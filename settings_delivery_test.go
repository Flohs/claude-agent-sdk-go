package claude

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const deliverySettings = `{"env":{"API_TOKEN":"secret"},"permissions":{"deny":["Bash(rm:*)"]}}`

func settingsDeliveryCommand(t *testing.T, opts *Options) []string {
	t.Helper()
	tr := &SubprocessTransport{cliPath: "/usr/local/bin/claude", options: opts, cwd: opts.Cwd}
	return tr.buildCommand()
}

func TestBuildCommand_SettingsDeliveryInitialize(t *testing.T) {
	cmd := settingsDeliveryCommand(t, &Options{Settings: deliverySettings, SettingsDelivery: SettingsDeliveryInitialize})
	assertNotContainsFlag(t, cmd, "--settings")
	assertContainsFlag(t, cmd, "--await-initialize")
	assertContainsFlag(t, cmd, "--initialize-fields=settings")
	if joined := strings.Join(cmd, " "); strings.Contains(joined, "secret") {
		t.Errorf("command line carries the settings: %v", cmd)
	}
}

func TestBuildCommand_SettingsDeliveryArgv(t *testing.T) {
	for _, delivery := range []SettingsDelivery{"", SettingsDeliveryArgv} {
		cmd := settingsDeliveryCommand(t, &Options{Settings: deliverySettings, SettingsDelivery: delivery})
		assertContainsFlag(t, cmd, "--settings")
		assertNotContainsFlag(t, cmd, "--await-initialize")
		assertNotContainsFlag(t, cmd, "--initialize-fields=settings")
	}
}

func TestBuildCommand_SettingsDeliveryInitializeKeepsFilePathOnArgv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(deliverySettings), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := &Options{Settings: path, SettingsDelivery: SettingsDeliveryInitialize}
	cmd := settingsDeliveryCommand(t, opts)
	assertContainsFlag(t, cmd, "--settings")
	assertNotContainsFlag(t, cmd, "--initialize-fields=settings")
	assertNotContainsFlag(t, cmd, "--await-initialize")
	if got := settingsViaInit(opts); got != nil {
		t.Errorf("settingsViaInit = %v, want nil for a file path", got)
	}

	// Merged with the sandbox option, the file's contents become inline
	// settings, which go over stdin.
	opts.Sandbox = &SandboxSettings{Enabled: boolPtr(true)}
	cmd = settingsDeliveryCommand(t, opts)
	assertNotContainsFlag(t, cmd, "--settings")
	assertContainsFlag(t, cmd, "--initialize-fields=settings")
	got := settingsViaInit(opts)
	if env, _ := got["env"].(map[string]any); env["API_TOKEN"] != "secret" {
		t.Errorf("settingsViaInit = %v, want the file's env", got)
	}
	if sandbox, _ := got["sandbox"].(map[string]any); sandbox["enabled"] != true {
		t.Errorf("settingsViaInit = %v, want the merged sandbox", got)
	}
}

func TestBuildCommand_SettingsDeliveryInitializeSandboxOnly(t *testing.T) {
	opts := &Options{Sandbox: &SandboxSettings{Enabled: boolPtr(true)}, SettingsDelivery: SettingsDeliveryInitialize}
	cmd := settingsDeliveryCommand(t, opts)
	assertNotContainsFlag(t, cmd, "--settings")
	assertContainsFlag(t, cmd, "--initialize-fields=settings")
	if sandbox, _ := settingsViaInit(opts)["sandbox"].(map[string]any); sandbox["enabled"] != true {
		t.Errorf("settingsViaInit = %v, want the sandbox", settingsViaInit(opts))
	}
}

func TestBuildCommand_SettingsDeliveryInitializeWithSdkURL(t *testing.T) {
	opts := &Options{
		Settings:         deliverySettings,
		SettingsDelivery: SettingsDeliveryInitialize,
		ExtraArgs:        map[string]string{"sdk-url": "wss://example.com"},
	}
	cmd := settingsDeliveryCommand(t, opts)
	assertContainsFlag(t, cmd, "--settings")
	assertNotContainsFlag(t, cmd, "--initialize-fields=settings")
	if got := settingsViaInit(opts); got != nil {
		t.Errorf("settingsViaInit = %v, want nil with --sdk-url", got)
	}
}

func TestBuildCommand_SettingsDeliveryInitializeNoSettings(t *testing.T) {
	opts := &Options{SettingsDelivery: SettingsDeliveryInitialize}
	cmd := settingsDeliveryCommand(t, opts)
	assertNotContainsFlag(t, cmd, "--settings")
	assertNotContainsFlag(t, cmd, "--await-initialize")
	assertNotContainsFlag(t, cmd, "--initialize-fields=settings")
	if got := settingsViaInit(opts); got != nil {
		t.Errorf("settingsViaInit = %v, want nil", got)
	}
}

func TestBuildCommand_SettingsDeliveryInitializeWithMcpServers(t *testing.T) {
	cmd := settingsDeliveryCommand(t, &Options{
		Settings:           deliverySettings,
		SettingsDelivery:   SettingsDeliveryInitialize,
		McpServers:         deliveryTestServers(),
		McpServersDelivery: McpServersDeliveryInitialize,
	})
	n := 0
	for _, arg := range cmd {
		if arg == "--await-initialize" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("--await-initialize appears %d times, want 1: %v", n, cmd)
	}
	assertContainsFlag(t, cmd, "--initialize-fields=settings")
}

func runSettingsDeliveryInitialize(t *testing.T, viaInit, extra map[string]any) (map[string]any, error) {
	t.Helper()
	p := &pendingRespondTransport{
		autoRespondTransport: autoRespondTransport{mockTransport: mockTransport{messages: make(chan map[string]any, 100)}},
		inner:                true,
		extra:                extra,
	}
	q := newQuery(queryConfig{transport: p, settingsViaInit: viaInit})
	q.start()
	_, err := q.initialize()

	p.mu.Lock()
	written := append([]string(nil), p.written...)
	p.mu.Unlock()
	_ = q.close()

	for _, w := range written {
		var msg map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(w)), &msg) != nil {
			continue
		}
		if req, _ := msg["request"].(map[string]any); req != nil && req["subtype"] == "initialize" {
			return req, err
		}
	}
	t.Fatal("no initialize request written")
	return nil, nil
}

func TestInitialize_SettingsDelivery(t *testing.T) {
	viaInit := settingsViaInit(&Options{Settings: deliverySettings, SettingsDelivery: SettingsDeliveryInitialize})
	if env, _ := viaInit["env"].(map[string]any); env["API_TOKEN"] != "secret" {
		t.Fatalf("settingsViaInit = %v", viaInit)
	}

	t.Run("sends settings and accepts applied", func(t *testing.T) {
		req, err := runSettingsDeliveryInitialize(t, viaInit, map[string]any{"settings_applied": true})
		if err != nil {
			t.Fatalf("initialize: %v", err)
		}
		settings, _ := req["settings"].(map[string]any)
		if env, _ := settings["env"].(map[string]any); env["API_TOKEN"] != "secret" {
			t.Errorf("settings = %v, want the inline settings", req["settings"])
		}
	})

	for name, extra := range map[string]map[string]any{
		"not applied":   {"settings_applied": false},
		"field missing": {"claude_code_version": "2.1.300"},
		"not a boolean": {"settings_applied": "true"},
	} {
		t.Run(name+" fails", func(t *testing.T) {
			_, err := runSettingsDeliveryInitialize(t, viaInit, extra)
			var connErr *ConnectionError
			if !errors.As(err, &connErr) {
				t.Fatalf("err = %v, want *ConnectionError", err)
			}
			for _, want := range []string{"did not confirm the settings", "SettingsDelivery", `"argv"`, "2.1.327"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %q, want it to mention %q", err, want)
				}
			}
		})
	}

	t.Run("nothing sent, nothing checked", func(t *testing.T) {
		req, err := runSettingsDeliveryInitialize(t, nil, nil)
		if err != nil {
			t.Fatalf("initialize: %v", err)
		}
		if _, ok := req["settings"]; ok {
			t.Errorf("settings = %v, want absent", req["settings"])
		}
	})
}

func TestSettingsDeliveryExitHint(t *testing.T) {
	initOpts := &Options{Settings: deliverySettings, SettingsDelivery: SettingsDeliveryInitialize}
	for _, stderr := range []string{
		"error: unknown option '--initialize-fields=settings'",
		"error: unknown option '--await-initialize'",
	} {
		hint := settingsDeliveryExitHint(initOpts, stderr)
		for _, want := range []string{"2.1.327", "SettingsDelivery", `"argv"`} {
			if !strings.Contains(hint, want) {
				t.Errorf("stderr %q: hint = %q, want it to mention %q", stderr, hint, want)
			}
		}
	}

	cases := map[string]struct {
		opts   *Options
		stderr string
	}{
		"other exit":    {initOpts, "error: something else"},
		"argv delivery": {&Options{Settings: deliverySettings}, "error: unknown option '--initialize-fields=settings'"},
		"no settings":   {&Options{SettingsDelivery: SettingsDeliveryInitialize}, "error: unknown option '--await-initialize'"},
		"nil options":   {nil, "error: unknown option '--initialize-fields=settings'"},
	}
	for name, tc := range cases {
		if hint := settingsDeliveryExitHint(tc.opts, tc.stderr); hint != "" {
			t.Errorf("%s: hint = %q, want none", name, hint)
		}
	}
}
