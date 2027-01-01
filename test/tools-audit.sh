#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
context=${1:?Usage: test/tools-audit.sh kind-context}
[[ "$context" == kind-* ]]
namespace=${NAMESPACE:-nono-operator-tools-audit}
kube=(kubectl --context "$context" -n "$namespace")
"${kube[@]}" create namespace "$namespace"
"${kube[@]}" label namespace "$namespace" pod-security.kubernetes.io/enforce=restricted
"${kube[@]}" apply -f - <<'YAML'
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: run-audit}
spec:
  accessModes: [ReadWriteOnce]
  resources: {requests: {storage: 128Mi}}
YAML
helm install nono-operator charts/nono-operator --kube-context "$context" -n "$namespace" --wait --timeout 2m \
  --set-string "operatorImage=${OPERATOR_IMAGE:-nono-operator:dev}" \
  --set-string auditClaim=run-audit
"${kube[@]}" apply -f examples/tools-audit.yaml
"${kube[@]}" wait nonorun/inspect-files --for=condition=Succeeded --timeout=120s
job=$("${kube[@]}" get nonorun inspect-files -o jsonpath='{.status.jobName}')
run_uid=$("${kube[@]}" get nonorun inspect-files -o jsonpath='{.metadata.uid}')
revision=$("${kube[@]}" get nonorun inspect-files -o jsonpath='{.status.policyRevision}')
image=$("${kube[@]}" get nonopolicy inspect-files -o jsonpath='{.spec.image}')
logs=$("${kube[@]}" logs "job/$job" -c agent)
[[ "$logs" == *"PASS: tool filesystem policy enforced"* ]]
"${kube[@]}" delete "job/$job" --cascade=foreground --timeout=60s
"${kube[@]}" apply -f - <<YAML
apiVersion: v1
kind: Pod
metadata: {name: audit-reader}
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext:
    runAsNonRoot: true
    runAsUser: 10001
    fsGroup: 10001
    seccompProfile: {type: RuntimeDefault}
  containers:
    - name: reader
      image: $image
      command: ["/bin/sh", "-ec"]
      args:
        - |
          evidence=\$(find "/audit/$run_uid/${revision#sha256:}" -path '*/nono/audit/*/session.json' -print -quit)
          test -n "\$evidence"
          id=\$(basename "\$(dirname "\$evidence")")
          export XDG_STATE_HOME=\$(dirname "\$(dirname "\$(dirname "\$(dirname "\$evidence")")")")
          /usr/bin/nono audit show "\$id" --json
      env: [{name: HOME, value: /tmp}]
      securityContext:
        allowPrivilegeEscalation: false
        readOnlyRootFilesystem: true
        capabilities: {drop: [ALL]}
      volumeMounts: [{name: audit, mountPath: /audit, readOnly: true}]
  volumes:
    - name: audit
      persistentVolumeClaim: {claimName: run-audit, readOnly: true}
YAML
"${kube[@]}" wait pod/audit-reader --for=jsonpath='{.status.phase}'=Succeeded --timeout=90s
report=$("${kube[@]}" logs pod/audit-reader)
[[ "$report" == *'"command_policy_events"'* ]]
echo 'PASS: tool policy and durable audit evidence after Job deletion'
