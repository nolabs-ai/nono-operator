#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
context=${1:?Usage: test/trust.sh kind-context}
[[ "$context" == kind-* ]]
namespace=${NAMESPACE:-nono-operator-trust}
image=$(sed -n 's/^runtimeImage: //p' charts/nono-operator/values.yaml)
kube=(kubectl --context "$context" -n "$namespace")
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
printf '# Approved instructions\n' > "$fixture/AGENTS.md"

# The verifier needs the public key only. Keep both private keys local.
docker run --rm --network none --user 0:0 -v "$fixture:/opt/nono" -w /opt/nono \
  --entrypoint /bin/sh "$image" -ec '
    nono trust keygen --keyref file:///opt/nono/trust-policy-key
    chmod 0644 /opt/nono/trust-policy-key.pub
    nono trust init --include AGENTS.md --keyref file:///opt/nono/trust-policy-key
    nono trust sign-policy --keyref file:///opt/nono/trust-policy-key
    nono trust sign AGENTS.md --keyref file:///opt/nono/trust-policy-key
    cp AGENTS.md.bundle approved.bundle
    nono trust keygen --keyref file:///opt/nono/other-key
    nono trust sign AGENTS.md --keyref file:///opt/nono/other-key
    mv AGENTS.md.bundle other.bundle
  '
printf '# Edited after signing\n' > "$fixture/edited.md"

"${kube[@]}" create namespace "$namespace"
"${kube[@]}" label namespace "$namespace" pod-security.kubernetes.io/enforce=restricted
helm install nono-operator charts/nono-operator --kube-context "$context" -n "$namespace" --wait --timeout 2m \
  --set-string "operatorImage=${OPERATOR_IMAGE:-nono-operator:dev}"

for case_name in approved edited unsigned missing other project-policy; do
  options=()
  case "$case_name" in
    edited) options+=(--from-file="AGENTS.md=$fixture/edited.md") ;;
    missing) options+=(--from-literal=placeholder=1) ;;
    *) options+=(--from-file="AGENTS.md=$fixture/AGENTS.md") ;;
  esac
  case "$case_name" in
    approved|edited|project-policy) options+=(--from-file="AGENTS.md.bundle=$fixture/approved.bundle") ;;
    other) options+=(--from-file="AGENTS.md.bundle=$fixture/other.bundle") ;;
  esac
  if [[ "$case_name" == project-policy ]]; then
    options+=(--from-file="trust-policy.json=$fixture/trust-policy.json")
  fi
  "${kube[@]}" create configmap "$case_name" "${options[@]}"
  "${kube[@]}" apply -f - <<YAML
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: $case_name}
spec:
  accessModes: [ReadWriteOnce]
  resources: {requests: {storage: 64Mi}}
---
apiVersion: v1
kind: Pod
metadata: {name: seed-$case_name}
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
      command: ["/bin/sh", "-ec", "cp /fixture/* /workspace/"]
      securityContext:
        allowPrivilegeEscalation: false
        readOnlyRootFilesystem: true
        capabilities: {drop: [ALL]}
      volumeMounts:
        - {name: fixture, mountPath: /fixture, readOnly: true}
        - {name: workspace, mountPath: /workspace}
  volumes:
    - name: fixture
      configMap: {name: $case_name}
    - name: workspace
      persistentVolumeClaim: {claimName: $case_name}
YAML
done

jq -n --arg image "$image" --rawfile policy "$fixture/trust-policy.json" \
  --rawfile bundle "$fixture/trust-policy.json.bundle" --rawfile key "$fixture/trust-policy-key.pub" '
  {apiVersion:"nono.sh/v1alpha1", kind:"NonoPolicy", metadata:{name:"signed"},
    spec:{image:$image, profile:"{\"filesystem\":{\"read\":[\"/workspace\"],\"allow\":[\"/work\"]}}",
      allowedWorkspaceClaims:["approved","edited","unsigned","missing","other","project-policy"],
      trust:{policy:$policy, bundle:$bundle, publicKey:($key|rtrimstr("\n"))}}}
' | "${kube[@]}" apply -f -

for case_name in approved edited unsigned missing other project-policy; do
  "${kube[@]}" wait "pod/seed-$case_name" --for=jsonpath='{.status.phase}'=Succeeded --timeout=90s
  "${kube[@]}" apply -f - <<YAML
apiVersion: nono.sh/v1alpha1
kind: NonoRun
metadata: {name: $case_name}
spec:
  policyRef: signed
  workspace: {persistentVolumeClaim: $case_name}
  command: ["/bin/sh", "-ec", "cat AGENTS.md"]
YAML
done

for case_name in approved edited unsigned missing other project-policy; do
  result=False
  if [[ "$case_name" == approved ]]; then result=True; fi
  if ! "${kube[@]}" wait "nonorun/$case_name" "--for=condition=Succeeded=$result" --timeout=60s; then
    "${kube[@]}" describe "nonorun/$case_name"
    job=$("${kube[@]}" get "nonorun/$case_name" -o jsonpath='{.status.jobName}')
    if [[ -n "$job" ]]; then "${kube[@]}" logs "job/$job" --all-containers=true || true; fi
    exit 1
  fi
  job=$("${kube[@]}" get "nonorun/$case_name" -o jsonpath='{.status.jobName}')
  if [[ "$case_name" == approved ]]; then
    logs=$("${kube[@]}" logs "job/$job" -c agent)
    [[ "$logs" == *"PASS AGENTS.md"* && "$logs" == *"Approved instructions"* ]]
  else
    reason=$("${kube[@]}" get "nonorun/$case_name" -o 'jsonpath={.status.conditions[?(@.type=="Succeeded")].reason}')
    [[ "$reason" == WorkspaceTrustFailed ]]
    state=$("${kube[@]}" get pods -l "batch.kubernetes.io/job-name=$job" -o 'jsonpath={.items[0].status.containerStatuses[?(@.name=="agent")].state.terminated.startedAt}')
    [[ -z "$state" ]]
  fi
done
echo 'PASS: signed workspace accepted, all invalid workspaces blocked before launch'
