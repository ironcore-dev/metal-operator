// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"fmt"
	"maps"

	"github.com/ironcore-dev/controller-utils/clientutils"
	"github.com/ironcore-dev/controller-utils/metautils"
	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/task"
	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	"k8s.io/utils/lru"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	// ServerFinalizer is the finalizer for the server
	ServerFinalizer = "metal.ironcore.dev/server"
)

// ServerReconciler reconciles a Server object
type ServerReconciler struct {
	client.Client
	APIReader               client.Reader
	Scheme                  *runtime.Scheme
	Recorder                events.EventRecorder
	AbsenceCache            *lru.Cache
	MaxConcurrentReconciles int
	PowerControl            boot.PowerControl
	PowerInspector          boot.PowerInspector
	SystemInspector         boot.SystemInspector
}

// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=bmcs,verbs=get;list;watch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=bmcsecrets,verbs=get;list;watch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=endpoints,verbs=get;list;watch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=servers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=servers/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=servers/finalizers,verbs=update
// +kubebuilder:rbac:groups=metal.ironcore.dev,resources=serverconfigurations,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="batch",resources=jobs,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
func (r *ServerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	server := &metalv1alpha1.Server{}
	if err := r.Get(ctx, req.NamespacedName, server); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	return r.reconcileExists(ctx, server)
}

func (r *ServerReconciler) reconcileExists(ctx context.Context, server *metalv1alpha1.Server) (ctrl.Result, error) {
	if !server.DeletionTimestamp.IsZero() {
		return r.delete(ctx, server)
	}
	return r.reconcile(ctx, server)
}

func (r *ServerReconciler) delete(ctx context.Context, server *metalv1alpha1.Server) (ctrl.Result, error) {
	log := ctrl.LoggerFrom(ctx)
	if !controllerutil.ContainsFinalizer(server, ServerFinalizer) {
		return ctrl.Result{}, nil
	}

	log.V(1).Info("Deleting server")

	log.V(1).Info("Ensuring that the finalizer is removed")
	if modified, err := clientutils.PatchEnsureNoFinalizer(ctx, r.Client, server, ServerFinalizer); err != nil || modified {
		return ctrl.Result{}, err
	}
	log.V(1).Info("Ensured that the finalizer has been removed")
	log.V(1).Info("Deleted server")
	return ctrl.Result{}, nil
}

func (r *ServerReconciler) claimExists(ctx context.Context, server *metalv1alpha1.Server) (bool, error) {
	claimRef := server.Spec.ServerClaimRef
	if _, ok := r.AbsenceCache.Get(server.Spec.ServerClaimRef.UID); ok {
		return false, nil
	}

	claim := &metalv1alpha1.ServerClaim{}
	claimKey := client.ObjectKey{Namespace: claimRef.Namespace, Name: claimRef.Name}
	if err := r.APIReader.Get(ctx, claimKey, claim); err != nil {
		if !apierrors.IsNotFound(err) {
			return false, fmt.Errorf("getting claim %s: %w", claimKey, err)
		}

		r.AbsenceCache.Add(claimRef.UID, nil)
		return false, nil
	}
	if claimRef.UID != claim.UID {
		r.AbsenceCache.Add(claim.UID, nil)
		return false, nil
	}
	return true, nil
}

func (r *ServerReconciler) releaseServer(ctx context.Context, server *metalv1alpha1.Server) error {
	base := server.DeepCopy()
	server.Spec.Power = metalv1alpha1.PowerOff
	server.Spec.ServerClaimRef = nil
	return r.Patch(ctx, server, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
}

func (r *ServerReconciler) updateStatus(ctx context.Context, server *metalv1alpha1.Server) error {
	log := logf.FromContext(ctx)

	claimRef := server.Spec.ServerClaimRef

	power := metalv1alpha1.PowerStateUnknown
	if powerState, err := r.PowerInspector.PowerState(ctx, server); err != nil {
		log.Error(err, "Getting power state")
	} else {
		power = bootPowerStateToPowerState(powerState)
	}

	info := server.Status.Info
	capacity := server.Status.Capacity
	if sysInfo, err := r.SystemInspector.SystemInfo(ctx, server); err != nil {
		log.Error(err, "Getting system information")
	} else {
		info = metalv1alpha1.ServerInfo{
			Manufacturer: sysInfo.Manufacturer,
			BIOSVersion:  sysInfo.BIOSVersion,
			Model:        sysInfo.Model,
			SKU:          sysInfo.SKU,
			SerialNumber: sysInfo.SerialNumber,
		}
		capacity = make(metalv1alpha1.ResourceList)
		if sysInfo.LogicalCPUs != nil {
			capacity[metalv1alpha1.ResourceCPU] = *resource.NewQuantity(int64(*sysInfo.LogicalCPUs), resource.DecimalSI)
		}
		if sysInfo.MemoryBytes != nil {
			capacity[metalv1alpha1.ResourceMemory] = *resource.NewQuantity(*sysInfo.MemoryBytes, resource.BinarySI)
		}
		if sysInfo.StorageBytes != nil {
			capacity[metalv1alpha1.ResourceStorage] = *resource.NewQuantity(*sysInfo.StorageBytes, resource.BinarySI)
		}
	}

	var state metalv1alpha1.ServerState
	switch {
	case isServerParked(server):
		state = metalv1alpha1.ServerStateParked
	case claimRef != nil:
		if claimRef.UID == "" {
			state = metalv1alpha1.ServerStateAvailable
		} else {
			serverClaim := &metalv1alpha1.ServerClaim{}
			serverClaimKey := client.ObjectKey{Namespace: claimRef.Namespace, Name: claimRef.Name}
			if err := r.Get(ctx, serverClaimKey, serverClaim); err != nil {
				if !apierrors.IsNotFound(err) {
					return fmt.Errorf("getting claim %s: %w", claimRef.Name, err)
				}

				state = metalv1alpha1.ServerStateReleased
			} else {
				state = metalv1alpha1.ServerStateBound
			}
		}
	default:
		state = metalv1alpha1.ServerStateAvailable
	}

	if server.Status.State == state &&
		server.Status.ObservedGeneration == server.Generation &&
		server.Status.Power == power &&
		server.Status.Info == info &&
		maps.Equal(server.Status.Capacity, capacity) {
		return nil
	}
	base := server.DeepCopy()
	server.Status.State = state
	server.Status.Power = power
	server.Status.ObservedGeneration = server.Generation
	server.Status.Capacity = capacity
	server.Status.Info = info
	return r.Status().Patch(ctx, server, client.MergeFrom(base))
}

func (r *ServerReconciler) reconcile(ctx context.Context, server *metalv1alpha1.Server) (ctrlRes ctrl.Result, retErr error) {
	log := ctrl.LoggerFrom(ctx)

	res, err := r.handleOperation(ctx, server)
	if err != nil {
		if !apierrors.IsConflict(err) {
			return ctrl.Result{}, fmt.Errorf("handling operation: %w", err)
		}
		log.V(1).Info("Server changed concurrently")
		return ctrl.Result{}, nil
	}
	if !res.Done() {
		return res.AsReconcileResult(), nil
	}

	defer func() {
		if err := r.updateStatus(ctx, server); err != nil {
			if retErr == nil {
				retErr = err
			} else {
				log.Error(err, "Failed to update status")
			}
		}
	}()

	if modified, err := clientutils.PatchEnsureFinalizer(ctx, r.Client, server, ServerFinalizer); err != nil || modified {
		log.V(1).Info("Added finalizer")
		return ctrl.Result{}, err
	}

	if isServerParked(server) {
		log.V(5).Info("Server is parked, standing down")
		return ctrl.Result{}, nil
	}

	claimRef := server.Spec.ServerClaimRef
	if claimRef == nil || claimRef.UID == "" {
		res, err = r.PowerControl.ApplyPower(ctx, server, powerToBool(server.Spec.Power), func() error {
			log.V(1).Info("Updating server power", "power", server.Spec.Power)
			return nil
		})
		if err != nil {
			return ctrl.Result{}, err
		}
		return res.AsReconcileResult(), nil
	}

	log.V(5).Info("Checking if the claim exists", "claimRef", claimRef)
	ok, err := r.claimExists(ctx, server)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("checking if claim exists: %w", err)
	}
	if ok {
		log.V(5).Info("Claim is present")
		res, err = r.PowerControl.ApplyPower(ctx, server, powerToBool(server.Spec.Power), func() error {
			log.V(1).Info("Updating server power", "power", server.Spec.Power)
			return nil
		})
		if err != nil {
			return ctrl.Result{}, err
		}
		return res.AsReconcileResult(), nil
	}

	switch server.Spec.ReclaimPolicy {
	case metalv1alpha1.ServerReclaimPolicyRetain:
		res, err = r.PowerControl.ApplyPower(ctx, server, powerToBool(server.Spec.Power), func() error {
			log.V(1).Info("Updating server power", "power", server.Spec.Power)
			return nil
		})
		if err != nil {
			return ctrl.Result{}, err
		}
		return res.AsReconcileResult(), nil
	case metalv1alpha1.ServerReclaimPolicyReuse:
		log.V(1).Info("Releasing server per reuse policy")
		if err := r.releaseServer(ctx, server); err != nil {
			return ctrl.Result{}, fmt.Errorf("removing claim: %w", err)
		}
		return res.AsReconcileResult(), nil
	default:
		return ctrl.Result{}, reconcile.TerminalError(fmt.Errorf("invalid reclaim policy %q", server.Spec.ReclaimPolicy))
	}
}

func (r *ServerReconciler) parkServer(ctx context.Context, server *metalv1alpha1.Server) (task.Result, error) {
	log := logf.FromContext(ctx)

	if isServerParked(server) {
		return task.Result{}, nil
	}

	res, err := r.PowerControl.ApplyPower(ctx, server, false, func() error {
		log.V(1).Info("Powering off server")
		return nil
	})
	if err != nil {
		return task.Result{}, fmt.Errorf("powering off server: %w", err)
	}
	if !res.Done() {
		return res, nil
	}

	base := server.DeepCopy()
	metav1.SetMetaDataAnnotation(&server.ObjectMeta, metalv1alpha1.ParkedAnnotation, "true")
	if err := r.Patch(ctx, server, client.MergeFromWithOptions(base, &client.MergeFromWithOptimisticLock{})); err != nil {
		return task.Result{}, fmt.Errorf("setting parked annotation: %w", err)
	}

	r.Recorder.Eventf(server, nil, v1.EventTypeNormal, "Parked", "Park", "Server has been parked")
	return task.Result{}, nil
}

func (r *ServerReconciler) handleOperation(ctx context.Context, server *metalv1alpha1.Server) (task.Result, error) {
	log := ctrl.LoggerFrom(ctx)
	operation, ok := server.GetAnnotations()[metalv1alpha1.OperationAnnotation]
	if !ok {
		return task.Result{}, nil
	}

	switch operation {
	case metalv1alpha1.OperationAnnotationPark:
		res, err := r.parkServer(ctx, server)
		if err != nil {
			return task.Result{}, fmt.Errorf("parking server: %w", err)
		}
		if !res.Done() {
			return res, nil
		}
	case metalv1alpha1.OperationAnnotationUnpark:
		res, err := r.unparkServer(ctx, server)
		if err != nil {
			return task.Result{}, fmt.Errorf("unparking server: %w", err)
		}
		if !res.Done() {
			return res, nil
		}
	case metalv1alpha1.OperationAnnotationReboot:
		if err := r.PowerControl.Reboot(ctx, server); err != nil {
			return task.Result{}, fmt.Errorf("rebooting server: %w", err)
		}
	default:
		log.V(1).Info("Unsupported Server operation annotation", "Operation", operation)
		r.Recorder.Eventf(server, nil, v1.EventTypeWarning, "UnsupportedOperation", "HandleOperation", "Unsupported operation annotation %q", operation)
	}

	if err := r.removeOperationAnnotation(ctx, server); err != nil {
		return task.Result{}, err
	}
	log.V(1).Info("Removed operation annotation", "Operation", operation)
	return task.Result{}, nil
}

func (r *ServerReconciler) removeOperationAnnotation(ctx context.Context, server *metalv1alpha1.Server) error {
	serverBase := server.DeepCopy()
	metautils.DeleteAnnotation(server, metalv1alpha1.OperationAnnotation)
	if err := r.Patch(ctx, server, client.MergeFromWithOptions(serverBase, client.MergeFromWithOptimisticLock{})); err != nil {
		return fmt.Errorf("removing operation annotation: %w", err)
	}
	return nil
}

func (r *ServerReconciler) unparkServer(ctx context.Context, server *metalv1alpha1.Server) (task.Result, error) { //nolint:unparam
	log := ctrl.LoggerFrom(ctx)

	if !isServerParked(server) {
		log.V(5).Info("Server is not parked, nothing to do")
		return task.Result{}, nil
	}

	log.V(1).Info("Unparking server")
	serverBase := server.DeepCopy()
	metautils.DeleteAnnotation(server, metalv1alpha1.ParkedAnnotation)
	if err := r.Patch(ctx, server, client.MergeFromWithOptions(serverBase, client.MergeFromWithOptimisticLock{})); err != nil {
		return task.Result{}, fmt.Errorf("removing parked state: %w", err)
	}
	r.Recorder.Eventf(server, nil, v1.EventTypeNormal, "Unparked", "Unpark", "Server unparked")
	return task.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *ServerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: r.MaxConcurrentReconciles,
		}).
		For(&metalv1alpha1.Server{}).
		Watches(
			&metalv1alpha1.ServerClaim{},
			r.enqueueServerByClaim(),
		).
		Complete(r)
}

func (r *ServerReconciler) enqueueServerByClaim() handler.EventHandler {
	return handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []ctrl.Request {
		claim := obj.(*metalv1alpha1.ServerClaim)
		if claim.Spec.ServerRef == nil {
			return nil
		}
		return []ctrl.Request{{Name: claim.Spec.ServerRef.Name}}
	})
}
