package controller

import (
	"context"
	"strings"
	"testing"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestReconcileSnapshotsPolicyAndDoesNotRerun(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{api.AddToScheme, batch.AddToScheme, core.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	const image = "registry.example/nono@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	run := &api.NonoRun{
		ObjectMeta: metav1.ObjectMeta{Name: "run", Namespace: "test", UID: "run-uid"},
		Spec:       api.RunSpec{PolicyRef: "policy", Command: []string{"/bin/echo", "$(HOME)"}},
	}
	policy := &api.NonoPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "policy", Namespace: run.Namespace},
		Spec:       api.PolicySpec{Image: image, Profile: "{}"},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(run).WithObjects(run).Build()
	r := RunReconciler{Client: c, Scheme: scheme, RuntimeImage: image}

	reconcile := func(phase string) {
		t.Helper()
		key := client.ObjectKeyFromObject(run)
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		if err := c.Get(ctx, key, run); err != nil {
			t.Fatal(err)
		}
		if run.Status.Phase != phase {
			t.Fatalf("phase = %q, want %q", run.Status.Phase, phase)
		}
	}

	reconcile("PolicyMissing")
	policy.Spec.Profile = `{"filesystem":{"allow":"/work"}}`
	if err := c.Create(ctx, policy); err != nil {
		t.Fatal(err)
	}
	reconcile("PolicyInvalid")
	policy.Spec.Profile = "{}"
	if err := c.Update(ctx, policy); err != nil {
		t.Fatal(err)
	}
	reconcile("Pending")

	var job batch.Job
	jobKey := client.ObjectKey{Namespace: run.Namespace, Name: run.Status.JobName}
	if err := c.Get(ctx, jobKey, &job); err != nil {
		t.Fatal(err)
	}
	pod := job.Spec.Template.Spec
	if pod.AutomountServiceAccountToken == nil || *pod.AutomountServiceAccountToken ||
		!pod.Containers[0].VolumeMounts[0].ReadOnly || pod.Containers[0].Args[1] != "--block-net" {
		t.Fatal("expected no service account token, a read-only runtime and blocked networking")
	}
	if arg := pod.Containers[0].Args[len(pod.Containers[0].Args)-1]; arg != "$$(HOME)" {
		t.Fatalf("Kubernetes argument escaping failed: %q", arg)
	}
	originalRevision := run.Status.PolicyRevision
	if originalRevision == "" {
		t.Fatal("job has no policy revision")
	}
	policy.Spec.Profile = `{"network":{"block":true}}`
	if err := c.Update(ctx, policy); err != nil {
		t.Fatal(err)
	}
	reconcile("Pending")
	if run.Status.PolicyRevision != originalRevision {
		t.Fatal("existing job picked up a different policy revision")
	}

	if err := c.Delete(ctx, &job); err != nil {
		t.Fatal(err)
	}
	reconcile("JobMissing")
	var jobs batch.JobList
	if err := c.List(ctx, &jobs, client.InNamespace(run.Namespace)); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 0 {
		t.Fatal("controller recreated a previously observed job")
	}
}

func TestConflictsAndCleanupPreserveExecution(t *testing.T) {
	for _, phase := range []string{"Active", "Succeeded", "Failed"} {
		t.Run(phase, func(t *testing.T) {
			ctx := context.Background()
			s := runtime.NewScheme()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(api.AddToScheme(s))
			check(batch.AddToScheme(s))
			check(core.AddToScheme(s))
			run := &api.NonoRun{
				ObjectMeta: metav1.ObjectMeta{Name: "one", Namespace: "test", UID: "run-uid"},
				Spec:       api.RunSpec{PolicyRef: "policy", Command: []string{"/bin/true"}},
			}
			run.Status = api.RunStatus{Phase: phase, JobName: jobName(run), JobUID: "original", PolicyRevision: "original-revision"}
			original := run.Status
			foreign := &batch.Job{ObjectMeta: metav1.ObjectMeta{Name: original.JobName, Namespace: run.Namespace, UID: "foreign"}}
			c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(run).WithObjects(run, foreign).Build()
			r := RunReconciler{Client: c, Scheme: s}
			key := client.ObjectKeyFromObject(run)
			reconcile := func(wantPhase string) {
				t.Helper()
				_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
				check(err)
				var found api.NonoRun
				check(c.Get(ctx, key, &found))
				got := found.Status
				if got.Phase != wantPhase || got.JobName != original.JobName || got.JobUID != original.JobUID || got.PolicyRevision != original.PolicyRevision {
					t.Fatalf("lost execution history, got %+v, want phase %s and original identity", got, wantPhase)
				}
			}
			before, after := phase, phase
			if phase == "Active" {
				before, after = "JobConflict", "JobMissing"
			}
			reconcile(before)
			check(c.Delete(ctx, foreign))
			reconcile(after)
			var jobs batch.JobList
			check(c.List(ctx, &jobs))
			if len(jobs.Items) != 0 {
				t.Fatal("conflict resolution recreated Job")
			}
		})
	}
}

func TestRuntimeFailureReporting(t *testing.T) {
	ctx := context.Background()
	s := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{api.AddToScheme, batch.AddToScheme, core.AddToScheme} {
		if err := add(s); err != nil {
			t.Fatal(err)
		}
	}
	run := &api.NonoRun{ObjectMeta: metav1.ObjectMeta{Name: "run", Namespace: "test", UID: "run-uid", Generation: 1}}
	job := &batch.Job{ObjectMeta: metav1.ObjectMeta{Name: jobName(run), Namespace: run.Namespace, UID: "job-uid",
		OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(run, api.GroupVersion.WithKind("NonoRun"))},
	}}
	job.Status.Active = 1
	pod := &core.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "pod", Namespace: run.Namespace, Labels: map[string]string{batch.ControllerUidLabel: string(job.UID)},
		OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batch.SchemeGroupVersion.WithKind("Job"))},
	}}
	pod.Status.InitContainerStatuses = []core.ContainerStatus{{Name: "install-nono", State: core.ContainerState{
		Terminated: &core.ContainerStateTerminated{ExitCode: 42, Message: "private output"},
	}}}
	c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(run).WithObjects(run, job, pod).Build()
	recorder := events.NewFakeRecorder(5)
	r := RunReconciler{Client: c, Scheme: s, Recorder: recorder}
	key := client.ObjectKeyFromObject(run)
	// The Pod event arrives first, then the Job controller records failure.
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
		t.Fatal(err)
	}
	job.Status.Active = 0
	job.Status.Conditions = []batch.JobCondition{{Type: batch.JobFailed, Status: core.ConditionTrue, Reason: "BackoffLimitExceeded"}}
	if err := c.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Get(ctx, key, run); err != nil {
		t.Fatal(err)
	}
	got := meta.FindStatusCondition(run.Status.Conditions, "Succeeded")
	if run.Status.Phase != "Failed" || got == nil || got.ObservedGeneration != 1 || got.Status != metav1.ConditionFalse ||
		got.Reason != "SandboxUnavailable" || strings.Contains(got.Message, "private output") {
		t.Fatalf("unexpected status %+v", run.Status)
	}
	if len(recorder.Events) != 1 || !strings.HasPrefix(<-recorder.Events, "Warning SandboxUnavailable ") {
		t.Fatal("expected one warning about the failed probe")
	}
}

func TestAgentResourceLimits(t *testing.T) {
	for _, limits := range []*api.AgentLimits{
		{CPU: "garbage", Memory: "1Gi"},
		{CPU: "1", Memory: "-1Gi"},
		{CPU: "0", Memory: "256Mi"},
	} {
		if _, err := resourcesForAgent(limits); err == nil {
			t.Errorf("accepted invalid limits %v", limits)
		}
	}
	res, err := resourcesForAgent(&api.AgentLimits{CPU: "50m", Memory: "64Mi"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Limits.Cpu().MilliValue() != 50 || res.Limits.Memory().Value() != 64<<20 ||
		res.Requests.Cpu().MilliValue() != 50 || res.Requests.Memory().Value() != 64<<20 {
		t.Fatalf("expected requests capped by policy limits, got %+v", res)
	}
}

func TestConfigureRunStorage(t *testing.T) {
	run := &api.NonoRun{ObjectMeta: metav1.ObjectMeta{UID: "run-test"}}
	job := &batch.Job{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{revisionAnnotation: "sha256:revision"}}}
	job.Spec.Template.Spec.Containers = []core.Container{{Name: "agent"}}
	spec := api.PolicySpec{Audit: true, HTTPS: []api.HTTPSHost{{
		Credential: &api.ProxyCredential{Name: "api", SecretRef: api.SecretKeyRef{Name: "credential", Key: "key"}},
	}}}
	configureRunStorage(job, spec, run, "audit-pvc")
	pod := job.Spec.Template.Spec
	if len(pod.Volumes) != 2 || len(pod.Containers[0].VolumeMounts) != 2 {
		t.Fatalf("unexpected storage %+v", pod.Volumes)
	}
	source := pod.Volumes[0].Projected.Sources[0].Secret
	mounts := pod.Containers[0].VolumeMounts
	if source.Name != "credential" || source.Items[0].Key != "key" ||
		!mounts[0].ReadOnly || mounts[0].MountPath != credentialDir {
		t.Fatalf("incorrect credential projection: %+v, %+v", source, mounts[0])
	}
	if pod.Volumes[1].PersistentVolumeClaim.ClaimName != "audit-pvc" ||
		mounts[1].SubPathExpr != "run-test/revision/$(NONO_OPERATOR_POD_UID)" {
		t.Fatalf("incorrect audit mount: %+v", mounts[1])
	}
}
