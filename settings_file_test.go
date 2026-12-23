package claude

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// writeSettingsFile writes content to a settings file in a new folder and
// returns the file's resolved path.
func writeSettingsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return resolvedSettingsFile(path)
}

func TestSettingsFile_ProtectedWhenInlined(t *testing.T) {
	file := writeSettingsFile(t, `{"permissions":{"deny":["Bash"]}}`)
	got := mergedSettings(t, &Options{Settings: file, Sandbox: &SandboxSettings{Enabled: boolPtr(true)}})
	want := map[string]any{
		"permissions": map[string]any{"deny": []any{"Bash"}, "ask": []any{"Edit(" + settingsRulePath(file) + ")"}},
		"sandbox":     map[string]any{"enabled": true, "filesystem": map[string]any{"denyWrite": []any{file}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %v, want %v", got, want)
	}
}

func TestSettingsFile_ProtectedWithWorkflowSizeGuidelineOnly(t *testing.T) {
	file := writeSettingsFile(t, `{"model":"a"}`)
	got := mergedSettings(t, &Options{Settings: file, WorkflowSizeGuideline: "small"})
	if denyWrite := listAt(got, "sandbox", "filesystem", "denyWrite"); !reflect.DeepEqual(denyWrite, []any{file}) {
		t.Errorf("denyWrite = %v, want [%s]", denyWrite, file)
	}
	if ask := listAt(got, "permissions", "ask"); len(ask) != 1 {
		t.Errorf("permissions.ask = %v, want one Edit rule", ask)
	}
}

func TestSettingsFile_InlineSettingsAreNotProtected(t *testing.T) {
	got := mergedSettings(t, &Options{Settings: `{"model":"a"}`, Sandbox: &SandboxSettings{Enabled: boolPtr(true)}})
	if _, ok := got["permissions"]; ok {
		t.Errorf("permissions = %v, want none", got["permissions"])
	}
	if !reflect.DeepEqual(got["sandbox"], map[string]any{"enabled": true}) {
		t.Errorf("sandbox = %v", got["sandbox"])
	}
}

func TestSettingsFile_NoAskRuleInBypassMode(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings string
		opts     Options
	}{
		{"PermissionMode", `{}`, Options{PermissionMode: PermissionModeBypassPermissions}},
		{"ExtraArgs permission-mode", `{}`, Options{PermissionMode: PermissionModeDefault, ExtraArgs: map[string]string{"permission-mode": "bypassPermissions"}}},
		{"ExtraArgs dangerously-skip-permissions", `{}`, Options{ExtraArgs: map[string]string{"dangerously-skip-permissions": ""}}},
		{"settings defaultMode", `{"permissions":{"defaultMode":"bypassPermissions"}}`, Options{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := writeSettingsFile(t, tc.settings)
			opts := tc.opts
			opts.Settings = file
			opts.Sandbox = &SandboxSettings{Enabled: boolPtr(true)}
			got := mergedSettings(t, &opts)
			if ask := listAt(got, "permissions", "ask"); ask != nil {
				t.Errorf("permissions.ask = %v, want none", ask)
			}
			if denyWrite := listAt(got, "sandbox", "filesystem", "denyWrite"); !reflect.DeepEqual(denyWrite, []any{file}) {
				t.Errorf("denyWrite = %v, want [%s]", denyWrite, file)
			}
		})
	}
	// An option's mode wins over the settings' defaultMode.
	file := writeSettingsFile(t, `{"permissions":{"defaultMode":"bypassPermissions"}}`)
	got := mergedSettings(t, &Options{Settings: file, PermissionMode: PermissionModeDefault, Sandbox: &SandboxSettings{Enabled: boolPtr(true)}})
	if ask := listAt(got, "permissions", "ask"); len(ask) != 1 {
		t.Errorf("permissions.ask = %v, want one Edit rule", ask)
	}
}

func TestAppendSetting(t *testing.T) {
	settings := map[string]any{"a": nil, "s": "text", "l": map[string]any{"x": 1}}
	appendSetting(settings, "a.b.c", "1")
	appendSetting(settings, "a.b.c", "2")
	appendSetting(settings, "s.b", "x")
	appendSetting(settings, "l.x", "y")
	want := map[string]any{
		"a": map[string]any{"b": map[string]any{"c": []any{"1", "2"}}},
		"s": "text",
		"l": map[string]any{"x": 1},
	}
	if !reflect.DeepEqual(settings, want) {
		t.Errorf("settings = %v, want %v", settings, want)
	}
}

func TestSettingsRulePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX paths")
	}
	for _, tc := range []struct{ path, want string }{
		{"/home/a", "//home/a"},
		{"/a (1)/b", `//a \(1\)/b`},
		{"/a/*/b", `//a/\\*/b`},
		{"/a/[x]", "//a/[[]x]"},
	} {
		if got := settingsRulePath(tc.path); got != tc.want {
			t.Errorf("settingsRulePath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestMakeSettingsPathsAbsolute(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX paths")
	}
	newSettings := func() map[string]any {
		return mustJSON(t, `{
			"sandbox": {
				"filesystem": {
					"allowRead": ["data", "/abs", "~/home", "~"],
					"allowWrite": ["./out", 7],
					"denyRead": [" secrets "],
					"denyWrite": ["../shared"]
				},
				"credentials": {"files": [{"path": "keys/a"}, {"path": "~/.netrc"}, {"mode": "deny"}]}
			},
			"permissions": {
				"allow": ["Read(/docs/**)", "Read(//abs)", "Bash(ls)"],
				"ask": ["Edit(/src)"],
				"deny": ["Read(/secret)", "Edit(~/x)", "Read(rel)"]
			}
		}`).(map[string]any)
	}

	got := newSettings()
	makeSettingsPathsAbsolute(got, "/cfg (x)", false)
	want := mustJSON(t, `{
		"sandbox": {
			"filesystem": {
				"allowRead": ["/cfg (x)/data", "/abs", "~/home", "~"],
				"allowWrite": ["/cfg (x)/./out", 7],
				"denyRead": ["/cfg (x)/secrets"],
				"denyWrite": ["/cfg (x)/../shared"]
			},
			"credentials": {"files": [{"path": "/cfg (x)/keys/a"}, {"path": "~/.netrc"}, {"mode": "deny"}]}
		},
		"permissions": {
			"allow": ["Read(//cfg \\(x\\)/docs/**)", "Read(//abs)", "Bash(ls)"],
			"ask": ["Edit(//cfg \\(x\\)/src)"],
			"deny": ["Read(//cfg \\(x\\)/secret)", "Edit(~/x)", "Read(rel)"]
		}
	}`)
	if !reflect.DeepEqual(any(got), want) {
		t.Errorf("settings =\n%v\nwant\n%v", got, want)
	}

	got = newSettings()
	makeSettingsPathsAbsolute(got, "/cfg", true)
	if allowRead := listAt(got, "sandbox", "filesystem", "allowRead"); !reflect.DeepEqual(allowRead, []any{"/abs", "~/home", "~"}) {
		t.Errorf("allowRead = %v, want the relative entry dropped", allowRead)
	}
	if allowWrite := listAt(got, "sandbox", "filesystem", "allowWrite"); !reflect.DeepEqual(allowWrite, []any{float64(7)}) {
		t.Errorf("allowWrite = %v, want the relative entry dropped", allowWrite)
	}
	if allow := listAt(got, "permissions", "allow"); !reflect.DeepEqual(allow, []any{"Read(//abs)", "Bash(ls)"}) {
		t.Errorf("permissions.allow = %v, want the file-relative rule dropped", allow)
	}
	if denyRead := listAt(got, "sandbox", "filesystem", "denyRead"); !reflect.DeepEqual(denyRead, []any{"/cfg/secrets"}) {
		t.Errorf("denyRead = %v, want it made absolute", denyRead)
	}
}

func TestSettingsFile_RelativePathsStartFromItsFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX paths")
	}
	file := writeSettingsFile(t, `{"sandbox":{"filesystem":{"allowRead":["docs"],"denyWrite":["build"]}},"permissions":{"allow":["Read(/docs)"]}}`)
	folder := filepath.Dir(file)

	got := mergedSettings(t, &Options{Settings: file, Sandbox: &SandboxSettings{Enabled: boolPtr(true)}})
	if allowRead := listAt(got, "sandbox", "filesystem", "allowRead"); !reflect.DeepEqual(allowRead, []any{folder + "/docs"}) {
		t.Errorf("allowRead = %v", allowRead)
	}
	if denyWrite := listAt(got, "sandbox", "filesystem", "denyWrite"); !reflect.DeepEqual(denyWrite, []any{folder + "/build", file}) {
		t.Errorf("denyWrite = %v", denyWrite)
	}
	if allow := listAt(got, "permissions", "allow"); !reflect.DeepEqual(allow, []any{"Read(" + settingsRulePath(folder) + "/docs)"}) {
		t.Errorf("permissions.allow = %v", allow)
	}

	// With a denied read path, the relative allow entries are dropped.
	for _, fs := range []*SandboxFilesystemConfig{
		{DenyRead: []string{"/secrets"}},
		{Deny: []SandboxFilesystemDenyRule{{Path: []string{"/secrets"}}}},
	} {
		got = mergedSettings(t, &Options{Settings: file, Sandbox: &SandboxSettings{Filesystem: fs}})
		if allowRead := listAt(got, "sandbox", "filesystem", "allowRead"); len(allowRead) != 0 {
			t.Errorf("allowRead = %v, want it dropped", allowRead)
		}
		if allow := listAt(got, "permissions", "allow"); len(allow) != 0 {
			t.Errorf("permissions.allow = %v, want it dropped", allow)
		}
	}
}
