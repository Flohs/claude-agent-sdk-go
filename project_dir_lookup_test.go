package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// longProjectPath returns an absolute path whose sanitized form is longer
// than maxSanitizedLength, ending in suffix.
func longProjectPath(suffix string) string {
	return "/" + strings.Repeat("a", maxSanitizedLength+10) + "/" + suffix
}

// makeProjectDir creates a project directory named name under the projects
// directory of configDir, with one session whose lines are given.
func makeProjectDir(t *testing.T, configDir, name string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(configDir, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSessionFile(t, dir, "11111111-1111-4111-8111-111111111111", strings.Join(lines, "\n")+"\n")
	return dir
}

func TestFindProjectDir_LongPathPicksTheDirOfThisProject(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	mine, other := longProjectPath("mine"), longProjectPath("other")
	prefix := sanitizePath(mine)[:maxSanitizedLength]
	// Hash suffixes that differ from simpleHash, as an older CLI wrote them.
	// The other project's directory sorts first.
	makeProjectDir(t, configDir, prefix+"-aaa", `{"type":"user","cwd":"`+other+`"}`)
	want := makeProjectDir(t, configDir, prefix+"-bbb", `{"type":"user","cwd":"`+mine+`"}`)

	if got := findProjectDir(mine); got != want {
		t.Errorf("findProjectDir = %q, want %q", got, want)
	}
}

func TestFindProjectDir_LongPathWithNoRecordedPathDoesNotMatch(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	mine := longProjectPath("mine")
	prefix := sanitizePath(mine)[:maxSanitizedLength]
	// A cwd nested in a tool input does not count; only top-level fields do.
	makeProjectDir(t, configDir, prefix+"-aaa", `{"type":"user","message":{"input":{"cwd":"`+mine+`"}}}`)

	if got := findProjectDir(mine); got != "" {
		t.Errorf("findProjectDir = %q, want none", got)
	}
}

func TestFindProjectDir_LongPathUsesTheLastRelocation(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	mine, other := longProjectPath("mine"), longProjectPath("other")
	prefix := sanitizePath(mine)[:maxSanitizedLength]
	// Started in other, then moved to mine with /cd, which keeps the old cwd
	// on earlier entries.
	want := makeProjectDir(t, configDir, prefix+"-aaa",
		`{"type":"user","cwd":"`+other+`"}`,
		`{"type":"relocated","relocatedCwd":"`+other+`"}`,
		`{"type":"relocated","relocatedCwd":"`+mine+`"}`,
	)

	if got := findProjectDir(mine); got != want {
		t.Errorf("findProjectDir(mine) = %q, want %q", got, want)
	}
	if got := findProjectDir(other); got != "" {
		t.Errorf("findProjectDir(other) = %q, want none", got)
	}
}

func TestFindProjectDir_LongPathFindsCwdPastALongFirstLine(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	mine := longProjectPath("mine")
	prefix := sanitizePath(mine)[:maxSanitizedLength]
	long := `{"type":"summary","summary":"` + strings.Repeat("x", 3*liteReadBufSize) + `"}`
	want := makeProjectDir(t, configDir, prefix+"-aaa", long, `{"type":"user","cwd":"`+mine+`"}`)

	if got := findProjectDir(mine); got != want {
		t.Errorf("findProjectDir = %q, want %q", got, want)
	}
}

func TestFindProjectDir_ShortPathNeedsTheExactDir(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	makeProjectDir(t, configDir, sanitizePath("/repo-foo"), `{"type":"user","cwd":"/repo-foo"}`)
	if got := findProjectDir("/repo"); got != "" {
		t.Errorf("findProjectDir = %q, want none", got)
	}
	want := makeProjectDir(t, configDir, sanitizePath("/repo"), `{"type":"user"}`)
	if got := findProjectDir("/repo"); got != want {
		t.Errorf("findProjectDir = %q, want %q", got, want)
	}
}

func TestListSessions_WorktreesResolveLikeFindProjectDir(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)

	root := canonicalizePath(t.TempDir())
	repo := filepath.Join(root, "repo")
	wt := filepath.Join(root, "wt")
	for _, args := range [][]string{
		{"init", "-q", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init"},
		{"-C", repo, "worktree", "add", "-q", wt},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Skipf("git %v: %v (%s)", args, err, out)
		}
	}

	ids := map[string]string{
		repo:          "11111111-1111-4111-8111-111111111111",
		wt:            "22222222-2222-4222-8222-222222222222",
		repo + "-foo": "33333333-3333-4333-8333-333333333333",
	}
	for path, id := range ids {
		dir := filepath.Join(configDir, "projects", sanitizePath(path))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeSessionFile(t, dir, id, `{"type":"user","cwd":"`+path+`","message":{"role":"user","content":"hi"}}`+"\n")
	}

	sessions, err := ListSessions(ListSessionsOptions{Directory: repo, IncludeWorktrees: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, s := range sessions {
		got[s.SessionID] = true
	}
	if !got[ids[repo]] || !got[ids[wt]] || got[ids[repo+"-foo"]] || len(sessions) != 2 {
		t.Errorf("sessions = %+v, want the repo's and the worktree's only", sessions)
	}
}
