# Publish the alpha

The [Release workflow](https://github.com/nolabs-ai/nono-operator/blob/main/.github/workflows/release.yml) runs on `v*` tags in the upstream repository. It checks that the tag matches the chart version and app version, runs Go and kind checks, builds the Linux amd64 and arm64 image, and signs and verifies its multi-platform digest before publishing the OCI chart and GitHub prerelease. The chart package pins that digest. The source chart continues to use a local development image for kind.

| Artifact | Registry path |
| --- | --- |
| Operator image | `ghcr.io/nolabs-ai/nono-operator:<version>` |
| Helm chart | `oci://ghcr.io/nolabs-ai/charts/nono-operator` |
| Release notes and chart archive | [GitHub Releases](https://github.com/nolabs-ai/nono-operator/releases) |

## Verify the operator image signature

The release workflow uses GitHub Actions OIDC to sign the image digest with Cosign. Once the packages are accessible, verify the image pinned in the chart against the exact workflow and release tag before installing it.

```sh
set -o pipefail
version=0.5.1
chart=oci://ghcr.io/nolabs-ai/charts/nono-operator
image=$(helm show values "$chart" --version "$version" |
  awk '$1 == "operatorImage:" { gsub(/"/, "", $2); print $2 }')
cosign verify \
  --certificate-identity "https://github.com/nolabs-ai/nono-operator/.github/workflows/release.yml@refs/tags/v$version" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  "$image"
```

The verification covers the operator image index and its platform manifests. This is a pre-install check you can run manually or in your deployment pipeline. [Cosign signature verification](https://docs.sigstore.dev/cosign/verifying/verify/)

## Verify a public install

For the first release, make both GHCR packages public in their package settings. GitHub initially creates new GHCR packages with private visibility. Run the smoke test against the public OCI chart from a fresh kind cluster, without logging in to GHCR or preloading the operator.

```sh
kind create cluster --name nono-public-smoke
OPERATOR_CHART=oci://ghcr.io/nolabs-ai/charts/nono-operator \
  CHART_VERSION=0.5.1 test/smoke.sh kind-nono-public-smoke
kind delete cluster --name nono-public-smoke
```

## List the chart on Artifact Hub

The [Artifact Hub listing](https://artifacthub.io/packages/search?repo=nono-operator) tracks the Helm chart at `oci://ghcr.io/nolabs-ai/charts/nono-operator`. Artifact Hub indexes new chart versions automatically.

The **Artifact Hub metadata** workflow publishes `artifacthub-repo.yml` to the chart's `artifacthub.io` OCI tag when the metadata or workflow changes on `main`. You can also run the workflow manually from **Actions**. Artifact Hub reads the repository ID from that tag to verify the publisher. Metadata updates work independently of chart releases. [Artifact Hub OCI chart instructions](https://artifacthub.io/docs/topics/repositories/helm-charts/#oci-support)
