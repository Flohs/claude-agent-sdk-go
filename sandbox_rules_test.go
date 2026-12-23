package claude

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSandboxSettings_RenamedKeysJSON(t *testing.T) {
	s := SandboxSettings{
		Limits: SandboxLimitsNetwork,
		Network: &SandboxNetworkConfig{
			Covers: SandboxNetworkCoversEverything,
			Allow: []SandboxNetworkAllowRule{
				{Domain: []string{"example.com"}},
				{Domain: []string{"api.example.com"}, Path: []string{"/v1/**"}, Access: SandboxAccessRead},
				{Domain: []string{"a.example.com", "b.example.com"}, When: "request_port == 443"},
			},
			Ask: []SandboxNetworkRequestRule{{
				Domain: []string{"api.github.com"},
				Path:   []string{"/graphql"},
				Access: SandboxAccessWrite,
				Unless: []SandboxNetworkRequestException{
					{Path: []string{"/graphql/ok"}},
					{Mutations: []string{}},
					{Domain: []string{"api.github.com"}, Mutations: []string{"addComment"}},
				},
				Reason:    "Writes to GitHub. Ask first.",
				YesLasts:  SandboxNetworkYesLastsSession,
				YesCovers: []string{"/graphql/*"},
			}},
			Deny: []SandboxNetworkRequestRule{{Domain: []string{"evil.example"}}},
		},
		Filesystem: &SandboxFilesystemConfig{
			Allow: []SandboxFilesystemAllowRule{{Path: []string{"./out"}}, {Path: []string{"/tmp/a", "/tmp/b"}}},
			Deny: []SandboxFilesystemDenyRule{
				{Path: []string{"~/.ssh"}},
				{Path: []string{"./vendor"}, Access: SandboxAccessWrite},
				{Path: []string{"/x", "/y"}},
			},
			Ask: []SandboxFilesystemAskRule{
				{Path: []string{"~/.config/gh"}},
				{Path: []string{"./db"}, Access: SandboxAccessWrite, Reason: "The test database.", YesLasts: SandboxFilesystemYesLastsSession},
				{Path: []string{"/p", "/q"}},
			},
		},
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
		"limits": "network",
		"network": map[string]any{
			"covers": "everything",
			"allow": []any{
				"example.com",
				map[string]any{"domain": []any{"api.example.com"}, "path": []any{"/v1/**"}, "access": "read"},
				map[string]any{"domain": []any{"a.example.com", "b.example.com"}, "when": "request_port == 443"},
			},
			"ask": []any{map[string]any{
				"domain": []any{"api.github.com"},
				"path":   []any{"/graphql"},
				"access": "write",
				"unless": []any{
					"/graphql/ok",
					map[string]any{"mutations": []any{}},
					map[string]any{"domain": []any{"api.github.com"}, "mutations": []any{"addComment"}},
				},
				"reason":    "Writes to GitHub. Ask first.",
				"yesLasts":  "session",
				"yesCovers": []any{"/graphql/*"},
			}},
			"deny": []any{"evil.example"},
		},
		"filesystem": map[string]any{
			"allow": []any{"./out", map[string]any{"path": []any{"/tmp/a", "/tmp/b"}}},
			"deny": []any{
				"~/.ssh",
				map[string]any{"path": []any{"./vendor"}, "access": "write"},
				map[string]any{"path": []any{"/x", "/y"}},
			},
			"ask": []any{
				"~/.config/gh",
				map[string]any{"path": []any{"./db"}, "access": "write", "reason": "The test database.", "yesLasts": "session"},
				map[string]any{"path": []any{"/p", "/q"}},
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %s\nwant %#v", data, want)
	}

	var back SandboxSettings
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, s) {
		t.Errorf("round trip: got %#v\nwant %#v", back, s)
	}
}

func TestSandboxRules_UnmarshalSingleValues(t *testing.T) {
	var allow SandboxNetworkAllowRule
	if err := json.Unmarshal([]byte(`{"domain":"example.com","path":"/api/**"}`), &allow); err != nil {
		t.Fatal(err)
	}
	if want := (SandboxNetworkAllowRule{Domain: []string{"example.com"}, Path: []string{"/api/**"}}); !reflect.DeepEqual(allow, want) {
		t.Errorf("allow: got %#v, want %#v", allow, want)
	}

	var rule SandboxNetworkRequestRule
	if err := json.Unmarshal([]byte(`{"domain":"example.com","unless":["/ok",{"domain":"example.com","path":"/also"}]}`), &rule); err != nil {
		t.Fatal(err)
	}
	wantRule := SandboxNetworkRequestRule{
		Domain: []string{"example.com"},
		Unless: []SandboxNetworkRequestException{
			{Path: []string{"/ok"}},
			{Domain: []string{"example.com"}, Path: []string{"/also"}},
		},
	}
	if !reflect.DeepEqual(rule, wantRule) {
		t.Errorf("rule: got %#v, want %#v", rule, wantRule)
	}

	var covered SandboxNetworkRequestRule
	if err := json.Unmarshal([]byte(`{"domain":"s3.example.com","path":"/buckets/**","yesCovers":"/buckets/*"}`), &covered); err != nil {
		t.Fatal(err)
	}
	wantCovered := SandboxNetworkRequestRule{Domain: []string{"s3.example.com"}, Path: []string{"/buckets/**"}, YesCovers: []string{"/buckets/*"}}
	if !reflect.DeepEqual(covered, wantCovered) {
		t.Errorf("yesCovers: got %#v, want %#v", covered, wantCovered)
	}
	data, err := json.Marshal(SandboxNetworkRequestRule{Domain: []string{"a.example"}, YesCovers: []string{"/x/*", "/y/*"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"domain":["a.example"],"yesCovers":["/x/*","/y/*"]}`; string(data) != want {
		t.Errorf("yesCovers marshal: got %s, want %s", data, want)
	}

	var deny SandboxFilesystemDenyRule
	if err := json.Unmarshal([]byte(`{"path":"~/.aws","access":"write"}`), &deny); err != nil {
		t.Fatal(err)
	}
	if want := (SandboxFilesystemDenyRule{Path: []string{"~/.aws"}, Access: SandboxAccessWrite}); !reflect.DeepEqual(deny, want) {
		t.Errorf("deny: got %#v, want %#v", deny, want)
	}

	var ask SandboxFilesystemAskRule
	if err := json.Unmarshal([]byte(`{"path":"~/.kube","yesLasts":"session"}`), &ask); err != nil {
		t.Fatal(err)
	}
	if want := (SandboxFilesystemAskRule{Path: []string{"~/.kube"}, YesLasts: SandboxFilesystemYesLastsSession}); !reflect.DeepEqual(ask, want) {
		t.Errorf("ask: got %#v, want %#v", ask, want)
	}
	if err := json.Unmarshal([]byte(`"~/.netrc"`), &ask); err != nil {
		t.Fatal(err)
	}
	if want := (SandboxFilesystemAskRule{Path: []string{"~/.netrc"}}); !reflect.DeepEqual(ask, want) {
		t.Errorf("ask alone: got %#v, want %#v", ask, want)
	}

	var fsAllow SandboxFilesystemAllowRule
	if err := json.Unmarshal([]byte(`"./build"`), &fsAllow); err != nil {
		t.Fatal(err)
	}
	if want := (SandboxFilesystemAllowRule{Path: []string{"./build"}}); !reflect.DeepEqual(fsAllow, want) {
		t.Errorf("fs allow: got %#v, want %#v", fsAllow, want)
	}
}

func TestMergeSandboxSettings_RenamedKeys(t *testing.T) {
	tests := []struct {
		name    string
		base    any
		sandbox *SandboxSettings
		want    map[string]any
	}{
		{
			name:    "appliesTo is also sent as covers",
			sandbox: &SandboxSettings{Network: &SandboxNetworkConfig{AppliesTo: SandboxNetworkAppliesToEverything}},
			want: map[string]any{
				"network": map[string]any{"appliesTo": "everything", "covers": "everything"},
			},
		},
		{
			name: "covers wins over appliesTo",
			sandbox: &SandboxSettings{Network: &SandboxNetworkConfig{
				AppliesTo: SandboxNetworkAppliesToEverything,
				Covers:    SandboxNetworkCoversCommands,
			}},
			want: map[string]any{
				"network": map[string]any{"appliesTo": "everything", "covers": "commands"},
			},
		},
		{
			name:    "limits wins over default",
			sandbox: &SandboxSettings{Default: SandboxDefaultAllow, Limits: SandboxLimitsAll},
			want:    map[string]any{"default": "allow", "limits": "all"},
		},
		{
			name: "limits all configures the filesystem",
			base: map[string]any{
				"limits":     "network",
				"filesystem": map[string]any{"disabled": true},
			},
			sandbox: &SandboxSettings{Limits: SandboxLimitsAll},
			want: map[string]any{
				"limits":     "all",
				"filesystem": map[string]any{},
			},
		},
		{
			name: "option filesystem drops limits network from the settings",
			base: map[string]any{"limits": "network"},
			sandbox: &SandboxSettings{Filesystem: &SandboxFilesystemConfig{
				Deny: []SandboxFilesystemDenyRule{{Path: []string{"~/.ssh"}}},
			}},
			want: map[string]any{
				"filesystem": map[string]any{"deny": []any{"~/.ssh"}},
			},
		},
		{
			name: "option limits network with filesystem keeps it",
			base: map[string]any{"limits": "network"},
			sandbox: &SandboxSettings{
				Limits:     SandboxLimitsNetwork,
				Filesystem: &SandboxFilesystemConfig{},
			},
			want: map[string]any{"limits": "network", "filesystem": map[string]any{}},
		},
		{
			name:    "limits network stays without filesystem",
			base:    map[string]any{"limits": "network"},
			sandbox: &SandboxSettings{Network: &SandboxNetworkConfig{AllowedDomains: []string{"example.com"}}},
			want: map[string]any{
				"limits":  "network",
				"network": map[string]any{"allowedDomains": []any{"example.com"}},
			},
		},
		{
			name: "deny and ask lists are combined",
			base: map[string]any{
				"network": map[string]any{
					"ask":  []any{"a.example"},
					"deny": []any{"b.example", map[string]any{"domain": "c.example", "access": "write"}},
				},
				"filesystem": map[string]any{"deny": []any{"/etc/secret"}},
			},
			sandbox: &SandboxSettings{
				Network: &SandboxNetworkConfig{
					Ask:  []SandboxNetworkRequestRule{{Domain: []string{"a.example"}}, {Domain: []string{"d.example"}}},
					Deny: []SandboxNetworkRequestRule{{Domain: []string{"e.example"}}},
				},
				Filesystem: &SandboxFilesystemConfig{Deny: []SandboxFilesystemDenyRule{{Path: []string{"~/.ssh"}}}},
			},
			want: map[string]any{
				"network": map[string]any{
					"ask":  []any{"a.example", "d.example"},
					"deny": []any{"b.example", map[string]any{"domain": "c.example", "access": "write"}, "e.example"},
				},
				"filesystem": map[string]any{"deny": []any{"/etc/secret", "~/.ssh"}},
			},
		},
		{
			name: "option allowedDomains drops the settings' network allow",
			base: map[string]any{
				"network": map[string]any{
					"allow":          []any{"open.example"},
					"allowedDomains": []any{"x.example"},
					"deniedDomains":  []any{"bad.example"},
				},
			},
			sandbox: &SandboxSettings{Network: &SandboxNetworkConfig{AllowedDomains: []string{"example.com"}}},
			want: map[string]any{
				"network": map[string]any{
					"allowedDomains": []any{"example.com"},
					"deniedDomains":  []any{"bad.example"},
				},
			},
		},
		{
			name: "option network allow drops the settings' allowedDomains",
			base: map[string]any{
				"network": map[string]any{"allowedDomains": []any{"x.example"}},
			},
			sandbox: &SandboxSettings{Network: &SandboxNetworkConfig{
				Allow: []SandboxNetworkAllowRule{{Domain: []string{"example.com"}}},
			}},
			want: map[string]any{
				"network": map[string]any{"allow": []any{"example.com"}},
			},
		},
		{
			name: "option filesystem allowWrite drops the settings' filesystem allow",
			base: map[string]any{
				"filesystem": map[string]any{"allow": []any{"/anywhere"}, "denyWrite": []any{"/ro"}},
			},
			sandbox: &SandboxSettings{Filesystem: &SandboxFilesystemConfig{AllowWrite: []string{"./out"}}},
			want: map[string]any{
				"filesystem": map[string]any{"allowWrite": []any{"./out"}, "denyWrite": []any{"/ro"}},
			},
		},
		{
			name: "settings allow stays when the option sets neither key",
			base: map[string]any{
				"network":    map[string]any{"allow": []any{"open.example"}},
				"filesystem": map[string]any{"allow": []any{"/w"}},
			},
			sandbox: &SandboxSettings{Network: &SandboxNetworkConfig{DeniedDomains: []string{"bad.example"}}},
			want: map[string]any{
				"network":    map[string]any{"allow": []any{"open.example"}, "deniedDomains": []any{"bad.example"}},
				"filesystem": map[string]any{"allow": []any{"/w"}},
			},
		},
		{
			name: "network request rule drops the settings' proxy and git over SSH",
			base: map[string]any{
				"network": map[string]any{"httpProxyPort": float64(8080), "trustGitOverSsh": []any{"github.com:22"}},
			},
			sandbox: &SandboxSettings{Network: &SandboxNetworkConfig{
				Deny: []SandboxNetworkRequestRule{{Domain: []string{"evil.example"}}},
			}},
			want: map[string]any{
				"network": map[string]any{"deny": []any{"evil.example"}},
			},
		},
		{
			name: "filesystem deny without access filters the settings' allowRead",
			base: map[string]any{
				"filesystem": map[string]any{"allowRead": []any{"/secret/a", "/secret2/b", "/ro/c", "/open"}},
			},
			sandbox: &SandboxSettings{Filesystem: &SandboxFilesystemConfig{
				Deny: []SandboxFilesystemDenyRule{
					{Path: []string{"/secret"}},
					{Path: []string{"/secret2", "/other"}},
					{Path: []string{"/ro"}, Access: SandboxAccessWrite},
				},
			}},
			want: map[string]any{
				"filesystem": map[string]any{
					"allowRead": []any{"/ro/c", "/open"},
					"deny": []any{
						"/secret",
						map[string]any{"path": []any{"/secret2", "/other"}},
						map[string]any{"path": []any{"/ro"}, "access": "write"},
					},
				},
			},
		},
		{
			name: "filesystem ask lists are combined",
			base: map[string]any{"filesystem": map[string]any{"ask": []any{"/a", map[string]any{"path": "/b", "access": "write"}}}},
			sandbox: &SandboxSettings{Filesystem: &SandboxFilesystemConfig{
				Ask: []SandboxFilesystemAskRule{{Path: []string{"/a"}}, {Path: []string{"/c"}}},
			}},
			want: map[string]any{
				"filesystem": map[string]any{"ask": []any{"/a", map[string]any{"path": "/b", "access": "write"}, "/c"}},
			},
		},
		{
			name: "filesystem ask without access filters the settings' allowRead",
			base: map[string]any{
				"filesystem": map[string]any{"allowRead": []any{"/asked/a", "/asked2/b", "/ro/c", "/open"}},
			},
			sandbox: &SandboxSettings{Filesystem: &SandboxFilesystemConfig{
				Ask: []SandboxFilesystemAskRule{
					{Path: []string{"/asked"}},
					{Path: []string{"/asked2"}, Reason: "why"},
					{Path: []string{"/ro"}, Access: SandboxAccessWrite},
				},
			}},
			want: map[string]any{
				"filesystem": map[string]any{
					"allowRead": []any{"/ro/c", "/open"},
					"ask": []any{
						"/asked",
						map[string]any{"path": []any{"/asked2"}, "reason": "why"},
						map[string]any{"path": []any{"/ro"}, "access": "write"},
					},
				},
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

func TestMergeSandboxSettings_AllowGroupsLeaveBaseUnchanged(t *testing.T) {
	network := map[string]any{"allow": []any{"open.example"}}
	base := map[string]any{"network": network}
	_, err := mergeSandboxSettings(base, &SandboxSettings{Network: &SandboxNetworkConfig{AllowedDomains: []string{"example.com"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := network["allow"]; !ok {
		t.Error("the settings' network block was changed")
	}
}
