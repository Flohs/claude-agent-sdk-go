package claude

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSandboxSettings_DefaultAndAppliesToJSON(t *testing.T) {
	s := SandboxSettings{
		Default: SandboxDefaultAllow,
		Network: &SandboxNetworkConfig{
			Default:   SandboxDefaultDeny,
			AppliesTo: SandboxNetworkAppliesToEverything,
		},
		Filesystem: &SandboxFilesystemConfig{Default: SandboxDefaultDeny},
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"default":"allow","network":{"default":"deny","appliesTo":"everything"},"filesystem":{"default":"deny"}}`
	if string(data) != want {
		t.Errorf("got %s\nwant %s", data, want)
	}

	empty, err := json.Marshal(SandboxSettings{Network: &SandboxNetworkConfig{}, Filesystem: &SandboxFilesystemConfig{}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(empty), `{"network":{},"filesystem":{}}`; got != want {
		t.Errorf("unset: got %s, want %s", got, want)
	}
}

func TestMergeSandboxSettings_Default(t *testing.T) {
	yes := true
	allowBase := func() map[string]any {
		return map[string]any{
			"default":    "allow",
			"filesystem": map[string]any{"default": "allow", "disabled": true},
		}
	}
	tests := []struct {
		name    string
		base    map[string]any
		sandbox *SandboxSettings
		want    map[string]any
	}{
		{
			name:    "option not configuring the filesystem keeps allow",
			base:    allowBase(),
			sandbox: &SandboxSettings{Enabled: &yes},
			want: map[string]any{
				"enabled":    true,
				"default":    "allow",
				"filesystem": map[string]any{"default": "allow", "disabled": true},
			},
		},
		{
			name:    "option filesystem drops allow and disabled",
			base:    allowBase(),
			sandbox: &SandboxSettings{Filesystem: &SandboxFilesystemConfig{DenyRead: []string{"/secret"}}},
			want: map[string]any{
				"filesystem": map[string]any{"denyRead": []any{"/secret"}},
			},
		},
		{
			name:    "option default deny configures the filesystem",
			base:    allowBase(),
			sandbox: &SandboxSettings{Default: SandboxDefaultDeny},
			want: map[string]any{
				"default":    "deny",
				"limits":     "all",
				"filesystem": map[string]any{},
			},
		},
		{
			name:    "option filesystem default allow keeps both",
			base:    allowBase(),
			sandbox: &SandboxSettings{Filesystem: &SandboxFilesystemConfig{Default: SandboxDefaultAllow}},
			want: map[string]any{
				"default":    "allow",
				"limits":     "network",
				"filesystem": map[string]any{"default": "allow"},
			},
		},
		{
			name:    "option default allow with filesystem keeps both",
			base:    allowBase(),
			sandbox: &SandboxSettings{Default: SandboxDefaultAllow, Filesystem: &SandboxFilesystemConfig{}},
			want: map[string]any{
				"default":    "allow",
				"limits":     "network",
				"filesystem": map[string]any{"default": "allow"},
			},
		},
		{
			name: "option filesystem default deny beats its own default allow",
			base: allowBase(),
			sandbox: &SandboxSettings{
				Default:    SandboxDefaultAllow,
				Filesystem: &SandboxFilesystemConfig{Default: SandboxDefaultDeny},
			},
			want: map[string]any{
				"default":    "allow",
				"limits":     "all",
				"filesystem": map[string]any{"default": "deny"},
			},
		},
		{
			name: "credentials file entry drops allow",
			base: allowBase(),
			sandbox: &SandboxSettings{Credentials: &SandboxCredentialsConfig{
				Files: []SandboxCredentialFileEntry{{Path: "~/.aws", Mode: "deny"}},
			}},
			want: map[string]any{
				"filesystem":  map[string]any{},
				"credentials": map[string]any{"files": []any{map[string]any{"path": "~/.aws", "mode": "deny"}}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := mergeSandboxSettings(tt.base, tt.sandbox, "")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v\nwant %#v", got, tt.want)
			}
		})
	}
}
