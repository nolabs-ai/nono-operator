package controller

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// The check runs inside the scheduled pod with its actual seccomp profile.
// Reserve exit codes 41 and 42 for runtime checks, without parsing CLI output.
const installRuntime = `umask 022
cp /usr/bin/nono /opt/nono/nono
printf '%s' "$NONO_JOB_PROFILE" | base64 -d > /opt/nono/profile.json
/usr/bin/nono profile validate /opt/nono/profile.json || exit 41
/usr/bin/nono run --block-net -- /bin/true || exit 42`

func jobName(run *api.NonoRun) string {
	digest := sha256.Sum256([]byte(run.UID))
	return fmt.Sprintf("nono-%x", digest[:16])
}

func (r *RunReconciler) buildJob(run *api.NonoRun, policy *api.NonoPolicy, agentResources core.ResourceRequirements, runtimeProfile string) (*batch.Job, error) {
	policyBytes, err := json.Marshal(policy.Spec)
	if err != nil {
		return nil, err
	}
	revision := fmt.Sprintf("sha256:%x", sha256.Sum256(policyBytes))
	labels := map[string]string{ManagedByLabel: ManagerName}
	args := []string{"run"}
	if len(policy.Spec.HTTPS) == 0 {
		args = append(args, "--block-net")
	} else {
		labels[egressLabel] = "https"
		// This port is outside the chart's permitted upstream egress ports.
		args = append(args, "--proxy-port", "18080")
	}
	args = append(args, "--profile", runtimePath+"/profile.json", "--")
	for _, arg := range run.Spec.Command {
		// Kubernetes expands dollar references in container arguments.
		args = append(args, strings.ReplaceAll(arg, "$", "$$"))
	}
	job := &batch.Job{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: run.Namespace, Name: jobName(run), Labels: labels,
			Annotations: map[string]string{revisionAnnotation: revision},
		},
		Spec: batch.JobSpec{
			TTLSecondsAfterFinished: r.JobTTL,
			BackoffLimit:            ptr.To(int32(0)),
			ActiveDeadlineSeconds:   ptr.To(int64(1800)),
			Template: core.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: map[string]string{runAnnotation: run.Name}},
				Spec: core.PodSpec{
					RestartPolicy:                core.RestartPolicyNever,
					AutomountServiceAccountToken: ptr.To(false),
					EnableServiceLinks:           ptr.To(false),
					NodeSelector:                 map[string]string{"kubernetes.io/os": "linux"},
					SecurityContext: &core.PodSecurityContext{
						RunAsNonRoot: ptr.To(true), RunAsUser: ptr.To(int64(10001)),
						RunAsGroup: ptr.To(int64(10001)), FSGroup: ptr.To(int64(10001)),
						SeccompProfile: &core.SeccompProfile{Type: core.SeccompProfileTypeRuntimeDefault},
					},
					InitContainers: []core.Container{{
						Name: "install-nono", Image: r.RuntimeImage,
						Command: []string{"/bin/sh", "-ec", installRuntime},
						Env: []core.EnvVar{
							{Name: "NONO_JOB_PROFILE", Value: base64.StdEncoding.EncodeToString([]byte(runtimeProfile))},
							{Name: "HOME", Value: "/tmp"},
						},
						SecurityContext: restrictedContainer(),
						VolumeMounts:    []core.VolumeMount{{Name: "runtime", MountPath: runtimePath}, {Name: "preflight", MountPath: "/tmp"}},
						Resources:       resources(),
					}},
					Containers: []core.Container{{
						Name: "agent", Image: policy.Spec.Image, WorkingDir: "/work",
						Command: []string{runtimePath + "/nono"}, Args: args,
						Env:             []core.EnvVar{{Name: "HOME", Value: "/home/agent"}},
						SecurityContext: restrictedContainer(),
						VolumeMounts: []core.VolumeMount{
							{Name: "runtime", MountPath: runtimePath, ReadOnly: true},
							{Name: "work", MountPath: "/work"},
							{Name: "home", MountPath: "/home/agent"},
							{Name: "tmp", MountPath: "/tmp"},
						},
						Resources: agentResources,
					}},
					Volumes: []core.Volume{scratch("runtime", "128Mi"), scratch("preflight", "64Mi"), scratch("work", "1Gi"), scratch("home", "512Mi"), scratch("tmp", "256Mi")},
				},
			},
		},
	}
	if ws := run.Spec.Workspace; ws != nil {
		pod := &job.Spec.Template.Spec
		pod.Volumes = append(pod.Volumes, core.Volume{
			Name: "workspace",
			VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{
				ClaimName: ws.PersistentVolumeClaim, ReadOnly: true,
			}},
		})
		container := &pod.Containers[0]
		container.VolumeMounts = append(container.VolumeMounts, core.VolumeMount{
			Name: "workspace", MountPath: "/workspace", ReadOnly: true,
		})
	}
	configureRunStorage(job, policy.Spec, run, r.AuditClaim)
	if err := controllerutil.SetControllerReference(run, job, r.Scheme, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
		return nil, err
	}
	return job, nil
}

func configureRunStorage(job *batch.Job, spec api.PolicySpec, run *api.NonoRun, auditClaim string) {
	pod := &job.Spec.Template.Spec
	agent := &pod.Containers[0]
	var sources []core.VolumeProjection
	for _, host := range spec.HTTPS {
		if credential := host.Credential; credential != nil {
			sources = append(sources, core.VolumeProjection{Secret: &core.SecretProjection{
				LocalObjectReference: core.LocalObjectReference{Name: credential.SecretRef.Name},
				Items:                []core.KeyToPath{{Key: credential.SecretRef.Key, Path: credential.Name}},
			}})
		}
	}
	if len(sources) != 0 {
		pod.Volumes = append(pod.Volumes, core.Volume{Name: "proxy-secrets", VolumeSource: core.VolumeSource{
			Projected: &core.ProjectedVolumeSource{Sources: sources, DefaultMode: ptr.To(int32(0440))},
		}})
		agent.VolumeMounts = append(agent.VolumeMounts, core.VolumeMount{Name: "proxy-secrets", MountPath: credentialDir, ReadOnly: true})
	}
	if spec.Audit {
		pod.Volumes = append(pod.Volumes, core.Volume{Name: "audit", VolumeSource: core.VolumeSource{
			PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: auditClaim},
		}})
		agent.Env = append(agent.Env, core.EnvVar{Name: "XDG_STATE_HOME", Value: auditDir}, core.EnvVar{
			Name:      "NONO_OPERATOR_POD_UID",
			ValueFrom: &core.EnvVarSource{FieldRef: &core.ObjectFieldSelector{FieldPath: "metadata.uid"}},
		})
		revision := strings.TrimPrefix(job.Annotations[revisionAnnotation], "sha256:")
		agent.VolumeMounts = append(agent.VolumeMounts, core.VolumeMount{
			Name: "audit", MountPath: auditDir,
			SubPathExpr: string(run.UID) + "/" + revision + "/$(NONO_OPERATOR_POD_UID)",
		})
	}
}

func scratch(name, size string) core.Volume {
	return core.Volume{
		Name:         name,
		VolumeSource: core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{SizeLimit: ptr.To(resource.MustParse(size))}},
	}
}

func restrictedContainer() *core.SecurityContext {
	return &core.SecurityContext{
		AllowPrivilegeEscalation: ptr.To(false), ReadOnlyRootFilesystem: ptr.To(true),
		Capabilities: &core.Capabilities{Drop: []core.Capability{"ALL"}},
	}
}

func resources() core.ResourceRequirements {
	return core.ResourceRequirements{
		Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("100m"), core.ResourceMemory: resource.MustParse("128Mi")},
		Limits:   core.ResourceList{core.ResourceCPU: resource.MustParse("1"), core.ResourceMemory: resource.MustParse("1Gi"), core.ResourceEphemeralStorage: resource.MustParse("2Gi")},
	}
}

func resourcesForAgent(limits *api.AgentLimits) (core.ResourceRequirements, error) {
	res := resources()
	if limits == nil {
		return res, nil
	}
	for _, limit := range []struct {
		name  core.ResourceName
		value string
	}{{core.ResourceCPU, limits.CPU}, {core.ResourceMemory, limits.Memory}} {
		name := limit.name
		q, err := resource.ParseQuantity(limit.value)
		if err != nil || q.Sign() <= 0 {
			return res, fmt.Errorf("spec.limits.%s must be a positive Kubernetes quantity", name)
		}
		res.Limits[name] = q
		if q.Cmp(res.Requests[name]) < 0 {
			res.Requests[name] = q
		}
	}
	return res, nil
}
