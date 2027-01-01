# Configure policies

## Validation and execution

The controller validates profile JSON against the embedded nono 0.84.0 schema before creating a Job. On the scheduled node, the init container installs the pinned binary, runs `nono profile validate` for runtime-specific checks and starts a short sandboxed command with networking blocked. A failed check stops the pod before the agent starts. The probe runs on the selected node and does not require cluster-wide access to Nodes.

Offline workloads start with `nono run --block-net --profile /opt/nono/profile.json --` followed by the submitted arguments. The administrator must supply a trusted Linux image compatible with the pinned binary. Use a self-contained profile and keep secrets out of profiles and commands. The offline example uses the same release for both containers.

### HTTPS endpoint filtering

Set `httpsEgress.enabled=true` in the Helm chart and set `httpsEgress.cidrs` to the upstream HTTPS destination CIDRs. The chart allows DNS to selected cluster DNS pods and TCP/443 to those CIDRs for HTTPS runs. Set `httpsEgress.dnsNamespace` and `httpsEgress.dnsPodLabels` to match your cluster DNS deployment. Use a CNI that enforces NetworkPolicy and account for any other policies selecting these pods since Kubernetes combines their allowances.

Add `spec.https` to an administrator-owned `NonoPolicy` to allow exact DNS hosts with HTTP method and path rules.

```yaml
https:
  - host: api.example.com
    allow:
      - method: GET
        path: /v1/catalog/**
```

nono starts a per-run loopback proxy, intercepts TLS and denies requests outside the allowlist. `*` matches one path segment and `**` matches zero or more. Clients need to honor the proxy and CA environment variables set by nono. Clients that pin upstream certificates need another trust configuration. Run submitters inherit these rules through their selected policy.

Policies without `spec.https` remain offline. If a policy uses HTTPS, tools, persistent audit, or workspace trust, its embedded profile can include `filesystem`, `workdir`, `meta`, and `$schema`. The operator generates the network and command sections from the policy fields.

### Inject an upstream credential

Add `credential` to an HTTPS host entry with a route `name` and a `secretRef` containing the Kubernetes Secret name and key. Create the Secret in the run namespace. Kubernetes mounts the key read-only under nono's protected state path, and nono injects it as the upstream `Authorization: Bearer` header. The controller handles references, and needs no Secret read permission. Keep Secret values out of submitted commands and policy JSON.

For the route `models`, point the client at `MODELS_BASE_URL` and use `MODELS_TOKEN` as its bearer token. nono issues that placeholder to authorize requests to the local proxy. The HTTPS rule's host, methods, and paths limit the requests that receive the real credential. Choose upstream endpoints that never return the credential in their response. Submit a fresh run after rotating the key. [Credential example](https://github.com/nolabs-ai/nono-operator/blob/main/examples/credentials.yaml)

### Scope a tool

Use `spec.tools` to name commands and pin their executables to absolute paths in the approved image. The agent calls the command by name through nono's shim. Each tool starts in its own sandbox with optional directory reads under `/work` or `/workspace` and writes under `/work`. Choose narrow executables with a defined interface when granting extra capabilities. Add `credential.tool: <tool-name>` to an HTTPS entry to make its proxy route and placeholder variables available to that tool alone. Invoke that tool with a client that reads the generated base URL and token from its environment. [Tool and audit example](https://github.com/nolabs-ai/nono-operator/blob/main/examples/tools-audit.yaml)

Follow the [tool credential walkthrough](tool-credentials.md) to create the Kubernetes Secret, publish a small tool image, and run the tool with its own proxy route.

### Persist and export audit evidence

Provision a dedicated PVC in the workload namespace. Set the Helm value `auditClaim` to its name and enable `spec.audit: true` on the policy. Choose storage that supports the concurrency and node placement you need. The operator mounts a distinct directory per Pod attempt and blocks its configured audit claim from being selected as a run workspace.

Each attempt is stored under `<run UID>/<policy revision without sha256:>/<pod UID>/` on the PVC. An administrator can mount the claim read-only in an evidence reader, set `XDG_STATE_HOME` to that attempt's directory, and use `nono audit list` and `nono audit show <session-id> --json`. Evidence persists after Job cleanup. Apply a retention and access policy to the PVC because audit data can contain workload details. Abrupt termination may leave partial evidence. The directory identifies the configured policy revision, and the evidence uses nono's native session format.

### Require signed workspace files

Set `NonoPolicy.spec.trust` to require nono file attestations for inputs such as `AGENTS.md` or `.claude/skills/review/SKILL.md`. Use an approved PVC backed by a snapshot or similarly stable checkout. The Pod mounts it read-only. The platform administrator must also keep other workloads from changing the underlying contents while the run is active.

| Field | Contents |
| --- | --- |
| `trust.policy` | The exact text of the administrator's native `trust-policy.json`, including trusted publishers, `"enforcement": "deny"`, and 1–64 literal, workspace-relative include paths. |
| `trust.bundle` | The matching `trust-policy.json.bundle`. Sign the policy with `nono trust sign-policy --keyref file:///opt/nono/trust-policy-key trust-policy.json` in the signing environment. nono embeds that key reference in the bundle. |
| `trust.publicKey` | The base64 DER public key from `trust-policy-key.pub`. Keep the private signing key in the signing environment. |

Have an approved publisher sign each required file and put its `<filename>.bundle` alongside it in the checkout. For example, in the publisher's signing environment, use `nono trust sign AGENTS.md --keyref "$SIGNER_KEY_REF"`. The administrator's policy names the file's authorized publisher. The workspace must exclude its own `trust-policy.json`.

The init container checks every required file and verifies its signature against the operator-supplied policy and public key. If a required file is missing, edited, unsigned, or signed by an unapproved publisher, the agent never starts. A successful run starts in `/workspace`, where nono applies its native trust checks. Use the separate `/work` directory for scratch output. See the [signed workspace walkthrough](signed-workspaces.md) for signing and provisioning instructions.

## Resource limits

An administrator can set `spec.limits` on a policy, for example `{cpu: "500m", memory: "256Mi"}`. Supply both values as positive Kubernetes quantity strings. The agent defaults to one CPU and 1 GiB of memory. Requests default to 100m CPU and 128 MiB and are capped at the configured limits. The init container has separate, fixed resources.
