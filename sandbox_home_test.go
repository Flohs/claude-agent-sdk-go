package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// homeEnv returns an Options.Env that sets the home folder to home.
func homeEnv(home string) map[string]string {
	return map[string]string{"HOME": home, "USERPROFILE": home}
}

func TestSandboxMerge_TildeIsTheHomeSetInEnv(t *testing.T) {
	ownHome, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	envHome := t.TempDir()
	for _, tc := range []struct {
		name, deny, allow string
		kept              bool
	}{
		{"denied ~ is the env home", "~/p", filepath.Join(envHome, "p", "a"), false},
		{"allowed ~ is the env home", filepath.Join(envHome, "p"), "~/p/a", false},
		{"own home is another folder", "~/p", filepath.Join(ownHome, "p", "a"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mergedSettings(t, &Options{
				Settings: `{"sandbox":{"filesystem":{"allowRead":[` + jsonString(t, tc.allow) + `]}}}`,
				Sandbox:  &SandboxSettings{Filesystem: &SandboxFilesystemConfig{DenyRead: []string{tc.deny}}},
				Env:      homeEnv(envHome),
			})
			fs := got["sandbox"].(map[string]any)["filesystem"].(map[string]any)
			want := []any{}
			if tc.kept {
				want = []any{tc.allow}
			}
			if !reflect.DeepEqual(fs["allowRead"], want) {
				t.Errorf("allowRead = %#v, want %#v", fs["allowRead"], want)
			}
		})
	}
}

func TestSandboxHome(t *testing.T) {
	ownHome, _ := os.UserHomeDir()
	if got := (&SubprocessTransport{options: &Options{}}).sandboxHome(); got != ownHome {
		t.Errorf("sandboxHome() without Env = %q, want %q", got, ownHome)
	}
	if got := (&SubprocessTransport{options: &Options{Env: homeEnv("/env/home")}}).sandboxHome(); got != "/env/home" {
		t.Errorf("sandboxHome() = %q, want the Env home", got)
	}
	other := "USERPROFILE"
	if runtime.GOOS == "windows" {
		other = "HOME"
	}
	if got := (&SubprocessTransport{options: &Options{Env: map[string]string{other: "/env/home"}}}).sandboxHome(); got != ownHome {
		t.Errorf("sandboxHome() with only %s = %q, want %q", other, got, ownHome)
	}
}

func TestAllowReadOutsideDenied_NoHomeFolder(t *testing.T) {
	// Without a home folder "~" is not expanded, so the entry counts as
	// relative and is dropped.
	got := allowReadOutsideDenied([]any{"~/p/a"}, []any{"~/p"}, "")
	if len(got) != 0 {
		t.Errorf("allowRead = %#v, want an empty list", got)
	}
}

// jsonString returns s as a JSON string literal.
func jsonString(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
