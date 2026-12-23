package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// activeChildren tracks all live CLI subprocess Commands so they can be
// terminated when the parent Go process exits unexpectedly.
// This mirrors Python SDK v0.1.74 PR #916 / TypeScript SDK parent-exit cleanup.
var (
	activeChildrenMu sync.Mutex
	activeChildren   []*exec.Cmd
)

func registerChild(cmd *exec.Cmd) {
	activeChildrenMu.Lock()
	activeChildren = append(activeChildren, cmd)
	activeChildrenMu.Unlock()
}

func unregisterChild(cmd *exec.Cmd) {
	activeChildrenMu.Lock()
	for i, c := range activeChildren {
		if c == cmd {
			activeChildren = append(activeChildren[:i], activeChildren[i+1:]...)
			break
		}
	}
	activeChildrenMu.Unlock()
}

// activeChildrenContains reports whether cmd is currently registered in
// activeChildren. Test-only accessor for exercising the registry directly
// (activeChildren itself is package-private and unexported).
func activeChildrenContains(cmd *exec.Cmd) bool {
	activeChildrenMu.Lock()
	defer activeChildrenMu.Unlock()
	for _, c := range activeChildren {
		if c == cmd {
			return true
		}
	}
	return false
}

func killActiveChildren() {
	activeChildrenMu.Lock()
	cmds := make([]*exec.Cmd, len(activeChildren))
	copy(cmds, activeChildren)
	activeChildren = activeChildren[:0]
	activeChildrenMu.Unlock()
	for _, cmd := range cmds {
		if cmd.Process != nil {
			if runtime.GOOS == "windows" {
				_ = cmd.Process.Kill()
			} else {
				_ = cmd.Process.Signal(os.Interrupt)
			}
		}
	}
}

func init() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-c
		killActiveChildren()
		// Re-raise the signal with the default handler so the process exits
		// with the correct status code.
		signal.Reset(os.Interrupt, syscall.SIGTERM)
		proc, _ := os.FindProcess(os.Getpid())
		if proc != nil {
			_ = proc.Signal(syscall.SIGTERM)
		}
	}()
}

const (
	defaultMaxBufferSize     = 1024 * 1024 // 1MB
	minimumClaudeCodeVersion = "2.1.90"
	sdkVersion               = "4.24.0"

	// stderrMaxBytes caps the rolling stderr buffer at ~8 KB.
	stderrMaxBytes = 8 * 1024
)

// stderrBuffer is a fixed-capacity rolling buffer that retains the tail of
// stderr output up to stderrMaxBytes bytes.
type stderrBuffer struct {
	mu    sync.Mutex
	lines []string
	size  int
}

func (b *stderrBuffer) add(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = append(b.lines, line)
	b.size += len(line) + 1 // +1 for the newline separator
	// Evict oldest lines until we are within the cap.
	for b.size > stderrMaxBytes && len(b.lines) > 0 {
		b.size -= len(b.lines[0]) + 1
		b.lines = b.lines[1:]
	}
}

func (b *stderrBuffer) tail() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Join(b.lines, "\n")
}

// SubprocessTransport implements Transport using the Claude Code CLI subprocess.
type SubprocessTransport struct {
	options *Options
	cliPath string
	cwd     string

	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stdout      io.ReadCloser
	stderr      io.ReadCloser
	stderrBuf   stderrBuffer
	ready       bool
	maxBufSize  int
	mu          sync.Mutex
	stdinClosed bool
	// versionChecked is set once the CLI's version has been checked (or the
	// check is turned off by CLAUDE_AGENT_SDK_SKIP_VERSION_CHECK). Only the
	// ReadMessages goroutine reads or writes it after Connect.
	versionChecked bool
	// loadedSettings is the --settings value Connect loaded, so the command
	// it spawns uses exactly what it validated.
	loadedSettings *string
	cleanupMu      sync.Mutex
	cleanupFuncs   []func()
}

// NewSubprocessTransport creates a new subprocess transport.
func NewSubprocessTransport(opts *Options) (*SubprocessTransport, error) {
	if opts == nil {
		opts = &Options{}
	}

	if err := validatePermissionMode(opts.PermissionMode); err != nil {
		return nil, err
	}

	if err := validateSkills(opts.Skills); err != nil {
		return nil, err
	}

	t := &SubprocessTransport{
		options:    opts,
		cwd:        opts.Cwd,
		maxBufSize: defaultMaxBufferSize,
	}

	if opts.MaxBufferSize != nil {
		t.maxBufSize = *opts.MaxBufferSize
	}

	if opts.CLIPath != "" {
		t.cliPath = opts.CLIPath
	} else {
		path, err := findCLI()
		if err != nil {
			return nil, err
		}
		t.cliPath = path
	}

	return t, nil
}

// Connect starts the CLI subprocess.
func (t *SubprocessTransport) Connect(ctx context.Context) error {
	if t.cmd != nil {
		return nil
	}

	// Security: refuse to spawn a .bat/.cmd CLI on Windows, and reject
	// cmd.exe metacharacters in Resume/SessionID. Both checks must run
	// before any process is spawned with the resolved CLI path. See
	// rejectWindowsBatchCLIForGOOS / rejectWindowsCmdMetacharactersForGOOS
	// for the CVE-2024-27980 ("BatBadBut") background; neither check does
	// anything off Windows.
	if err := rejectWindowsBatchCLIForGOOS(runtime.GOOS, t.cliPath); err != nil {
		return err
	}
	if err := rejectWindowsCmdMetacharactersForGOOS(runtime.GOOS, "Resume", t.options.Resume); err != nil {
		return err
	}
	if err := rejectWindowsCmdMetacharactersForGOOS(runtime.GOOS, "SessionID", t.options.SessionID); err != nil {
		return err
	}

	// The CLI's version is checked from its first system/init message (see
	// ReadMessages), so cliPath is only ever executed by the spawn below.
	t.versionChecked = os.Getenv("CLAUDE_AGENT_SDK_SKIP_VERSION_CHECK") != ""

	settings, settingsErr := t.settingsValue()
	if settingsErr != nil {
		return settingsErr
	}
	t.loadedSettings = &settings

	args := t.buildCommand()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)

	cmd.Env = t.buildEnv()
	if t.cwd != "" {
		cmd.Dir = t.cwd
	}

	var err error
	t.stdin, err = cmd.StdinPipe()
	if err != nil {
		return &ConnectionError{SDKError: SDKError{Message: fmt.Sprintf("Failed to create stdin pipe: %v", err)}}
	}

	t.stdout, err = cmd.StdoutPipe()
	if err != nil {
		return &ConnectionError{SDKError: SDKError{Message: fmt.Sprintf("Failed to create stdout pipe: %v", err)}}
	}

	// Always pipe stderr so we can capture it for error reporting.
	// The handleStderr goroutine also forwards lines to opts.Stderr callback when set.
	t.stderr, err = cmd.StderrPipe()
	if err != nil {
		return &ConnectionError{SDKError: SDKError{Message: fmt.Sprintf("Failed to create stderr pipe: %v", err)}}
	}

	setPlatformProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		if t.cwd != "" {
			if _, statErr := os.Stat(t.cwd); os.IsNotExist(statErr) {
				return &ConnectionError{SDKError: SDKError{Message: fmt.Sprintf("Working directory does not exist: %s", t.cwd)}}
			}
		}
		// If the binary exists on disk but cannot execute, it is likely a
		// libc mismatch (e.g. musl binary on a glibc host) or wrong architecture.
		// Provide a diagnostic that points to Options.CLIPath. Port of TS SDK v0.3.178.
		if _, statErr := os.Stat(t.cliPath); statErr == nil {
			return &NotFoundError{
				ConnectionError: ConnectionError{SDKError: SDKError{Message: fmt.Sprintf(
					"Failed to execute Claude Code at %s: %v\n"+
						"This may be caused by a libc mismatch (e.g. a musl-compiled binary "+
						"running on a glibc host, or vice versa) or an incompatible architecture.\n"+
						"Install a compatible binary or set Options.CLIPath to point to an alternative.",
					t.cliPath, err)}},
				CLIPath: t.cliPath,
			}
		}
		return &NotFoundError{
			ConnectionError: ConnectionError{SDKError: SDKError{Message: "Claude Code not found"}},
			CLIPath:         t.cliPath,
		}
	}

	t.cmd = cmd
	registerChild(cmd)
	t.ready = true

	// Handle stderr in background
	if t.stderr != nil {
		go t.handleStderr()
	}

	return nil
}

// Write sends raw data to stdin.
func (t *SubprocessTransport) Write(data string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.ready || t.stdin == nil || t.stdinClosed {
		return &ConnectionError{SDKError: SDKError{Message: "Transport is not ready for writing"}}
	}

	if t.cmd != nil && t.cmd.ProcessState != nil {
		return &ConnectionError{SDKError: SDKError{Message: fmt.Sprintf("Cannot write to terminated process (exit code: %d)", t.cmd.ProcessState.ExitCode())}}
	}

	_, err := io.WriteString(t.stdin, data)
	if err != nil {
		t.ready = false
		return &ConnectionError{SDKError: SDKError{Message: fmt.Sprintf("Failed to write to process stdin: %v", err)}}
	}
	return nil
}

// ReadMessages returns a channel that receives parsed JSON messages from stdout.
func (t *SubprocessTransport) ReadMessages(ctx context.Context) <-chan map[string]any {
	ch := make(chan map[string]any, 100)

	go func() {
		defer close(ch)

		// Capture cmd now so unregistration is unaffected by Close() concurrently
		// nilling out t.cmd. Whatever path exits this goroutine — natural scanner
		// EOF, scanner.Err(), or the early return via ctx.Done() inside the scan
		// loop below — must unregister the child from activeChildren and run the
		// transport's registered cleanup funcs exactly once. Previously that
		// cleanup only ran after the scan loop ended naturally, so cancelling ctx
		// while the loop was still running leaked the *exec.Cmd entry in
		// activeChildren and skipped t.runCleanup() entirely. unregisterChild and
		// runCleanup are both safe to call more than once (e.g. if this defer
		// races with a concurrent Close()), so it is safe to run them here
		// unconditionally even on the normal-exit path where cmd.Wait() below
		// also completes first.
		cmd := t.cmd
		defer func() {
			if cmd != nil {
				unregisterChild(cmd)
			}
			t.runCleanup()
		}()

		if t.stdout == nil {
			return
		}

		scanner := bufio.NewScanner(t.stdout)
		scanner.Buffer(make([]byte, 0, t.maxBufSize), t.maxBufSize)

		jsonBuffer := ""

		for scanner.Scan() {
			select {
			case <-ctx.Done():
				return
			default:
			}

			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}

			// Skip non-JSON lines when not accumulating a partial object
			if jsonBuffer == "" && len(line) > 0 && line[0] != '{' {
				continue
			}

			jsonBuffer += line

			if len(jsonBuffer) > t.maxBufSize {
				jsonBuffer = ""
				continue
			}

			var data map[string]any
			if err := json.Unmarshal([]byte(jsonBuffer), &data); err != nil {
				// Partial JSON, keep accumulating
				continue
			}

			jsonBuffer = ""

			t.checkClaudeVersion(data)

			select {
			case ch <- data:
			case <-ctx.Done():
				return
			}
		}

		if err := scanner.Err(); err != nil {
			select {
			case ch <- map[string]any{
				"type":  "error",
				"error": fmt.Sprintf("Failed to read CLI output: %v", err),
			}:
			case <-ctx.Done():
				return
			}
		}

		// Wait for process to finish and check exit code
		if cmd != nil {
			if err := cmd.Wait(); err != nil {
				if exitErr, ok := err.(*exec.ExitError); ok {
					code := exitErr.ExitCode()
					stderrTail := t.stderrBuf.tail()
					procErr := &ProcessError{
						SDKError: SDKError{Message: "Command failed" + mcpAwaitInitializeExitHint(t.options, stderrTail) + settingsDeliveryExitHint(t.options, stderrTail)},
						ExitCode: &code,
						Stderr:   stderrTail,
					}
					select {
					case ch <- map[string]any{
						"type":  "error",
						"error": procErr.Error(),
						// exit_code rides along as a plain int (this map is
						// constructed directly, never JSON-decoded) so query's
						// read loop can build a *ProcessError/*ResultError
						// with a real ExitCode instead of re-parsing it out
						// of the message string.
						"exit_code": code,
					}:
					case <-ctx.Done():
					}
				}
			}
		}
	}()

	return ch
}

// Close terminates the subprocess and cleans up resources.
func (t *SubprocessTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.ready = false

	if t.stdin != nil && !t.stdinClosed {
		_ = t.stdin.Close()
		t.stdinClosed = true
	}

	if t.cmd != nil && t.cmd.Process != nil {
		cmd := t.cmd
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		// Wait for process to exit naturally after stdin close
		select {
		case <-done:
			// Process exited cleanly — no signal needed
		case <-time.After(5 * time.Second):
			// Grace period expired — escalate to SIGINT
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
		}
		unregisterChild(cmd)
	}

	t.cmd = nil
	t.stdout = nil
	t.stdin = nil
	t.stderr = nil

	t.runCleanup()

	return nil
}

// runCleanup executes and clears all registered cleanup functions.
// Must be called without holding t.mu (cleanup functions may need to acquire it).
// Safe to call more than once (e.g. when both the ReadMessages goroutine's exit
// path and a concurrent Close() call race to clean up the same transport): the
// cleanupMu-guarded swap ensures only the first caller sees a non-empty fns
// slice, so a second call is a harmless no-op.
func (t *SubprocessTransport) runCleanup() {
	t.cleanupMu.Lock()
	fns := t.cleanupFuncs
	t.cleanupFuncs = nil
	t.cleanupMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// IsReady returns whether the transport is ready.
func (t *SubprocessTransport) IsReady() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ready
}

// EndInput closes stdin to signal end of input.
func (t *SubprocessTransport) EndInput() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.stdin != nil && !t.stdinClosed {
		err := t.stdin.Close()
		t.stdinClosed = true
		return err
	}
	return nil
}

// applySkillsDefaults computes the effective AllowedTools and SettingSources
// when Options.Skills is set. When Skills is "all", it injects the bare Skill
// tool; when it is a []string, it injects Skill(name) for each entry. In either
// case SettingSources defaults to [user, project] if unset so the CLI
// discovers installed skills without the caller having to wire both options
// manually. Returns copies — the original options are not mutated.
func applySkillsDefaults(opts *Options) ([]string, []SettingSource) {
	allowed := append([]string(nil), opts.AllowedTools...)
	settingSources := opts.SettingSources

	if opts.Skills == nil {
		return allowed, settingSources
	}

	injected := false
	switch s := opts.Skills.(type) {
	case string:
		if s == "all" {
			if !stringSliceContains(allowed, "Skill") {
				allowed = append(allowed, "Skill")
			}
			injected = true
		}
	case []string:
		for _, name := range s {
			pattern := "Skill(" + name + ")"
			if !stringSliceContains(allowed, pattern) {
				allowed = append(allowed, pattern)
			}
		}
		injected = len(s) > 0
	}

	if injected && settingSources == nil {
		settingSources = []SettingSource{SettingSourceUser, SettingSourceProject}
	}

	return allowed, settingSources
}

func stringSliceContains(s []string, target string) bool {
	for _, v := range s {
		if v == target {
			return true
		}
	}
	return false
}

func (t *SubprocessTransport) handleStderr() {
	if t.stderr == nil {
		return
	}
	scanner := bufio.NewScanner(t.stderr)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		// Always capture into the rolling buffer for error reporting.
		t.stderrBuf.add(line)
		// Forward to the caller's callback if provided.
		if t.options.Stderr != nil {
			t.callStderr(line)
		}
	}
}

func (t *SubprocessTransport) callStderr(line string) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "Warning: StderrCallback panicked: %v\n", r)
		}
	}()
	t.options.Stderr(line)
}

// flagWithValue returns flag and value as one "--flag=value" argument. For
// an option the CLI declares with a value, everything after the first "="
// is that value, even when it is empty, begins with dashes or looks like
// another option (e.g. resume: "--version"). buildCommand uses it for every
// option the TypeScript and Python SDKs send this way. Port of Python SDK
// v0.2.190.
func flagWithValue(flag, value string) string {
	return "--" + flag + "=" + value
}

// appendFlagValue appends a "--flag value" pair to cmd, binding dash-leading
// values with equals-form argv ("--flag=value") so the CLI's arg parser
// cannot mistake the value for a flag of its own. It is for options that
// stay two arguments where possible: ExtraArgs (which may name a flag
// declared without a value, for which the CLI rejects "--flag=value"),
// --mcp-config and --managed-settings (as the TypeScript SDK sends them),
// and the options only the Go SDK sends.
func appendFlagValue(cmd []string, flag, value string) []string {
	if strings.HasPrefix(value, "-") {
		return append(cmd, "--"+flag+"="+value)
	}
	return append(cmd, "--"+flag, value)
}

// buildCommand returns the CLI command line. Option values go out as one
// "--flag=value" argument (see flagWithValue), except the fixed stream-json
// values and where a comment below says why not.
func (t *SubprocessTransport) buildCommand() []string {
	cmd := []string{t.cliPath, "--output-format", "stream-json", "--verbose"}

	opts := t.options

	// System prompt
	if opts.SystemPromptFile != "" {
		cmd = append(cmd, flagWithValue("system-prompt-file", opts.SystemPromptFile))
	} else if opts.SystemPrompt == nil {
		cmd = append(cmd, flagWithValue("system-prompt", ""))
	} else {
		switch sp := opts.SystemPrompt.(type) {
		case StringPrompt:
			cmd = append(cmd, flagWithValue("system-prompt", string(sp)))
		case CustomPrompt:
			cmd = append(cmd, flagWithValue("system-prompt", sp.Prompt))
		case PresetPrompt:
			if sp.Append != "" {
				cmd = append(cmd, flagWithValue("append-system-prompt", sp.Append))
			}
		case ContentBlocksPrompt:
			data, err := json.Marshal([]map[string]any(sp))
			if err == nil {
				tmpFile, err := os.CreateTemp("", "claude-system-prompt-*.json")
				if err == nil {
					_, writeErr := tmpFile.Write(data)
					closeErr := tmpFile.Close()
					if writeErr == nil && closeErr == nil {
						tmpPath := tmpFile.Name()
						cmd = append(cmd, flagWithValue("system-prompt-file", tmpPath))
						t.cleanupFuncs = append(t.cleanupFuncs, func() {
							_ = os.Remove(tmpPath)
						})
					} else {
						_ = os.Remove(tmpFile.Name())
					}
				}
			}
		}
	}

	// Tools
	if opts.Tools != nil {
		switch tools := opts.Tools.(type) {
		case []string:
			toolList := append([]string(nil), tools...)
			// When skills are active and an explicit tool list is given, inject
			// "Skill" so the model can invoke skills. Without this, Skill is
			// authorised via AllowedTools but never loadable.
			if opts.Skills != nil && len(toolList) > 0 {
				hasSkill := false
				for _, t := range toolList {
					if t == "Skill" {
						hasSkill = true
						break
					}
				}
				if !hasSkill {
					toolList = append(toolList, "Skill")
				}
			}
			if len(toolList) == 0 {
				cmd = append(cmd, flagWithValue("tools", ""))
			} else {
				cmd = append(cmd, flagWithValue("tools", strings.Join(toolList, ",")))
			}
		case *ToolsPreset:
			cmd = append(cmd, flagWithValue("tools", "default"))
		}
	}

	effectiveAllowedTools, effectiveSettingSources := applySkillsDefaults(opts)
	if len(effectiveAllowedTools) > 0 {
		cmd = append(cmd, flagWithValue("allowedTools", strings.Join(effectiveAllowedTools, ",")))
	}

	if opts.MaxTurns != nil {
		cmd = append(cmd, flagWithValue("max-turns", strconv.Itoa(*opts.MaxTurns)))
	}

	if opts.MaxBudgetUSD != nil {
		cmd = append(cmd, flagWithValue("max-budget-usd", strconv.FormatFloat(*opts.MaxBudgetUSD, 'f', -1, 64)))
	}

	if opts.TaskBudget != nil {
		cmd = append(cmd, flagWithValue("task-budget", strconv.Itoa(*opts.TaskBudget)))
	}

	if len(opts.DisallowedTools) > 0 {
		cmd = append(cmd, flagWithValue("disallowedTools", strings.Join(normaliseDisallowedTools(opts.DisallowedTools), ",")))
	}

	if opts.Model != "" {
		cmd = append(cmd, flagWithValue("model", opts.Model))
	}

	if opts.FallbackModel != "" {
		cmd = append(cmd, flagWithValue("fallback-model", opts.FallbackModel))
	}

	if len(opts.Betas) > 0 {
		betas := make([]string, len(opts.Betas))
		for i, b := range opts.Betas {
			betas[i] = string(b)
		}
		cmd = append(cmd, flagWithValue("betas", strings.Join(betas, ",")))
	}

	if opts.PermissionPromptToolName != "" {
		cmd = append(cmd, flagWithValue("permission-prompt-tool", opts.PermissionPromptToolName))
	}

	if opts.PermissionPrompts != "" {
		cmd = append(cmd, flagWithValue("permission-prompts", opts.PermissionPrompts))
	}

	if opts.PermissionMode != "" {
		cmd = append(cmd, flagWithValue("permission-mode", string(opts.PermissionMode)))
	}

	// With a SessionStore, the store decides what to continue: a session it
	// has was already rewritten to --resume before the spawn. Otherwise
	// start fresh, as materializeResumeSession documents, rather than let
	// the CLI continue a local transcript the store never saw. Port of
	// Python SDK v0.2.191.
	if opts.ContinueConversation && opts.SessionStore == nil {
		cmd = append(cmd, "--continue")
	}

	if opts.Resume != "" {
		cmd = append(cmd, flagWithValue("resume", opts.Resume))
	}

	if opts.ResumeSessionAt != "" {
		cmd = append(cmd, flagWithValue("resume-session-at", opts.ResumeSessionAt))
	}

	if opts.ResumeDropsTurn != "" {
		cmd = append(cmd, flagWithValue("resume-drops-turn", opts.ResumeDropsTurn))
	}

	if opts.SessionID != "" {
		cmd = append(cmd, flagWithValue("session-id", opts.SessionID))
	}

	if opts.Title != "" {
		cmd = appendFlagValue(cmd, "title", opts.Title)
	}

	// Settings and sandbox
	settingsValue := t.buildSettingsValue()
	settingsOnStdin := t.settingsViaInit(settingsValue)
	if settingsValue != "" && !settingsOnStdin {
		// Two arguments: Claude Code 2.0.69 and earlier ignore
		// "--settings=<value>". A value starting with "-" can only be a file
		// path (JSON starts with "{"), so "./" keeps the same file and stops
		// the CLI reading it as an option. Port of Python SDK v0.2.190.
		if strings.HasPrefix(settingsValue, "-") {
			settingsValue = "./" + settingsValue
		}
		cmd = append(cmd, "--settings", settingsValue)
	}

	managedSettings := opts.ManagedSettings
	if opts.FastMode {
		ms := make(map[string]any)
		if managedSettings != "" {
			_ = json.Unmarshal([]byte(managedSettings), &ms)
		}
		ms["isFast"] = true
		if data, err := json.Marshal(ms); err == nil {
			managedSettings = string(data)
		}
	}
	if managedSettings != "" {
		cmd = appendFlagValue(cmd, "managed-settings", managedSettings)
	}

	for _, dir := range opts.AddDirs {
		cmd = append(cmd, flagWithValue("add-dir", dir))
	}

	// MCP servers
	if opts.McpServers != nil {
		switch servers := opts.McpServers.(type) {
		case map[string]McpServerConfig:
			// With McpServersDelivery "initialize", the servers Claude Code
			// runs or connects to go in the initialize control request
			// instead (see query.go's initialize()); SDK servers stay here.
			if serversForCLI, _ := splitMcpServersForDelivery(opts); len(serversForCLI) > 0 {
				mcpConfig := map[string]any{"mcpServers": serversForCLI}
				data, _ := json.Marshal(mcpConfig)
				cmd = appendFlagValue(cmd, "mcp-config", string(data))
			}
		case string:
			if servers != "" {
				cmd = appendFlagValue(cmd, "mcp-config", servers)
			}
		}
	}

	if opts.IncludePartialMessages {
		cmd = append(cmd, "--include-partial-messages")
	}

	if opts.IncludeHookEvents {
		cmd = append(cmd, "--include-hook-events")
	}

	if opts.AgentProgressSummaries {
		cmd = append(cmd, "--agent-progress-summaries")
	}

	if opts.StrictMcpConfig {
		cmd = append(cmd, "--strict-mcp-config")
	}

	if opts.ForwardSubagentText {
		cmd = append(cmd, "--forward-subagent-text")
	}

	if opts.ForkSession {
		cmd = append(cmd, "--fork-session")
	}

	if opts.SessionStore != nil {
		cmd = append(cmd, "--session-mirror")
	}

	// Setting sources
	if effectiveSettingSources != nil {
		sources := make([]string, len(effectiveSettingSources))
		for i, s := range effectiveSettingSources {
			sources[i] = string(s)
		}
		cmd = append(cmd, flagWithValue("setting-sources", strings.Join(sources, ",")))
	}

	// Plugins. With PluginDelivery "initialize", the list is sent over
	// stdin in the initialize control request instead (see query.go's
	// initialize()), and the CLI is started with --await-initialize so the
	// command line does not depend on the plugin count.
	// McpServersDelivery "initialize" likewise needs --await-initialize.
	_, mcpViaInit := splitMcpServersForDelivery(opts)
	pluginsViaInit := opts.PluginDelivery == "initialize" && len(opts.Plugins) > 0
	if pluginsViaInit || len(mcpViaInit) > 0 || settingsOnStdin {
		cmd = append(cmd, "--await-initialize")
	}
	// SettingsDelivery "initialize": the settings go in the initialize
	// request (see query.go's initialize()) instead of --settings. Port of
	// TypeScript SDK v0.3.346.
	if settingsOnStdin {
		cmd = append(cmd, flagWithValue("initialize-fields", "settings"))
	}
	if !pluginsViaInit {
		for _, plugin := range opts.Plugins {
			if plugin.Type == "local" {
				cmd = append(cmd, flagWithValue("plugin-dir", plugin.Path))
				if plugin.SkipMcpDiscovery {
					cmd = appendFlagValue(cmd, "plugin-skip-mcp-discovery", plugin.Path)
				}
			}
		}
	}

	if opts.Debug {
		cmd = append(cmd, "--debug")
		if opts.DebugFile != "" {
			cmd = append(cmd, flagWithValue("debug-file", opts.DebugFile))
		}
	}

	// Extra args
	for flag, value := range opts.ExtraArgs {
		if flag == "settings" && t.mergesSettings() {
			// settingsValue merged it; a second --settings flag would
			// replace the merged value. Port of Python SDK v0.2.191.
			continue
		}
		if value == "" {
			cmd = append(cmd, "--"+flag)
		} else {
			cmd = appendFlagValue(cmd, flag, value)
		}
	}

	// Thinking config
	var thinkingDisplay ThinkingDisplay
	if opts.Thinking != nil {
		switch tc := opts.Thinking.(type) {
		case ThinkingConfigAdaptive:
			cmd = append(cmd, flagWithValue("thinking", "adaptive"))
			thinkingDisplay = tc.Display
		case ThinkingConfigDisabled:
			cmd = append(cmd, flagWithValue("thinking", "disabled"))
		case ThinkingConfigEnabled:
			cmd = append(cmd, flagWithValue("max-thinking-tokens", strconv.Itoa(tc.BudgetTokens)))
			thinkingDisplay = tc.Display
		}
	} else if opts.MaxThinkingTokens != nil {
		cmd = append(cmd, flagWithValue("max-thinking-tokens", strconv.Itoa(*opts.MaxThinkingTokens)))
	}
	if thinkingDisplay != "" {
		cmd = append(cmd, flagWithValue("thinking-display", string(thinkingDisplay)))
	}

	if opts.Effort != "" {
		cmd = append(cmd, flagWithValue("effort", string(opts.Effort)))
	}

	// Output format / JSON schema
	if opts.OutputFormat != nil {
		switch opts.OutputFormat["type"] {
		case "json_schema":
			if schema, ok := opts.OutputFormat["schema"]; ok {
				data, err := json.Marshal(schema)
				if err == nil {
					// Prefer writing to a temp file to avoid arg-length limits and log noise.
					tmpFile, tmpErr := os.CreateTemp("", "claude-json-schema-*.json")
					if tmpErr == nil {
						_, writeErr := tmpFile.Write(data)
						closeErr := tmpFile.Close()
						if writeErr == nil && closeErr == nil {
							tmpPath := tmpFile.Name()
							cmd = appendFlagValue(cmd, "json-schema-file", tmpPath)
							t.cleanupFuncs = append(t.cleanupFuncs, func() {
								_ = os.Remove(tmpPath)
							})
						} else {
							_ = os.Remove(tmpFile.Name())
							// Fall back to inline if temp file write/close failed.
							cmd = append(cmd, flagWithValue("json-schema", string(data)))
						}
					} else {
						// Fall back to inline if temp file creation failed.
						cmd = append(cmd, flagWithValue("json-schema", string(data)))
					}
				}
			}
		case "json_schema_file":
			if path, ok := opts.OutputFormat["path"]; ok {
				if pathStr, ok := path.(string); ok && pathStr != "" {
					cmd = appendFlagValue(cmd, "json-schema-file", pathStr)
				}
			}
		}
	}

	// Tool config
	if opts.ToolConfig != nil {
		data, err := json.Marshal(opts.ToolConfig)
		if err == nil && string(data) != "{}" && string(data) != "null" {
			cmd = appendFlagValue(cmd, "tool-config", string(data))
		}
	}

	// Always use streaming mode
	cmd = append(cmd, "--input-format", "stream-json")

	return cmd
}

// normaliseDisallowedTools expands server-level MCP disallow specs to
// the explicit wildcard form. "mcp__server" (one __ pair) becomes
// "mcp__server__*" so the CLI correctly denies all tools from the named
// server. Tool-level specs ("mcp__server__tool") and non-MCP names are
// passed through unchanged.
// Port of TypeScript SDK v0.3.178.
func normaliseDisallowedTools(tools []string) []string {
	out := make([]string, len(tools))
	for i, t := range tools {
		// A server-level spec starts with "mcp__" and has exactly one double-
		// underscore separator (mcp__servername). Tool-level specs have two
		// (mcp__servername__toolname) or already end in __*.
		if strings.HasPrefix(t, "mcp__") && strings.Count(t, "__") == 1 {
			out[i] = t + "__*"
		} else {
			out[i] = t
		}
	}
	return out
}

// clientAppEnv names the app or library that is using the SDK on API
// requests; Options.ClientApp sets it.
const clientAppEnv = "CLAUDE_AGENT_SDK_CLIENT_APP"

// derivedClientAppEnv is the app label the Python SDK derives from its
// installed distribution. It is never passed on to the CLI. Port of Python
// SDK v0.2.181.
const derivedClientAppEnv = "CLAUDE_AGENT_SDK_DERIVED_CLIENT_APP"

// sdkReadsSessionStateEnv asks Claude Code to send session_state_changed
// frames, marked sdk_host_only, for the SDK's own use.
const sdkReadsSessionStateEnv = "CLAUDE_CODE_SDK_READS_SESSION_STATE"

// envHasKey reports whether env, a list of KEY=value entries, has an entry
// for key, compared case-insensitively.
func envHasKey(env []string, key string) bool {
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}

// buildEnv returns the CLI subprocess environment.
func (t *SubprocessTransport) buildEnv() []string {
	// Merge environment using layered ordering:
	// 1. SDK defaults (overridable by system env or user env)
	env := []string{"CLAUDE_CODE_ENTRYPOINT=sdk-go"}

	inheritEnv := t.options.InheritEnv == nil || *t.options.InheritEnv
	if inheritEnv {
		// 2. System environment (filter CLAUDECODE to prevent interference with nested instances)
		for _, e := range os.Environ() {
			if !strings.HasPrefix(e, "CLAUDECODE=") {
				env = append(env, e)
			}
		}
	}
	// 3. User-provided env vars (override defaults and system env)
	for k, v := range t.options.Env {
		env = append(env, k+"="+v)
	}
	// Ask for the session_state_changed frames that waitForIdleState reads,
	// unless the caller chose a value (any case). Claude Code marks them
	// sdk_host_only and readMessages drops them;
	// CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS stays the caller's own opt-in to
	// seeing them. Port of Python SDK v0.2.193 and TypeScript SDK v0.3.347.
	if !envHasKey(env, sdkReadsSessionStateEnv) {
		env = append(env, sdkReadsSessionStateEnv+"=1")
	}
	// 4. SDK-controlled vars (never overridable)
	env = append(env, "CLAUDE_AGENT_SDK_VERSION="+sdkVersion)
	if t.options.EnableFileCheckpointing {
		env = append(env, "CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING=true")
	}
	if t.options.TraceParent != "" {
		env = append(env, "TRACEPARENT="+t.options.TraceParent)
	}
	if t.options.TraceState != "" {
		env = append(env, "TRACESTATE="+t.options.TraceState)
	}
	if t.cwd != "" {
		env = append(env, "PWD="+t.cwd)
	}
	if t.options.ClientApp != "" {
		env = append(env, clientAppEnv+"="+t.options.ClientApp)
	}

	// A derived app label from an outer SDK session names that session's
	// app, not this one; the Go SDK derives none itself.
	filtered := env[:0]
	for _, e := range env {
		if !strings.HasPrefix(e, derivedClientAppEnv+"=") {
			filtered = append(filtered, e)
		}
	}
	return filtered
}

// buildSettingsValue returns the --settings value, or "" when there is none
// or Options.Settings cannot be loaded (Connect reports that error before
// spawning; see settingsValue).
func (t *SubprocessTransport) buildSettingsValue() string {
	if t.loadedSettings != nil {
		return *t.loadedSettings
	}
	value, err := t.settingsValue()
	if err != nil {
		return ""
	}
	return value
}

// settingsValue builds the --settings value, merging Options.Sandbox and
// Options.WorkflowSizeGuideline into Options.Settings when either is set.
// Options.Settings is then parsed as inline JSON or read from the file it
// names, relative to Options.Cwd when that is set and with or without a
// UTF-8 BOM, as the CLI reads it. Settings that cannot be loaded are an
// error: launching without them would drop the caller's permission rules
// and hooks. Port of Python SDK v0.2.181.
//
// When the SDK merges, ExtraArgs["settings"] stands in for an unset
// Options.Settings, and buildCommand does not send it as a flag of its own:
// Claude Code reads only the last --settings flag, so a second one would
// replace the merged value. Port of Python SDK v0.2.191.
//
// Claude Code then gets a settings file's content, not its path, so the
// file's relative paths are made absolute from its folder (see
// makeSettingsPathsAbsolute) and the file is protected from sandboxed
// writes and unapproved edits (see protectSettingsFile). Port of Python SDK
// v0.2.204.
func (t *SubprocessTransport) settingsValue() (string, error) {
	settings := t.options.Settings
	hasSandbox := t.options.Sandbox != nil
	hasWorkflowSizeGuideline := t.options.WorkflowSizeGuideline != ""
	if settings == "" && t.mergesSettings() {
		settings = t.options.ExtraArgs["settings"]
	}
	hasSettings := settings != ""

	if !hasSettings && !hasSandbox && !hasWorkflowSizeGuideline {
		return "", nil
	}

	if hasSettings && !hasSandbox && !hasWorkflowSizeGuideline {
		return settings, nil
	}

	settingsObj := make(map[string]any)
	// settingsFile is the resolved path of the settings file, when
	// Options.Settings names one.
	var settingsFile string

	if hasSettings {
		data := []byte(strings.TrimSpace(settings))
		if !bytes.HasPrefix(data, []byte("{")) || !bytes.HasSuffix(data, []byte("}")) {
			// A file path.
			path := string(data)
			if t.cwd != "" && !filepath.IsAbs(path) {
				path = filepath.Join(t.cwd, path)
			}
			fileData, err := os.ReadFile(path)
			if err != nil {
				return "", &ConnectionError{SDKError: SDKError{
					Message: fmt.Sprintf("Failed to load settings: %v", err),
				}}
			}
			data = bytes.TrimPrefix(fileData, []byte("\xef\xbb\xbf"))
			settingsFile = resolvedSettingsFile(path)
		}
		if err := json.Unmarshal(data, &settingsObj); err != nil {
			return "", &ConnectionError{SDKError: SDKError{
				Message: fmt.Sprintf("Failed to load settings: %v", err),
			}}
		}
		if settingsObj == nil {
			// JSON null: nothing to merge into.
			settingsObj = make(map[string]any)
		}
		if settingsFile != "" {
			dropAllows, err := sandboxOptionDeniesReads(t.options.Sandbox)
			if err != nil {
				return "", &ConnectionError{SDKError: SDKError{
					Message: fmt.Sprintf("Failed to build settings: %v", err),
				}}
			}
			makeSettingsPathsAbsolute(settingsObj, filepath.Dir(settingsFile), dropAllows)
		}
	}

	if hasSandbox {
		merged, err := mergeSandboxSettings(settingsObj["sandbox"], t.options.Sandbox, t.sandboxHome())
		if err != nil {
			return "", &ConnectionError{SDKError: SDKError{
				Message: fmt.Sprintf("Failed to build settings: %v", err),
			}}
		}
		settingsObj["sandbox"] = merged
	}

	if hasWorkflowSizeGuideline {
		settingsObj["workflowSizeGuideline"] = t.options.WorkflowSizeGuideline
	}

	if settingsFile != "" {
		protectSettingsFile(settingsObj, settingsFile, t.options)
	}

	data, err := json.Marshal(settingsObj)
	if err != nil {
		return "", &ConnectionError{SDKError: SDKError{
			Message: fmt.Sprintf("Failed to build settings: %v", err),
		}}
	}
	return string(data), nil
}

// settingsViaInit reports whether value, the --settings value, is sent in
// the initialize request instead (SettingsDelivery "initialize"; see
// settingsViaInit in options.go).
func (t *SubprocessTransport) settingsViaInit(value string) bool {
	opts := t.options
	if opts == nil || opts.SettingsDelivery != SettingsDeliveryInitialize || hasSdkURLExtraArg(opts.ExtraArgs) {
		return false
	}
	return inlineSettingsObject(value) != nil
}

// mergesSettings reports whether the SDK builds the --settings value itself,
// merging Options.Sandbox or Options.WorkflowSizeGuideline into the settings.
func (t *SubprocessTransport) mergesSettings() bool {
	return t.options.Sandbox != nil || t.options.WorkflowSizeGuideline != ""
}

// sandboxCombinedLists are the lists in a sandbox block, by dotted path,
// that Options.Sandbox adds to instead of replacing: the settings' entries
// come first, then the option's, with repeated strings dropped. The option
// replaces every other list, since combining an allow-list,
// excludedCommands or an ignoreViolations entry would allow, exempt or hide
// more than the option chose. Port of Python SDK v0.2.191.
var sandboxCombinedLists = map[string]bool{
	"filesystem.ask":        true,
	"filesystem.deny":       true,
	"filesystem.denyRead":   true,
	"filesystem.denyWrite":  true,
	"network.deniedDomains": true,
	"network.ask":           true,
	"network.deny":          true,
	"network.askRead":       true,
	"network.askWrite":      true,
	"network.denyRead":      true,
	"network.denyWrite":     true,
	"credentials.files":     true,
	"credentials.envVars":   true,
}

// sandboxReplacedWhole are the objects in a sandbox block that
// Options.Sandbox replaces whole instead of merging key by key: each
// describes one ripgrep command or one certificate and key pair, so mixing
// halves from two places would pair one side's command or certificate with
// the other side's arguments or key. Port of Python SDK v0.2.191.
var sandboxReplacedWhole = map[string]bool{
	"ripgrep":              true,
	"network.tlsTerminate": true,
}

// sandboxNetworkBypasses are the network keys that let traffic skip the
// option's lists: the caller's own proxy, and git over SSH judged by
// repository.
var sandboxNetworkBypasses = []string{"httpProxyPort", "socksProxyPort", "trustGitOverSsh"}

// sandboxAllowGroups are keys of a sandbox block's sections that open the
// same thing: when the option sets any key of a group, the settings' values
// for every key of that group are dropped, so the settings can't re-open
// what the option leaves closed under the other spelling. Port of
// TypeScript SDK v0.3.353.
var sandboxAllowGroups = []struct {
	section string
	keys    []string
}{
	{"network", []string{"allow", "allowedDomains"}},
	{"filesystem", []string{"allow", "allowWrite"}},
}

// sandboxRenamedKeys translates the deprecated keys that Claude Code
// v2.1.353 renamed, where the option does not set the new key:
// filesystem.default, else default, to limits ("deny" to "all", "allow" to
// "network"), and network.appliesTo to network.covers. The old keys stay,
// for Claude Code v2.1.352. Port of TypeScript SDK v0.3.353.
func sandboxRenamedKeys(option map[string]any) {
	if _, ok := option["limits"]; !ok {
		filesDefault := option["default"]
		if fs, ok := option["filesystem"].(map[string]any); ok {
			if d, ok := fs["default"]; ok {
				filesDefault = d
			}
		}
		switch filesDefault {
		case string(SandboxDefaultDeny):
			option["limits"] = string(SandboxLimitsAll)
		case string(SandboxDefaultAllow):
			option["limits"] = string(SandboxLimitsNetwork)
		}
	}
	if network, ok := option["network"].(map[string]any); ok {
		if _, ok := network["covers"]; !ok {
			if appliesTo, ok := network["appliesTo"]; ok {
				network["covers"] = appliesTo
			}
		}
	}
}

// sandboxDeniedReadPaths returns the paths the option closes to reading:
// filesystem.denyRead, and the filesystem.deny and filesystem.ask entries
// without access.
func sandboxDeniedReadPaths(optionFS map[string]any) []any {
	denied, _ := optionFS["denyRead"].([]any)
	denied = append([]any{}, denied...)
	deny, _ := optionFS["deny"].([]any)
	ask, _ := optionFS["ask"].([]any)
	for _, entry := range append(append([]any{}, deny...), ask...) {
		switch e := entry.(type) {
		case string:
			denied = append(denied, e)
		case map[string]any:
			if _, ok := e["access"]; ok {
				continue
			}
			switch path := e["path"].(type) {
			case string:
				denied = append(denied, path)
			case []any:
				denied = append(denied, path...)
			}
		}
	}
	return denied
}

// mergeSandboxSettings merges sandbox over base, the sandbox block of the
// settings (anything but a JSON object counts as empty), and returns the
// merged block. base may be changed; sandbox is not.
//
// A key sandbox sets replaces the value from base and keys it leaves out
// keep it; nested objects merge key by key, except those in
// sandboxReplacedWhole, and the lists in sandboxCombinedLists are combined.
// The deprecated keys are first translated; see sandboxRenamedKeys. Values
// from base are dropped where they would undo the option: the keys of a
// sandboxAllowGroups group the option sets a key of; filesystem.disabled:
// true, when sandbox sets Filesystem, a credentials file entry, the
// "standard" credentials preset or limits "all" (or Default "deny") but not
// Filesystem.Disabled; limits "network", in the same case unless sandbox
// sets limits; default and filesystem.default "allow", in the same
// case unless sandbox chooses "allow" itself (Filesystem.Default, else
// Default), with default kept when sandbox sets Default; and
// network.httpProxyPort, network.socksProxyPort or network.trustGitOverSsh,
// when sandbox sets Network.AllowedDomains, Network.DeniedDomains, a
// network request rule or Network.StrictAllowlist true but not that key,
// since traffic through the settings' own proxy, or git over SSH, would
// skip those lists. A filesystem.allowRead entry
// from base is also dropped when it would re-open a path in sandbox's
// Filesystem.DenyRead, Filesystem.Deny or Filesystem.Ask (entries without
// access), unless
// sandbox sets Filesystem.AllowRead; see allowReadOutsideDenied. Port of
// Python SDK v0.2.191 and TypeScript SDK v0.3.341, v0.3.346, v0.3.352,
// v0.3.353 and v0.3.354. home is the folder a leading "~" stands for in
// those paths; see sandboxHome.
func mergeSandboxSettings(base any, sandbox *SandboxSettings, home string) (map[string]any, error) {
	data, err := json.Marshal(sandbox)
	if err != nil {
		return nil, err
	}
	var option map[string]any
	if err := json.Unmarshal(data, &option); err != nil {
		return nil, err
	}
	option, _ = withoutNulls(option).(map[string]any)
	sandboxRenamedKeys(option)
	if b, ok := base.(map[string]any); ok {
		base = withoutSandboxAllowGroups(b, option)
	}
	merged := mergeSandboxBlock(base, option, "")

	optionFS, setsFS := option["filesystem"].(map[string]any)
	credentials, _ := option["credentials"].(map[string]any)
	files, _ := credentials["files"].([]any)
	// Entries with mode "mask" count too: Claude Code denies reads instead
	// where it can't mask the path, such as a directory or a glob.
	configuresFS := setsFS || len(files) > 0 || credentials["preset"] == string(SandboxCredentialsPresetStandard) ||
		option["limits"] == string(SandboxLimitsAll) || option["default"] == string(SandboxDefaultDeny)
	_, setsDisabled := optionFS["disabled"]
	if mergedFS, ok := merged["filesystem"].(map[string]any); ok && configuresFS && !setsDisabled && mergedFS["disabled"] == true {
		delete(mergedFS, "disabled")
	}
	// Limits "network" from base would open the files the option closes,
	// unless the option sets limits itself.
	if _, setsLimits := option["limits"]; configuresFS && !setsLimits && merged["limits"] == string(SandboxLimitsNetwork) {
		delete(merged, "limits")
	}
	// An "allow" default from base would open what the option closes,
	// unless the option chooses "allow" itself.
	fsDefault, setsFSDefault := optionFS["default"]
	if !setsFSDefault {
		fsDefault = option["default"]
	}
	if configuresFS && fsDefault != string(SandboxDefaultAllow) {
		if _, setsDefault := option["default"]; !setsDefault && merged["default"] == string(SandboxDefaultAllow) {
			delete(merged, "default")
		}
		if mergedFS, ok := merged["filesystem"].(map[string]any); ok && mergedFS["default"] == string(SandboxDefaultAllow) {
			delete(mergedFS, "default")
		}
	}

	if mergedFS, ok := merged["filesystem"].(map[string]any); ok {
		_, setsAllowRead := optionFS["allowRead"]
		denyRead := sandboxDeniedReadPaths(optionFS)
		if allowRead, ok := mergedFS["allowRead"].([]any); ok && !setsAllowRead && len(denyRead) > 0 {
			mergedFS["allowRead"] = allowReadOutsideDenied(allowRead, denyRead, home)
		}
	}

	optionNet, _ := option["network"].(map[string]any)
	mergedNet, _ := merged["network"].(map[string]any)
	denied, _ := optionNet["deniedDomains"].([]any)
	_, setsAllowed := optionNet["allowedDomains"]
	setsRequestRule := false
	for key := range optionNet {
		if key == "allow" || key == "ask" || key == "deny" || strings.HasSuffix(key, "Read") || strings.HasSuffix(key, "Write") {
			setsRequestRule = true
			break
		}
	}
	if mergedNet != nil && (setsAllowed || len(denied) > 0 || setsRequestRule || optionNet["strictAllowlist"] == true) {
		for _, key := range sandboxNetworkBypasses {
			if _, ok := optionNet[key]; !ok {
				delete(mergedNet, key)
			}
		}
	}
	return merged, nil
}

// sandboxReadPathWildcard matches an allowRead path from the first segment
// that holds a wildcard to the end, leaving the folder before the wildcard.
var sandboxReadPathWildcard = regexp.MustCompile(`(?s)[^\\/]*[*?\[].*$`)

// sandboxTrailingGlobStar matches a trailing "/**", which only names the
// folder before it.
var sandboxTrailingGlobStar = regexp.MustCompile(`[\\/]\*\*$`)

// allowReadOutsideDenied returns the allowRead entries from the settings
// that do not re-open a path in the option's denyRead: an entry is dropped
// when it is at or inside a denied path, when it is not an absolute path,
// and, for an entry with a wildcard, when the folder before the wildcard is
// inside a denied path or contains one. Entries that are not strings are
// kept. Links are not followed and wildcards in denyRead are not expanded.
// A leading "~" stands for home; see normalizeSandboxReadPath. Port of
// TypeScript SDK v0.3.346 and Python SDK v0.2.204.
func allowReadOutsideDenied(allowRead, denyRead []any, home string) []any {
	var denied []string
	for _, d := range denyRead {
		if s, ok := d.(string); ok {
			denied = append(denied, normalizeSandboxReadPath(s, home))
		}
	}
	kept := make([]any, 0, len(allowRead))
	for _, entry := range allowRead {
		s, ok := entry.(string)
		if !ok {
			kept = append(kept, entry)
			continue
		}
		path := normalizeSandboxReadPath(s, home)
		folder := sandboxReadPathWildcard.ReplaceAllString(path, "")
		drop := false
		for _, d := range denied {
			if !filepath.IsAbs(path) || pathAtOrInside(folder, d) || (folder != path && pathAtOrInside(d, folder)) {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, entry)
		}
	}
	return kept
}

// normalizeSandboxReadPath prepares a sandbox read path for comparison: it
// trims spaces, expands a leading "~" to home (left as it is when home is
// empty, so the path counts as relative), turns a trailing "/**" into the
// folder, cleans the path and lowercases it.
func normalizeSandboxReadPath(p, home string) string {
	p = strings.TrimSpace(p)
	if home != "" && (p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`)) {
		p = home + p[1:]
	}
	p = sandboxTrailingGlobStar.ReplaceAllString(p, "/")
	return strings.ToLower(filepath.Clean(p))
}

// sandboxHome returns the folder Claude Code expands a leading "~" in
// sandbox paths to: HOME (USERPROFILE on Windows) from Options.Env when it is
// set, since Claude Code runs with that environment, else this process's
// home folder, or "" when there is none. Port of Python SDK v0.2.204.
func (t *SubprocessTransport) sandboxHome() string {
	key := "HOME"
	if runtime.GOOS == "windows" {
		key = "USERPROFILE"
	}
	if home := t.options.Env[key]; home != "" {
		return home
	}
	home, _ := os.UserHomeDir()
	return home
}

// pathAtOrInside reports whether path is dir or inside it, resolving
// relative paths against the working directory.
func pathAtOrInside(path, dir string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// withoutSandboxAllowGroups returns base without the keys of each
// sandboxAllowGroups group that option sets a key of. Maps from base are
// copied, not changed.
func withoutSandboxAllowGroups(base, option map[string]any) map[string]any {
	out, copied := base, false
	for _, group := range sandboxAllowGroups {
		baseSection, ok := base[group.section].(map[string]any)
		if !ok {
			continue
		}
		optionSection, _ := option[group.section].(map[string]any)
		setsAny := false
		for _, key := range group.keys {
			if _, ok := optionSection[key]; ok {
				setsAny = true
			}
		}
		if !setsAny {
			continue
		}
		section := make(map[string]any, len(baseSection))
		for k, v := range baseSection {
			section[k] = v
		}
		for _, key := range group.keys {
			delete(section, key)
		}
		if !copied {
			out = make(map[string]any, len(base))
			for k, v := range base {
				out[k] = v
			}
			copied = true
		}
		out[group.section] = section
	}
	return out
}

// mergeSandboxBlock merges option over base at the dotted path; see
// mergeSandboxSettings. Maps from base are copied, not changed.
func mergeSandboxBlock(base any, option map[string]any, path string) map[string]any {
	merged := make(map[string]any)
	if b, ok := base.(map[string]any); ok {
		for k, v := range b {
			merged[k] = v
		}
	}
	for key, value := range option {
		keyPath := key
		if path != "" {
			keyPath = path + "." + key
		}
		existingList, existingIsList := merged[key].([]any)
		valueList, valueIsList := value.([]any)
		existingMap, existingIsMap := merged[key].(map[string]any)
		valueMap, valueIsMap := value.(map[string]any)
		switch {
		case sandboxCombinedLists[keyPath] && existingIsList && valueIsList:
			merged[key] = combineSandboxLists(existingList, valueList)
		case existingIsMap && valueIsMap && !sandboxReplacedWhole[keyPath]:
			merged[key] = mergeSandboxBlock(existingMap, valueMap, keyPath)
		default:
			merged[key] = value
		}
	}
	return merged
}

// combineSandboxLists returns base followed by option, dropping repeated
// strings; other entries, such as credential objects, are all kept.
func combineSandboxLists(base, option []any) []any {
	combined := make([]any, 0, len(base)+len(option))
	seen := make(map[string]bool)
	for _, entry := range append(append([]any{}, base...), option...) {
		if s, ok := entry.(string); ok {
			if seen[s] {
				continue
			}
			seen[s] = true
		}
		combined = append(combined, entry)
	}
	return combined
}

// withoutNulls returns v with every JSON null map value and list entry
// removed, at any depth: a null in the sandbox option means "not set".
func withoutNulls(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if e != nil {
				out[k] = withoutNulls(e)
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			if e != nil {
				out = append(out, withoutNulls(e))
			}
		}
		return out
	}
	return v
}

// findCLI locates the Claude Code CLI binary.
func findCLI() (string, error) {
	home, _ := os.UserHomeDir()
	return findCLIFor(runtime.GOOS, os.Getenv("PATH"), home, exec.LookPath, isRegularFile)
}

// isRegularFile reports whether path names an existing regular file.
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// findCLIFor is findCLI with its platform inputs passed in, so the Windows
// and POSIX discovery rules can be tested on any host.
//
// On Windows only a native claude.exe is discovered, and only in absolute
// PATH entries, in order, then in ~/.local/bin: CreateProcess cannot run an
// extensionless wrapper script, Connect refuses npm's claude.cmd shim
// (rejectWindowsBatchCLIForGOOS), and the POSIX locations are not probed
// because a driveless path such as /usr/local/bin/claude resolves against
// the current drive. Port of Python SDK v0.2.181.
func findCLIFor(goos, pathEnv, home string, lookPath func(string) (string, error), isFile func(string) bool) (string, error) {
	var locations []string
	if goos == "windows" {
		for _, dir := range strings.Split(pathEnv, ";") {
			if !isWindowsAbsPath(dir) {
				continue
			}
			if exe := joinWindowsPath(dir, "claude.exe"); isFile(exe) {
				return exe, nil
			}
		}
		if home != "" {
			locations = []string{joinWindowsPath(home, `.local\bin\claude.exe`)}
		}
	} else {
		if path, err := lookPath("claude"); err == nil {
			return path, nil
		}
		locations = []string{
			filepath.Join(home, ".npm-global", "bin", "claude"),
			"/usr/local/bin/claude",
			filepath.Join(home, ".local", "bin", "claude"),
			filepath.Join(home, "node_modules", ".bin", "claude"),
			filepath.Join(home, ".yarn", "bin", "claude"),
			filepath.Join(home, ".claude", "local", "claude"),
		}
	}

	for _, path := range locations {
		if isFile(path) {
			return path, nil
		}
	}

	if goos == "windows" {
		// npm's Windows install is a claude.cmd shim, which Connect refuses,
		// so it is not recommended here.
		return "", &NotFoundError{
			ConnectionError: ConnectionError{SDKError: SDKError{
				Message: "Claude Code not found. Install the native claude.exe with (PowerShell):\n" +
					"  irm https://claude.ai/install.ps1 | iex\n\n" +
					"Or provide the path to a claude.exe via Options:\n" +
					"  Options{CLIPath: `C:\\path\\to\\claude.exe`}\n\n" +
					"(npm install -g @anthropic-ai/claude-code produces a claude.cmd shim, " +
					"which this SDK refuses to run on Windows.)",
			}},
		}
	}

	return "", &NotFoundError{
		ConnectionError: ConnectionError{SDKError: SDKError{
			Message: "Claude Code not found. Install with:\n" +
				"  npm install -g @anthropic-ai/claude-code\n\n" +
				"If already installed, try:\n" +
				"  export PATH=\"$HOME/node_modules/.bin:$PATH\"\n\n" +
				"Or provide the path via Options:\n" +
				"  Options{CLIPath: \"/path/to/claude\"}",
		}},
	}
}

// isWindowsAbsPath reports whether p is an absolute Windows path: a drive
// letter followed by a colon and a separator, or a UNC path. A relative or
// drive-relative PATH entry would be searched against the current
// directory or drive.
func isWindowsAbsPath(p string) bool {
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		c := p[0] | 0x20
		return c >= 'a' && c <= 'z'
	}
	return len(p) >= 2 && (p[0] == '\\' || p[0] == '/') && (p[1] == '\\' || p[1] == '/')
}

// joinWindowsPath joins dir and name with a backslash.
func joinWindowsPath(dir, name string) string {
	if strings.HasSuffix(dir, `\`) || strings.HasSuffix(dir, "/") {
		return dir + name
	}
	return dir + `\` + name
}

// windowsCmdMetacharacters is the set of characters that carry special
// meaning to cmd.exe's command-line re-parser (CVE-2024-27980, the
// "BatBadBut" vulnerability class). Values containing any of these, or a CR
// or LF, are flagged by containsWindowsCmdMetacharacters.
const windowsCmdMetacharacters = `&|<>^%!"`

// isWindowsBatchScript reports whether cliPath names a .bat/.cmd batch
// script under Win32 path-normalization rules. It is pure string logic with
// no runtime.GOOS dependency so it can be unit-tested on any host; callers
// gate its use to Windows (see rejectWindowsBatchCLIForGOOS).
//
// Windows has no shebang mechanism: CreateProcess runs batch scripts by
// silently rewriting the spawn into a "cmd.exe /c" invocation, and cmd.exe
// re-parses the whole command line at execution time. Quoting rules that
// correctly protect a native executable's argv (e.g. our appendFlagValue
// equals-form binding, from #495/#502) do not protect against cmd.exe
// metacharacter expansion once that re-parse happens — %VAR% expands even
// inside double quotes — so no reliable escaping for cmd.exe exists.
// Refusing to spawn a batch script at all is the same remediation Node.js
// and Rust shipped for this vulnerability class (CVE-2024-27980,
// "BatBadBut").
//
// The normalization below classifies EVERY path component, not only the
// final one, and handles the obfuscations that a naive filepath.Ext check
// would miss:
//   - trailing dots/spaces on a segment are stripped (Windows ignores them,
//     so "claude.cmd." and "claude.CMD " both name claude.cmd)
//   - both '/' and '\' are treated as path separators; repeated separators
//     are tolerated since splitting simply yields extra empty components
//   - each separator-delimited component is further split on ':' to catch
//     NTFS alternate-data-stream specs ("claude.cmd:stream",
//     "claude:evil.cmd") and drive-relative paths ("C:claude.cmd")
//   - "." and ".." components, and a bare ".cmd" component, fall out of the
//     same logic naturally: "." and ".." trim away to nothing and never
//     match the suffix, while a bare ".cmd" component trims to itself and
//     does match, so it is correctly flagged
func isWindowsBatchScript(cliPath string) bool {
	normalized := strings.ReplaceAll(cliPath, "\\", "/")
	for _, component := range strings.Split(normalized, "/") {
		for _, segment := range strings.Split(component, ":") {
			trimmed := strings.ToLower(strings.TrimRight(segment, ". "))
			if strings.HasSuffix(trimmed, ".bat") || strings.HasSuffix(trimmed, ".cmd") {
				return true
			}
		}
	}
	return false
}

// containsWindowsCmdMetacharacters reports whether value contains a
// character that carries special meaning to cmd.exe (windowsCmdMetacharacters)
// or a CR/LF. It is pure string logic so it can be unit-tested on any host;
// callers gate its use to Windows.
func containsWindowsCmdMetacharacters(value string) bool {
	return strings.ContainsAny(value, windowsCmdMetacharacters+"\r\n")
}

// rejectWindowsBatchCLIForGOOS refuses to proceed if goos is "windows" and
// cliPath names a .bat/.cmd batch script (per isWindowsBatchScript). goos is
// threaded through as a parameter — rather than read internally via
// runtime.GOOS — purely so this gating logic can be exercised directly by
// tests on any host; Connect always calls it with runtime.GOOS, so the
// refusal is only ever active on real Windows hosts and behavior on
// Linux/macOS is unchanged.
//
// This must run before any process is spawned with cliPath, which is why
// Connect calls it before the CLI spawn, regardless of whether cliPath came from
// Options.CLIPath or the findCLI() fallback.
func rejectWindowsBatchCLIForGOOS(goos, cliPath string) error {
	if goos != "windows" || !isWindowsBatchScript(cliPath) {
		return nil
	}
	return &ConnectionError{SDKError: SDKError{Message: fmt.Sprintf(
		"Refusing to execute batch script %q: Windows runs .bat/.cmd files via "+
			"cmd.exe, which re-parses the entire command line and can execute "+
			"commands injected through CLI arguments (CVE-2024-27980, the "+
			"\"BatBadBut\" vulnerability class); no reliable escaping for cmd.exe "+
			"exists. Use a native claude.exe instead: install Claude Code with the "+
			"native Windows installer, point Options.CLIPath at a claude.exe, or "+
			"use an SDK platform build that bundles claude.exe.",
		cliPath,
	)}}
}

// rejectWindowsCmdMetacharactersForGOOS refuses optionName's value if goos is
// "windows" and the value contains a cmd.exe metacharacter or CR/LF (per
// containsWindowsCmdMetacharacters). goos is threaded through as a parameter
// for the same testability reason as rejectWindowsBatchCLIForGOOS.
//
// This is defense in depth: with batch-script spawning already refused
// (rejectWindowsBatchCLIForGOOS), these characters are harmless to a native
// claude.exe, whose argv is quoted correctly by exec.Cmd / appendFlagValue.
// They are rejected anyway so that Resume/SessionID values — which
// applications commonly take from external input — stay inert even if a
// cmd.exe hop is ever reintroduced between the SDK and the CLI. No format is
// imposed beyond this (Resume values may be arbitrary session titles, not
// only UUIDs), and POSIX/Linux/macOS behavior is completely unchanged: the
// goos guard means this never rejects anything off Windows.
func rejectWindowsCmdMetacharactersForGOOS(goos, optionName, value string) error {
	if goos != "windows" || !containsWindowsCmdMetacharacters(value) {
		return nil
	}
	return &ConnectionError{SDKError: SDKError{Message: fmt.Sprintf(
		"%s value %q contains characters that are unsafe to pass on a Windows "+
			"command line (%s or CR/LF)",
		optionName, value, windowsCmdMetacharacters,
	)}}
}

// mcpAwaitInitializeExitHint explains a CLI exit caused by
// McpServersDelivery "initialize" on a Claude Code too old to know
// --await-initialize, or returns "" for any other exit. Port of
// TypeScript SDK v0.3.333.
func mcpAwaitInitializeExitHint(opts *Options, stderrTail string) string {
	if opts == nil || !strings.Contains(stderrTail, "unknown option '--await-initialize'") {
		return ""
	}
	if _, viaInit := splitMcpServersForDelivery(opts); len(viaInit) == 0 {
		return ""
	}
	return ". McpServersDelivery \"initialize\" sends MCP servers over stdin (--await-initialize), " +
		"which needs Claude Code 2.1.326 or newer: update the Claude Code you start, or set " +
		"McpServersDelivery to \"argv\", which puts the servers' Env and Headers on its command line"
}

// settingsDeliveryExitHint explains a CLI exit caused by SettingsDelivery
// "initialize" on a Claude Code too old to know --initialize-fields or
// --await-initialize, or returns "" for any other exit. Port of TypeScript
// SDK v0.3.346.
func settingsDeliveryExitHint(opts *Options, stderrTail string) string {
	if !strings.Contains(stderrTail, "unknown option '--initialize-fields") &&
		!strings.Contains(stderrTail, "unknown option '--await-initialize'") {
		return ""
	}
	if settingsViaInit(opts) == nil {
		return ""
	}
	return ". SettingsDelivery \"initialize\" sends settings over stdin (--initialize-fields=settings), " +
		"which needs Claude Code 2.1.327 or newer: update the Claude Code you start, or set " +
		"SettingsDelivery to \"argv\", which puts the settings on its command line"
}

var versionRegexp = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)`)

// verbatimPromptsMinimumClaudeCodeVersion is the first Claude Code CLI
// version that recognizes "client_composed" on an outgoing user message.
// Older CLIs ignore the field, so prompts sent with Options.VerbatimPrompts
// are still expanded there.
const verbatimPromptsMinimumClaudeCodeVersion = "2.1.248"

// checkClaudeVersion warns on stderr, once, when the CLI's first system/init
// message shows an old version. The version comes from the running CLI
// rather than from a separate "<cliPath> -v", so cliPath is only ever
// executed by Connect. Port of Python SDK v0.2.181.
func (t *SubprocessTransport) checkClaudeVersion(data map[string]any) {
	if t.versionChecked || data["type"] != "system" || data["subtype"] != "init" {
		return
	}
	t.versionChecked = true
	for _, w := range claudeVersionWarnings(t.cliPath, t.options, data["claude_code_version"]) {
		fmt.Fprintln(os.Stderr, w)
	}
}

// claudeVersionWarnings returns the warnings for the claude_code_version
// value of an init message: none for a supported version. CLIs below the
// minimum, and the first 2.0 releases, send no version.
func claudeVersionWarnings(cliPath string, opts *Options, reported any) []string {
	versionStr, _ := reported.(string)
	var version string
	if match := versionRegexp.FindStringSubmatch(strings.TrimSpace(versionStr)); len(match) >= 2 {
		version = match[1]
	}

	var warnings []string
	switch {
	case version == "":
		warnings = append(warnings, fmt.Sprintf(
			"Warning: Claude Code at %s is too old to report its version, and may be "+
				"unsupported in the Agent SDK. Minimum required version is %s. "+
				"Some features may not work correctly.",
			cliPath, minimumClaudeCodeVersion))
	case compareVersions(version, minimumClaudeCodeVersion) < 0:
		warnings = append(warnings, fmt.Sprintf(
			"Warning: Claude Code version %s at %s is unsupported in the Agent SDK. "+
				"Minimum required version is %s. Some features may not work correctly.",
			version, cliPath, minimumClaudeCodeVersion))
	}

	if opts != nil && opts.VerbatimPrompts &&
		(version == "" || compareVersions(version, verbatimPromptsMinimumClaudeCodeVersion) < 0) {
		shown := version
		if shown == "" {
			shown = "unknown"
		}
		warnings = append(warnings, fmt.Sprintf(
			"Warning: VerbatimPrompts is enabled, but Claude Code version %s at %s ignores it: "+
				"prompts will still have @path mentions expanded and slash commands dispatched. "+
				"Claude Code %s or later is required.",
			shown, cliPath, verbatimPromptsMinimumClaudeCodeVersion))
	}
	return warnings
}

func compareVersions(a, b string) int {
	aParts := strings.Split(a, ".")
	bParts := strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var av, bv int
		if i < len(aParts) {
			av, _ = strconv.Atoi(aParts[i])
		}
		if i < len(bParts) {
			bv, _ = strconv.Atoi(bParts[i])
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}
