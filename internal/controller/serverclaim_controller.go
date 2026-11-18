// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"cmp"
	"context"
	"fmt"

	"github.com/ironcore-dev/controller-utils/clientutils"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
	"github.com/ironcore-dev/metal-operator/internal/image"
	"github.com/ironcore-dev/metal-operator/internal/task"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	serverClaimFinalizer = "metal.ironcore.dev/serverclaim"
)

// ServerClaimReconciler reconciles a ServerClaim object.
type ServerClaimReconciler struct {
	client.Client
	Scheme                  *runtime.Scheme
	MaxConcurrentReconciles int

	RepositoryProvider image.RepositoryProvider
	ImageResolver      image.Resolver
	PowerControl       boot.PowerControl

	DirectDeployer deploy.DirectDeployer
	DiskDeployer   deploy.DiskDeployer
}

// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=serverclaims,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=serverclaims/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=serverclaims/finalizers,verbs=update
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=servers,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=serverbootconfigurations,verbs=get;list;watch;create;update;patch;delete

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
func (r *ServerClaimReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	claim := &metalv1alpha1.ServerClaim{}
	if err := r.Get(ctx, req.NamespacedName, claim); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	serverRef := claim.Spec.ServerRef
	if serverRef == nil {
		log.V(5).Info("Server claim has not yet been scheduled")
		return ctrl.Result{}, nil
	}

	return r.reconcileExists(ctx, claim)
}

func (r *ServerClaimReconciler) reconcileExists(ctx context.Context, claim *metalv1alpha1.ServerClaim) (ctrl.Result, error) {
	if !claim.DeletionTimestamp.IsZero() {
		return r.delete(ctx, claim)
	}
	return r.reconcile(ctx, claim)
}

func (r *ServerClaimReconciler) delete(ctx context.Context, claim *metalv1alpha1.ServerClaim) (ctrl.Result, error) {
	log := ctrl.LoggerFrom(ctx)
	log.V(1).Info("Deleting ServerClaim")
	if !controllerutil.ContainsFinalizer(claim, serverClaimFinalizer) {
		return ctrl.Result{}, nil
	}

	server := &metalv1alpha1.Server{}
	serverKey := client.ObjectKey{Name: claim.Spec.ServerRef.Name}
	if err := r.Get(ctx, serverKey, server); err != nil {
		return ctrl.Result{}, fmt.Errorf("getting server: %w", err)
	}

	serverClaimRef := server.Spec.ServerClaimRef
	if serverClaimRef == nil || serverClaimRef.Namespace != claim.Namespace || serverClaimRef.Name != claim.Name {
		log.V(1).Info("Server is already unbound / running a different claim, releasing finalizer",
			"serverClaimRef", serverClaimRef)
		return ctrl.Result{}, clientutils.PatchRemoveFinalizer(ctx, r.Client, claim, serverClaimFinalizer)
	}

	records, err := deploy.GetRecordsFor(ctx, r.Client, claim)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("getting records: %w", err)
	}

	if records == nil || records.Image() == nil {
		log.V(1).Info("No records / image for claim, releasing finalizer")
		return ctrl.Result{}, clientutils.PatchRemoveFinalizer(ctx, r.Client, claim, serverClaimFinalizer)
	}

	var res task.Result
	switch kind := records.Image().Kind; kind {
	case metalv1alpha1.ImageKindDirect:
		res, err = r.DirectDeployer.Cleanup(ctx, server, client.ObjectKeyFromObject(claim))
	case metalv1alpha1.ImageKindDisk:
		res, err = r.DiskDeployer.Cleanup(ctx, server, client.ObjectKeyFromObject(claim))
	default:
		err = fmt.Errorf("unknown image kind: %s", kind)
	}
	if err != nil {
		return ctrl.Result{}, err
	}
	if !res.Done() {
		return res.AsReconcileResult(), nil
	}

	log.V(1).Info("Claim cleaned up, releasing finalizer")
	return ctrl.Result{}, clientutils.PatchRemoveFinalizer(ctx, r.Client, claim, serverClaimFinalizer)
}

func (r *ServerClaimReconciler) resolveImage(
	ctx context.Context,
	server *metalv1alpha1.Server,
	claim *metalv1alpha1.ServerClaim,
	records deploy.Records,
) error {
	log := logf.FromContext(ctx)

	img := claim.Spec.Image
	repo, err := r.RepositoryProvider.RepositoryFor(img)
	if err != nil {
		return fmt.Errorf("getting repository for %q: %w", img, err)
	}

	imageRef, imageKind, err := r.ImageResolver.Resolve(ctx, repo, img, server.Spec.Architecture)
	if err != nil {
		return fmt.Errorf("resolving image ref of %q: %w", img, err)
	}

	log.V(5).Info("Resolved image", "image", img, "imageRef", imageRef, "imageKind", imageKind)

	log.V(5).Info("Setting image")
	return records.SetImage(ctx, metalv1alpha1.Image{
		Ref:  imageRef,
		Kind: imageKind,
	})
}

func (r *ServerClaimReconciler) bindClaim(
	ctx context.Context,
	server *metalv1alpha1.Server,
	claim *metalv1alpha1.ServerClaim,
) error {
	base := server.DeepCopy()
	server.Spec.ServerClaimRef = &metalv1alpha1.NamespacedUIDReference{
		Namespace: claim.Namespace,
		Name:      claim.Name,
		UID:       claim.UID,
	}
	return r.Patch(ctx, server, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
}

func (r *ServerClaimReconciler) patchClaimStatus(
	ctx context.Context,
	claim *metalv1alpha1.ServerClaim,
	phase metalv1alpha1.Phase,
) error {
	if claim.Status.Phase == phase {
		return nil
	}
	base := claim.DeepCopy()
	claim.Status.Phase = phase
	return r.Status().Patch(ctx, claim, client.MergeFrom(base))
}

func powerToBool(power metalv1alpha1.Power) bool {
	var b bool
	if power == metalv1alpha1.PowerOn {
		b = true
	}
	return b
}

func bootPowerStateToPowerState(bootPowerState boot.PowerState) metalv1alpha1.PowerState {
	switch bootPowerState {
	case boot.PowerStateUnknown:
		return metalv1alpha1.PowerStateUnknown
	case boot.PowerStateOn:
		return metalv1alpha1.PowerStateOn
	case boot.PowerStateOff:
		return metalv1alpha1.PowerStateOff
	case boot.PowerStatePoweringOn:
		return metalv1alpha1.PowerStatePoweringOn
	case boot.PowerStatePoweringOff:
		return metalv1alpha1.PowerStatePoweringOff
	default:
		return metalv1alpha1.PowerStateUnknown
	}
}

func (r *ServerClaimReconciler) updateClaimStatus(
	ctx context.Context,
	claim *metalv1alpha1.ServerClaim,
	records deploy.Records,
) error {
	var phase metalv1alpha1.Phase
	switch {
	case records == nil || records.Image() == nil:
		phase = metalv1alpha1.PhasePending
	case records.Image().Kind == metalv1alpha1.ImageKindDirect && records.MarkerExists(metalv1alpha1.MarkerBooted):
		phase = metalv1alpha1.PhaseBooted
	case records.Image().Kind == metalv1alpha1.ImageKindDisk && records.MarkerExists(metalv1alpha1.MarkerDiskRebooted):
		phase = metalv1alpha1.PhaseBooted
	default:
		phase = metalv1alpha1.PhasePending
	}

	return r.patchClaimStatus(ctx, claim, phase)
}

func (r *ServerClaimReconciler) reconcile(ctx context.Context, claim *metalv1alpha1.ServerClaim) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	server := &metalv1alpha1.Server{}
	serverKey := client.ObjectKey{Name: claim.Spec.ServerRef.Name}
	if err := r.Get(ctx, serverKey, server); err != nil {
		return ctrl.Result{}, fmt.Errorf("getting server: %w", err)
	}

	if isServerParked(server) {
		log.V(1).Info("Server is parked, standing down")
		return ctrl.Result{}, nil
	}

	serverClaimRef := server.Spec.ServerClaimRef
	if serverClaimRef == nil || serverClaimRef.Namespace == claim.Namespace && serverClaimRef.Name == claim.Name && serverClaimRef.UID == "" {
		if !server.DeletionTimestamp.IsZero() {
			log.V(1).Info("Won't bind claim to server in deletion")
			return ctrl.Result{}, r.updateClaimStatus(ctx, claim, nil)
		}
		log.V(1).Info("Binding claim")
		return ctrl.Result{}, r.bindClaim(ctx, server, claim)
	}

	if serverClaimRef.Namespace != claim.Namespace || serverClaimRef.Name != claim.Name {
		log.V(1).Info("Server is bound to another claim",
			"otherServerClaim", klog.KRef(serverClaimRef.Namespace, serverClaimRef.Name))
		if err := r.updateClaimStatus(ctx, claim, nil); err != nil {
			return ctrl.Result{}, fmt.Errorf("updating claim status: %w", err)
		}
		return ctrl.Result{}, nil
	}

	modified, err := clientutils.PatchEnsureFinalizer(ctx, r.Client, claim, serverClaimFinalizer)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("patching finalizer: %w", err)
	}
	if modified {
		return ctrl.Result{}, nil
	}

	records, err := deploy.GetOrCreateRecordsFor(ctx, r.Client, claim)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("getting records: %w", err)
	}
	defer func() {
		if err := r.updateClaimStatus(ctx, claim, records); err != nil {
			log.Error(err, "Failed to update claim status")
		}
	}()

	if records.Image() == nil {
		if err := r.resolveImage(ctx, server, claim, records); err != nil {
			return ctrl.Result{}, fmt.Errorf("resolving image: %w", err)
		}
	}

	if claim.Spec.Power == metalv1alpha1.PowerOff {
		res, err := r.PowerControl.ApplyPower(ctx, server, false, func() error {
			log.V(1).Info("Powering off server")
			return nil
		})
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("powering off server: %w", err)
		}
		return res.AsReconcileResult(), nil
	}

	switch kind := records.Image().Kind; kind {
	case metalv1alpha1.ImageKindDirect:
		return r.reconcileDirect(ctx, server, claim, records)
	case metalv1alpha1.ImageKindDisk:
		return r.reconcileDisk(ctx, server, claim, records)
	default:
		return ctrl.Result{}, reconcile.TerminalError(fmt.Errorf("unknown image kind %q", kind))
	}
}

func (r *ServerClaimReconciler) getUserData(ctx context.Context, namespace string, ref *metalv1alpha1.LocalObjectKeyReference) ([]byte, error) {
	secret := &corev1.Secret{}
	secretKey := client.ObjectKey{Namespace: namespace, Name: ref.Name}
	if err := r.Get(ctx, secretKey, secret); err != nil {
		return nil, fmt.Errorf("getting secret %s: %w", ref.Name, err)
	}

	key := cmp.Or(ref.Key, metalv1alpha1.DefaultUserDataKey)
	userData, ok := secret.Data[key]
	if !ok {
		return nil, fmt.Errorf("secret %q does not contain key %q", secret.Name, key)
	}
	return userData, nil
}

func (r *ServerClaimReconciler) reconcileDirect(ctx context.Context, server *metalv1alpha1.Server, claim *metalv1alpha1.ServerClaim, records deploy.Records) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var userData []byte
	if ref := claim.Spec.UserDataRef; ref != nil {
		retrievedUserData, err := r.getUserData(ctx, claim.Namespace, ref)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("getting user data: %w", err)
		}

		userData = retrievedUserData
	}

	res, err := r.DirectDeployer.Deploy(ctx, server, records, deploy.DirectConfig{
		Metadata: boot.ServerClaimMetadata{
			Namespace: claim.Namespace,
			Name:      claim.Name,
			UID:       claim.UID,
		},
		ImageRef: records.Image().Ref,
		UserData: userData,
		Hostname: claim.Name,
		Cmdline:  claim.Spec.Cmdline,
		Args:     claim.Spec.Args,
	})
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("deploy direct: %w", err)
	}
	if !res.Done() {
		return res.AsReconcileResult(), nil
	}

	res, err = r.PowerControl.ApplyPower(ctx, server, true, func() error {
		log.V(1).Info("Powering on server")
		return nil
	})
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("powering on server: %w", err)
	}
	if !res.Done() {
		return res.AsReconcileResult(), nil
	}
	log.V(5).Info("Server is powered on")
	if err := records.UpdateMarkers(ctx, deploy.AddMarker(metalv1alpha1.MarkerBooted)); err != nil {
		return ctrl.Result{}, fmt.Errorf("updating markers: %w", err)
	}
	return ctrl.Result{}, nil
}

func (r *ServerClaimReconciler) reconcileDisk(ctx context.Context, server *metalv1alpha1.Server, claim *metalv1alpha1.ServerClaim, records deploy.Records) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var userData []byte
	if ref := claim.Spec.UserDataRef; ref != nil {
		retrievedUserData, err := r.getUserData(ctx, claim.Namespace, ref)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("getting user data: %w", err)
		}

		userData = retrievedUserData
	}

	res, err := r.DiskDeployer.Deploy(ctx, server, records, deploy.DiskConfig{
		Metadata: boot.ServerClaimMetadata{
			Namespace: claim.Namespace,
			Name:      claim.Name,
			UID:       claim.UID,
		},
		ImageRef: records.Image().Ref,
		Hostname: claim.Name,
		UserData: userData,
	})
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("deploy disk: %w", err)
	}
	if !res.Done() {
		return res.AsReconcileResult(), nil
	}

	res, err = r.PowerControl.ApplyPower(ctx, server, true, func() error {
		log.V(1).Info("Powering on server")
		return nil
	})
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("powering on server: %w", err)
	}
	if !res.Done() {
		return res.AsReconcileResult(), nil
	}
	log.V(5).Info("Server is powered on")
	if err := records.UpdateMarkers(ctx, deploy.AddMarker(metalv1alpha1.MarkerBooted)); err != nil {
		return ctrl.Result{}, fmt.Errorf("updating markers: %w", err)
	}
	return ctrl.Result{}, nil
}

func (r *ServerClaimReconciler) claimIsAssigned() predicate.Predicate {
	return predicate.NewPredicateFuncs(func(obj client.Object) bool {
		claim := obj.(*metalv1alpha1.ServerClaim)
		return claim.Spec.ServerRef != nil
	})
}

// SetupWithManager sets up the controller with the Manager.
func (r *ServerClaimReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: r.MaxConcurrentReconciles,
		}).
		For(&metalv1alpha1.ServerClaim{}, builder.WithPredicates(r.claimIsAssigned())).
		Watches(&metalv1alpha1.Server{}, r.enqueueClaimsByServer()).
		Owns(&metalv1alpha1.Records{}).
		Owns(&metalv1alpha1.Artifact{}).
		Owns(&metalv1alpha1.Exposure{}).
		Owns(&metalv1alpha1.GlobalExposure{}).
		Complete(r)
}

func (r *ServerClaimReconciler) enqueueClaimsByServer() handler.EventHandler {
	return handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, object client.Object) []reconcile.Request {
		log := ctrl.LoggerFrom(ctx)

		server := object.(*metalv1alpha1.Server)

		claimList := &metalv1alpha1.ServerClaimList{}
		if err := r.List(ctx, claimList, client.MatchingFields{serverRefField: server.Name}); err != nil {
			log.Error(err, "Failed to list ServerClaims")
			return nil
		}

		req := make([]reconcile.Request, 0, len(claimList.Items))
		for _, claim := range claimList.Items {
			req = append(req, reconcile.Request{
				Namespace: claim.Namespace,
				Name:      claim.Name,
			})
		}
		return req
	})
}
