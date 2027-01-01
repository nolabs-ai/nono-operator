package controller

import (
	"encoding/json"
	"testing"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
	"github.com/nolabs-ai/nono-operator/internal/profile"
)

func TestConnectedProfile(t *testing.T) {
	rule := api.HTTPSHost{Host: "api.example.com", Allow: []api.HTTPEndpoint{{Method: "GET", Path: "/v1/**"}}}
	spec := api.PolicySpec{Profile: `{"filesystem":{"read":["/workspace"]}}`, HTTPS: []api.HTTPSHost{rule}}
	got, err := managedProfile(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := profile.Validate(got); err != nil {
		t.Fatal(err)
	}
	var generated struct {
		Network struct {
			AllowDomain []struct {
				Domain    string
				Endpoints []api.HTTPEndpoint
			} `json:"allow_domain"`
		}
	}
	if err := json.Unmarshal([]byte(got), &generated); err != nil {
		t.Fatal(err)
	}
	domains := generated.Network.AllowDomain
	if len(domains) != 1 || domains[0].Domain != rule.Host || len(domains[0].Endpoints) != 1 || domains[0].Endpoints[0] != rule.Allow[0] {
		t.Fatalf("incorrect proxy configuration: %s", got)
	}
	for _, raw := range []string{`{"network":{"connect_port":[443]}}`, `{"extends":"default"}`, `{"platform_overrides":{"linux":{"network":{}}}}`} {
		spec.Profile = raw
		if _, err := managedProfile(spec); err == nil {
			t.Errorf("accepted additional network settings: %s", raw)
		}
	}
	spec.Profile = "{}"
	for _, host := range []api.HTTPSHost{
		{Host: rule.Host},
		{Host: "*.example.com", Allow: rule.Allow},
		{Host: "127.0.0.1", Allow: rule.Allow},
		{Host: rule.Host, Allow: []api.HTTPEndpoint{{Method: "GET", Path: "/*?query=x"}}},
	} {
		spec.HTTPS = []api.HTTPSHost{host}
		if _, err := managedProfile(spec); err == nil {
			t.Errorf("accepted invalid host rules: %+v", host)
		}
	}
}

func TestCredentialIsScopedToTheMediatedTool(t *testing.T) {
	spec := api.PolicySpec{
		Profile: "{}",
		Tools:   []api.ToolPolicy{{Name: "curl", Executable: "/usr/bin/curl", Read: []string{"/workspace"}}},
		HTTPS: []api.HTTPSHost{{
			Host:  "api.example.com",
			Allow: []api.HTTPEndpoint{{Method: "GET", Path: "/v1/models"}},
			Credential: &api.ProxyCredential{
				Name: "models", Tool: "curl",
				SecretRef: api.SecretKeyRef{Name: "api-secret", Key: "token"},
			},
		}},
	}
	got, err := managedProfile(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := profile.Validate(got); err != nil {
		t.Fatal(err)
	}
	var generated map[string]json.RawMessage
	if err := json.Unmarshal([]byte(got), &generated); err != nil {
		t.Fatal(err)
	}
	if string(generated["network"]) != `{"allow_domain":["no-egress.invalid"],"deny_domain":["no-egress.invalid"]}` || len(generated["command_policies"]) == 0 {
		t.Fatalf("expected the credential in command policies only: %s", got)
	}
	spec.HTTPS[0].Credential.Tool = "missing"
	if _, err := managedProfile(spec); err == nil {
		t.Fatal("accepted a missing tool")
	}
	spec.HTTPS[0].Credential.Tool = ""
	spec.Tools[0].Read = []string{"/workspace/../home"}
	if _, err := managedProfile(spec); err == nil {
		t.Fatal("accepted a tool path outside its workspace")
	}
}
