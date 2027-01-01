# nono Kubernetes Operator

[![Artifact Hub](https://img.shields.io/endpoint?url=https://artifacthub.io/badge/repository/nono-operator)](https://artifacthub.io/packages/search?repo=nono-operator)

Run batch workloads on Kubernetes under [nono](https://github.com/nolabs-ai/nono). A platform administrator defines a `NonoPolicy` with an approved image and sandbox profile. A submitter creates an immutable `NonoRun` with the policy name, a command and an optional read-only workspace. The operator watches one namespace and creates one restricted Linux Job per run.

Runs are offline by default. Policies can opt in to HTTPS endpoint filtering, proxy-injected credentials, per-tool permissions, persistent audit, and signed workspace files.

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

The smoke test creates a fresh namespace under Restricted Pod Security and runs [examples/smoke.yaml](examples/smoke.yaml). It checks a permitted write under `/work`, a denied write to another writable volume and a denied socket operation.

## User guides

- [Install the operator](docs/install.md) covers Helm values and permissions.
- [Submit and observe runs](docs/runs.md) covers workspace mounts, status, and retention.
- [Configure policies](docs/policies.md) covers profile validation and resource limits.
- [HTTPS endpoint filtering](docs/https-endpoint-filtering.md) covers host, method, and path rules.
- [Tool Sandboxing](docs/tool-sandboxing.md) covers per-tool permissions and credential routes.
- [Audit Evidence](docs/audit-evidence.md) covers retention and export.
- [Attestation and Provenance](docs/attestation-and-provenance.md) covers signed workspace files.

## Development

See [Publish the alpha](docs/releasing.md) for the release workflow, public install check, and Artifact Hub listing steps.

```sh
go test ./...
go vet ./...
helm lint charts/nono-operator
# With the image loaded on a dedicated kind cluster
test/integration.sh kind-nono-operator
# With outbound HTTPS to example.com available
test/https.sh kind-nono-operator
test/tools-audit.sh kind-nono-operator
test/trust.sh kind-nono-operator
```

The integration suite includes the smoke test, API immutability, rejected profiles, failure events, PVC access and TTL cleanup. It uses the default kind storage provisioner and a fresh namespace. Set `NAMESPACE` to choose a new namespace on repeat runs and `OPERATOR_IMAGE` to test a different image. Delete the dedicated cluster when finished.

The embedded [JSON Schema](internal/profile/nono-profile.schema.json) is from nono v0.84.0 under Apache-2.0. When changing the pinned runtime, regenerate it with the matching CLI using `nono profile schema > internal/profile/nono-profile.schema.json` and update the version references and examples together.

### Documentation site

Build or preview the docs with [Zensical](https://zensical.org/). From the repository root, install the pinned version in a Python environment and run either command.

```sh
python3 -m pip install zensical==0.1.8
zensical serve
# Or generate the static site in site/
zensical build --clean
```

For GitHub Pages, select **GitHub Actions** as the source in **Settings → Pages**. The **Documentation** workflow builds the site on pull requests that change the docs, README, or build configuration. Matching pushes to `main` also publish the site. You can still run the workflow manually from the **Actions** tab.
