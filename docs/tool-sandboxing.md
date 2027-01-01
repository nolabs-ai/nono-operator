# Tool Sandboxing

Use a separate sandbox for a command that needs different file permissions or access to a credentialed API.

## Define a tool

Use `spec.tools` to name commands and pin their executables to absolute paths in the approved image. The agent calls the command by name through nono's shim. Each tool starts in its own sandbox with optional directory reads under `/work` or `/workspace` and writes under `/work`. Choose narrow executables with a defined interface when granting extra capabilities.

Add this under `spec` on the policy. The image must contain the executable. This example lets `cat` read the existing `/work/input` directory.

```yaml
tools:
  - name: cat
    executable: /usr/bin/cat
    read: [/work/input]
```

Call `cat /work/input/report.txt` by name so the shim can apply the tool policy. The [tool and audit example](https://github.com/nolabs-ai/nono-operator/blob/main/examples/tools-audit.yaml) also checks denied reads and direct invocation by absolute path.

## Give one tool an API credential

Add `credential.tool: <tool-name>` to an [HTTPS endpoint rule](https-endpoint-filtering.md) to grant that tool a proxy route. Kubernetes supplies the Secret to the nono supervisor. The tool receives a local proxy URL and placeholder token. The proxy injects the real credential on approved upstream requests.

Follow the [tool credential walkthrough](tool-credentials.md) for Secret creation, the policy manifest, and a buildable example client.
