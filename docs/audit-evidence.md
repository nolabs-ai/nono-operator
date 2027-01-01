# Audit Evidence

Persist nono's native evidence on a dedicated PVC so it remains available after Kubernetes cleans up Jobs and Pods.

## Enable persistent audit

Provision a dedicated PVC in the workload namespace. Set the Helm value `auditClaim` to its name and enable `spec.audit: true` on the policy. Choose storage that supports the concurrency and node placement you need. The operator mounts a distinct directory per Pod attempt and blocks its configured audit claim from being selected as a run workspace.

## Find and export an attempt

Each attempt is stored under `<run UID>/<policy revision without sha256:>/<pod UID>/` on the PVC. Read the run UID and policy revision from the `NonoRun`. An administrator can then mount the claim read-only in an evidence reader and list the Pod attempt directories even after the Job has been deleted.

```sh
kubectl -n nono-runs get nonorun inspect-files \
  -o 'jsonpath={.metadata.uid}{"\n"}{.status.policyRevision}{"\n"}'
```

In the evidence reader, set `XDG_STATE_HOME` to one attempt's directory on the mounted claim. Use the session ID from `nono audit list` to export its record.

```sh
export XDG_STATE_HOME=/audit/RUN_UID/POLICY_REVISION_HEX/POD_UID
nono audit list
nono audit show SESSION_ID --json
```

Apply a retention and access policy to the PVC because audit data can contain workload details. Abrupt termination may leave partial evidence. The directory identifies the configured policy revision, and the evidence uses nono's native session format.

For a reproducible example, run the [tool and audit integration test](https://github.com/nolabs-ai/nono-operator/blob/main/test/tools-audit.sh). It deletes the Job, then reads its saved audit record from the PVC.
