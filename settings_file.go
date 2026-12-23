package claude

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// When the SDK merges Options.Sandbox or Options.WorkflowSizeGuideline into
// a settings file, it sends the result to Claude Code as inline JSON, so
// Claude Code no longer knows the file: it resolves the file's relative
// paths from a temporary folder, and protects the file only when it is
// given its path. makeSettingsPathsAbsolute and protectSettingsFile do
// both for it. Port of Python SDK v0.2.204.

// resolvedSettingsFile returns path made absolute, with links followed
// where it can be.
func resolvedSettingsFile(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}

// settingsPathExpanded matches a path Claude Code expands itself: a leading
// "~", and on Windows also a variable like %APPDATA%.
var settingsPathExpanded = func() *regexp.Regexp {
	if runtime.GOOS == "windows" {
		return regexp.MustCompile(`^(~($|[\\/])|%\w+%)`)
	}
	return regexp.MustCompile(`^~($|/)`)
}()

// settingsPathAnchored reports whether p starts from a root, as Python's
// PurePath.anchor sees it: "/" or, on Windows, a drive or "\".
func settingsPathAnchored(p string) bool {
	if runtime.GOOS == "windows" {
		return filepath.VolumeName(p) != "" || strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "/")
	}
	return strings.HasPrefix(p, "/")
}

var (
	ruleLeadingSlashes = regexp.MustCompile(`^/+`)
	rulePatternEscaped = regexp.MustCompile(`[\\*]`)
	ruleToolEscaped    = regexp.MustCompile(`[\\()]`)
	ruleFromFileFolder = regexp.MustCompile(`^(Read|Edit)\(/`)
)

// settingsRulePath spells an absolute path as permission rules do:
// //home/a, or C:/a on Windows, escaped once for the gitignore-style
// pattern and then for the Tool(...) around it.
func settingsRulePath(path string) string {
	pattern := ruleLeadingSlashes.ReplaceAllString(filepath.ToSlash(path), "//")
	pattern = rulePatternEscaped.ReplaceAllString(pattern, `\$0`)
	pattern = strings.ReplaceAll(pattern, "[", "[[]")
	return ruleToolEscaped.ReplaceAllString(pattern, `\$0`)
}

// listAt returns the list under these nested keys, or nil.
func listAt(node any, keys ...string) []any {
	for _, key := range keys {
		m, _ := node.(map[string]any)
		node = m[key]
	}
	list, _ := node.([]any)
	return list
}

// setListAt replaces the list under these nested keys, which listAt found.
func setListAt(node any, list []any, keys ...string) {
	for _, key := range keys[:len(keys)-1] {
		node = node.(map[string]any)[key]
	}
	node.(map[string]any)[keys[len(keys)-1]] = list
}

// makeSettingsPathsAbsolute rewrites, in place, the paths in settings, read
// from a file in folder, that are relative to that folder: the
// sandbox.filesystem allowRead, allowWrite, denyRead and denyWrite paths
// and sandbox.credentials.files paths that are neither absolute nor start
// with "~" (or, on Windows, a variable like %APPDATA%), and the
// permissions allow, ask and deny rules Read(/path) and Edit(/path), where
// /path starts from the file's folder and //path is absolute. When
// dropAllows is set, because the sandbox option closes paths to reading,
// such entries in the allow lists are dropped instead: made absolute, an
// allowed path could reach a denied one, and through a link no check would
// see it. Port of Python SDK v0.2.204.
func makeSettingsPathsAbsolute(settings map[string]any, folder string, dropAllows bool) {
	absolutePath := func(entry any) any {
		path, ok := entry.(string)
		if !ok {
			return entry
		}
		stripped := strings.TrimSpace(path)
		if settingsPathAnchored(stripped) || settingsPathExpanded.MatchString(stripped) {
			return entry
		}
		return folder + string(filepath.Separator) + stripped
	}
	absoluteRule := func(entry any) any {
		rule, ok := entry.(string)
		if !ok {
			return entry
		}
		if loc := ruleFromFileFolder.FindStringIndex(rule); loc == nil || strings.HasPrefix(rule[loc[1]:], "/") {
			return entry
		}
		return strings.Replace(rule, "(", "("+settingsRulePath(folder), 1)
	}

	for _, field := range []struct {
		keys     []string
		absolute func(any) any
	}{
		{[]string{"sandbox", "filesystem", "allowRead"}, absolutePath},
		{[]string{"sandbox", "filesystem", "allowWrite"}, absolutePath},
		{[]string{"sandbox", "filesystem", "denyRead"}, absolutePath},
		{[]string{"sandbox", "filesystem", "denyWrite"}, absolutePath},
		{[]string{"permissions", "allow"}, absoluteRule},
		{[]string{"permissions", "ask"}, absoluteRule},
		{[]string{"permissions", "deny"}, absoluteRule},
	} {
		entries := listAt(settings, field.keys...)
		if entries == nil {
			continue
		}
		isAllow := strings.HasPrefix(field.keys[len(field.keys)-1], "allow")
		out := make([]any, 0, len(entries))
		for _, entry := range entries {
			s, isString := entry.(string)
			changed := field.absolute(entry)
			if !isString || changed.(string) == s {
				out = append(out, entry)
			} else if !(dropAllows && isAllow) {
				out = append(out, changed)
			}
		}
		setListAt(settings, out, field.keys...)
	}
	for _, entry := range listAt(settings, "sandbox", "credentials", "files") {
		if m, ok := entry.(map[string]any); ok {
			if path, ok := m["path"]; ok {
				m["path"] = absolutePath(path)
			}
		}
	}
}

// appendSetting adds entry to the list at the dotted keyPath of settings,
// creating what is missing or null. It adds nothing if a value on the path
// has another type: Claude Code reports that.
func appendSetting(settings map[string]any, keyPath, entry string) {
	keys := strings.Split(keyPath, ".")
	node := settings
	for _, key := range keys[:len(keys)-1] {
		if node[key] == nil {
			node[key] = map[string]any{}
		}
		next, ok := node[key].(map[string]any)
		if !ok {
			return
		}
		node = next
	}
	last := keys[len(keys)-1]
	if node[last] == nil {
		node[last] = []any{}
	}
	list, ok := node[last].([]any)
	if !ok {
		return
	}
	node[last] = append(list, entry)
}

// protectSettingsFile keeps sandboxed commands from writing file, the
// settings file settings were read from, by adding it to
// sandbox.filesystem.denyWrite, and requires approval to edit it with an
// Edit ask rule, unless the session starts in bypassPermissions mode, where
// an ask rule would still apply. Port of Python SDK v0.2.204.
func protectSettingsFile(settings map[string]any, file string, opts *Options) {
	appendSetting(settings, "sandbox.filesystem.denyWrite", file)
	if !startsInBypassMode(settings, opts) {
		appendSetting(settings, "permissions.ask", "Edit("+settingsRulePath(file)+")")
	}
}

// startsInBypassMode reports whether the options or settings start the
// session in bypassPermissions mode.
func startsInBypassMode(settings map[string]any, opts *Options) bool {
	if _, ok := opts.ExtraArgs["dangerously-skip-permissions"]; ok {
		return true
	}
	mode := opts.ExtraArgs["permission-mode"]
	if mode == "" {
		mode = string(opts.PermissionMode)
	}
	if mode == "" {
		permissions, _ := settings["permissions"].(map[string]any)
		mode, _ = permissions["defaultMode"].(string)
	}
	return mode == string(PermissionModeBypassPermissions)
}

// sandboxOptionDeniesReads reports whether sandbox closes any path to
// reading (see sandboxDeniedReadPaths).
func sandboxOptionDeniesReads(sandbox *SandboxSettings) (bool, error) {
	if sandbox == nil || sandbox.Filesystem == nil {
		return false, nil
	}
	data, err := json.Marshal(sandbox.Filesystem)
	if err != nil {
		return false, err
	}
	var fs map[string]any
	if err := json.Unmarshal(data, &fs); err != nil {
		return false, err
	}
	fs, _ = withoutNulls(fs).(map[string]any)
	return len(sandboxDeniedReadPaths(fs)) > 0, nil
}
