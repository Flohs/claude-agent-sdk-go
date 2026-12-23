package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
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
	fs := got["sandbox"].(map[string]any)["filesystem"].(map[string]any)
	if !reflect.DeepEqual(fs["denyRead"], []any{"~/.ssh", "~/.aws"}) {
		t.Errorf("denyRead = %v", fs["denyRead"])
	}
	// The file itself is protected; see settings_file_test.go.
	if list, ok := fs["denyWrite"].([]any); !ok || len(list) != 1 {
		t.Errorf("denyWrite = %v, want the settings file", fs["denyWrite"])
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

func TestSandboxMerge_DropsAllowReadUnderOptionDenyRead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX absolute paths")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	settings := `{"sandbox":{"filesystem":{"allowRead":[
		"/secrets",
		"/Secrets/api/key.txt",
		"/secrets-public",
		"/data/*.csv",
		"/srv/**",
		"/srv/app",
		"/srv/app/*",
		"/secrets/**",
		"/opt/*/conf",
		"~/.aws/credentials",
		"relative/path",
		"/public",
		42
	],"denyWrite":["/etc"]}}}`
	got := mergedSettings(t, &Options{
		Settings: settings,
		Sandbox: &SandboxSettings{Filesystem: &SandboxFilesystemConfig{
			DenyRead: []string{"/secrets", "/data/private", "/srv/app/.env", "/opt/x/conf/key", "~/.AWS"},
		}},
	})
	fs := got["sandbox"].(map[string]any)["filesystem"].(map[string]any)
	// "/srv/**" and "/srv/app" contain a denied path but have no wildcard,
	// so only a path at or inside a denied one drops them; "/srv/app/*"
	// is judged by its folder, which contains "/srv/app/.env".
	want := []any{"/secrets-public", "/srv/**", "/srv/app", "/public", float64(42)}
	if !reflect.DeepEqual(fs["allowRead"], want) {
		t.Errorf("allowRead = %v, want %v (home %s)", fs["allowRead"], want, home)
	}
	if !reflect.DeepEqual(fs["denyWrite"], []any{"/etc"}) {
		t.Errorf("denyWrite = %v, want kept", fs["denyWrite"])
	}
}

func TestSandboxMerge_KeepsAllowReadWhenOptionSetsItOrDeniesNothing(t *testing.T) {
	settings := `{"sandbox":{"filesystem":{"allowRead":["/secrets/ok"]}}}`
	for _, tc := range []struct {
		name string
		fs   *SandboxFilesystemConfig
		want any
	}{
		{"option sets allowRead", &SandboxFilesystemConfig{DenyRead: []string{"/secrets"}, AllowRead: []string{"/secrets/mine"}}, []any{"/secrets/mine"}},
		{"option denies nothing", &SandboxFilesystemConfig{DenyWrite: []string{"/secrets"}}, []any{"/secrets/ok"}},
		{"denied path elsewhere", &SandboxFilesystemConfig{DenyRead: []string{"/other"}}, []any{"/secrets/ok"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mergedSettings(t, &Options{Settings: settings, Sandbox: &SandboxSettings{Filesystem: tc.fs}})
			fs := got["sandbox"].(map[string]any)["filesystem"].(map[string]any)
			if !reflect.DeepEqual(fs["allowRead"], tc.want) {
				t.Errorf("allowRead = %v, want %v", fs["allowRead"], tc.want)
			}
		})
	}
}

func TestSandboxMerge_AllowReadAllDroppedLeavesEmptyList(t *testing.T) {
	got := mergedSettings(t, &Options{
		Settings: `{"sandbox":{"filesystem":{"allowRead":["/secrets/a"]}}}`,
		Sandbox:  &SandboxSettings{Filesystem: &SandboxFilesystemConfig{DenyRead: []string{"/secrets"}}},
	})
	fs := got["sandbox"].(map[string]any)["filesystem"].(map[string]any)
	if list, ok := fs["allowRead"].([]any); !ok || len(list) != 0 {
		t.Errorf("allowRead = %#v, want an empty list", fs["allowRead"])
	}
}

func TestPathAtOrInside(t *testing.T) {
	for _, tc := range []struct {
		path, dir string
		want      bool
	}{
		{"/a/b", "/a/b", true},
		{"/a/b/c", "/a/b", true},
		{"/a/bc", "/a/b", false},
		{"/a", "/a/b", false},
		{"/a/..b", "/a", true},
		{"/", "/", true},
		{"/x", "/", true},
	} {
		if got := pathAtOrInside(filepath.FromSlash(tc.path), filepath.FromSlash(tc.dir)); got != tc.want {
			t.Errorf("pathAtOrInside(%q, %q) = %v, want %v", tc.path, tc.dir, got, tc.want)
		}
	}
}
