package controller

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"strings"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
)

const trustConfig = runtimePath + "/trust-config"

var trustPath = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// A signed checkout must contain each required file as an ordinary file
// under the mount. The policy used by both launches comes from the runtime
// volume, and a checkout cannot contribute a project trust policy.
const verifyTrust = `
mkdir -p /opt/nono/trust-config/nono
printf '%s' "$NONO_OPERATOR_TRUST_POLICY" | base64 -d > /opt/nono/trust-config/nono/trust-policy.json
printf '%s' "$NONO_OPERATOR_TRUST_BUNDLE" | base64 -d > /opt/nono/trust-config/nono/trust-policy.json.bundle
printf '%s\n' "$NONO_OPERATOR_TRUST_PUBLIC_KEY" > /opt/nono/trust-policy-key.pub
cd /workspace || exit 43
if [ -e trust-policy.json ] || [ -L trust-policy.json ]; then
  echo 'The workspace must use the operator-supplied trust policy' >&2
  exit 43
fi
set -f
set -- $NONO_OPERATOR_TRUST_FILES
for file do
  if [ ! -f "$file" ] || [ "$(readlink -f -- "$file")" != "/workspace/$file" ]; then
    printf 'Missing or non-regular required workspace file: %s\n' "$file" >&2
    exit 43
  fi
done
XDG_CONFIG_HOME=/opt/nono/trust-config /usr/bin/nono trust verify --policy /opt/nono/trust-config/nono/trust-policy.json -- "$@" || exit 43`

func requiredTrustFiles(spec *api.WorkspaceTrust) ([]string, error) {
	var policy struct {
		Predicate   string            `json:"predicate"`
		Enforcement string            `json:"enforcement"`
		Includes    []string          `json:"includes"`
		Publishers  []json.RawMessage `json:"publishers"`
	}
	if err := json.Unmarshal([]byte(spec.Policy), &policy); err != nil ||
		policy.Predicate != "https://nono.sh/attestation/trust-policy/v1" ||
		policy.Enforcement != "deny" || len(policy.Includes) == 0 || len(policy.Includes) > 64 || len(policy.Publishers) == 0 {
		return nil, errors.New("Trust policy must use the nono trust policy predicate, deny enforcement, required files and trusted publishers")
	}
	for _, file := range policy.Includes {
		if !trustPath.MatchString(file) || path.IsAbs(file) || path.Clean(file) != file ||
			file == "." || file == ".." || strings.HasPrefix(file, "../") || strings.HasPrefix(file, "-") ||
			file == "trust-policy.json" || strings.HasSuffix(file, ".bundle") {
			return nil, errors.New("Trust policy includes must be literal paths relative to the workspace, without symlinks or bundle paths")
		}
	}
	var bundle map[string]json.RawMessage
	key, err := base64.StdEncoding.DecodeString(spec.PublicKey)
	if json.Unmarshal([]byte(spec.Bundle), &bundle) != nil || len(bundle) == 0 || err != nil || len(key) == 0 {
		return nil, errors.New("Trust requires a signed policy bundle and a base64 DER public key")
	}
	return policy.Includes, nil
}

func configureTrust(job *batch.Job, spec *api.WorkspaceTrust, files []string) {
	pod := &job.Spec.Template.Spec
	init := &pod.InitContainers[0]
	init.Command[2] += "\n" + verifyTrust
	init.Env = append(init.Env,
		core.EnvVar{Name: "NONO_OPERATOR_TRUST_POLICY", Value: base64.StdEncoding.EncodeToString([]byte(spec.Policy))},
		core.EnvVar{Name: "NONO_OPERATOR_TRUST_BUNDLE", Value: base64.StdEncoding.EncodeToString([]byte(spec.Bundle))},
		core.EnvVar{Name: "NONO_OPERATOR_TRUST_PUBLIC_KEY", Value: spec.PublicKey},
		core.EnvVar{Name: "NONO_OPERATOR_TRUST_FILES", Value: strings.Join(files, "\n")},
	)
	init.VolumeMounts = append(init.VolumeMounts, core.VolumeMount{Name: "workspace", MountPath: "/workspace", ReadOnly: true})
	agent := &pod.Containers[0]
	agent.WorkingDir = "/workspace"
	agent.Env = append(agent.Env,
		core.EnvVar{Name: "XDG_CONFIG_HOME", Value: trustConfig},
		core.EnvVar{Name: "NONO_TRUST_OVERRIDE", Value: "false"},
	)
}
