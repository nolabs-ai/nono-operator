# Run with signed workspace files

A signed workspace gives the platform team control over which publishers can supply an agent's instructions or configuration. This walkthrough signs `AGENTS.md` with a local test key, publishes the verification policy to Kubernetes, then runs a command against a read-only checkout.

## Which keys does the cluster need?

**The workload needs no Kubernetes Secret to verify a signed workspace.** Verification uses the signed policy, file bundles, and public keys. The signing environment holds the private keys.

| Material | Where it goes |
| --- | --- |
| Private trust-policy signing key | The platform team's signing environment. |
| Private file-signing key | The approved publisher's signing environment. |
| Trust-policy public key | `NonoPolicy.spec.trust.publicKey`, as base64 DER. |
| Approved file publishers and their public keys | The signed `trust-policy.json`, supplied as `NonoPolicy.spec.trust.policy`. |
| Policy signature bundle | `NonoPolicy.spec.trust.bundle`. |
| File signature bundles | Alongside the signed files on the workspace PVC. |

If you sign in CI, keep the signing key in the CI secret store and publish only the signed files and bundles. For a dedicated signing Job on Kubernetes, you can store the private key in that Job's namespace and mount it read-only in the signing container. For the policy signer, the mounted key path must be `/opt/nono/trust-policy-key` so the bundle carries the identity the operator expects. For example, provision the signing namespace separately, then create its Secret from the private key file.

```sh
kubectl -n nono-signing create secret generic nono-policy-signer \
  --from-file=trust-policy-key=/secure/path/to/trust-policy-key
```

In the signing Pod template, add the volume under `spec.volumes` and its mount under the signing container's `volumeMounts`.

```yaml
volumes:
  - name: policy-signing-key
    secret:
      secretName: nono-policy-signer
      defaultMode: 0440
# Under the signing container
volumeMounts:
  - name: policy-signing-key
    mountPath: /opt/nono/trust-policy-key
    subPath: trust-policy-key
    readOnly: true
```

Set the signing Pod's `fsGroup` for the signing container's user so it can read the group-readable key. Run `nono trust sign-policy --keyref file:///opt/nono/trust-policy-key trust-policy.json` from the directory with the policy to sign. Limit Secret access and signing Job creation to trusted release automation. Supply the corresponding public key to the workload policy. [nono Trust & Attestation](https://nono.sh/docs/cli/features/trust) · [Kubernetes Secrets](https://kubernetes.io/docs/tasks/configmap-secret/managing-secret-using-kubectl/)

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
    chmod 0644 /opt/nono/trust-policy-key.pub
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
