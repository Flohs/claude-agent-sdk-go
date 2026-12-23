package claude

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSandboxNetworkConfig_RequestRulesJSON(t *testing.T) {
	net := SandboxNetworkConfig{
		AllowRead: []SandboxNetworkRule{
			{Path: []string{"example.com/api/**"}},
			{Path: []string{"a.example.com", "b.example.com"}, When: "request_port == 443", Platforms: []SandboxPlatform{SandboxPlatformMacOS, SandboxPlatformLinux}},
		},
		AllowWrite: []SandboxNetworkRule{{Path: []string{"uploads.example.com"}}},
		AskRead: []SandboxNetworkRestrictionRule{{
			Path:     []string{"*.internal"},
			Reason:   "Internal hosts. Ask first.",
			YesLasts: SandboxNetworkYesLastsSession,
		}},
		AskWrite: []SandboxNetworkRestrictionRule{{
			Path: []string{"api.github.com/graphql"},
			Unless: []SandboxNetworkRuleException{
				{Mutations: []string{}},
				{Mutations: []string{"addComment"}},
				{Path: []string{"api.github.com/graphql/ok"}},
				{When: "request_method == 'POST'"},
			},
		}},
		DenyRead:        []SandboxNetworkRestrictionRule{{Path: []string{"evil.example"}}},
		DenyWrite:       []SandboxNetworkRestrictionRule{{Path: []string{"prod.example.com"}, YesLasts: SandboxNetworkYesLastsRequest}},
		TrustGitOverSsh: []string{"github.com:22"},
	}
	data, err := json.Marshal(net)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"allowRead": []any{
			"example.com/api/**",
			map[string]any{"path": []any{"a.example.com", "b.example.com"}, "when": "request_port == 443", "platforms": []any{"macos", "linux"}},
		},
		"allowWrite": []any{"uploads.example.com"},
		"askRead": []any{map[string]any{
			"path": []any{"*.internal"}, "reason": "Internal hosts. Ask first.", "yesLasts": "session",
		}},
		"askWrite": []any{map[string]any{
			"path": []any{"api.github.com/graphql"},
			"unless": []any{
				map[string]any{"mutations": []any{}},
				map[string]any{"mutations": []any{"addComment"}},
				"api.github.com/graphql/ok",
				map[string]any{"when": "request_method == 'POST'"},
			},
		}},
		"denyRead":        []any{"evil.example"},
		"denyWrite":       []any{map[string]any{"path": []any{"prod.example.com"}, "yesLasts": "request"}},
		"trustGitOverSsh": []any{"github.com:22"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %s\nwant %#v", data, want)
	}

	var back SandboxNetworkConfig
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, net) {
		t.Errorf("round trip:\ngot  %#v\nwant %#v", back, net)
	}
}

func TestSandboxNetworkRules_UnmarshalPathString(t *testing.T) {
	var r SandboxNetworkRestrictionRule
	if err := json.Unmarshal([]byte(`{"path":"x.example","unless":["y.example",{"path":"z.example","mutations":null}]}`), &r); err != nil {
		t.Fatal(err)
	}
	want := SandboxNetworkRestrictionRule{
		Path:   []string{"x.example"},
		Unless: []SandboxNetworkRuleException{{Path: []string{"y.example"}}, {Path: []string{"z.example"}}},
	}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("got %#v\nwant %#v", r, want)
	}
	var bad SandboxNetworkRule
	if err := json.Unmarshal([]byte(`{"path":7}`), &bad); err == nil {
		t.Error("want an error for a path that is not a string or a list")
	}
}

func TestMergeSandboxSettings_NetworkRequestRules(t *testing.T) {
	base := func() map[string]any {
		return map[string]any{"network": map[string]any{
			"httpProxyPort":   float64(8080),
			"socksProxyPort":  float64(1080),
			"trustGitOverSsh": []any{"github.com:22"},
			"askRead":         []any{"a.example", map[string]any{"path": "b.example"}},
			"denyWrite":       []any{"c.example"},
			"allowRead":       []any{"d.example"},
		}}
	}
	t.Run("request rule drops bypasses and combines ask and deny lists", func(t *testing.T) {
		got, err := mergeSandboxSettings(base(), &SandboxSettings{Network: &SandboxNetworkConfig{
			AskRead:   []SandboxNetworkRestrictionRule{{Path: []string{"a.example"}}, {Path: []string{"e.example"}}},
			DenyWrite: []SandboxNetworkRestrictionRule{{Path: []string{"f.example"}}},
			AllowRead: []SandboxNetworkRule{{Path: []string{"g.example"}}},
		}}, "")
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"network": map[string]any{
			"askRead":   []any{"a.example", map[string]any{"path": "b.example"}, "e.example"},
			"denyWrite": []any{"c.example", "f.example"},
			"allowRead": []any{"g.example"},
		}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v\nwant %#v", got, want)
		}
	})
	t.Run("option keeping its own bypass", func(t *testing.T) {
		got, err := mergeSandboxSettings(base(), &SandboxSettings{Network: &SandboxNetworkConfig{
			DenyRead:        []SandboxNetworkRestrictionRule{{Path: []string{"h.example"}}},
			TrustGitOverSsh: []string{"gitlab.com:22"},
		}}, "")
		if err != nil {
			t.Fatal(err)
		}
		net := got["network"].(map[string]any)
		if _, ok := net["httpProxyPort"]; ok {
			t.Errorf("httpProxyPort kept: %v", net)
		}
		if !reflect.DeepEqual(net["trustGitOverSsh"], []any{"gitlab.com:22"}) {
			t.Errorf("trustGitOverSsh = %v, want the option's", net["trustGitOverSsh"])
		}
	})
	t.Run("deniedDomains also drops trustGitOverSsh", func(t *testing.T) {
		got, err := mergeSandboxSettings(base(), &SandboxSettings{Network: &SandboxNetworkConfig{DeniedDomains: []string{"x.example"}}}, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := got["network"].(map[string]any)["trustGitOverSsh"]; ok {
			t.Errorf("trustGitOverSsh kept: %v", got)
		}
	})
	t.Run("other network keys keep bypasses", func(t *testing.T) {
		yes := true
		got, err := mergeSandboxSettings(base(), &SandboxSettings{Network: &SandboxNetworkConfig{AllowLocalBinding: &yes}}, "")
		if err != nil {
			t.Fatal(err)
		}
		net := got["network"].(map[string]any)
		for _, key := range []string{"httpProxyPort", "socksProxyPort", "trustGitOverSsh"} {
			if _, ok := net[key]; !ok {
				t.Errorf("%s dropped: %v", key, net)
			}
		}
	})
}
