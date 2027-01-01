# Attestation and Provenance

Workspace attestations let a platform team require files from approved publishers before an agent reads them. This is useful for instructions, skills, scripts, and configuration supplied with a checkout.

## Require signed workspace files

Set `NonoPolicy.spec.trust` to require nono file attestations for inputs such as `AGENTS.md` or `.claude/skills/review/SKILL.md`. Use an approved PVC backed by a snapshot or similarly stable checkout. The Pod mounts it read-only. The platform administrator must also keep other workloads from changing the underlying contents while the run is active.

| Field | Contents |
| --- | --- |
| `trust.policy` | The exact text of the administrator's native `trust-policy.json`, including trusted publishers, `"enforcement": "deny"`, and 1–64 literal, workspace-relative include paths. |
| `trust.bundle` | The matching `trust-policy.json.bundle`. Sign the policy with `nono trust sign-policy --keyref file:///opt/nono/trust-policy-key trust-policy.json` in the signing environment. nono embeds that key reference in the bundle. |
| `trust.publicKey` | The base64 DER public key from `trust-policy-key.pub`. Keep the private signing key in the signing environment. |

Have an approved publisher sign each required file and put its `<filename>.bundle` alongside it in the checkout. For example, in the publisher's signing environment, use `nono trust sign AGENTS.md --keyref "$SIGNER_KEY_REF"`. The administrator's policy names the file's authorized publisher. The workspace must exclude its own `trust-policy.json`.

The init container checks every required file and verifies its signature against the operator-supplied policy and public key. If a required file is missing, edited, unsigned, or signed by an unapproved publisher, the agent never starts. A successful run starts in `/workspace`, where nono applies its native trust checks. Use the separate `/work` directory for scratch output. See the [signed workspace walkthrough](signed-workspaces.md) for signing and provisioning instructions.

## What the evidence covers

- **File provenance.** The signed bundle binds file content to a publisher accepted by the platform trust policy. Verification needs the bundle and public trust material. Private keys stay in the signing environment.
- **Run evidence.** The policy revision identifies the configured policy. [Audit Evidence](audit-evidence.md) describes the session records that survive Job cleanup.
- **Container images.** The policy selects a digest-pinned image. Workspace verification covers the listed files on the PVC. Image publisher and build provenance require their own verification controls.
