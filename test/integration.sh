#!/usr/bin/env bash
# Requires a dedicated kind cluster with its default dynamic storage provisioner.
set -euo pipefail
cd "$(dirname "$0")/.."
context=${1:?Usage: test/integration.sh kind-context}
export NAMESPACE=${NAMESPACE:-nono-operator-integration}
export JOB_TTL=30
test/smoke.sh "$context"
kube=(kubectl --context "$context" -n "$NAMESPACE")

run_field() {
  "${kube[@]}" get "nonorun/$1" -o "jsonpath={.status.$2}"
}

smoke_job=$(run_field smoke jobName)
smoke_uid=$(run_field smoke jobUID)
[[ -n "$smoke_uid" ]]
[[ $("${kube[@]}" get "job/$smoke_job" -o jsonpath='{.spec.ttlSecondsAfterFinished}') == "$JOB_TTL" ]]
if error=$("${kube[@]}" patch nonorun/smoke --type=merge --dry-run=server -p '{"spec":{"command":["/bin/false"]}}' 2>&1); then
  echo "API server accepted a change to an immutable run" >&2
  exit 1
fi
[[ "$error" == *"Create a new NonoRun"* ]]

image=$("${kube[@]}" get nonopolicy/smoke -o jsonpath='{.spec.image}')
"${kube[@]}" apply -f - <<YAML
apiVersion: nono.sh/v1alpha1
kind: NonoPolicy
metadata: {name: invalid}
spec:
  image: $image
  profile: '{"filesystem":{"allow":"/work"}}'
---
apiVersion: nono.sh/v1alpha1
kind: NonoRun
metadata: {name: blocked}
spec:
  policyRef: invalid
  command: ["/bin/true"]
---
apiVersion: nono.sh/v1alpha1
kind: NonoRun
metadata: {name: denied}
spec:
  policyRef: smoke
  workspace: {persistentVolumeClaim: repository}
  command: ["/bin/true"]
---
apiVersion: nono.sh/v1alpha1
kind: NonoRun
metadata: {name: failure}
spec:
  policyRef: smoke
  command: ["/bin/sh", "-c", "exit 7"]
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: repository}
spec:
  accessModes: [ReadWriteOnce]
  resources: {requests: {storage: 64Mi}}
---
apiVersion: v1
kind: Pod
metadata: {name: seed}
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext:
    runAsNonRoot: true
    runAsUser: 10001
    fsGroup: 10001
    seccompProfile: {type: RuntimeDefault}
  containers:
    - name: seed
      image: $image
      command: ["/bin/sh", "-ec", "echo 'TODO integration fixture' > /repo/main.go"]
      securityContext:
        allowPrivilegeEscalation: false
        readOnlyRootFilesystem: true
        capabilities: {drop: [ALL]}
      volumeMounts: [{name: repository, mountPath: /repo}]
  volumes:
    - name: repository
      persistentVolumeClaim: {claimName: repository}
YAML
"${kube[@]}" wait nonorun/blocked --for=jsonpath='{.status.phase}'=PolicyInvalid --timeout=30s
"${kube[@]}" wait nonorun/denied --for=jsonpath='{.status.phase}'=WorkspaceDenied --timeout=30s
[[ -z $(run_field blocked jobName) && -z $(run_field denied jobName) ]]
# A schema-valid profile with an unknown group must fail in the init container.
"${kube[@]}" patch nonopolicy/invalid --type=merge \
  -p '{"spec":{"profile":"{\"groups\":{\"include\":[\"unknown_test_group\"]}}"}}'
"${kube[@]}" wait nonorun/blocked --for=condition=Succeeded=False --timeout=60s
[[ $(run_field blocked 'conditions[?(@.type=="Succeeded")].reason') == ProfileRejected ]]
"${kube[@]}" wait nonorun/failure --for=condition=Succeeded=False --timeout=60s
[[ $(run_field failure 'conditions[?(@.type=="Succeeded")].reason') == AgentFailed ]]
warnings=$("${kube[@]}" get events --field-selector involvedObject.kind=NonoRun,involvedObject.name=failure,reason=AgentFailed,type=Warning -o name)
[[ -n "$warnings" && "$warnings" != *$'\n'* ]]
"${kube[@]}" wait pod/seed --for=jsonpath='{.status.phase}'=Succeeded --timeout=120s
"${kube[@]}" apply -f examples/workspace.yaml
"${kube[@]}" wait nonorun/review-todos --for=condition=Succeeded --timeout=90s
job=$(run_field review-todos jobName)
logs=$("${kube[@]}" logs "job/$job" -c agent)
[[ "$logs" == *"TODO integration fixture"* ]]
[[ $("${kube[@]}" get "job/$job" -o jsonpath='{.spec.template.spec.containers[0].volumeMounts[?(@.name=="workspace")].readOnly}') == true ]]
[[ $("${kube[@]}" get "job/$job" -o jsonpath='{.spec.template.spec.volumes[?(@.name=="workspace")].persistentVolumeClaim.readOnly}') == true ]]
[[ $("${kube[@]}" get "job/$job" -o jsonpath='{.spec.template.spec.containers[0].resources.limits.cpu}') == 500m ]]

"${kube[@]}" wait --for=delete "job/$smoke_job" --timeout=90s
"${kube[@]}" annotate nonorun/smoke test.nono.sh/reconcile=again
[[ $(run_field smoke phase) == Succeeded && $(run_field smoke jobUID) == "$smoke_uid" ]]
[[ -z $("${kube[@]}" get "job/$smoke_job" --ignore-not-found -o name) ]]
echo 'PASS: admission, rejection, failure reporting, workspace and Job cleanup'
