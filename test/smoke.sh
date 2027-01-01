#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
context=${1:?Usage: test/smoke.sh kind-context}
case "$context" in
  kind-*) ;;
  *) echo "Choose a dedicated kind cluster for this test" >&2; exit 1 ;;
esac

namespace=${NAMESPACE:-nono-operator-smoke}
chart=${OPERATOR_CHART:-charts/nono-operator}
kube=(kubectl --context "$context")
settings=(--set "jobTTLSecondsAfterFinished=${JOB_TTL:--1}")
if [[ -n ${CHART_VERSION:-} ]]; then
  settings+=(--version "$CHART_VERSION")
fi
if [[ -n ${OPERATOR_IMAGE:-} ]]; then
  settings+=(--set-string "operatorImage=$OPERATOR_IMAGE")
fi
"${kube[@]}" create namespace "$namespace"
"${kube[@]}" label namespace "$namespace" pod-security.kubernetes.io/enforce=restricted
helm install nono-operator "$chart" --kube-context "$context" -n "$namespace" --wait --timeout 2m "${settings[@]}"
"${kube[@]}" -n "$namespace" apply -f examples/smoke.yaml
if ! "${kube[@]}" -n "$namespace" wait nonorun/smoke --for=condition=Succeeded --timeout=180s; then
  "${kube[@]}" -n "$namespace" describe nonorun/smoke
  "${kube[@]}" -n "$namespace" get pods
  exit 1
fi
job=$("${kube[@]}" -n "$namespace" get nonorun smoke -o jsonpath='{.status.jobName}')
logs=$("${kube[@]}" -n "$namespace" logs "job/$job" -c agent)
printf '%s\n' "$logs"
[[ "$logs" == *"PASS: nono enforced filesystem and network restrictions"* ]]
