package controller

import (
	"context"
	"regexp"
	"slices"
	"time"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
	"github.com/nolabs-ai/nono-operator/internal/profile"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

const (
	policyIndex        = "spec.policyRef"
	revisionAnnotation = "nono.sh/policy-revision"
	runAnnotation      = "nono.sh/run"
	runtimePath        = "/opt/nono"
	ManagedByLabel     = "app.kubernetes.io/managed-by"
	ManagerName        = "nono-operator"
)

var pinnedImage = regexp.MustCompile(`^[^[:space:]@]+@sha256:[a-f0-9]{64}$`)

func IsPinnedImage(image string) bool {
	return pinnedImage.MatchString(image)
}

type RunReconciler struct {
	client.Client
	Scheme       *runtime.Scheme
	RuntimeImage string
	JobTTL       *int32
	EnableHTTPS  bool
	AuditClaim   string
	Recorder     events.EventRecorder
}

func (r *RunReconciler) Setup(ctx context.Context, mgr ctrl.Manager) error {
	if err := mgr.GetFieldIndexer().IndexField(ctx, &api.NonoRun{}, policyIndex, func(obj client.Object) []string {
		return []string{obj.(*api.NonoRun).Spec.PolicyRef}
	}); err != nil {
		return err
	}
	return ctrl.NewControllerManagedBy(mgr).
		For(&api.NonoRun{}).
		Owns(&batch.Job{}).
		Watches(&core.Pod{}, handler.EnqueueRequestsFromMapFunc(runForPod)).
		Watches(&api.NonoPolicy{}, handler.EnqueueRequestsFromMapFunc(r.runsForPolicy)).
		Complete(r)
}

func runForPod(_ context.Context, pod client.Object) []ctrl.Request {
	name := pod.GetAnnotations()[runAnnotation]
	if name == "" {
		return nil
	}
	return []ctrl.Request{{NamespacedName: client.ObjectKey{Namespace: pod.GetNamespace(), Name: name}}}
}

func (r *RunReconciler) runsForPolicy(ctx context.Context, policy client.Object) []ctrl.Request {
	var runs api.NonoRunList
	if err := r.List(ctx, &runs, client.InNamespace(policy.GetNamespace()), client.MatchingFields{policyIndex: policy.GetName()}); err != nil {
		log.FromContext(ctx).Error(err, "list runs referencing policy")
		return nil
	}
	requests := make([]ctrl.Request, 0, len(runs.Items))
	for i := range runs.Items {
		run := &runs.Items[i]
		if run.Status.JobName == "" {
			requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(run)})
		}
	}
	return requests
}

func (r *RunReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var run api.NonoRun
	if err := r.Get(ctx, req.NamespacedName, &run); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !run.DeletionTimestamp.IsZero() || run.Status.Phase == "Succeeded" || run.Status.Phase == "Failed" {
		return ctrl.Result{}, nil
	}

	var job batch.Job
	err := r.Get(ctx, client.ObjectKey{Namespace: run.Namespace, Name: jobName(&run)}, &job)
	switch {
	case err == nil:
		if !metav1.IsControlledBy(&job, &run) || (run.Status.JobUID != "" && job.UID != run.Status.JobUID) {
			// A foreign Job won't trigger our owner watch when it disappears.
			return ctrl.Result{RequeueAfter: 30 * time.Second}, r.report(ctx, &run, nil, "JobConflict", "JobConflict", "A different Job already uses the run's Job name")
		}
		return ctrl.Result{}, r.observeJob(ctx, &run, &job)
	case !apierrors.IsNotFound(err):
		return ctrl.Result{}, err
	case run.Status.JobName != "":
		return ctrl.Result{}, r.report(ctx, &run, nil, "JobMissing", "JobMissing", "Job disappeared before its result was observed. Submit a new run to retry")
	}

	var policy api.NonoPolicy
	err = r.Get(ctx, client.ObjectKey{Namespace: run.Namespace, Name: run.Spec.PolicyRef}, &policy)
	if apierrors.IsNotFound(err) {
		return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyMissing", "PolicyMissing", "Waiting for the referenced policy")
	}
	if err != nil {
		return ctrl.Result{}, err
	}
	if !policy.DeletionTimestamp.IsZero() || !IsPinnedImage(policy.Spec.Image) {
		return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyInvalid", "PolicyInvalid", "Policy is deleting or lacks a digest-pinned image")
	}
	if err := profile.Validate(policy.Spec.Profile); err != nil {
		return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyInvalid", "ProfileInvalid", err.Error())
	}
	runtimeProfile := policy.Spec.Profile
	if len(policy.Spec.HTTPS) != 0 && !r.EnableHTTPS {
		return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyInvalid", "HTTPSDisabled", "Enable HTTPS egress in the operator chart to use this policy")
	}
	if policy.Spec.Audit && r.AuditClaim == "" {
		return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyInvalid", "AuditDisabled", "Configure an audit PVC in the operator chart to use this policy")
	}
	if len(policy.Spec.HTTPS) != 0 || len(policy.Spec.Tools) != 0 || policy.Spec.Audit || policy.Spec.Trust != nil {
		runtimeProfile, err = managedProfile(policy.Spec)
		if err != nil {
			return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyInvalid", "ManagedPolicyInvalid", err.Error())
		}
		if err := profile.Validate(runtimeProfile); err != nil {
			return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyInvalid", "ManagedPolicyInvalid", err.Error())
		}
	}
	if ws := run.Spec.Workspace; ws != nil && (ws.PersistentVolumeClaim == "" || ws.PersistentVolumeClaim == r.AuditClaim || !slices.Contains(policy.Spec.AllowedWorkspaceClaims, ws.PersistentVolumeClaim)) {
		return ctrl.Result{}, r.report(ctx, &run, nil, "WorkspaceDenied", "WorkspaceDenied", "Policy does not allow this workspace claim")
	}
	var trustFiles []string
	if policy.Spec.Trust != nil {
		if run.Spec.Workspace == nil {
			return ctrl.Result{}, r.report(ctx, &run, nil, "WorkspaceDenied", "TrustWorkspaceRequired", "A signed workspace policy requires an approved workspace claim")
		}
		trustFiles, err = requiredTrustFiles(policy.Spec.Trust)
		if err != nil {
			return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyInvalid", "TrustPolicyInvalid", err.Error())
		}
	}
	if len(run.Spec.Command) == 0 || run.Spec.Command[0] == "" {
		return ctrl.Result{}, r.report(ctx, &run, nil, "CommandInvalid", "CommandInvalid", "Command must start with a nonempty executable")
	}
	resources, err := resourcesForAgent(policy.Spec.Limits)
	if err != nil {
		return ctrl.Result{}, r.report(ctx, &run, nil, "PolicyInvalid", "LimitsInvalid", err.Error())
	}
	newJob, err := r.buildJob(&run, &policy, resources, runtimeProfile)
	if err != nil {
		return ctrl.Result{}, err
	}
	if policy.Spec.Trust != nil {
		configureTrust(newJob, policy.Spec.Trust, trustFiles)
	}
	if err := r.Create(ctx, newJob); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			if statusErr := r.report(ctx, &run, nil, "Pending", "JobCreateFailed", "Kubernetes rejected Job creation or was unavailable. Retrying"); statusErr != nil {
				return ctrl.Result{}, statusErr
			}
		}
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, r.report(ctx, &run, newJob, "Pending", "JobCreated", "Waiting for the Job to start")
}
