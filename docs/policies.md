# Configure policies

## Validation and execution

The controller validates profile JSON against the embedded nono 0.84.0 schema before creating a Job. On the scheduled node, the init container installs the pinned binary, runs `nono profile validate` for runtime-specific checks and starts a short sandboxed command with networking blocked. A failed check stops the pod before the agent starts. The probe runs on the selected node and does not require cluster-wide access to Nodes.

Offline workloads start with `nono run --block-net --profile /opt/nono/profile.json --` followed by the submitted arguments. The administrator must supply a trusted Linux image compatible with the pinned binary. Use a self-contained profile and keep secrets out of profiles and commands. The offline example uses the same release for both containers.

Policies without `spec.https` remain offline. If a policy uses HTTPS, tools, persistent audit, or workspace trust, its embedded profile can include `filesystem`, `workdir`, `meta`, and `$schema`. The operator generates the network and command sections from the policy fields.

## Resource limits

An administrator can set `spec.limits` on a policy, for example `{cpu: "500m", memory: "256Mi"}`. Supply both values as positive Kubernetes quantity strings. The agent defaults to one CPU and 1 GiB of memory. Requests default to 100m CPU and 128 MiB and are capped at the configured limits. The init container has separate, fixed resources.

## HTTPS endpoint filtering

[Configure HTTPS host, method, and path rules](https-endpoint-filtering.md).

## Inject an upstream credential

[Configure an HTTPS credential route](https-endpoint-filtering.md#inject-an-upstream-credential).

## Scope a tool

[Define tools and scope credential access](tool-sandboxing.md).

## Persist and export audit evidence

[Configure audit storage and export session records](audit-evidence.md).

## Require signed workspace files

[Configure workspace attestation](attestation-and-provenance.md) and follow the [signing walkthrough](signed-workspaces.md).
