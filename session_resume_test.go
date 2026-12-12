package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sessionA/sessionB/sessionC are canonical UUIDs used throughout the
// tests as session IDs. Plain placeholders so the test signal isn't
// drowned in boilerplate.
const (
	sessionA = "aaaaaaaa-1111-2222-3333-444444444444"
	sessionB = "bbbbbbbb-1111-2222-3333-444444444444"
	sessionC = "cccccccc-1111-2222-3333-444444444444"
)

// readJSONLFile reads a JSONL file into parsed map entries for
// assertions.
func readJSONLFile(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	var out []map[string]any
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("parse JSONL in %s: %v", path, err)
		}
		out = append(out, m)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	return out
}

func TestMaterializeResumeSession_BasicMainTranscript(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()

	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)

	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "user", "message": map[string]any{"content": "hello"}}),
		entry(map[string]any{"type": "assistant", "message": map[string]any{"content": "hi"}}),
	}
	if err := store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, entries); err != nil {
		t.Fatalf("seed Append: %v", err)
	}

	opts := &Options{
		SessionStore: store,
		Resume:       sessionA,
		Cwd:          cwd,
	}

	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr == nil {
		t.Fatal("expected materializedResume, got nil")
	}
	defer mr.cleanup()

	if mr.resumeSessionID != sessionA {
		t.Errorf("resumeSessionID = %q, want %q", mr.resumeSessionID, sessionA)
	}
	mainFile := filepath.Join(mr.configDir, "projects", projectKey, sessionA+".jsonl")
	got := readJSONLFile(t, mainFile)
	if len(got) != 2 {
		t.Fatalf("want 2 entries in main transcript, got %d", len(got))
	}
	if got[0]["type"] != "user" || got[1]["type"] != "assistant" {
		t.Errorf("entries out of order: %+v", got)
	}
}

func TestMaterializeResumeSession_SubkeysMaterialized(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()

	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)

	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user"}),
	})
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA, Subpath: "subagents/agent-xyz"}, []SessionStoreEntry{
		entry(map[string]any{"type": "user", "from": "agent-xyz"}),
	})
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA, Subpath: "subagents/agent-abc"}, []SessionStoreEntry{
		entry(map[string]any{"type": "assistant", "from": "agent-abc"}),
	})

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr == nil {
		t.Fatal("expected materializedResume, got nil")
	}
	defer mr.cleanup()

	projectDir := filepath.Join(mr.configDir, "projects", projectKey)
	for _, suffix := range []string{
		sessionA + ".jsonl",
		filepath.Join(sessionA, "subagents", "agent-xyz.jsonl"),
		filepath.Join(sessionA, "subagents", "agent-abc.jsonl"),
	} {
		path := filepath.Join(projectDir, suffix)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected file %s to exist: %v", path, err)
		}
	}
}

func TestMaterializeResumeSession_SubkeysWithAgentMetadataSplit(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()

	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)

	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user"}),
	})
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA, Subpath: "subagents/agent-xyz"}, []SessionStoreEntry{
		entry(map[string]any{"type": "agent_metadata", "name": "xyz", "task": "t1"}),
		entry(map[string]any{"type": "user", "content": "hi"}),
		entry(map[string]any{"type": "agent_metadata", "name": "xyz", "task": "t2"}), // last wins
	})

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	defer mr.cleanup()

	subDir := filepath.Join(mr.configDir, "projects", projectKey, sessionA, "subagents")
	transcript := readJSONLFile(t, filepath.Join(subDir, "agent-xyz.jsonl"))
	if len(transcript) != 1 {
		t.Fatalf("want 1 transcript entry (metadata partitioned out), got %d", len(transcript))
	}
	if transcript[0]["type"] != "user" {
		t.Errorf("expected transcript[0] to be user entry, got %+v", transcript[0])
	}

	metaBytes, err := os.ReadFile(filepath.Join(subDir, "agent-xyz.meta.json"))
	if err != nil {
		t.Fatalf("read meta.json: %v", err)
	}
	var meta map[string]any
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatalf("parse meta.json: %v", err)
	}
	if _, has := meta["type"]; has {
		t.Error("meta.json should not contain the synthetic 'type' field")
	}
	if meta["task"] != "t2" {
		t.Errorf("last-wins: want task=t2, got %v", meta["task"])
	}
}

func TestMaterializeResumeSession_ContinueResolvesNewest(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()

	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)

	// Seed three sessions; Append bumps mtime on every call so inserting
	// sessionC last makes it the newest.
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{entry(map[string]any{"type": "user", "content": "A"})})
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionB}, []SessionStoreEntry{entry(map[string]any{"type": "user", "content": "B"})})
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionC}, []SessionStoreEntry{entry(map[string]any{"type": "user", "content": "C"})})

	opts := &Options{SessionStore: store, ContinueConversation: true, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr == nil {
		t.Fatal("expected materializedResume, got nil")
	}
	defer mr.cleanup()

	if mr.resumeSessionID != sessionC {
		t.Errorf("resumeSessionID = %q, want newest %q", mr.resumeSessionID, sessionC)
	}
}

func TestMaterializeResumeSession_ContinueSkipsSidechains(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()

	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)

	// Non-sidechain first, then a sidechain with a later mtime.
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user", "content": "user convo"}),
	})
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionB}, []SessionStoreEntry{
		entry(map[string]any{"type": "user", "content": "side", "isSidechain": true}),
	})

	opts := &Options{SessionStore: store, ContinueConversation: true, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr == nil {
		t.Fatal("expected materializedResume, got nil")
	}
	defer mr.cleanup()

	if mr.resumeSessionID != sessionA {
		t.Errorf("resumeSessionID = %q, want non-sidechain %q", mr.resumeSessionID, sessionA)
	}
}

func TestMaterializeResumeSession_ContinueEmptyStoreReturnsNil(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()
	cwd := t.TempDir()

	opts := &Options{SessionStore: store, ContinueConversation: true, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr != nil {
		defer mr.cleanup()
		t.Fatalf("expected nil for empty store, got %+v", mr)
	}
}

func TestMaterializeResumeSession_ResumeUnknownSessionErrors(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()
	cwd := t.TempDir()

	// Unknown but valid UUID.
	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	_, err := materializeResumeSession(ctx, opts)
	if err == nil {
		t.Fatal("expected error for unknown session UUID, got nil")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' in error, got %v", err)
	}
}

func TestMaterializeResumeSession_InvalidUUIDErrors(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()
	opts := &Options{SessionStore: store, Resume: "not-a-uuid", Cwd: t.TempDir()}
	_, err := materializeResumeSession(ctx, opts)
	if err == nil {
		t.Fatal("expected error for invalid UUID, got nil")
	}
	if !strings.Contains(err.Error(), "not a valid session UUID") {
		t.Errorf("expected UUID validation error, got %v", err)
	}
}

func TestMaterializeResumeSession_NoStoreReturnsNil(t *testing.T) {
	ctx := context.Background()
	opts := &Options{Resume: sessionA}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr != nil {
		defer mr.cleanup()
		t.Fatalf("expected nil when no store set, got %+v", mr)
	}
}

func TestMaterializeResumeSession_NoResumeReturnsNil(t *testing.T) {
	ctx := context.Background()
	opts := &Options{SessionStore: NewInMemorySessionStore()}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr != nil {
		defer mr.cleanup()
		t.Fatalf("expected nil when neither Resume nor ContinueConversation set, got %+v", mr)
	}
}

// slowStore is a SessionStore whose Load blocks longer than the
// configured LoadTimeoutMs; used to exercise the timeout error path.
type slowStore struct {
	delay time.Duration
}

func (s *slowStore) Append(ctx context.Context, key SessionKey, entries []SessionStoreEntry) error {
	return nil
}
func (s *slowStore) Load(ctx context.Context, key SessionKey) ([]SessionStoreEntry, error) {
	select {
	case <-time.After(s.delay):
		return []SessionStoreEntry{entry(map[string]any{"type": "user"})}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestMaterializeResumeSession_LoadTimeoutHonored(t *testing.T) {
	ctx := context.Background()
	opts := &Options{
		SessionStore:  &slowStore{delay: 500 * time.Millisecond},
		Resume:        sessionA,
		Cwd:           t.TempDir(),
		LoadTimeoutMs: 50, // much shorter than slowStore's delay
	}
	start := time.Now()
	_, err := materializeResumeSession(ctx, opts)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("expected 'timed out' in error, got %v", err)
	}
	// Sanity: should fire well before the 500ms delay.
	if elapsed > 400*time.Millisecond {
		t.Errorf("timeout fired too late (%v); bound was 50ms", elapsed)
	}
}

func TestSafeRemoveAll_Cleanup(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "claude-resume-test-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	// Populate with a nested file.
	if err := os.MkdirAll(filepath.Join(tempDir, "a", "b"), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "a", "b", "c.json"), []byte(`{"k":1}`), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	safeRemoveAll(tempDir)
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Errorf("expected temp dir removed, got stat err %v", err)
	}

	// Idempotent on missing path.
	safeRemoveAll(tempDir)
}

func TestSafeRemoveAll_EmptyPath(t *testing.T) {
	// Must not panic or touch the filesystem.
	safeRemoveAll("")
}

func TestMaterializeResumeSession_CleanupRemovesTempDir(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()
	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user"}),
	})

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if _, err := os.Stat(mr.configDir); err != nil {
		t.Fatalf("configDir should exist before cleanup: %v", err)
	}
	mr.cleanup()
	if _, err := os.Stat(mr.configDir); !os.IsNotExist(err) {
		t.Errorf("configDir should be removed after cleanup, stat err: %v", err)
	}
}

func TestMaterializeResumeSession_PartialFailureCleanup(t *testing.T) {
	// A store that returns entries for Load (so we reach subkeys) but
	// fails ListSubkeys. materializeResumeSession must clean up the temp
	// dir before returning the error.
	ctx := context.Background()
	store := &failingSubkeysStore{
		main: []SessionStoreEntry{entry(map[string]any{"type": "user"})},
	}
	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: t.TempDir()}

	// Snapshot pre-existing claude-resume-* dirs to detect a leak from this call.
	preExisting := countClaudeResumeDirs(t)

	_, err := materializeResumeSession(ctx, opts)
	if err == nil {
		t.Fatal("expected error from ListSubkeys failure, got nil")
	}
	post := countClaudeResumeDirs(t)
	if post > preExisting {
		t.Errorf("partial failure leaked a temp dir: pre=%d post=%d", preExisting, post)
	}
}

// countClaudeResumeDirs returns the number of claude-resume-* dirs under
// os.TempDir(). Used by the leak check in TestMaterializeResumeSession_PartialFailureCleanup.
func countClaudeResumeDirs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatalf("ReadDir TempDir: %v", err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "claude-resume-") {
			n++
		}
	}
	return n
}

// failingSubkeysStore is a store that returns entries for main Load but
// errors on ListSubkeys.
type failingSubkeysStore struct {
	main []SessionStoreEntry
}

func (s *failingSubkeysStore) Append(ctx context.Context, key SessionKey, entries []SessionStoreEntry) error {
	return nil
}
func (s *failingSubkeysStore) Load(ctx context.Context, key SessionKey) ([]SessionStoreEntry, error) {
	if key.Subpath == "" {
		return s.main, nil
	}
	return nil, nil
}
func (s *failingSubkeysStore) ListSubkeys(ctx context.Context, key SessionListSubkeysKey) ([]string, error) {
	return nil, errors.New("simulated subkeys failure")
}

func TestMaterializeResumeSession_AuthFilesCopied(t *testing.T) {
	// Use a fake CLAUDE_CONFIG_DIR with stub credential + settings files
	// and verify they land in the temp dir.
	fakeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", fakeHome)

	// Python's source of truth copies `.credentials.json` and
	// `.claude.json`. `.credentials.json` gets the refreshToken redaction
	// dance; `.claude.json` copies as-is. `.claude.json` lives at
	// $CLAUDE_CONFIG_DIR/.claude.json when set. `settings.json` (carrying
	// apiKeyHelper/env/hooks/permissions) also copies as-is, alongside
	// `.credentials.json` under the config dir.
	credsPath := filepath.Join(fakeHome, ".credentials.json")
	credsContent := `{"claudeAiOauth":{"accessToken":"AT","refreshToken":"RT","expiresAt":"tomorrow"},"other":"x"}`
	if err := os.WriteFile(credsPath, []byte(credsContent), 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}
	claudePath := filepath.Join(fakeHome, ".claude.json")
	if err := os.WriteFile(claudePath, []byte(`{"foo":"bar"}`), 0o600); err != nil {
		t.Fatalf("write .claude.json: %v", err)
	}
	settingsPath := filepath.Join(fakeHome, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"apiKeyHelper":"/bin/helper"}`), 0o600); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}

	ctx := context.Background()
	store := NewInMemorySessionStore()
	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user"}),
	})

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	defer mr.cleanup()

	// .credentials.json should be present with refreshToken redacted.
	credsOut, err := os.ReadFile(filepath.Join(mr.configDir, ".credentials.json"))
	if err != nil {
		t.Fatalf("read copied credentials: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(credsOut, &got); err != nil {
		t.Fatalf("parse copied credentials: %v", err)
	}
	oauth, ok := got["claudeAiOauth"].(map[string]any)
	if !ok {
		t.Fatalf("claudeAiOauth missing in copied credentials: %+v", got)
	}
	if _, present := oauth["refreshToken"]; present {
		t.Error("refreshToken should be redacted from copied credentials")
	}
	if oauth["accessToken"] != "AT" {
		t.Errorf("accessToken should survive redaction, got %v", oauth["accessToken"])
	}

	// .claude.json copies verbatim.
	claudeOut, err := os.ReadFile(filepath.Join(mr.configDir, ".claude.json"))
	if err != nil {
		t.Fatalf("read copied .claude.json: %v", err)
	}
	if string(claudeOut) != `{"foo":"bar"}` {
		t.Errorf(".claude.json not copied verbatim, got %q", string(claudeOut))
	}

	// settings.json copies verbatim.
	settingsOut, err := os.ReadFile(filepath.Join(mr.configDir, "settings.json"))
	if err != nil {
		t.Fatalf("read copied settings.json: %v", err)
	}
	if string(settingsOut) != `{"apiKeyHelper":"/bin/helper"}` {
		t.Errorf("settings.json not copied verbatim, got %q", string(settingsOut))
	}
}

// TestResolveGlobalConfigPath_Default verifies the unchanged default case:
// no legacy .config.json present, no OAuth environment suffix, so the
// global config resolves to plain .claude.json at the config dir.
func TestResolveGlobalConfigPath_Default(t *testing.T) {
	configDir := t.TempDir()
	name, path := resolveGlobalConfigPath(configDir, configDir, nil)
	if name != ".claude.json" {
		t.Errorf("name = %q, want .claude.json", name)
	}
	if want := filepath.Join(configDir, ".claude.json"); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
}

// TestResolveGlobalConfigPath_LegacyConfigJSON verifies that a legacy
// .config.json under the config dir takes precedence over .claude.json when
// present. Port of TypeScript SDK v0.3.271.
func TestResolveGlobalConfigPath_LegacyConfigJSON(t *testing.T) {
	configDir := t.TempDir()
	legacyPath := filepath.Join(configDir, ".config.json")
	if err := os.WriteFile(legacyPath, []byte(`{"legacy":true}`), 0o600); err != nil {
		t.Fatalf("write legacy .config.json: %v", err)
	}

	name, path := resolveGlobalConfigPath(configDir, configDir, nil)
	if name != ".config.json" {
		t.Errorf("name = %q, want .config.json", name)
	}
	if path != legacyPath {
		t.Errorf("path = %q, want %q", path, legacyPath)
	}
}

// TestResolveGlobalConfigPath_CustomOAuthSuffix verifies that
// CLAUDE_CODE_CUSTOM_OAUTH_URL (checked via optEnv, then the process
// environment) resolves the global config to the -custom-oauth-suffixed
// basename when no legacy .config.json is present. Port of TypeScript SDK
// v0.3.271.
func TestResolveGlobalConfigPath_CustomOAuthSuffix(t *testing.T) {
	configDir := t.TempDir()
	optEnv := map[string]string{"CLAUDE_CODE_CUSTOM_OAUTH_URL": "https://example.test/oauth"}

	name, path := resolveGlobalConfigPath(configDir, configDir, optEnv)
	if name != ".claude-custom-oauth.json" {
		t.Errorf("name = %q, want .claude-custom-oauth.json", name)
	}
	if want := filepath.Join(configDir, ".claude-custom-oauth.json"); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
}

// TestResolveGlobalConfigPath_LegacyConfigJSONTakesPrecedenceOverOAuthSuffix
// verifies the legacy .config.json check runs before the OAuth-suffix
// resolution, matching the CLI's own resolver.
func TestResolveGlobalConfigPath_LegacyConfigJSONTakesPrecedenceOverOAuthSuffix(t *testing.T) {
	configDir := t.TempDir()
	legacyPath := filepath.Join(configDir, ".config.json")
	if err := os.WriteFile(legacyPath, []byte(`{"legacy":true}`), 0o600); err != nil {
		t.Fatalf("write legacy .config.json: %v", err)
	}
	optEnv := map[string]string{"CLAUDE_CODE_CUSTOM_OAUTH_URL": "https://example.test/oauth"}

	name, path := resolveGlobalConfigPath(configDir, configDir, optEnv)
	if name != ".config.json" {
		t.Errorf("name = %q, want .config.json (legacy takes precedence)", name)
	}
	if path != legacyPath {
		t.Errorf("path = %q, want %q", path, legacyPath)
	}
}

// TestMaterializeResumeSession_LegacyConfigJSONCopied verifies the
// end-to-end copyAuthFiles path: when the caller's config dir has a legacy
// .config.json instead of .claude.json, materializeResumeSession copies it
// under its own name (.config.json) into the resumed subprocess's temp
// config dir, rather than losing it. Port of TypeScript SDK v0.3.271.
func TestMaterializeResumeSession_LegacyConfigJSONCopied(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", fakeHome)

	legacyPath := filepath.Join(fakeHome, ".config.json")
	if err := os.WriteFile(legacyPath, []byte(`{"legacy":true}`), 0o600); err != nil {
		t.Fatalf("write legacy .config.json: %v", err)
	}

	ctx := context.Background()
	store := NewInMemorySessionStore()
	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user"}),
	})

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	defer mr.cleanup()

	legacyOut, err := os.ReadFile(filepath.Join(mr.configDir, ".config.json"))
	if err != nil {
		t.Fatalf("read copied .config.json: %v", err)
	}
	if string(legacyOut) != `{"legacy":true}` {
		t.Errorf(".config.json not copied verbatim, got %q", string(legacyOut))
	}

	if _, err := os.Stat(filepath.Join(mr.configDir, ".claude.json")); !os.IsNotExist(err) {
		t.Errorf(".claude.json should not exist when only legacy .config.json was present, stat err = %v", err)
	}
}

func TestMaterializeResumeSession_SettingsStrippedAndCoworkSettingsCopied(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", fakeHome)

	settingsPath := filepath.Join(fakeHome, "settings.json")
	settingsContent := `{"apiKeyHelper":"/bin/helper","enabledPlugins":{"foo":true},"extraKnownMarketplaces":{"bar":{}},"env":{"CLAUDE_CONFIG_DIR":"/should/be/removed","OTHER":"keep-me"}}`
	if err := os.WriteFile(settingsPath, []byte(settingsContent), 0o600); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}
	coworkPath := filepath.Join(fakeHome, "cowork_settings.json")
	if err := os.WriteFile(coworkPath, []byte(`{"someCoworkKey":"value"}`), 0o600); err != nil {
		t.Fatalf("write cowork_settings.json: %v", err)
	}

	ctx := context.Background()
	store := NewInMemorySessionStore()
	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user"}),
	})

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	defer mr.cleanup()

	settingsOut, err := os.ReadFile(filepath.Join(mr.configDir, "settings.json"))
	if err != nil {
		t.Fatalf("read copied settings.json: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(settingsOut, &got); err != nil {
		t.Fatalf("parse copied settings.json: %v", err)
	}
	if _, present := got["enabledPlugins"]; present {
		t.Errorf("enabledPlugins should be stripped, got %+v", got)
	}
	if _, present := got["extraKnownMarketplaces"]; present {
		t.Errorf("extraKnownMarketplaces should be stripped, got %+v", got)
	}
	env, _ := got["env"].(map[string]any)
	if _, present := env["CLAUDE_CONFIG_DIR"]; present {
		t.Errorf("env.CLAUDE_CONFIG_DIR should be stripped, got %+v", env)
	}
	if env["OTHER"] != "keep-me" {
		t.Errorf("other env keys should survive stripping, got %+v", env)
	}
	if got["apiKeyHelper"] != "/bin/helper" {
		t.Errorf("apiKeyHelper should survive stripping, got %v", got["apiKeyHelper"])
	}

	coworkOut, err := os.ReadFile(filepath.Join(mr.configDir, "cowork_settings.json"))
	if err != nil {
		t.Fatalf("read copied cowork_settings.json: %v", err)
	}
	if string(coworkOut) != `{"someCoworkKey":"value"}` {
		t.Errorf("cowork_settings.json not copied verbatim, got %q", string(coworkOut))
	}
}

func TestStripSettingsForResume(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "strips enabledPlugins and extraKnownMarketplaces and env.CLAUDE_CONFIG_DIR",
			input: `{"apiKeyHelper":"/bin/helper","enabledPlugins":{"foo":true},"extraKnownMarketplaces":{"bar":{}},"env":{"CLAUDE_CONFIG_DIR":"/x","OTHER":"y"}}`,
			want:  `{"apiKeyHelper":"/bin/helper","env":{"OTHER":"y"}}`,
		},
		{
			name:  "no-op when none of the keys are present",
			input: `{"apiKeyHelper":"/bin/helper"}`,
			want:  `{"apiKeyHelper":"/bin/helper"}`,
		},
		{
			name:  "strips UTF-8 BOM",
			input: "\xEF\xBB\xBF" + `{"apiKeyHelper":"/bin/helper"}`,
			want:  `{"apiKeyHelper":"/bin/helper"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripSettingsForResume([]byte(tt.input))

			var gotParsed, wantParsed map[string]any
			if err := json.Unmarshal(got, &gotParsed); err != nil {
				t.Fatalf("output is not valid JSON: %v (%q)", err, got)
			}
			if err := json.Unmarshal([]byte(tt.want), &wantParsed); err != nil {
				t.Fatalf("bad test want: %v", err)
			}
			gotJSON, _ := json.Marshal(gotParsed)
			wantJSON, _ := json.Marshal(wantParsed)
			if string(gotJSON) != string(wantJSON) {
				t.Errorf("stripSettingsForResume(%q) = %q, want %q", tt.input, got, wantJSON)
			}
		})
	}
}

func TestStripSettingsForResume_MalformedPassesThroughUnmodified(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "invalid JSON", input: `{not valid json`},
		{name: "non-object top level", input: `["a","b"]`},
		{name: "empty", input: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripSettingsForResume([]byte(tt.input))
			if string(got) != tt.input {
				t.Errorf("stripSettingsForResume(%q) = %q, want unmodified passthrough", tt.input, got)
			}
		})
	}
}

func TestMaterializeResumeSession_AuthFilesMissingIsOK(t *testing.T) {
	// Fresh install: no .credentials.json, no .claude.json, no
	// settings.json. Must not error.
	fakeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", fakeHome)

	ctx := context.Background()
	store := NewInMemorySessionStore()
	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)
	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user"}),
	})

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	defer mr.cleanup()

	// No credential or settings file should exist at the target.
	if _, err := os.Stat(filepath.Join(mr.configDir, ".credentials.json")); !os.IsNotExist(err) {
		t.Errorf(".credentials.json should not exist when source is missing, stat err: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mr.configDir, "settings.json")); !os.IsNotExist(err) {
		t.Errorf("settings.json should not exist when source is missing, stat err: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mr.configDir, "cowork_settings.json")); !os.IsNotExist(err) {
		t.Errorf("cowork_settings.json should not exist when source is missing, stat err: %v", err)
	}
}

func TestApplyMaterializedOptions_SetsEnvAndResume(t *testing.T) {
	orig := &Options{
		Env:                  map[string]string{"FOO": "bar"},
		Resume:               "",
		ContinueConversation: true,
	}
	mr := &materializedResume{
		configDir:       "/tmp/fake-resume",
		resumeSessionID: sessionA,
	}
	out := applyMaterializedOptions(orig, mr)

	if out.Env["CLAUDE_CONFIG_DIR"] != "/tmp/fake-resume" {
		t.Errorf("CLAUDE_CONFIG_DIR not set in Env: %+v", out.Env)
	}
	if out.Env["FOO"] != "bar" {
		t.Error("existing env vars should survive")
	}
	if out.Resume != sessionA {
		t.Errorf("Resume = %q, want %q", out.Resume, sessionA)
	}
	if out.ContinueConversation {
		t.Error("ContinueConversation should be cleared")
	}

	// Mutation guarantee: modifying out.Env must not affect orig.Env.
	out.Env["NEW"] = "x"
	if _, has := orig.Env["NEW"]; has {
		t.Error("applyMaterializedOptions leaked mutation into caller's Env")
	}
}

func TestApplyMaterializedOptions_OverridesCallerConfigDir(t *testing.T) {
	// The resumed transcript lives in the temp dir, so Claude Code must read
	// it there; the caller's dir still selects the login.
	orig := &Options{
		Env: map[string]string{"CLAUDE_CONFIG_DIR": "/caller/preset"},
	}
	mr := &materializedResume{configDir: "/tmp/fake-resume", resumeSessionID: sessionA}
	out := applyMaterializedOptions(orig, mr)
	if out.Env["CLAUDE_CONFIG_DIR"] != "/tmp/fake-resume" {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want the materialized dir", out.Env["CLAUDE_CONFIG_DIR"])
	}
	if got := out.Env["CLAUDE_SECURESTORAGE_CONFIG_DIR"]; got != "/caller/preset" {
		t.Errorf("CLAUDE_SECURESTORAGE_CONFIG_DIR = %q, want the caller's config dir", got)
	}
	if orig.Env["CLAUDE_CONFIG_DIR"] != "/caller/preset" {
		t.Error("caller's Env must not change")
	}
}

func TestApplyMaterializedOptions_SecureStorageConfigDir(t *testing.T) {
	const unset = "\x00unset"
	for _, tc := range []struct {
		name      string
		env       map[string]string
		inherited map[string]string // values in the process env; unset removes
		want      string            // unset: not in Env
	}{
		{"caller sets it", map[string]string{"CLAUDE_SECURESTORAGE_CONFIG_DIR": "/mine", "CLAUDE_CONFIG_DIR": "/cfg"}, map[string]string{"CLAUDE_SECURESTORAGE_CONFIG_DIR": "/inherited"}, "/mine"},
		{"caller config dir beats inherited", map[string]string{"CLAUDE_CONFIG_DIR": "/cfg"}, map[string]string{"CLAUDE_SECURESTORAGE_CONFIG_DIR": "/inherited", "CLAUDE_CONFIG_DIR": "/inh-cfg"}, "/cfg"},
		{"inherited secure storage dir is left alone", nil, map[string]string{"CLAUDE_SECURESTORAGE_CONFIG_DIR": "/inherited", "CLAUDE_CONFIG_DIR": "/inh-cfg"}, unset},
		{"inherited config dir", nil, map[string]string{"CLAUDE_SECURESTORAGE_CONFIG_DIR": unset, "CLAUDE_CONFIG_DIR": "/inh-cfg"}, "/inh-cfg"},
		{"default entry", nil, map[string]string{"CLAUDE_SECURESTORAGE_CONFIG_DIR": unset, "CLAUDE_CONFIG_DIR": unset}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.inherited {
				if v == unset {
					t.Setenv(k, "")
					_ = os.Unsetenv(k)
				} else {
					t.Setenv(k, v)
				}
			}
			out := applyMaterializedOptions(&Options{Env: tc.env}, &materializedResume{configDir: "/tmp/fake-resume", resumeSessionID: sessionA})
			got, ok := out.Env["CLAUDE_SECURESTORAGE_CONFIG_DIR"]
			if tc.want == unset {
				if ok {
					t.Errorf("CLAUDE_SECURESTORAGE_CONFIG_DIR = %q, want it left out", got)
				}
				return
			}
			if !ok || got != tc.want {
				t.Errorf("CLAUDE_SECURESTORAGE_CONFIG_DIR = %q (set %v), want %q", got, ok, tc.want)
			}
			if out.Env["CLAUDE_CONFIG_DIR"] != "/tmp/fake-resume" {
				t.Errorf("CLAUDE_CONFIG_DIR = %q, want the materialized dir", out.Env["CLAUDE_CONFIG_DIR"])
			}
		})
	}
}

// ---------------------------------------------------------------------------
// detectActiveTasks tests
// ---------------------------------------------------------------------------

func TestDetectActiveTasks_EmptyTranscript(t *testing.T) {
	got := detectActiveTasks(nil)
	if len(got) != 0 {
		t.Errorf("expected 0 active tasks for empty transcript, got %d", len(got))
	}
}

func TestDetectActiveTasks_NoTaskEvents(t *testing.T) {
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "user", "message": map[string]any{"content": "hello"}}),
		entry(map[string]any{"type": "assistant", "message": map[string]any{"content": "hi"}}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 0 {
		t.Errorf("expected 0 active tasks, got %d", len(got))
	}
}

func TestDetectActiveTasks_CompletedTask(t *testing.T) {
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "t1", "status": "completed"}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 0 {
		t.Errorf("expected 0 active tasks (task completed), got %d", len(got))
	}
}

func TestDetectActiveTasks_FailedTask(t *testing.T) {
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "t1", "status": "failed"}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 0 {
		t.Errorf("expected 0 active tasks (task failed), got %d", len(got))
	}
}

func TestDetectActiveTasks_StoppedTask(t *testing.T) {
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "t1", "status": "stopped"}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 0 {
		t.Errorf("expected 0 active tasks (task stopped), got %d", len(got))
	}
}

func TestDetectActiveTasks_ActiveTask(t *testing.T) {
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1", "description": "do something"}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 1 {
		t.Fatalf("expected 1 active task, got %d", len(got))
	}
	if got[0].taskID != "t1" {
		t.Errorf("taskID = %q, want t1", got[0].taskID)
	}
	if got[0].data["description"] != "do something" {
		t.Errorf("description = %v, want 'do something'", got[0].data["description"])
	}
	// The "type" field should be preserved in data (it's only stripped in the meta.json writer).
	if got[0].data["type"] != "system" {
		t.Errorf("data[type] = %v, want system", got[0].data["type"])
	}
}

func TestDetectActiveTasks_MultipleTasksMixedStates(t *testing.T) {
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t2"}),
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t3"}),
		entry(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "t1", "status": "completed"}),
		entry(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "t3", "status": "failed"}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 1 {
		t.Fatalf("expected 1 active task, got %d: %+v", len(got), got)
	}
	if got[0].taskID != "t2" {
		t.Errorf("active task = %q, want t2", got[0].taskID)
	}
}

func TestDetectActiveTasks_TaskUpdatedKilled(t *testing.T) {
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_updated", "task_id": "t1", "status": "killed"}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 0 {
		t.Errorf("expected 0 active tasks (task_updated killed), got %d", len(got))
	}
}

func TestDetectActiveTasks_TaskUpdatedCompleted(t *testing.T) {
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_updated", "task_id": "t1", "status": "completed"}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 0 {
		t.Errorf("expected 0 active tasks (task_updated completed), got %d", len(got))
	}
}

func TestDetectActiveTasks_DeterministicOrder(t *testing.T) {
	// Tasks with no terminal events should come out sorted by task_id.
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t3"}),
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t2"}),
	}
	got := detectActiveTasks(entries)
	if len(got) != 3 {
		t.Fatalf("expected 3 active tasks, got %d", len(got))
	}
	ids := []string{got[0].taskID, got[1].taskID, got[2].taskID}
	want := []string{"t1", "t2", "t3"}
	for i, id := range ids {
		if id != want[i] {
			t.Errorf("got[%d].taskID = %q, want %q", i, id, want[i])
		}
	}
}

// ---------------------------------------------------------------------------
// materializeActiveTasks tests
// ---------------------------------------------------------------------------

func TestMaterializeActiveTasks_NoActiveTasks(t *testing.T) {
	sessionDir := t.TempDir()
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "t1", "status": "completed"}),
	}
	if err := materializeActiveTasks(entries, sessionDir); err != nil {
		t.Fatalf("materializeActiveTasks: %v", err)
	}
	// No tasks/t1 directory should be created for a completed task.
	if _, err := os.Stat(filepath.Join(sessionDir, "tasks", "t1")); !os.IsNotExist(err) {
		t.Errorf("expected tasks/t1 dir to not exist for completed task, stat err: %v", err)
	}
}

func TestMaterializeActiveTasks_ActiveTaskWritesMetaJSON(t *testing.T) {
	sessionDir := t.TempDir()
	entries := []SessionStoreEntry{
		entry(map[string]any{
			"type":          "system",
			"subtype":       "task_started",
			"task_id":       "t1",
			"description":   "do something",
			"subagent_type": "general-purpose",
		}),
	}
	if err := materializeActiveTasks(entries, sessionDir); err != nil {
		t.Fatalf("materializeActiveTasks: %v", err)
	}

	metaFile := filepath.Join(sessionDir, "tasks", "t1", ".meta.json")
	metaBytes, err := os.ReadFile(metaFile)
	if err != nil {
		t.Fatalf("read .meta.json: %v", err)
	}
	var meta map[string]any
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatalf("parse .meta.json: %v", err)
	}
	// "type" field should be stripped (matches agent_metadata convention).
	if _, has := meta["type"]; has {
		t.Error("meta.json should not contain 'type' field")
	}
	if meta["task_id"] != "t1" {
		t.Errorf("task_id = %v, want t1", meta["task_id"])
	}
	if meta["description"] != "do something" {
		t.Errorf("description = %v, want 'do something'", meta["description"])
	}
	if meta["subagent_type"] != "general-purpose" {
		t.Errorf("subagent_type = %v, want general-purpose", meta["subagent_type"])
	}
}

func TestMaterializeActiveTasks_MultipleActiveTasks(t *testing.T) {
	sessionDir := t.TempDir()
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t1"}),
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t2"}),
		entry(map[string]any{"type": "system", "subtype": "task_started", "task_id": "t3"}),
		entry(map[string]any{"type": "system", "subtype": "task_notification", "task_id": "t2", "status": "completed"}),
	}
	if err := materializeActiveTasks(entries, sessionDir); err != nil {
		t.Fatalf("materializeActiveTasks: %v", err)
	}

	// t1 and t3 should have meta.json; t2 should not.
	for _, taskID := range []string{"t1", "t3"} {
		metaFile := filepath.Join(sessionDir, "tasks", taskID, ".meta.json")
		if _, err := os.Stat(metaFile); err != nil {
			t.Errorf("expected .meta.json for task %s to exist: %v", taskID, err)
		}
	}
	if _, err := os.Stat(filepath.Join(sessionDir, "tasks", "t2", ".meta.json")); !os.IsNotExist(err) {
		t.Errorf("expected .meta.json for completed task t2 to not exist")
	}
}

// ---------------------------------------------------------------------------
// Integration: materializeResumeSession writes task metadata for active tasks
// ---------------------------------------------------------------------------

func TestMaterializeResumeSession_ActiveTasksMetadataWritten(t *testing.T) {
	ctx := context.Background()
	store := NewInMemorySessionStore()

	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)

	// Seed a session with one active task (t1) and one completed task (t2).
	entries := []SessionStoreEntry{
		entry(map[string]any{"type": "user", "message": map[string]any{"content": "go"}}),
		entry(map[string]any{
			"type":          "system",
			"subtype":       "task_started",
			"task_id":       "t1",
			"description":   "background task",
			"subagent_type": "general-purpose",
		}),
		entry(map[string]any{
			"type":    "system",
			"subtype": "task_started",
			"task_id": "t2",
		}),
		entry(map[string]any{
			"type":    "system",
			"subtype": "task_notification",
			"task_id": "t2",
			"status":  "completed",
		}),
	}
	if err := store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, entries); err != nil {
		t.Fatalf("seed Append: %v", err)
	}

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr == nil {
		t.Fatal("expected materializedResume, got nil")
	}
	defer mr.cleanup()

	sessionDir := filepath.Join(mr.configDir, "projects", projectKey, sessionA)

	// t1 is active → .meta.json should exist.
	metaFile := filepath.Join(sessionDir, "tasks", "t1", ".meta.json")
	metaBytes, err := os.ReadFile(metaFile)
	if err != nil {
		t.Fatalf("read active task .meta.json: %v", err)
	}
	var meta map[string]any
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatalf("parse .meta.json: %v", err)
	}
	if _, has := meta["type"]; has {
		t.Error(".meta.json should not contain 'type' field")
	}
	if meta["task_id"] != "t1" {
		t.Errorf("task_id = %v, want t1", meta["task_id"])
	}

	// t2 is completed → no .meta.json.
	if _, err := os.Stat(filepath.Join(sessionDir, "tasks", "t2", ".meta.json")); !os.IsNotExist(err) {
		t.Errorf("expected no .meta.json for completed task t2")
	}
}

func TestMaterializeResumeSession_NoActiveTasks(t *testing.T) {
	// Sessions with no task events should behave exactly as before.
	ctx := context.Background()
	store := NewInMemorySessionStore()

	cwd := t.TempDir()
	projectKey := ProjectKeyForDirectory(cwd)

	_ = store.Append(ctx, SessionKey{ProjectKey: projectKey, SessionID: sessionA}, []SessionStoreEntry{
		entry(map[string]any{"type": "user", "message": map[string]any{"content": "hello"}}),
		entry(map[string]any{"type": "assistant", "message": map[string]any{"content": "hi"}}),
	})

	opts := &Options{SessionStore: store, Resume: sessionA, Cwd: cwd}
	mr, err := materializeResumeSession(ctx, opts)
	if err != nil {
		t.Fatalf("materializeResumeSession: %v", err)
	}
	if mr == nil {
		t.Fatal("expected materializedResume, got nil")
	}
	defer mr.cleanup()

	// No tasks/ directory should be created.
	sessionDir := filepath.Join(mr.configDir, "projects", projectKey, sessionA)
	if _, err := os.Stat(filepath.Join(sessionDir, "tasks")); !os.IsNotExist(err) {
		t.Errorf("expected tasks/ directory to not exist when no active tasks, stat err: %v", err)
	}
}

func TestIsSafeSubpath_RejectsTraversalAndAbsolute(t *testing.T) {
	sessionDir := t.TempDir()
	cases := []struct {
		in   string
		safe bool
	}{
		{"", false},
		{"subagents/agent-xyz", true},
		{"subagents/nested/agent-xyz", true},
		{"../escape", false},
		{"subagents/../../escape", false},
		{"/abs/path", false},
		{`\abs\path`, false},
		{`C:\Windows\file`, false},
		{"C:foo", false},
		{"//server/share/file", false},
		{`\\server\share\file`, false},
		{"with\x00null", false},
		{"./relative", false},
	}
	for _, tc := range cases {
		got := isSafeSubpath(tc.in, sessionDir)
		if got != tc.safe {
			t.Errorf("isSafeSubpath(%q) = %v, want %v", tc.in, got, tc.safe)
		}
	}
}
