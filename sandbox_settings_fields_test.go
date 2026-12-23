package claude

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSandboxSettings_NewFieldsJSON(t *testing.T) {
	yes := true
	s := SandboxSettings{
		Network: &SandboxNetworkConfig{
			AllowMachLookupServices: []string{"com.apple.CoreSimulator.*"},
			TLSTerminate:            &SandboxTLSTerminateConfig{CACertPath: "/ca.pem", CAKeyPath: "/ca.key"},
		},
		Filesystem:       &SandboxFilesystemConfig{Disabled: &yes},
		Credentials:      &SandboxCredentialsConfig{Preset: SandboxCredentialsPresetNone},
		AllowAppleEvents: &yes,
		Ripgrep:          &SandboxRipgrepConfig{Command: "/usr/bin/rg", Args: []string{"--hidden"}},
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"network": map[string]any{
			"allowMachLookup": []any{"com.apple.CoreSimulator.*"},
			"tlsTerminate":    map[string]any{"caCertPath": "/ca.pem", "caKeyPath": "/ca.key"},
		},
		"filesystem":       map[string]any{"disabled": true},
		"credentials":      map[string]any{"preset": "none"},
		"allowAppleEvents": true,
		"ripgrep":          map[string]any{"command": "/usr/bin/rg", "args": []any{"--hidden"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %s\nwant %v", data, want)
	}
}

func TestSandboxSettings_NewFieldsOmittedWhenUnset(t *testing.T) {
	data, err := json.Marshal(SandboxSettings{
		Network:     &SandboxNetworkConfig{TLSTerminate: &SandboxTLSTerminateConfig{}},
		Credentials: &SandboxCredentialsConfig{},
	})
	if err != nil {
		t.Fatal(err)
	}
	// An empty TLSTerminate is meaningful: it asks for a generated CA.
	if got, want := string(data), `{"network":{"tlsTerminate":{}},"credentials":{}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// The deprecated bool was sent as a bool, which Claude Code's settings
// validation refuses (allowMachLookup is a list), rejecting every setting.
func TestSandboxNetworkConfig_DeprecatedAllowMachLookupNotSent(t *testing.T) {
	yes := true
	data, err := json.Marshal(SandboxNetworkConfig{AllowMachLookup: &yes})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != `{}` {
		t.Errorf("got %s, want {}", got)
	}

	var n SandboxNetworkConfig
	if err := json.Unmarshal([]byte(`{"allowMachLookup":["com.example.*"]}`), &n); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(n.AllowMachLookupServices, []string{"com.example.*"}) || n.AllowMachLookup != nil {
		t.Errorf("unmarshal: got %+v", n)
	}
}

func TestSandboxSettings_AllowNewRepositoriesAndManagedExcludedCommandsOnly(t *testing.T) {
	yes, no := true, false
	data, err := json.Marshal(SandboxSettings{
		AllowNewRepositories:             &yes,
		AllowManagedExcludedCommandsOnly: &no,
		ExcludedCommands:                 []string{"docker *"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"excludedCommands":["docker *"],"allowManagedExcludedCommandsOnly":false,"allowNewRepositories":true}`
	if string(data) != want {
		t.Errorf("got %s, want %s", data, want)
	}

	empty, err := json.Marshal(SandboxSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if string(empty) != "{}" {
		t.Errorf("unset fields: got %s, want {}", empty)
	}

	merged, err := mergeSandboxSettings(map[string]any{"allowNewRepositories": false, "allowManagedExcludedCommandsOnly": true}, &SandboxSettings{AllowNewRepositories: &yes}, "")
	if err != nil {
		t.Fatal(err)
	}
	if merged["allowNewRepositories"] != true || merged["allowManagedExcludedCommandsOnly"] != true {
		t.Errorf("merged = %v, want allowNewRepositories from the option and allowManagedExcludedCommandsOnly kept", merged)
	}
}
