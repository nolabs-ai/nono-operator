#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
context=${1:?Usage: test/https.sh kind-context}
[[ "$context" == kind-* ]]
namespace=${NAMESPACE:-nono-operator-https}
kube=(kubectl --context "$context")
"${kube[@]}" create namespace "$namespace"
"${kube[@]}" label namespace "$namespace" pod-security.kubernetes.io/enforce=restricted
helm install nono-operator charts/nono-operator --kube-context "$context" -n "$namespace" --wait --timeout 2m \
  --set-string "operatorImage=${OPERATOR_IMAGE:-nono-operator:dev}" \
  --set httpsEgress.enabled=true --set 'httpsEgress.cidrs={0.0.0.0/0,::/0}'
"${kube[@]}" -n "$namespace" apply -f examples/https.yaml
if ! "${kube[@]}" -n "$namespace" wait nonorun/https-demo --for=condition=Succeeded --timeout=120s; then
  "${kube[@]}" -n "$namespace" describe nonorun/https-demo
  job=$("${kube[@]}" -n "$namespace" get nonorun https-demo -o jsonpath='{.status.jobName}')
  if [[ -n "$job" ]]; then
    "${kube[@]}" -n "$namespace" logs "job/$job" --all-containers=true
  fi
  exit 1
fi
job=$("${kube[@]}" -n "$namespace" get nonorun https-demo -o jsonpath='{.status.jobName}')
"${kube[@]}" -n "$namespace" logs "job/$job" -c agent
