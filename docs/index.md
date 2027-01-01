# nono Kubernetes Operator

Run batch workloads on Kubernetes with nono. The operator watches a single namespace and creates one restricted Linux Job for each `NonoRun`.

A platform administrator defines a `NonoPolicy` with a digest-pinned image and sandbox profile. A submitter chooses a policy, supplies a command, and can select a policy-approved read-only workspace.

- [Install the operator](install.md) on kind or in an existing cluster.
- [Submit and observe runs](runs.md) and inspect their results.
- [Configure policies](policies.md) for HTTPS, credentials, tools, and persistent audit. Runs are offline by default.
- [Give one tool an API credential](tool-credentials.md) backed by a Kubernetes Secret.
- [Require signed workspace files](signed-workspaces.md) for inputs such as `AGENTS.md`.
