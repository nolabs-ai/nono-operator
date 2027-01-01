# Give one tool access to an API credential

A tool can use a Kubernetes Secret through its own nono proxy. The run's main process invokes a named tool through the nono shim. The tool receives a local proxy URL and a short-lived placeholder bearer token. nono loads the real credential from the mounted Secret and applies it to approved upstream requests.

The main process can invoke the tool and consume what it returns. Choose a narrow executable for that reason. This example always calls `GET https://api.openai.com/v1/models` and prints model IDs. It accepts no caller-supplied URL or HTTP method.

## Before you start

Install the operator in `nono-runs`, enable HTTPS egress, and configure the chart's destination CIDRs and cluster DNS selectors. The documented NetworkPolicy permits the upstream connection from the Pod, and the tool proxy enforces HTTP method and path rules. See [HTTPS endpoint filtering](policies.md#https-endpoint-filtering).

## Create the Kubernetes Secret

An administrator creates the Secret in the release namespace. Put the API key in a local file accessible only to the administrator or use your existing Secret manager. Create a key named `api-key` in the Secret named `openai-api`.

```sh
kubectl -n nono-runs create secret generic openai-api \
  --from-file=api-key=/secure/path/to/openai-api-key
```

The policy contains only the Secret name and key. Kubernetes projects that key read-only into nono's protected state path. The controller needs no permission to read Secret values. Keep the real key out of policy manifests, run commands, and agent environment variables. [Managing Kubernetes Secrets with kubectl](https://kubernetes.io/docs/tasks/configmap-secret/managing-secret-using-kubectl/)

## Build and publish the tool image

The [example source and Dockerfile](https://github.com/nolabs-ai/nono-operator/tree/main/examples/credentialed-tool) install a standalone tool at `/usr/local/bin/list-models`. From the repository root, set the tag to an image your cluster can pull and push it.

```sh
tool_image_tag=registry.example.com/agents/list-models:demo
docker buildx build --push -t "$tool_image_tag" examples/credentialed-tool
docker buildx imagetools inspect "$tool_image_tag"
```

## Connect the Secret to the tool

The [example manifest](https://github.com/nolabs-ai/nono-operator/blob/main/examples/credentialed-tool/run.yaml) pins the executable with `spec.tools`. The HTTPS entry sets `credential.tool: list-models` to make the route and its environment variables available only in that tool's sandbox. The route name `models` produces `MODELS_BASE_URL` and `MODELS_TOKEN`. The tool uses the placeholder token with the local proxy. nono substitutes the real bearer token upstream. [Sandboxed tool execution](https://nono.sh/docs/cli/features/tool-sandbox)

```yaml
tools:
  - name: list-models
    executable: /usr/local/bin/list-models
https:
  - host: api.openai.com
    allow:
      - method: GET
        path: /v1/models
    credential:
      name: models
      tool: list-models
      secretRef:
        name: openai-api
        key: api-key
```

Set `AGENT_IMAGE` to the digest reference from the image inspection output. Substitute just `AGENT_IMAGE` so the manifest's shell variables are preserved. The run checks that the main process has no credential variables, then calls `list-models` by name through the shim.

```sh
export AGENT_IMAGE='registry.example.com/agents/list-models@sha256:REPLACE_WITH_DIGEST'
envsubst '${AGENT_IMAGE}' < examples/credentialed-tool/run.yaml | kubectl -n nono-runs apply -f -
kubectl -n nono-runs wait nonorun/credentialed-tool --for=condition=Succeeded --timeout=180s
job=$(kubectl -n nono-runs get nonorun credentialed-tool -o jsonpath='{.status.jobName}')
kubectl -n nono-runs logs "job/$job" -c agent
```

If the Pod stays pending, check its events for a missing Secret or key. If the tool receives HTTP 403, check the tool binding and the method and path allowlist. HTTP 401 from the upstream usually means the provider rejected the token. After rotation, submit a fresh run to pick up the new credential.
