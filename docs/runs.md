# Submit and observe runs

## Submit a run

With the smoke policy installed, save this manifest as `hello.yaml` and apply it in the same namespace. The commands below use the kind smoke namespace. Substitute your release namespace for a shared installation.

```yaml
apiVersion: nono.sh/v1alpha1
kind: NonoRun
metadata:
  name: hello
spec:
  policyRef: smoke
  command: ["/bin/echo", "hello from nono"]
```

```sh
kubectl -n nono-operator-smoke apply -f hello.yaml
kubectl -n nono-operator-smoke wait nonorun/hello --for=condition=Succeeded --timeout=180s
kubectl -n nono-operator-smoke describe nonorun hello
```

A run takes an argument vector. It can invoke any command available under its policy. Submit a new run to change the command, workspace or policy reference. Each Job snapshots the policy at creation. Policy changes can unblock waiting runs and apply to future Jobs.

### Review a repository offline

[examples/workspace.yaml](https://github.com/nolabs-ai/nono-operator/blob/main/examples/workspace.yaml) searches a source checkout for TODOs and FIXMEs. It expects an existing PVC named `repository` in the workload namespace. The example grants read access in three places.

1. The administrator lists `repository` in `NonoPolicy.spec.allowedWorkspaceClaims`.
2. The administrator grants `filesystem.read` on `/workspace` in the nono profile.
3. The submitter selects `spec.workspace.persistentVolumeClaim: repository`. The operator mounts that claim read-only at `/workspace` in the agent container.

The default policy permits no claims. Only approve data that every submitter in the namespace may read. A claim is selected by name and its contents can change independently of the policy revision. Use a dedicated snapshot for reproducible inputs. `/work`, home and temporary storage stay ephemeral. Runs with signed workspace policies start in `/workspace`.

## Observe a run

```sh
kubectl -n nono-operator-smoke wait nonorun/smoke --for=condition=Succeeded --timeout=180s
kubectl -n nono-operator-smoke describe nonorun/smoke
job=$(kubectl -n nono-operator-smoke get nonorun smoke -o jsonpath='{.status.jobName}')
kubectl -n nono-operator-smoke logs "job/$job" -c install-nono
kubectl -n nono-operator-smoke logs "job/$job" -c agent
```

The operator records the Job name, UID and SHA-256 digest of the configured policy spec. The digest is a configuration record. The runtime does not attest which policy it loaded. The `Submitted` condition becomes true once a Job is observed. `Succeeded` stays unknown until the Job succeeds or fails. Inspect condition reasons and Kubernetes events for details.

| Phase or reason | What to check |
| --- | --- |
| `PolicyMissing`, `PolicyInvalid` | Check the policy name, image digest and profile against the pinned schema. |
| `WorkspaceDenied` | Check the policy's allowed PVC names. |
| `HTTPSDisabled`, `AuditDisabled`, `ManagedPolicyInvalid` | Check chart settings and the policy's endpoint, credential, tool, and audit fields. |
| `ProfileRejected` | Inspect the init logs for native validation errors such as unknown groups. |
| `SandboxUnavailable` | Check init logs, node Landlock support and the runtime seccomp profile. |
| `AgentFailed`, `OOMKilled` | Inspect container logs, exit code and memory usage. |
| `TrustWorkspaceRequired`, `TrustPolicyInvalid`, `WorkspaceTrustFailed` | Check the approved claim, trust policy, and required file bundles. The init logs show verification failures. |
| `JobConflict`, `JobMissing` | Check Job ownership and deletion history. An observed Job is never intentionally recreated. |

## Retention

Deleting a run also removes its owned Job. The chart defaults to `jobTTLSecondsAfterFinished: -1`, keeping finished Jobs until deletion. Set a nonnegative value such as `86400` for Kubernetes to remove Jobs and their pods after that many seconds. The operator retains the recorded result on the run. Allow time for status observation and log collection. A short TTL or controller outage can leave a run in `JobMissing` if the Job disappears before its outcome is recorded.

Jobs have a 30-minute deadline and zero retries after failure. Kubernetes can still start a program more than once in some failure scenarios. Make external effects idempotent.
