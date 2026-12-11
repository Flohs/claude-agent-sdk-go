package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// mergedSettings builds the --settings value for opts and returns it parsed.
func mergedSettings(t *testing.T, opts *Options) map[string]any {
	t.Helper()
	tr := &SubprocessTransport{cliPath: "claude", options: opts}
	value, err := tr.settingsValue()
	if err != nil {
		t.Fatalf("settingsValue: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(value), &got); err != nil {
		t.Fatalf("settings value is not JSON: %v (%s)", err, value)
	}
	return got
}

func mustJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func boolPtr(b bool) *bool { return &b }

func TestSandboxMerge_KeepsSettingsKeysAndOverridesSetOnes(t *testing.T) {
	got := mergedSettings(t, &Options{
		Settings: `{"env":{"A":"1"},"sandbox":{"enabled":false,"excludedCommands":["docker"],"network":{"allowLocalBinding":true,"allowedDomains":["a.com"]},"ignoreViolations":{"*":["/x"]}}}`,
		Sandbox: &SandboxSettings{
			Enabled:          boolPtr(true),
			ExcludedCommands: []string{"git"},
			Network:          &SandboxNetworkConfig{AllowUnixSockets: []string{"/s"}},
			IgnoreViolations: SandboxIgnoreViolations{"*": {"/y"}},
		},
	})
	want := mustJSON(t, `{"env":{"A":"1"},"sandbox":{"enabled":true,"excludedCommands":["git"],"network":{"allowLocalBinding":true,"allowedDomains":["a.com"],"allowUnixSockets":["/s"]},"ignoreViolations":{"*":["/y"]}}}`)
	if !reflect.DeepEqual(any(got), want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestSandboxMerge_CombinesRestrictionLists(t *testing.T) {
	got := mergedSettings(t, &Options{
		Settings: `{"sandbox":{
			"filesystem":{"denyRead":["~/.ssh","~/.aws"],"denyWrite":["/etc"],"allowWrite":["/tmp"]},
			"network":{"deniedDomains":["bad.com"],"allowedDomains":["a.com"]},
			"credentials":{"files":[{"path":"~/.netrc","mode":"deny"}],"envVars":[{"name":"TOKEN","mode":"deny"}]}}}`,
		Sandbox: &SandboxSettings{
			Filesystem: &SandboxFilesystemConfig{DenyRead: []string{"~/.aws", "~/.kube"}, DenyWrite: []string{"/usr"}, AllowWrite: []string{"/work"}},
			Network:    &SandboxNetworkConfig{DeniedDomains: []string{"bad.com", "worse.com"}, AllowedDomains: []string{"b.com"}},
			Credentials: &SandboxCredentialsConfig{
				Files:   []SandboxCredentialFileEntry{{Path: "~/.netrc", Mode: "deny"}},
				EnvVars: []SandboxCredentialEnvVarEntry{{Name: "KEY", Mode: "mask"}},
			},
		},
	})
	want := mustJSON(t, `{"sandbox":{
		"filesystem":{"denyRead":["~/.ssh","~/.aws","~/.kube"],"denyWrite":["/etc","/usr"],"allowWrite":["/work"]},
		"network":{"deniedDomains":["bad.com","worse.com"],"allowedDomains":["b.com"]},
		"credentials":{"files":[{"path":"~/.netrc","mode":"deny"},{"path":"~/.netrc","mode":"deny"}],"envVars":[{"name":"TOKEN","mode":"deny"},{"name":"KEY","mode":"mask"}]}}}`)
	if !reflect.DeepEqual(any(got), want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestSandboxMerge_ReplacesRipgrepAndTLSTerminateWhole(t *testing.T) {
	got := mergedSettings(t, &Options{
		Settings: `{"sandbox":{"ripgrep":{"command":"/a/rg","args":["--x"]},"network":{"tlsTerminate":{"caCertPath":"/a.pem","caKeyPath":"/a.key"}}}}`,
		Sandbox: &SandboxSettings{
			Ripgrep: &SandboxRipgrepConfig{Command: "/b/rg"},
			Network: &SandboxNetworkConfig{TLSTerminate: &SandboxTLSTerminateConfig{CACertPath: "/b.pem"}},
		},
	})
	want := mustJSON(t, `{"sandbox":{"ripgrep":{"command":"/b/rg"},"network":{"tlsTerminate":{"caCertPath":"/b.pem"}}}}`)
	if !reflect.DeepEqual(any(got), want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestSandboxMerge_DropsFilesystemDisabled(t *testing.T) {
	settings := `{"sandbox":{"filesystem":{"disabled":true,"allowWrite":["/tmp"]}}}`
	for _, tc := range []struct {
		name     string
		sandbox  *SandboxSettings
		disabled any // value of sandbox.filesystem.disabled, nil when absent
	}{
		{"option sets filesystem", &SandboxSettings{Filesystem: &SandboxFilesystemConfig{DenyRead: []string{"~/.ssh"}}}, nil},
		{"option sets a credentials file", &SandboxSettings{Credentials: &SandboxCredentialsConfig{Files: []SandboxCredentialFileEntry{{Path: "~/.netrc", Mode: "mask"}}}}, nil},
		{"option sets the standard preset", &SandboxSettings{Credentials: &SandboxCredentialsConfig{Preset: SandboxCredentialsPresetStandard}}, nil},
		{"option sets disabled itself", &SandboxSettings{Filesystem: &SandboxFilesystemConfig{Disabled: boolPtr(true)}}, true},
		{"none preset keeps it", &SandboxSettings{Credentials: &SandboxCredentialsConfig{Preset: SandboxCredentialsPresetNone}}, true},
		{"unrelated option keeps it", &SandboxSettings{Enabled: boolPtr(true)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mergedSettings(t, &Options{Settings: settings, Sandbox: tc.sandbox})
			fs := got["sandbox"].(map[string]any)["filesystem"].(map[string]any)
			if fs["disabled"] != tc.disabled {
				t.Errorf("filesystem.disabled = %v, want %v (%v)", fs["disabled"], tc.disabled, fs)
			}
		})
	}
}

func TestSandboxMerge_DropsProxyPorts(t *testing.T) {
	settings := `{"sandbox":{"network":{"httpProxyPort":8080,"socksProxyPort":1080}}}`
	for _, tc := range []struct {
		name    string
		network *SandboxNetworkConfig
		want    string
	}{
		{"allowedDomains", &SandboxNetworkConfig{AllowedDomains: []string{"a.com"}}, `{"allowedDomains":["a.com"]}`},
		{"deniedDomains", &SandboxNetworkConfig{DeniedDomains: []string{"b.com"}}, `{"deniedDomains":["b.com"]}`},
		{"strictAllowlist", &SandboxNetworkConfig{StrictAllowlist: boolPtr(true)}, `{"strictAllowlist":true}`},
		{"option sets one port", &SandboxNetworkConfig{AllowedDomains: []string{"a.com"}, HTTPProxyPort: intPtr(9090)}, `{"allowedDomains":["a.com"],"httpProxyPort":9090}`},
		{"strictAllowlist false keeps them", &SandboxNetworkConfig{StrictAllowlist: boolPtr(false)}, `{"httpProxyPort":8080,"socksProxyPort":1080,"strictAllowlist":false}`},
		{"unrelated keeps them", &SandboxNetworkConfig{AllowLocalBinding: boolPtr(true)}, `{"httpProxyPort":8080,"socksProxyPort":1080,"allowLocalBinding":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mergedSettings(t, &Options{Settings: settings, Sandbox: &SandboxSettings{Network: tc.network}})
			if net := got["sandbox"].(map[string]any)["network"]; !reflect.DeepEqual(net, mustJSON(t, tc.want)) {
				t.Errorf("network = %v, want %s", net, tc.want)
			}
		})
	}
}

func TestSandboxMerge_NonObjectSandboxBlockCountsAsEmpty(t *testing.T) {
	got := mergedSettings(t, &Options{Settings: `{"sandbox":"bogus"}`, Sandbox: &SandboxSettings{Enabled: boolPtr(true)}})
	if !reflect.DeepEqual(got["sandbox"], mustJSON(t, `{"enabled":true}`)) {
		t.Errorf("sandbox = %v", got["sandbox"])
	}
}

func TestSandboxMerge_FromSettingsFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "s.json"), []byte(`{"sandbox":{"filesystem":{"denyRead":["~/.ssh"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := mergedSettings(t, &Options{
		Settings: filepath.Join(dir, "s.json"),
		Sandbox:  &SandboxSettings{Filesystem: &SandboxFilesystemConfig{DenyRead: []string{"~/.aws"}}},
	})
	if !reflect.DeepEqual(got["sandbox"], mustJSON(t, `{"filesystem":{"denyRead":["~/.ssh","~/.aws"]}}`)) {
		t.Errorf("sandbox = %v", got["sandbox"])
	}
}

func TestSandboxMerge_DoesNotChangeTheOption(t *testing.T) {
	sb := &SandboxSettings{Filesystem: &SandboxFilesystemConfig{DenyRead: []string{"~/.aws"}}}
	mergedSettings(t, &Options{Settings: `{"sandbox":{"filesystem":{"denyRead":["~/.ssh"]}}}`, Sandbox: sb})
	if !reflect.DeepEqual(sb.Filesystem.DenyRead, []string{"~/.aws"}) {
		t.Errorf("option changed: %v", sb.Filesystem.DenyRead)
	}
}

func TestSandboxMerge_ExtraArgsSettings(t *testing.T) {
	t.Run("used when Settings is empty and sent once", func(t *testing.T) {
		tr := &SubprocessTransport{cliPath: "claude", options: &Options{
			ExtraArgs: map[string]string{"settings": `{"env":{"A":"1"},"sandbox":{"excludedCommands":["docker"]}}`},
			Sandbox:   &SandboxSettings{Enabled: boolPtr(true)},
		}}
		cmd := tr.buildCommand()
		var values []string
		for i, a := range cmd {
			if a == "--settings" && i+1 < len(cmd) {
				values = append(values, cmd[i+1])
			} else if strings.HasPrefix(a, "--settings=") {
				values = append(values, strings.TrimPrefix(a, "--settings="))
			}
		}
		if len(values) != 1 {
			t.Fatalf("want one --settings, got %d: %v", len(values), cmd)
		}
		if !reflect.DeepEqual(mustJSON(t, values[0]), mustJSON(t, `{"env":{"A":"1"},"sandbox":{"enabled":true,"excludedCommands":["docker"]}}`)) {
			t.Errorf("--settings %s", values[0])
		}
	})

	t.Run("passed through when the SDK does not merge", func(t *testing.T) {
		tr := &SubprocessTransport{cliPath: "claude", options: &Options{
			ExtraArgs: map[string]string{"settings": `{"env":{"A":"1"}}`},
		}}
		cmd := tr.buildCommand()
		found := false
		for i, a := range cmd {
			if (a == "--settings" && i+1 < len(cmd) && cmd[i+1] == `{"env":{"A":"1"}}`) || a == `--settings={"env":{"A":"1"}}` {
				found = true
			}
		}
		if !found {
			t.Errorf("ExtraArgs settings not passed: %v", cmd)
		}
	})
}
