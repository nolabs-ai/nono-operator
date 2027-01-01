# HTTPS endpoint filtering

Runs are offline by default. Enable HTTPS for policies that need access to a defined set of upstream API endpoints.

## Enable HTTPS egress

Set `httpsEgress.enabled=true` in the Helm chart and set `httpsEgress.cidrs` to the upstream HTTPS destination CIDRs. The chart allows DNS to selected cluster DNS pods and TCP/443 to those CIDRs for HTTPS runs. Set `httpsEgress.dnsNamespace` and `httpsEgress.dnsPodLabels` to match your cluster DNS deployment. Use a CNI that enforces NetworkPolicy and account for any other policies selecting these pods since Kubernetes combines their allowances.

## Define an endpoint allowlist

Add `spec.https` to an administrator-owned `NonoPolicy` to allow exact DNS hosts with HTTP method and path rules.

```yaml
https:
  - host: api.example.com
    allow:
      - method: GET
        path: /v1/catalog/**
```

nono starts a per-run loopback proxy, intercepts TLS and denies requests outside the allowlist. `*` matches one path segment and `**` matches zero or more. Clients need to honor the proxy and CA environment variables set by nono. Clients that pin upstream certificates need another trust configuration. Run submitters inherit these rules through their selected policy.

## Inject an upstream credential

Add `credential` to an HTTPS host entry with a route `name` and a `secretRef` containing the Kubernetes Secret name and key. Create the Secret in the run namespace. Kubernetes mounts the key read-only under nono's protected state path, and nono injects it as the upstream `Authorization: Bearer` header. The controller handles references, and needs no Secret read permission. Keep Secret values out of submitted commands and policy JSON.

For the route `models`, point the client at `MODELS_BASE_URL` and use `MODELS_TOKEN` as its bearer token. nono issues that placeholder to authorize requests to the local proxy. The HTTPS rule's host, methods, and paths limit the requests that receive the real credential. Choose upstream endpoints that never return the credential in their response. Submit a fresh run after rotating the key. [Credential example](https://github.com/nolabs-ai/nono-operator/blob/main/examples/credentials.yaml)

To grant the route to a named tool, see [Tool Sandboxing](tool-sandboxing.md) and the [tool credential walkthrough](tool-credentials.md).
