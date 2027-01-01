package controller

import (
	"encoding/json"
	"testing"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
)

func TestRequiredTrustFiles(t *testing.T) {
	spec := api.WorkspaceTrust{Bundle: `{"test":true}`, PublicKey: "YWJj"}
	policy := map[string]any{
		"predicate":   "https://nono.sh/attestation/trust-policy/v1",
		"enforcement": "deny",
		"includes":    []string{"AGENTS.md", ".claude/skills/example/SKILL.md"},
		"publishers":  []map[string]string{{"name": "ci"}},
	}
	check := func() error {
		t.Helper()
		data, err := json.Marshal(policy)
		if err != nil {
			t.Fatal(err)
		}
		spec.Policy = string(data)
		_, err = requiredTrustFiles(&spec)
		return err
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"/AGENTS.md", "../AGENTS.md", ".claude/../../AGENTS.md", "**/AGENTS.md", ".", "AGENTS.md.bundle", "trust-policy.json"} {
		policy["includes"] = []string{filename}
		if err := check(); err == nil {
			t.Errorf("accepted invalid required path %q", filename)
		}
	}
	policy["includes"] = []string{"AGENTS.md"}
	policy["enforcement"] = "warn"
	if err := check(); err == nil {
		t.Fatal("accepted non-blocking enforcement")
	}
}
