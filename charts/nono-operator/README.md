# nono Kubernetes Operator

Run Linux batch jobs under nono. An administrator creates a `NonoPolicy`, and a submitter creates a `NonoRun` selecting that policy. Each run creates a restricted Kubernetes Job in the release namespace.

This chart is an alpha. Nodes need Landlock and a container runtime whose default seccomp profile permits Landlock syscalls. Runs are offline by default.

## Install the published chart

```sh
kubectl create namespace nono-runs
kubectl label namespace nono-runs pod-security.kubernetes.io/enforce=restricted
helm install nono-operator oci://ghcr.io/nolabs-ai/charts/nono-operator \
  --namespace nono-runs --version 0.5.0 --wait
```

The packaged chart pins the Cosign-signed release image by digest. See how to [verify the image signature](https://nolabs-ai.github.io/nono-operator/releasing/#verify-the-operator-image-signature), then try the [install guide and smoke example](https://nolabs-ai.github.io/nono-operator/install/).

| Helm setting | What it controls |
| --- | --- |
| `operatorImage` | The controller image. The packaged default is pinned to the release digest. |
| `jobTTLSecondsAfterFinished` | Retention for completed Jobs. The default `-1` keeps them until run deletion. |
| `httpsEgress.enabled` and `httpsEgress.cidrs` | Opt-in HTTPS egress and upstream destination CIDRs. |
| `auditClaim` | An existing same-namespace PVC for persistent audit evidence. |

Read the [operator documentation](https://nolabs-ai.github.io/nono-operator/) for tool credentials, signed workspace files, and the permissions model. Use the [issue tracker](https://github.com/nolabs-ai/nono-operator/issues) to report a problem.
