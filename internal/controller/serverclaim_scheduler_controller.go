// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"fmt"
	"iter"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

type ServerInfo struct {
	server *metalv1alpha1.Server
	claims map[types.UID]*metalv1alpha1.ServerClaim
}

func (i *ServerInfo) Server() *metalv1alpha1.Server {
	return i.server
}

type ServerClaimCache struct {
	servers map[string]*ServerInfo
}

func newServerInfo() *ServerInfo {
	return &ServerInfo{
		claims: make(map[types.UID]*metalv1alpha1.ServerClaim),
	}
}

func (c *ServerClaimCache) AddServer(server *metalv1alpha1.Server) {
	s, ok := c.servers[server.Name]
	if !ok {
		s = newServerInfo()
		if c.servers == nil {
			c.servers = map[string]*ServerInfo{}
		}
		c.servers[server.Name] = s
	}
	s.server = server
}

func (c *ServerClaimCache) RemoveServer(server *metalv1alpha1.Server) {
	s, ok := c.servers[server.Name]
	if !ok {
		return
	}

	s.server = nil
	if len(s.claims) == 0 {
		delete(c.servers, server.Name)
	}
}

func (c *ServerClaimCache) AddClaim(claim *metalv1alpha1.ServerClaim) {
	server := claim.Spec.ServerRef
	s, ok := c.servers[server.Name]
	if !ok {
		s = newServerInfo()
		if c.servers == nil {
			c.servers = map[string]*ServerInfo{}
		}
		c.servers[server.Name] = s
	}

	s.claims[claim.UID] = claim
}

func (c *ServerClaimCache) RemoveClaim(claim *metalv1alpha1.ServerClaim) {
	server := claim.Spec.ServerRef
	s, ok := c.servers[server.Name]
	if !ok {
		return
	}

	delete(s.claims, claim.UID)
	// Garbage collect non-existent server if it's not used anymore.
	if len(s.claims) == 0 && s.server == nil {
		delete(c.servers, server.Name)
	}
}

func (c *ServerClaimCache) Servers() iter.Seq[*ServerInfo] {
	return func(yield func(*ServerInfo) bool) {
		for _, server := range c.servers {
			if server.server == nil {
				continue
			}
			if !yield(server) {
				return
			}
		}
	}
}

// ServerClaimSchedulerReconciler schedules unbound ServerClaims onto matching Servers
// and drives the claim phase from Unbound to Bound once the binding is complete.
type ServerClaimSchedulerReconciler struct {
	client.Client
	events.EventRecorder
	APIReader client.Reader
	cache     ServerClaimCache
}

// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=serverclaims,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=serverclaims/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=serverclaims/finalizers,verbs=update
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=servers,verbs=get;list;watch;update;patch

// Reconcile moves a ServerClaim from unbound to bound by selecting a matching,
// claimable Server, claiming it and recording the server reference on the claim.
func (r *ServerClaimSchedulerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	claim := &metalv1alpha1.ServerClaim{}
	if err := r.Get(ctx, req.NamespacedName, claim); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !claim.DeletionTimestamp.IsZero() || claim.Spec.ServerRef != nil {
		return ctrl.Result{}, nil
	}
	return r.schedule(ctx, claim)
}

func (r *ServerClaimSchedulerReconciler) toleratesTaints(info *ServerInfo, claim *metalv1alpha1.ServerClaim) bool {
	return tolerates(info.Server().Spec.Taints, claim.Spec.Tolerations)
}

func (r *ServerClaimSchedulerReconciler) matchesLabels(server *ServerInfo, claim *metalv1alpha1.ServerClaim) (bool, error) {
	serverSel := claim.Spec.ServerSelector
	if serverSel == nil {
		return true, nil
	}
	sel, err := metav1.LabelSelectorAsSelector(serverSel)
	if err != nil {
		return false, err
	}
	return sel.Matches(labels.Set(server.Server().Labels)), nil
}

func (r *ServerClaimSchedulerReconciler) schedule(ctx context.Context, claim *metalv1alpha1.ServerClaim) (res ctrl.Result, err error) {
	log := ctrl.LoggerFrom(ctx)

	// late state initialization, so unscheduled claims show up as Unbound
	if claim.Status.Phase == "" {
		if modified, err := r.patchClaimPhase(ctx, r.Client, claim, metalv1alpha1.PhaseUnbound); err != nil || modified {
			return ctrl.Result{}, err
		}
	}

	var filtered []*ServerInfo
	for server := range r.cache.Servers() {
		if !r.isServerClaimable(server) {
			log.V(5).Info("Server filtered", "reason", "server not claimable")
			continue
		}
		if !r.toleratesTaints(server, claim) {
			log.V(5).Info("Server filtered", "reason", "taints do not match")
			continue
		}
		ok, err := r.matchesLabels(server, claim)
		if err != nil {
			return ctrl.Result{}, reconcile.TerminalError(fmt.Errorf("matching server labels: %w", err))
		}
		if !ok {
			log.V(5).Info("Server filtered", "reason", "labels do not match")
			continue
		}

		filtered = append(filtered, server)
	}
	if len(filtered) == 0 {
		r.Eventf(claim, nil, v1.EventTypeNormal, "OutOfCapacity", "Scheduling", "No servers available after filtering to schedule claim on")
		return ctrl.Result{}, nil
	}

	server := filtered[0].Server()
	log.V(1).Info("Binding claim to server", "serverName", server.Name)
	return ctrl.Result{}, r.bind(ctx, claim, server)
}

func (r *ServerClaimSchedulerReconciler) bind(ctx context.Context, claim *metalv1alpha1.ServerClaim, server *metalv1alpha1.Server) error {
	base := claim.DeepCopy()
	claim.Spec.ServerRef = &metalv1alpha1.LocalObjectReference{
		Name: server.Name,
	}
	if err := r.Patch(ctx, claim, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); err != nil {
		return fmt.Errorf("binding claim: %w", err)
	}
	return nil
}

func (r *ServerClaimSchedulerReconciler) isServerClaimable(info *ServerInfo) bool {
	server := info.Server()
	if !server.DeletionTimestamp.IsZero() {
		return false
	}
	if server.Spec.Unclaimable {
		return false
	}
	if server.Status.State != metalv1alpha1.ServerStateAvailable {
		return false
	}
	if isServerParked(server) {
		return false
	}
	if server.Spec.ServerClaimRef != nil {
		return false
	}
	return true
}

func (r *ServerClaimSchedulerReconciler) patchClaimPhase(
	ctx context.Context,
	c client.Client,
	claim *metalv1alpha1.ServerClaim,
	phase metalv1alpha1.Phase,
) (bool, error) {
	if claim.Status.Phase == phase {
		return false, nil
	}
	claimBase := claim.DeepCopy()
	claim.Status.Phase = phase
	if err := c.Status().Patch(ctx, claim, client.MergeFromWithOptions(claimBase, client.MergeFromWithOptimisticLock{})); err != nil {
		return false, fmt.Errorf("failed to patch server claim phase: %w", err)
	}
	return true, nil
}

func (r *ServerClaimSchedulerReconciler) claimIsAssigned() predicate.Predicate {
	return predicate.NewPredicateFuncs(func(obj client.Object) bool {
		claim := obj.(*metalv1alpha1.ServerClaim)
		return claim.Spec.ServerRef != nil
	})
}

func (r *ServerClaimSchedulerReconciler) claimIsNotAssigned() predicate.Predicate {
	return predicate.NewPredicateFuncs(func(obj client.Object) bool {
		claim := obj.(*metalv1alpha1.ServerClaim)
		return claim.Spec.ServerRef == nil
	})
}

func (r *ServerClaimSchedulerReconciler) handleAssignedClaim() handler.EventHandler {
	return handler.Funcs{
		CreateFunc: func(ctx context.Context, evt event.CreateEvent, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) {
			claim := evt.Object.(*metalv1alpha1.ServerClaim)
			r.cache.AddClaim(claim)
		},
		UpdateFunc: func(ctx context.Context, evt event.UpdateEvent, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) {
			claim := evt.ObjectNew.(*metalv1alpha1.ServerClaim)
			if claim.Spec.ServerRef == nil {
				return
			}

			r.cache.AddClaim(claim)
		},
		DeleteFunc: func(ctx context.Context, evt event.DeleteEvent, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) {
			claim := evt.Object.(*metalv1alpha1.ServerClaim)
			r.cache.RemoveClaim(claim)
		},
	}
}

func (r *ServerClaimSchedulerReconciler) handleServer() handler.EventHandler {
	return handler.Funcs{
		CreateFunc: func(ctx context.Context, evt event.CreateEvent, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) {
			server := evt.Object.(*metalv1alpha1.Server)
			r.cache.AddServer(server)
			r.enqueueUnscheduledClaims(ctx, queue)
		},
		UpdateFunc: func(ctx context.Context, evt event.UpdateEvent, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) {
			server := evt.ObjectNew.(*metalv1alpha1.Server)
			r.cache.AddServer(server)
			r.enqueueUnscheduledClaims(ctx, queue)
		},
		DeleteFunc: func(ctx context.Context, evt event.DeleteEvent, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) {
			server := evt.Object.(*metalv1alpha1.Server)
			r.cache.RemoveServer(server)
		},
	}
}

func (r *ServerClaimSchedulerReconciler) enqueueUnscheduledClaims(
	ctx context.Context,
	queue workqueue.TypedRateLimitingInterface[reconcile.Request],
) {
	log := logf.FromContext(ctx)
	claimList := &metalv1alpha1.ServerClaimList{}
	if err := r.List(ctx, claimList,
		client.MatchingFields{serverRefField: ""},
	); err != nil {
		log.Error(err, "Listing machine pools")
		return
	}

	for _, claim := range claimList.Items {
		if !claim.DeletionTimestamp.IsZero() {
			continue
		}
		if claim.Spec.ServerRef != nil {
			continue
		}
		queue.Add(ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&claim)})
	}
}

// SetupWithManager sets up the controller with the Manager.
func (r *ServerClaimSchedulerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		Named("serverclaim-scheduler").
		WithOptions(controller.Options{
			// Only a single concurrent reconcile since it is serialized on the scheduling algorithm's node fitting.
			MaxConcurrentReconciles: 1,
		}).
		For(
			&metalv1alpha1.ServerClaim{},
			builder.WithPredicates(r.claimIsNotAssigned()),
		).
		Watches(
			&metalv1alpha1.ServerClaim{},
			r.handleAssignedClaim(),
			builder.WithPredicates(r.claimIsAssigned()),
		).
		Watches(
			&metalv1alpha1.Server{},
			r.handleServer(),
		).
		Complete(r)
}
