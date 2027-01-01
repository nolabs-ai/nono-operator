# nono Kubernetes Operator

Run batch workloads on Kubernetes with nono. A platform administrator defines a `NonoPolicy`, a submitter creates a `NonoRun`, and the operator creates one restricted Linux Job in the workload namespace.

[Install the operator](install.md){ .md-button .md-button--primary }
[Submit a run](runs.md){ .md-button }

## Explore the controls

<div class="grid cards" markdown>

-   **[HTTPS endpoint filtering](https-endpoint-filtering.md)**

    Allow outbound HTTPS by host, HTTP method, and path.

-   **[Tool Sandboxing](tool-sandboxing.md)**

    Give a named command its own filesystem permissions and optional credential route.

-   **[Audit Evidence](audit-evidence.md)**

    Retain session records and export them after Jobs are deleted.

-   **[Attestation and Provenance](attestation-and-provenance.md)**

    Verify signed instructions, skills, and configuration in a workspace.

</div>

See [Configure policies](policies.md) for shared settings, including image selection, profile validation, and resource limits.
