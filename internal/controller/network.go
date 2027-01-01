package controller

import (
	"encoding/json"
	"errors"
	"net"
	"path"
	"regexp"
	"strings"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	egressLabel   = "nono.sh/network"
	credentialDir = "/home/agent/.nono/operator-secrets"
	auditDir      = "/var/lib/nono-audit"
)

var (
	httpMethod   = regexp.MustCompile(`^(GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS|\*)$`)
	endpointPath = regexp.MustCompile(`^/[A-Za-z0-9._~/*-]*$`)
)

// managedProfile translates policy fields into the pinned nono profile format.
func managedProfile(spec api.PolicySpec) (string, error) {
	var profile map[string]json.RawMessage
	if err := json.Unmarshal([]byte(spec.Profile), &profile); err != nil || profile == nil {
		return "", errors.New("Managed policies need a valid JSON profile")
	}
	// Restrict connected profiles to filesystem and descriptive settings so
	// inherited profiles and native network settings cannot add egress routes.
	for key := range profile {
		switch key {
		case "$schema", "meta", "filesystem", "workdir":
		default:
			return "", errors.New("Managed policies support only meta, filesystem, workdir and $schema in the nono profile")
		}
	}
	tools, err := commandSandboxes(spec.Tools)
	if err != nil {
		return "", err
	}
	type domain struct {
		Domain    string             `json:"domain"`
		Endpoints []api.HTTPEndpoint `json:"endpoints"`
	}
	domains := make([]domain, 0, len(spec.HTTPS))
	seen := make(map[string]bool)
	names := make(map[string]bool)
	sessionCredentials := make(map[string]any)
	toolCredentials := make(map[string]any)
	var services []string
	for _, host := range spec.HTTPS {
		if !strings.Contains(host.Host, ".") || net.ParseIP(host.Host) != nil ||
			len(validation.IsDNS1123Subdomain(host.Host)) != 0 || seen[host.Host] || len(host.Allow) == 0 {
			return "", errors.New("HTTPS egress requires unique DNS hostnames with at least one endpoint each")
		}
		seen[host.Host] = true
		for _, endpoint := range host.Allow {
			if !httpMethod.MatchString(endpoint.Method) || !endpointPath.MatchString(endpoint.Path) {
				return "", errors.New("HTTPS endpoints require a supported HTTP method and an absolute path or path glob")
			}
		}
		credential := host.Credential
		if credential == nil {
			domains = append(domains, domain{Domain: host.Host, Endpoints: host.Allow})
			continue
		}
		name := credential.Name
		if !credentialName.MatchString(name) || names[name] ||
			len(validation.IsDNS1123Subdomain(credential.SecretRef.Name)) != 0 ||
			len(validation.IsConfigMapKey(credential.SecretRef.Key)) != 0 {
			return "", errors.New("Proxy credential names must be unique and reference a valid Secret name and key")
		}
		names[name] = true
		env := strings.ToUpper(name)
		route := map[string]any{
			"upstream":          "https://" + host.Host,
			"credential_key":    "file://" + path.Join(credentialDir, name),
			"inject_header":     "Authorization",
			"credential_format": "Bearer {}",
			"env_var":           env + "_TOKEN",
		}
		if credential.Tool == "" {
			route["endpoint_rules"] = host.Allow
			sessionCredentials[name] = route
			services = append(services, name)
			continue
		}
		tool, ok := tools[credential.Tool]
		if !ok {
			return "", errors.New("Proxy credential references a tool absent from spec.tools")
		}
		route["type"] = "proxy"
		route["base_url_env_var"] = env + "_BASE_URL"
		toolCredentials[name] = route
		tool.Credentials = append(tool.Credentials, map[string]any{
			"name": name, "endpoint_policy": map[string]any{"default": "deny", "allow": host.Allow},
		})
	}
	if len(spec.HTTPS) != 0 {
		network := make(map[string]any)
		if len(domains) != 0 {
			network["allow_domain"] = domains
		} else {
			// In nono 0.84.0 an empty host allowlist is open. A host in both
			// lists activates the allowlist without granting that host. The
			// proxy adds session credential hosts, but excludes tool routes.
			const closedHost = "no-egress.invalid"
			network["allow_domain"] = []string{closedHost}
			network["deny_domain"] = []string{closedHost}
		}
		if len(services) != 0 {
			network["credentials"] = services
			network["custom_credentials"] = sessionCredentials
		}
		profile["network"], err = json.Marshal(network)
		if err != nil {
			return "", err
		}
	}
	if len(tools) != 0 {
		commands := make(map[string]any, len(tools))
		for _, tool := range spec.Tools {
			commands[tool.Name] = map[string]any{"executable": tool.Executable, "sandbox": tools[tool.Name]}
		}
		policy := map[string]any{"commands": commands}
		if len(toolCredentials) != 0 {
			policy["credentials"] = toolCredentials
		}
		profile["command_policies"], err = json.Marshal(policy)
		if err != nil {
			return "", err
		}
	}
	encoded, err := json.Marshal(profile)
	return string(encoded), err
}

var (
	credentialName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	toolName       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
)

type toolSandbox struct {
	Read        []string         `json:"fs_read,omitempty"`
	Write       []string         `json:"fs_write,omitempty"`
	Credentials []map[string]any `json:"credentials,omitempty"`
}

func commandSandboxes(spec []api.ToolPolicy) (map[string]*toolSandbox, error) {
	tools := make(map[string]*toolSandbox, len(spec))
	for _, tool := range spec {
		if !toolName.MatchString(tool.Name) || tools[tool.Name] != nil ||
			!path.IsAbs(tool.Executable) || path.Clean(tool.Executable) != tool.Executable || path.Base(tool.Executable) != tool.Name {
			return nil, errors.New("Each tool needs a unique command name and a matching absolute executable path")
		}
		for _, dir := range tool.Read {
			if !inToolDirectory(dir, "/work") && !inToolDirectory(dir, "/workspace") {
				return nil, errors.New("Tool reads must be in /work or /workspace")
			}
		}
		for _, dir := range tool.Write {
			if !inToolDirectory(dir, "/work") {
				return nil, errors.New("Tool writes must be in /work")
			}
		}
		tools[tool.Name] = &toolSandbox{Read: tool.Read, Write: tool.Write}
	}
	return tools, nil
}

func inToolDirectory(dir, root string) bool {
	return path.Clean(dir) == dir && !strings.ContainsAny(dir, "$~*?") &&
		(dir == root || strings.HasPrefix(dir, root+"/"))
}
