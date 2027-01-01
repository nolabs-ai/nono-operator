# Install the operator

## Try it on kind

Use Docker, kind, kubectl and Helm. The Linux nodes need Landlock and a runtime seccomp profile that permits the Landlock syscalls.

```sh
docker build -t nono-operator:dev .
kind create cluster --name nono-operator
kind load docker-image nono-operator:dev --name nono-operator
test/smoke.sh kind-nono-operator
kubectl --context kind-nono-operator -n nono-operator-smoke get nonoruns
kubectl --context kind-nono-operator -n nono-operator-smoke describe nonorun smoke
```

The smoke test creates a fresh namespace under Restricted Pod Security and runs [examples/smoke.yaml](https://github.com/nolabs-ai/nono-operator/blob/main/examples/smoke.yaml). It checks a permitted write under `/work`, a denied write to another writable volume and a denied socket operation.

## Install in a namespace

The chart in this repository defaults to the local development image. For a shared cluster, first make an operator image available to its nodes through your registry and use its digest in the Helm command. The release namespace is also the workload namespace. Run these commands as an administrator who can install CRDs and manage the release.

```sh
kubectl create namespace nono-runs
kubectl label namespace nono-runs pod-security.kubernetes.io/enforce=restricted
helm install nono-operator charts/nono-operator \
  --namespace nono-runs \
  --set-string "operatorImage=${OPERATOR_IMAGE:?Set OPERATOR_IMAGE to your operator image reference}" \
  --wait
kubectl -n nono-runs apply -f examples/smoke.yaml
kubectl -n nono-runs get nonoruns,nonopolicies
```

### Chart settings

| Value | Default | Use |
| --- | --- | --- |
| `operatorImage` | `nono-operator:dev` | Image used by the operator Deployment. |
| `imagePullPolicy` | `IfNotPresent` | Pull policy for the operator image. |
| `runtimeImage` | Pinned nono 0.84.0 image | Supplies the nono binary and init tools. Keep it compatible with the embedded profile schema and agent images. |
| `jobTTLSecondsAfterFinished` | `-1` | Keep finished Jobs until their run is deleted, or set a TTL in seconds. |
| `auditClaim` | Empty | Existing PVC in the release namespace for policies that enable audit. |
| `httpsEgress.enabled` | `false` | Permit policies with HTTPS rules. Requires upstream CIDRs. |
| `httpsEgress.cidrs` | Empty list | Upstream destination CIDRs for TCP/443. |
| `httpsEgress.dnsNamespace` | `kube-system` | Namespace containing the cluster DNS pods. |
| `httpsEgress.dnsPodLabels` | `k8s-app: kube-dns` | Labels that select the cluster DNS pods. |

## Permissions

- Give submitters access to `nonoruns`. Reserve policy writes, status changes, Helm and RBAC changes, direct workload creation, workload mutation and interactive access for trusted administrators. Everyone who can submit runs in a namespace can use every policy there.
- The namespaced Role allows the controller to read policies and runs, update run status, create and observe Jobs, watch and list pods, and write events. The pod cache selects operator-managed pods. RBAC permits listing all pods in that namespace. No Secret reads, pod log access or direct pod creation are required.
- Keep the namespace under Restricted Pod Security and use resource quotas. The chart adds a NetworkPolicy isolating agent pods where the CNI enforces it. Review other policies that might allow traffic.

## Upgrading from NonoAgent

Apply the CRDs with `kubectl apply -f charts/nono-operator/crds/` before upgrading the Helm release. If upgrading from `NonoAgent`, finish in-flight agents first and update submitter RBAC and manifests to use `nonoruns` and `kind: NonoRun`. Creating a run for a previous agent starts a fresh execution.
