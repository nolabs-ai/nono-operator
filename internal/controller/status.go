package controller

import (
	"context"
	"fmt"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// report never clears the identity of an observed execution. In particular, a
// conflict or a TTL deletion cannot make that run eligible to create another Job.
func (r *RunReconciler) report(ctx context.Context, run *api.NonoRun, job *batch.Job, phase, reason, message string) error {
	status := &run.Status
	previous := meta.FindStatusCondition(status.Conditions, "Succeeded")
	// Pod termination and Job failure arrive independently with the same cause.
	emitEvent := previous == nil || previous.Reason != reason || previous.Message != message
	changed := status.Phase != phase
	status.Phase = phase
	if job != nil && status.JobName == "" {
		status.JobName = job.Name
		status.JobUID = job.UID
		status.PolicyRevision = job.Annotations[revisionAnnotation]
		changed = true
	}
	set := func(name string, value metav1.ConditionStatus, why, detail string) {
		if meta.SetStatusCondition(&status.Conditions, metav1.Condition{
			Type: name, Status: value, ObservedGeneration: run.Generation, Reason: why, Message: detail,
		}) {
			changed = true
		}
	}
	if status.JobName == "" {
		set("Submitted", metav1.ConditionFalse, reason, message)
	} else {
		set("Submitted", metav1.ConditionTrue, "JobCreated", "Job created for this run")
	}
	result := metav1.ConditionUnknown
	eventType := core.EventTypeWarning
	switch phase {
	case "Succeeded":
		result = metav1.ConditionTrue
		eventType = core.EventTypeNormal
	case "Failed":
		result = metav1.ConditionFalse
	case "Pending", "Active":
		if reason == "JobCreated" || reason == "JobActive" {
			eventType = core.EventTypeNormal
		}
	}
	set("Succeeded", result, reason, message)
	if !changed {
		return nil
	}
	if err := r.Status().Update(ctx, run); err != nil {
		return err
	}
	if emitEvent && r.Recorder != nil {
		r.Recorder.Eventf(run, nil, eventType, reason, "Reconcile", "%s", message)
	}
	return nil
}

func (r *RunReconciler) observeJob(ctx context.Context, run *api.NonoRun, job *batch.Job) error {
	phase, reason, message := "Pending", "JobCreated", "Waiting for the Job to start"
	// Active can drop to zero while the Job controller finalizes its result.
	if job.Status.Active > 0 || run.Status.Phase == "Active" {
		phase, reason, message = "Active", "JobActive", "Job is active"
	}
	for _, condition := range job.Status.Conditions {
		if condition.Status != core.ConditionTrue {
			continue
		}
		switch condition.Type {
		case batch.JobComplete:
			return r.report(ctx, run, job, "Succeeded", "JobComplete", "Job completed successfully")
		case batch.JobFailed:
			phase, reason, message = "Failed", condition.Reason, condition.Message
			if reason == "" {
				reason = "JobFailed"
			}
			if message == "" {
				message = "Job failed"
			}
		}
	}

	// Only use pods controlled by this exact Job. Never copy workload output
	// or arbitrary termination messages to the operator's status or events.
	var pods core.PodList
	if err := r.List(ctx, &pods, client.InNamespace(job.Namespace), client.MatchingLabels{batch.ControllerUidLabel: string(job.UID)}); err != nil {
		return err
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if !metav1.IsControlledBy(pod, job) {
			continue
		}
		if why, detail := podProblem(pod); why != "" && reason != "DeadlineExceeded" {
			reason, message = why, detail
			break
		}
	}
	return r.report(ctx, run, job, phase, reason, message)
}

func podProblem(pod *core.Pod) (string, string) {
	for _, c := range pod.Status.Conditions {
		if c.Type == core.PodScheduled && c.Status == core.ConditionFalse && c.Reason == core.PodReasonUnschedulable {
			return "Unschedulable", "No eligible node could schedule the pod. Check resources and volume binding"
		}
	}
	for _, containers := range [][]core.ContainerStatus{pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses} {
		for _, c := range containers {
			if c.Name != "install-nono" && c.Name != "agent" {
				continue
			}
			if w := c.State.Waiting; w != nil {
				switch w.Reason {
				case "ImagePullBackOff", "ErrImagePull", "InvalidImageName", "CreateContainerConfigError", "CreateContainerError":
					return w.Reason, "Kubernetes could not start container " + c.Name
				}
			}
			t := c.State.Terminated
			if t == nil || t.ExitCode == 0 {
				continue
			}
			if t.Reason == "OOMKilled" {
				return "OOMKilled", c.Name + " exceeded its memory limit"
			}
			if c.Name == "install-nono" {
				switch t.ExitCode {
				case 41:
					return "ProfileRejected", "The installed nono runtime rejected the profile"
				case 42:
					return "SandboxUnavailable", "The sandbox probe failed on this node. Check Landlock, seccomp and install-nono logs"
				case 43:
					return "WorkspaceTrustFailed", "Workspace file verification failed. Check the policy, required files, and bundles in the install-nono logs"
				}
				return "RuntimeInstallFailed", "Failed to install nono. Check install-nono logs"
			}
			return "AgentFailed", fmt.Sprintf("Agent container exited with code %d", t.ExitCode)
		}
	}
	return "", ""
}
