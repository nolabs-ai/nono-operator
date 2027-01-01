# Run with signed workspace files

A signed workspace gives the platform team control over which publishers can supply an agent's instructions or configuration. This walkthrough signs `AGENTS.md` with a local test key, publishes the verification policy to Kubernetes, then runs a command against a read-only checkout.

## Before you start

- Install the operator in your workload namespace using the [README](install.md#install-in-a-namespace). The commands below use `nono-runs`.
- Use Docker and `jq` on the signing machine. The example uses the same nono 0.84.0 image as the chart.
- Prepare a same-namespace PVC named `repository` using your team's checkout or snapshot workflow. Put the two workspace files below at its root and keep the stored contents stable during the run. A read-only Pod mount protects against writes from that Pod.

## Sign the policy and the file

Create a private signing directory. The Docker bind mount gives the policy signing key the path expected by the operator. The walkthrough uses one test key for both signatures. A platform team can keep the policy signing key separately and put its approved file publishers in the native trust policy.

```sh
trust_dir=$(mktemp -d)
mkdir "$trust_dir/workspace"
printf '# Approved agent instructions\n' > "$trust_dir/workspace/AGENTS.md"
runtime_image=$(sed -n 's/^runtimeImage: //p' charts/nono-operator/values.yaml)

docker run --rm --network none --user 0:0 \
  -v "$trust_dir:/opt/nono" -w /opt/nono/workspace \
  --entrypoint /bin/sh "$runtime_image" -ec '
    keyref=file:///opt/nono/trust-policy-key
    nono trust keygen --keyref "$keyref"
    nono trust init --include AGENTS.md --keyref "$keyref"
    nono trust sign-policy --keyref "$keyref" trust-policy.json
    nono trust sign AGENTS.md --keyref "$keyref"
    mv trust-policy.json trust-policy.json.bundle /opt/nono/
  '
```

Publish `workspace/AGENTS.md` and `workspace/AGENTS.md.bundle` into the `repository` checkout. Keep `trust-policy-key` private. Keep `trust-policy.json` and its bundle with the platform configuration. The operator rejects a workspace with its own `trust-policy.json` so the checkout cannot add publishers.

## Install the policy

The administrator applies the exact signed policy bytes, its bundle, and the base64 DER public key. Use literal paths in the trust policy's `includes` array. Every listed file must exist and have a per-file bundle.

```sh
jq -n \
  --arg image "$runtime_image" \
  --rawfile policy "$trust_dir/trust-policy.json" \
  --rawfile bundle "$trust_dir/trust-policy.json.bundle" \
  --rawfile key "$trust_dir/trust-policy-key.pub" '
    {
      apiVersion: "nono.sh/v1alpha1",
      kind: "NonoPolicy",
      metadata: {name: "signed-repository"},
      spec: {
        image: $image,
        profile: "{\"filesystem\":{\"read\":[\"/workspace\"],\"allow\":[\"/work\"]}}",
        allowedWorkspaceClaims: ["repository"],
        trust: {policy: $policy, bundle: $bundle, publicKey: ($key | rtrimstr("\n"))}
      }
    }
  ' | kubectl -n nono-runs apply -f -
```

## Submit and inspect a run

```sh
kubectl -n nono-runs apply -f - <<'YAML'
apiVersion: nono.sh/v1alpha1
kind: NonoRun
metadata:
  name: read-approved-instructions
spec:
  policyRef: signed-repository
  workspace:
    persistentVolumeClaim: repository
  command: ["/bin/cat", "AGENTS.md"]
YAML

kubectl -n nono-runs wait nonorun/read-approved-instructions --for=condition=Succeeded --timeout=180s
job=$(kubectl -n nono-runs get nonorun read-approved-instructions -o jsonpath='{.status.jobName}')
kubectl -n nono-runs logs "job/$job" -c agent
```

The agent logs should show a passed trust scan and the approved file content. Trust-enabled runs start in `/workspace`. The policy above lets the command write scratch output under `/work`.

If a run fails before launch, use `kubectl -n nono-runs describe nonorun read-approved-instructions` and check the Job's `install-nono` logs if your role allows it. For `WorkspaceTrustFailed`, check the required file, its bundle, and the publisher in the platform policy. Re-sign changed files before publishing a new workspace snapshot. Use a new `NonoRun` to retry.

The [kind integration test](https://github.com/nolabs-ai/nono-operator/blob/main/test/trust.sh) provisions its own PVCs and exercises approved, edited, unsigned, missing, wrong-signer, and checkout-supplied policy cases.
