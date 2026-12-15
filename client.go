package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Client provides bidirectional, interactive conversations with Claude Code.
//
// Use [NewClient] to create a client, then [Client.Connect] to start.
// For simple one-shot queries, use [Query] instead.
type Client struct {
	options   *Options
	transport Transport
	q         *query
	// resumeCleanup removes the ephemeral CLAUDE_CONFIG_DIR created by
	// materializeResumeSession when Options.SessionStore is combined with
	// Resume/ContinueConversation. Nil when no materialization happened.
	// Invoked once on Close (and before returning from Connect on error).
	resumeCleanup func()
}

// NewClient creates a new Claude SDK client.
func NewClient(opts *Options) *Client {
	if opts == nil {
		opts = &Options{}
	}
	return &Client{
		options: opts,
	}
}

// Connect establishes the connection to Claude Code.
// An optional initial prompt can be provided.
func (c *Client) Connect(ctx context.Context, prompt ...string) error {
	if os.Getenv("CLAUDE_CODE_ENTRYPOINT") == "" {
		_ = os.Setenv("CLAUDE_CODE_ENTRYPOINT", "sdk-go-client")
	}

	// Configure permission settings
	configuredOpts := *c.options
	if c.options.CanUseTool != nil {
		if c.options.PermissionPromptToolName != "" {
			return &SDKError{Message: "CanUseTool callback cannot be used with PermissionPromptToolName"}
		}
		configuredOpts.PermissionPromptToolName = "stdio"
	}
	warnCanUseToolPermissionConflicts(c.options)
	warnAgentSdkMcpServers(c.options)

	// Pre-flight SessionStore validation — fail fast on mutually-exclusive
	// combinations (e.g. SessionStore + EnableFileCheckpointing) instead of
	// letting a misconfiguration surface mid-session.
	if err := validateSessionStoreOptions(&configuredOpts); err != nil {
		return err
	}

	// If the caller paired a SessionStore with Resume/ContinueConversation,
	// materialize the requested session from the store into an ephemeral
	// CLAUDE_CONFIG_DIR before spawning the CLI. The CLI then resolves
	// --resume against that temp dir via its normal on-disk path. Cleanup
	// happens on teardown (Close) with Windows-safe retries.
	materialized, err := materializeResumeSession(ctx, &configuredOpts)
	if err != nil {
		return err
	}
	// projectsDir passed to the mirror batcher must match where the CLI
	// writes its JSONL — same env precedence the CLI subprocess will see:
	// Options.Env > parent env > $HOME/.claude. When we've materialized a
	// resume session, the CLI's projects dir lives under the temp dir.
	projectsDir := resolveProjectsDir(configuredOpts.Env)
	if materialized != nil {
		configuredOpts = *applyMaterializedOptions(&configuredOpts, materialized)
		projectsDir = filepath.Join(materialized.configDir, "projects")
		c.resumeCleanup = materialized.cleanup
	}

	// Create transport
	transport, err := NewSubprocessTransport(&configuredOpts)
	if err != nil {
		if c.resumeCleanup != nil {
			c.resumeCleanup()
			c.resumeCleanup = nil
		}
		return err
	}

	if err := transport.Connect(ctx); err != nil {
		if c.resumeCleanup != nil {
			c.resumeCleanup()
			c.resumeCleanup = nil
		}
		return err
	}
	c.transport = transport

	// Extract SDK MCP servers
	sdkServers := extractSdkMcpServers(configuredOpts.McpServers)

	// Extract excludeDynamicSections and systemPromptSnapshot from
	// PresetPrompt/CustomPrompt if set
	var excludeDynamic, snapshot bool
	switch sp := configuredOpts.SystemPrompt.(type) {
	case PresetPrompt:
		excludeDynamic = sp.ExcludeDynamicSections
		snapshot = sp.Snapshot
	case CustomPrompt:
		snapshot = sp.Snapshot
	}

	// Create query handler
	c.q = newQuery(queryConfig{
		transport:                  transport,
		canUseTool:                 configuredOpts.CanUseTool,
		hooks:                      configuredOpts.Hooks,
		mcpServers:                 sdkServers,
		agents:                     configuredOpts.Agents,
		excludeDynamicSections:     excludeDynamic,
		systemPromptSnapshot:       snapshot,
		forwardSubagentText:        configuredOpts.ForwardSubagentText,
		askWhenAutoModeCannotCheck: configuredOpts.AskWhenAutoModeCannotCheck,
		readUntilIdle:              configuredOpts.WaitForBackgroundAgents,
		pluginDelivery:             configuredOpts.PluginDelivery,
		plugins:                    configuredOpts.Plugins,
		mcpServersViaInit:          mcpServersViaInit(&configuredOpts),
		settingsViaInit:            settingsViaInit(&configuredOpts),
		sessionStore:               configuredOpts.SessionStore,
		projectsDir:                projectsDir,
		loadTimeoutMs:              configuredOpts.LoadTimeoutMs,
		sessionStoreFlush:          configuredOpts.SessionStoreFlush,
		stderr:                     configuredOpts.Stderr,
	})

	c.q.start()

	// Initialize
	if _, err := c.q.initialize(); err != nil {
		_ = c.Close()
		return err
	}

	// Send initial prompt if provided
	if len(prompt) > 0 && prompt[0] != "" {
		return c.SendQuery(ctx, prompt[0])
	}

	return nil
}

// SendQuery sends a new text message to Claude.
func (c *Client) SendQuery(ctx context.Context, prompt string) error {
	return c.SendQueryWithContent(ctx, prompt)
}

// SendQueryWithContent sends a message to Claude with arbitrary content.
// The content parameter can be a plain string for text-only messages,
// or a slice of content blocks for multimodal messages (text, images, documents).
//
// Use the helper constructors to build content blocks:
//
//	content := []any{
//	    claude.NewTextContent("Describe this image"),
//	    claude.NewBase64Content("image/png", base64ImageData),
//	}
//	client.SendQueryWithContent(ctx, content)
//
// For documents (PDFs, plain text, HTML, CSV):
//
//	content := []any{
//	    claude.NewTextContent("Summarize this document"),
//	    claude.NewBase64Content("application/pdf", base64PDFData),
//	}
func (c *Client) SendQueryWithContent(ctx context.Context, content any) error {
	return c.SendUserMessage(ctx, UserInput{Content: content})
}

// MessagePriority tells the CLI when to read a user message that arrives
// while a turn is running. Behaviour observed with Claude Code CLI 2.1.312.
type MessagePriority string

const (
	// MessagePriorityNow ends the running turn at its next tool boundary,
	// without a final reply (its command reports
	// [CommandLifecycleStateCancelled]), and runs the message as a turn of
	// its own. A tool that is already running finishes first;
	// [Client.BackgroundTask] moves it to the background instead.
	MessagePriorityNow MessagePriority = "now"
	// MessagePriorityNext has the running turn read the message at its next
	// tool boundary and answer it inside the same turn.
	MessagePriorityNext MessagePriority = "next"
	// MessagePriorityLater runs the message as a turn of its own once the
	// running turn has ended.
	MessagePriorityLater MessagePriority = "later"
)

// UserInput is one user message written to the CLI by [Client.SendUserMessage].
type UserInput struct {
	// Content is a string or a []any of content blocks, as for
	// [Client.SendQueryWithContent].
	Content any
	// UUID identifies the message. The CLI reports it back in
	// [CommandLifecycleMessage.CommandUUID] and, when the session runs with
	// the replay-user-messages extra arg, in the echoed user message;
	// [Client.CancelAsyncMessage] takes it. Use a fresh uuid per message: one
	// the session's transcript already holds (for example re-sent after a
	// resume) is acknowledged as completed without running a turn. Omitted
	// when empty, unless [Options.WaitForBackgroundAgents] is set: the
	// message then gets a new uuid, so results can be matched to prompts.
	UUID string
	// Priority says when the CLI reads the message if a turn is running.
	// Omitted when empty, which queues the message like [MessagePriorityLater].
	Priority MessagePriority
}

// SendUserMessage sends a user message with an optional uuid and priority.
// With neither set it writes exactly what [Client.SendQueryWithContent]
// writes.
func (c *Client) SendUserMessage(ctx context.Context, in UserInput) error {
	switch in.Priority {
	case "", MessagePriorityNow, MessagePriorityNext, MessagePriorityLater:
	default:
		return &SDKError{Message: fmt.Sprintf("unknown message priority %q", in.Priority)}
	}

	content := in.Content
	if c.q == nil || c.transport == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}

	if !c.transport.IsReady() {
		return &ConnectionError{SDKError: SDKError{Message: "Transport is not ready. The subprocess may have exited."}}
	}

	switch v := content.(type) {
	case string:
		if !c.options.VerbatimPrompts {
			content = escapeSlashCommand(v)
		}
	case []any:
		// ok
	default:
		return &SDKError{Message: fmt.Sprintf("content must be a string or []any, got %T", content)}
	}

	message := map[string]any{
		"type":               "user",
		"message":            map[string]any{"role": "user", "content": content},
		"parent_tool_use_id": nil,
		"session_id":         "default",
	}
	if in.UUID != "" {
		message["uuid"] = in.UUID
	}
	if in.Priority != "" {
		message["priority"] = string(in.Priority)
	}
	message = stampUserMessage(message, c.options.VerbatimPrompts)

	var promptID string
	if c.q.idle != nil {
		message, promptID = stampPrompt(message)
	}
	data, err := json.Marshal(message)
	if err != nil {
		return &SDKError{Message: fmt.Sprintf("encode user message: %v", err)}
	}
	if promptID == "" {
		return c.transport.Write(string(data) + "\n")
	}
	// Recorded before the write, so a result that answers it cannot be read
	// before it counts as unanswered.
	c.q.idle.addPrompt(promptID)
	if err := c.transport.Write(string(data) + "\n"); err != nil {
		c.q.idle.removePrompt(promptID)
		return err
	}
	return nil
}

// AppendMessage enqueues a user message without triggering an assistant
// response turn. The message is added to the conversation context and will
// be visible as prior history on the next SendQuery call.
//
// Use this to inject context — tool results, system notes, or background
// information — into an ongoing session before the next interactive turn.
//
// Requires CLI >= v2.1.110.
func (c *Client) AppendMessage(ctx context.Context, content any) error {
	if c.q == nil || c.transport == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}

	if !c.transport.IsReady() {
		return &ConnectionError{SDKError: SDKError{Message: "Transport is not ready. The subprocess may have exited."}}
	}

	switch content.(type) {
	case string:
		// ok
	case []any:
		// ok
	default:
		return &SDKError{Message: fmt.Sprintf("content must be a string or []any, got %T", content)}
	}

	message := stampUserMessage(map[string]any{
		"type":               "user",
		"message":            map[string]any{"role": "user", "content": content},
		"parent_tool_use_id": nil,
		"session_id":         "default",
		"shouldQuery":        false,
	}, c.options.VerbatimPrompts)

	data, _ := json.Marshal(message)
	return c.transport.Write(string(data) + "\n")
}

// ReceiveMessages returns a channel of all messages from Claude.
func (c *Client) ReceiveMessages(ctx context.Context) <-chan Message {
	out := make(chan Message, 100)

	if c.q == nil {
		close(out)
		return out
	}

	msgCh := c.q.receiveMessages()
	idle := c.q.idle

	go func() {
		defer close(out)
		for {
			select {
			case msg, ok := <-msgCh:
				if !ok {
					return
				}
				if idle != nil {
					idle.consume(msg)
					if isHostOnlyFrame(msg) {
						continue
					}
				}
				parsed, err := ParseMessage(msg)
				if err != nil || parsed == nil {
					continue
				}
				select {
				case out <- parsed:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	return out
}

// ReceiveResponse returns a channel that yields messages until (and
// including) the main-session ResultMessage. With
// [Options.WaitForBackgroundAgents] set, it goes on past that result while
// Claude Code reports it is still busy (for example, a background sub-agent
// is running), delivering the turns Claude runs when such work finishes, and
// their ResultMessages, until Claude reports that it is idle; see that option
// for when the wait ends. Either way, [Client.Close] ends it early, perhaps
// with no ResultMessage.
func (c *Client) ReceiveResponse(ctx context.Context) <-chan Message {
	out := make(chan Message, 100)

	if c.q == nil {
		close(out)
		return out
	}

	msgCh := c.q.receiveMessages()
	if idle := c.q.idle; idle != nil {
		go func() {
			defer close(out)
			c.receiveUntilIdle(ctx, idle, msgCh, out)
		}()
		return out
	}

	go func() {
		defer close(out)
		for {
			select {
			case msg, ok := <-msgCh:
				if !ok {
					return
				}
				parsed, err := ParseMessage(msg)
				if err != nil || parsed == nil {
					continue
				}
				select {
				case out <- parsed:
				case <-ctx.Done():
					return
				}
				if r, ok := parsed.(*ResultMessage); ok {
					// Only stop on the main-session result (nil Origin).
					// Background-agent results (non-nil Origin) are forwarded
					// but must not end the response stream.
					if r.Origin == nil {
						return
					}
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	return out
}

// Interrupt sends an interrupt signal to the current operation.
// The ctx parameter is respected: if the context is cancelled or its deadline
// expires, the interrupt request is abandoned.
//
// On CLIs advertising the "interrupt_receipt_v1" protocol capability (see
// [ServerCapabilities.Capabilities]), the returned [InterruptReceipt] lists
// uuids of async user messages that survive the interrupt. Older CLIs return
// a zero-value receipt with a nil StillQueued.
func (c *Client) Interrupt(ctx context.Context) (*InterruptReceipt, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.interrupt(ctx, false)
}

// InterruptCancelQueued is like [Client.Interrupt], but also cancels every
// uuid-stamped main-thread command still queued or already dequeued for the
// imminent turn but not yet reachable by the abort — the same set
// [Client.Interrupt] would otherwise leave for the returned receipt's
// StillQueued. Each cancelled uuid is listed under the returned receipt's
// Cancelled field instead, and StillQueued is empty.
//
// Commands without a uuid (task notifications) still in the queue are
// dequeued too, except a passive notice that a task was stopped or paused,
// which stays queued; they cannot be listed under Cancelled. One already
// dequeued for the imminent turn is out of reach of the cancel, but that
// turn starts aborted.
//
// On CLIs advertising the "interrupt_cancel_queued_v1" protocol capability
// (see [ServerCapabilities.Capabilities]), older CLIs ignore the request and
// behave exactly like [Client.Interrupt]. Port of TypeScript SDK v0.3.219.
func (c *Client) InterruptCancelQueued(ctx context.Context) (*InterruptReceipt, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.interrupt(ctx, true)
}

// SetPermissionMode changes the permission mode during a conversation.
//
// The mode now in effect is not always the mode asked for; use
// [Client.SetPermissionModeWithResult] to learn which mode the CLI applied.
func (c *Client) SetPermissionMode(ctx context.Context, mode string) error {
	_, err := c.SetPermissionModeWithResult(ctx, mode)
	return err
}

// SetPermissionModeWithResult changes the permission mode during a
// conversation, like [Client.SetPermissionMode], and returns the permission
// mode now in effect, which is not always the mode asked for: record
// [SetPermissionModeResponse.Mode], not the argument. It returns a nil
// response (and a nil error) when the CLI's answer names no mode, or one
// outside the known [PermissionMode] values; the argument is then only a
// best guess. "manual" in the answer is reported as [PermissionModeDefault].
// It returns an error where the mode is refused. Port of TypeScript SDK
// v0.3.332.
func (c *Client) SetPermissionModeWithResult(ctx context.Context, mode string) (*SetPermissionModeResponse, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	if err := validatePermissionMode(PermissionMode(mode)); err != nil {
		return nil, err
	}
	return c.q.setPermissionMode(mode)
}

// SetModel changes the AI model during a conversation.
func (c *Client) SetModel(ctx context.Context, model string) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.setModel(model)
}

// ApplyFlagSettings applies one or more flag settings to the running session.
// Settings take effect on the next query turn. Pass nil as the value for a
// key to clear that setting (e.g. map[string]any{"agent": nil} resets to the
// default agent).
//
// The call fails if a value would make Claude Code discard the flag settings
// layer: nothing in that call applies, including its valid keys, and
// settings from earlier calls stay in force, so check the error. A value
// Claude Code ignores on its own does not fail the call, and its key still
// replaces the earlier value: a "permissions" object whose only deny rule is
// malformed leaves no deny rules (TypeScript SDK v0.3.324). Port of
// TypeScript SDK v0.2.132 / v0.3.161.
func (c *Client) ApplyFlagSettings(ctx context.Context, settings map[string]any) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.applyFlagSettings(settings)
}

// GetMcpStatus returns the current MCP server connection status.
func (c *Client) GetMcpStatus(ctx context.Context) (*McpStatusResponse, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.getMcpStatus()
}

// GetContextUsage returns the current context window usage breakdown, with
// the CLI's default 'full' detail level: it counts each category via the
// token-count API, which is more accurate but more expensive. Use
// [Client.GetContextUsageDetail] to request the cheaper 'summary' level
// instead.
func (c *Client) GetContextUsage(ctx context.Context) (*ContextUsage, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.getContextUsage("")
}

// GetContextUsageDetail is like [Client.GetContextUsage], but lets the
// caller pick the detail level explicitly: detail must be "full" (counts
// each category via the token-count API — more accurate, more expensive) or
// "summary" (answers from the last response's usage and local estimates
// without the per-category token-count calls — cheaper). Port of TypeScript
// SDK v0.3.257.
func (c *Client) GetContextUsageDetail(ctx context.Context, detail string) (*ContextUsage, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.getContextUsage(detail)
}

// GetSettings returns the effective merged settings for the running session,
// including the "applied" section with runtime-resolved values (e.g. the
// actual model after alias resolution, the effective effort level). Unlike
// ResolveSettings (which reads from disk without spawning the CLI), GetSettings
// queries the live subprocess for the exact settings it is running with.
// Port of TypeScript SDK v0.2.72.
func (c *Client) GetSettings(ctx context.Context) (map[string]any, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.getSettings()
}

// ListPermissionRules returns the session's live permission rules and
// workspace directories — the same data the terminal's /permissions command
// lists: rules from settings files plus session-only approvals,
// slash-command grants, and --allowedTools flag rules, each with its
// source. A connection that stores its answers (a cloud or self-hosted
// session) gets a cut answer: see [PermissionRulesState.Withheld]. Port of
// TypeScript SDK v0.3.269; the cut documented per TypeScript SDK v0.3.324.
func (c *Client) ListPermissionRules(ctx context.Context) (*PermissionRulesState, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.listPermissionRules()
}

// GetHooksListing returns the same data the CLI's read-only /hooks menu
// renders: settings-file, session, and plugin hooks grouped by event and
// matcher, with display-ready strings (control characters revealed) and the
// policy/safe-mode/bare-mode state the menu banners on. The result is a
// snapshot at request time; callers should re-request it when the
// consuming surface (re)opens. Port of TypeScript SDK v0.3.269.
func (c *Client) GetHooksListing(ctx context.Context) (*HooksListing, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.getHooksListing()
}

// UpdateSettings merges settings into a settings file through the CLI's own
// writer (canonical store root, gitignore upkeep, hardened write) and
// live-applies them — the same path /config uses. Unlike ApplyFlagSettings,
// which only touches the session-scoped flag layer, this persists to disk.
// source is "localSettings" (the project's local settings file, allowing
// currently just "outputStyle"), "userSettings" (the user's global
// settings, allowing currently just "effortLevel", saved for the session's
// current model the same way /effort saves it) or "projectConfig" (the
// project's entry in ~/.claude.json, allowing currently just
// "hasClaudeMdExternalIncludesApproved" as "true" or "false": the person's
// answer to whether instruction files from outside the project load;
// TypeScript SDK v0.3.346). Each file feeds hook and permission-rule
// loading, so each allowed key is a security decision. The CLI enforces an
// explicit per-source key allowlist, string-only values (no deletion), and
// refuses remote transports and sessions whose --setting-sources excludes
// the target source — this method does not pre-validate any of that
// itself. Port of TypeScript SDK v0.3.257; "userSettings" source added in
// TypeScript SDK v0.3.277.
func (c *Client) UpdateSettings(ctx context.Context, source string, settings map[string]any) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.updateSettings(source, settings)
}

// ReloadPlugins reloads plugins and returns refreshed commands, agents, and
// MCP server status. Use [Client.ReloadPluginsWithOptions] to hold the
// reload back when it would invalidate the conversation's prompt cache.
func (c *Client) ReloadPlugins(ctx context.Context) (map[string]any, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.reloadPlugins(false)
}

// ReloadPluginsWithOptions is like [Client.ReloadPlugins], but lets the
// caller opt into the check the interactive /reload-plugins makes before it
// asks for --force: with holdOnCacheImpact true, the CLI does not apply the
// reload if doing so would change the session's tool list while the
// conversation's prompt cache depends on it — the returned map then carries
// "held": true and "cache_impact" describing what applying would change,
// and the session keeps its current plugins; call again with
// holdOnCacheImpact false to apply anyway. Port of TypeScript SDK v0.3.268.
func (c *Client) ReloadPluginsWithOptions(ctx context.Context, holdOnCacheImpact bool) (map[string]any, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.reloadPlugins(holdOnCacheImpact)
}

// ReloadPluginsAdding is like [Client.ReloadPluginsWithOptions], but the
// reload also loads addPlugins, as if each had been in
// [Options.Plugins] at launch. Plugins already loaded stay; nothing is
// removed. Each plugin Path must be absolute. The CLI refuses the request for
// a malformed list or relative path, when managed settings set
// disableSideloadFlags, in a cloud-hosted session, and over a connection
// whose frames persist server-side. Port of TypeScript SDK
// reloadPlugins({addPlugins}) (v0.3.297-v0.3.301).
func (c *Client) ReloadPluginsAdding(ctx context.Context, holdOnCacheImpact bool, addPlugins []SdkPluginConfig) (map[string]any, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.reloadPluginsAdding(holdOnCacheImpact, addPlugins)
}

// ReloadPluginsOptions configures [Client.ReloadPluginsWithConfig]. The zero
// value reloads unconditionally, as [Client.ReloadPlugins] does.
type ReloadPluginsOptions struct {
	// HoldOnCacheImpact holds the reload back when it would change the
	// session's tool list while the conversation's prompt cache depends on
	// it (see [Client.ReloadPluginsWithOptions]).
	HoldOnCacheImpact bool
	// AddPlugins are also loaded by the reload, as if each had been in
	// [Options.Plugins] at launch (see [Client.ReloadPluginsAdding]).
	AddPlugins []SdkPluginConfig
	// RefuseIfBusy makes a request that finds the session busy reload
	// nothing: the call fails with a [*ControlRequestError] whose ErrorCode
	// is [ReloadPluginsBusyErrorCode], and the caller asks again once the
	// session is idle. Busy means a turn is running or still ending, a
	// message is queued for one, a permission prompt taken over from an
	// earlier process is unanswered, background work that keeps the session
	// running (an agent, a workflow and the like) is live, or an in-process
	// teammate is at work; a session that only waits for a background shell
	// command is not busy. Meant for a host whose request can arrive late,
	// such as one that reaches the session over SSH: a reload changes the
	// commands, agents, hooks and servers under a running turn, agent or
	// teammate. Only a CLI whose init capabilities list
	// "reload_plugins_refuse_if_busy_v1" is sure to honor it; any other may
	// ignore the field and serve the request, in a turn too. Port of
	// TypeScript SDK v0.3.324.
	RefuseIfBusy bool
}

// ReloadPluginsWithConfig is like [Client.ReloadPlugins], with every
// reload_plugins option available: see [ReloadPluginsOptions]. Port of
// TypeScript SDK reloadPlugins(options) (v0.3.324).
func (c *Client) ReloadPluginsWithConfig(ctx context.Context, opts ReloadPluginsOptions) (map[string]any, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.reloadPluginsWithConfig(opts)
}

// ReloadOutputStyles re-reads the output-style directories from disk and
// returns the refreshed style names. A style file written while the session
// runs is otherwise invisible to it until the next session. This also drops
// the shared markdown-file scan cache, so agents, skills and routines
// re-read their directories on their next use. Port of TypeScript SDK
// v0.3.261. ([#673])
func (c *Client) ReloadOutputStyles(ctx context.Context) ([]string, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.reloadOutputStyles()
}

// EnableMcpChannel activates a capability channel on an MCP server. Available
// channels for a given server are advertised in McpServerStatus.Capabilities.
func (c *Client) EnableMcpChannel(ctx context.Context, serverName, channel string) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.enableMcpChannel(serverName, channel)
}

// SupportedAgents returns the list of subagent names available in the session.
func (c *Client) SupportedAgents(ctx context.Context) ([]string, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.supportedAgents()
}

// SupportedCommands returns the names of the slash commands available in the
// session (including plugin-provided commands). It never issues a control
// request: like the TypeScript SDK, it answers from the initialize
// handshake's own command list, kept fresh by any commands_changed push the
// CLI sends mid-session (e.g. skills discovered dynamically as the agent
// works in a subdirectory). Use [Client.SlashCommands] for the full typed
// list (description, argument hint, aliases, and whether the command is
// built into Claude Code) this method derives its names from.
func (c *Client) SupportedCommands(ctx context.Context) ([]string, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.supportedCommands()
}

// SlashCommands returns the full typed slash-command list available in the
// session (including plugin-provided commands and, per [SlashCommand]'s
// Builtin field, which ones are built into Claude Code), the data
// [Client.SupportedCommands] derives its name-only list from. Like
// SupportedCommands, it never issues a control request. Port of TypeScript
// SDK v0.3.277 (SlashCommand.Builtin).
func (c *Client) SlashCommands(ctx context.Context) ([]SlashCommand, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.slashCommands()
}

// PromptSuggestion requests prompt suggestions based on the current
// conversation context and returns them as a list of strings.
func (c *Client) PromptSuggestion(ctx context.Context) ([]string, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.promptSuggestion()
}

// StopAsyncMessage cancels a queued user message by its UUID before it
// reaches execution. It does not report whether the message was still
// queued; [Client.CancelAsyncMessage] does.
func (c *Client) StopAsyncMessage(ctx context.Context, uuid string) error {
	_, err := c.CancelAsyncMessage(ctx, uuid)
	return err
}

// CancelAsyncMessage cancels a queued user message by its UUID before it
// reaches execution, and reports whether the CLI cancelled it. false means
// the message was no longer queued: it already ran, is running, or was never
// sent. The uuid is the one the message was sent with; the CLI echoes it in
// [CommandLifecycleMessage.CommandUUID].
func (c *Client) CancelAsyncMessage(ctx context.Context, uuid string) (bool, error) {
	if c.q == nil {
		return false, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.cancelAsyncMessage(uuid)
}

// SeedReadState seeds the CLI's read-file-state tracker with the given
// entries so Edit-style tools can operate across context compactions
// without first requiring a fresh Read.
func (c *Client) SeedReadState(ctx context.Context, entries []ReadStateEntry) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.seedReadState(entries)
}

// ReconnectMcpServer reconnects a disconnected or failed MCP server.
func (c *Client) ReconnectMcpServer(ctx context.Context, name string) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.reconnectMcpServer(name)
}

// ReadMcpResource reads an MCP Apps "ui://" resource from an MCP server that
// Claude Code has connected, returning its contents (text or base64-encoded
// binary, per the MCP ReadResourceResult shape). The named server must be
// connected and must itself expose MCP Apps UI resources; servers without
// that capability, or one that is disconnected/unknown, return an error.
// In a cloud session, a server on the user's own computer or browser is
// rejected too (TypeScript SDK v0.3.323).
//
// WARNING: This method is alpha/experimental and may change or be removed
// without notice. Port of TypeScript SDK v0.3.280 (readMcpResource, alpha;
// no Python SDK equivalent as of this port).
func (c *Client) ReadMcpResource(ctx context.Context, serverName, uri string) (*McpReadResourceResponse, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.readMcpResource(serverName, uri)
}

// ToggleMcpServer enables or disables an MCP server.
func (c *Client) ToggleMcpServer(ctx context.Context, name string, enabled bool) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.toggleMcpServer(name, enabled)
}

// SetMcpServers updates the set of MCP servers available in the running session.
// Servers included in the map are added or refreshed; servers omitted from the
// map are disconnected. Builtin servers (e.g. "claude-in-chrome") can be added
// even if the CLI was launched without them. SDK MCP servers with resources
// correctly advertise the resources capability so that resource tools are
// injected. Port of TypeScript SDK v0.3.163 and v0.3.166.
//
// Servers from settings files are not affected. A .mcp.json or local-scope
// server of the session's current folder stays up when omitted, unless
// enterprise policy denies it; once a call has named such a server it is the
// caller's, and a later call that omits it removes it. Servers introduced by
// plugins also keep running when omitted (naming one explicitly still
// replaces it). So an empty map does not guarantee a session with no dynamic
// MCP servers when plugins are loaded or the current folder has such
// servers. Documented in TypeScript SDK v0.3.317.
//
// A call replaces the servers added by earlier calls and all in-process SDK
// servers, including any passed in Options.McpServers. Outside a cloud
// session, a call that leaves out a stdio, sse or http server passed in
// Options.McpServers does not disconnect it or list it as removed, unless an
// earlier call named that server; to be able to remove a server later, add
// it with SetMcpServers instead of in Options.McpServers. Because of these
// exceptions, an empty map does not guarantee that a session has no MCP
// servers left. Documented in TypeScript SDK v0.3.323.
func (c *Client) SetMcpServers(ctx context.Context, servers map[string]McpServerConfig) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.setMcpServers(servers)
}

// BackgroundTask moves a running foreground tool call (a Bash command, an
// Agent or Task call) to the background, so the turn goes on without waiting
// for it: the CLI answers the tool call at once and the work keeps running as
// a background task, reported by [BackgroundTasksChangedMessage] and a
// [TaskUpdatedMessage]. toolUseID is the id of the tool_use block. It reports
// whether the CLI backgrounded the call. Paired with
// [MessagePriorityNow], it lets a message sent while a long tool blocks be
// read right away. Observed with Claude Code CLI 2.1.312; the TypeScript
// SDK's backgroundTasks.
func (c *Client) BackgroundTask(ctx context.Context, toolUseID string) (bool, error) {
	if c.q == nil {
		return false, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.backgroundTask(toolUseID)
}

// StopTask stops a running task.
func (c *Client) StopTask(ctx context.Context, taskID string) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.stopTask(taskID)
}

// GetTaskOutput reads the end of one background shell or Monitor task's
// output: at most the last 8 KiB the command wrote, the same tail the
// terminal's /tasks detail view reads. Read-only and starts no model turn, so
// a host can poll it while the task runs and read it once more after the task
// ends. taskID is the task_id from a task_started message or a
// background_tasks_changed update. The output is whatever the command
// printed, escape sequences included; render it as plain text. A non-empty
// [TaskOutput.TaskID] that differs from taskID means the reply was meant for
// another client sharing the session. Port of TypeScript SDK v0.3.287
// (get_task_output; no Python SDK equivalent).
func (c *Client) GetTaskOutput(ctx context.Context, taskID string) (*TaskOutput, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.getTaskOutput(taskID)
}

// RewindFiles rewinds tracked files to their state at a specific user message.
// Requires EnableFileCheckpointing to be set in Options.
func (c *Client) RewindFiles(ctx context.Context, userMessageID string) (*RewindFilesResult, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.rewindFiles(userMessageID)
}

// Reinitialize re-sends the initialize control request and re-delivers any
// pending permission or dialog prompts queued since the last initialization.
// Call this after a transport gap to restore session state without creating a
// new Client. Port of TypeScript SDK v0.3.195.
//
// When a [HookMatcher] sets OnFailure to "block" and the process answering
// does not report honoring it, Reinitialize closes the client and returns a
// [*ConnectionError], as the TypeScript SDK does, so a hook meant to fail
// closed never fails open.
func (c *Client) Reinitialize(ctx context.Context) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	_, err := c.q.initialize()
	if err != nil && c.q.hookOnFailureRefused {
		_ = c.Close()
	}
	return err
}

// RewindConversation rewinds the conversation history to the state at a
// specific user message and sets a durable resume anchor so the rewound
// state persists across reconnects. Port of TypeScript SDK v0.3.186.
func (c *Client) RewindConversation(ctx context.Context, userMessageID string) error {
	if c.q == nil {
		return &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.rewindConversation(userMessageID)
}

// GetUsageExperimental returns session cost, plan rate-limit, and local
// usage-behavior data. The method name signals that the returned data shape
// may change without notice. Equivalent to calling
// [Client.GetUsageExperimentalDetail] with skipBehaviors false. Port of
// TypeScript SDK v0.3.169. ([#350])
func (c *Client) GetUsageExperimental(ctx context.Context) (*UsageDataExperimental, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.getUsageExperimental()
}

// GetUsageExperimentalDetail is like [Client.GetUsageExperimental], but lets
// the caller skip the local-behavior scan: skipBehaviors true skips the scan
// of local transcripts that fills the response's behaviors section, for
// callers that need only the plan rate limits — the scan reads every
// transcript touched in the last seven days. skipBehaviors false (the
// default, and what [Client.GetUsageExperimental] always requests) scans as
// before. This SDK does not currently model the behaviors section of the
// response, so skipping it changes only the cost of the CLI-side scan, not
// the shape of the returned [UsageDataExperimental]. The method name signals
// that the returned data shape may change without notice. Port of
// TypeScript SDK v0.3.261. ([#675])
func (c *Client) GetUsageExperimentalDetail(ctx context.Context, skipBehaviors bool) (*UsageDataExperimental, error) {
	if c.q == nil {
		return nil, &ConnectionError{SDKError: SDKError{Message: "Not connected. Call Connect() first."}}
	}
	return c.q.getUsageExperimentalDetail(skipBehaviors)
}

// GetServerInfo returns server initialization info.
func (c *Client) GetServerInfo() map[string]any {
	if c.q == nil {
		return nil
	}
	return c.q.initializationResult
}

// GetServerCapabilities returns the model capability fields from the CLI
// initialization result. Returns nil when the client is not yet connected.
// The raw initialization data is also available via [Client.GetServerInfo].
func (c *Client) GetServerCapabilities() *ServerCapabilities {
	if c.q == nil || c.q.initializationResult == nil {
		return nil
	}
	caps := &ServerCapabilities{}
	if v, ok := c.q.initializationResult["supportsEffort"].(bool); ok {
		caps.SupportsEffort = v
	}
	if v, ok := c.q.initializationResult["supportsAdaptiveThinking"].(bool); ok {
		caps.SupportsAdaptiveThinking = v
	}
	if v, ok := c.q.initializationResult["supportsFastMode"].(bool); ok {
		caps.SupportsFastMode = v
	}
	if v, ok := c.q.initializationResult["fast_mode_state"].(string); ok {
		caps.FastModeState = FastModeState(v)
	}
	if v, ok := c.q.initializationResult["fast_mode_disabled_reason"].(string); ok {
		caps.FastModeDisabledReason = FastModeDisabledReason(v)
	}
	if levels, ok := c.q.initializationResult["supportedEffortLevels"].([]any); ok {
		for _, l := range levels {
			if s, ok := l.(string); ok {
				caps.SupportedEffortLevels = append(caps.SupportedEffortLevels, Effort(s))
			}
		}
	}
	if paths, ok := c.q.initializationResult["memoryPaths"].([]any); ok {
		for _, p := range paths {
			if s, ok := p.(string); ok {
				caps.MemoryPaths = append(caps.MemoryPaths, s)
			}
		}
	}
	if v, ok := c.q.initializationResult["claude_code_version"].(string); ok {
		caps.ClaudeCodeVersion = v
	}
	if values, ok := c.q.initializationResult["capabilities"].([]any); ok {
		for _, v := range values {
			if s, ok := v.(string); ok {
				caps.Capabilities = append(caps.Capabilities, s)
			}
		}
	}
	if v, ok := c.q.initializationResult["resumes_deferred_tool"].(bool); ok {
		caps.ResumesDeferredTool = v
	}
	return caps
}

// Close disconnects from Claude Code and cleans up resources.
//
// When Connect materialized a SessionStore-backed session into an ephemeral
// CLAUDE_CONFIG_DIR, Close also removes that temp dir (Windows-safe retries).
//
// With the built-in transport, Claude Code is given 5 seconds to exit once
// its input is closed. If it is still running after that (still writing a
// reply, or waiting on background work), it is stopped and that work is
// lost. To let background sub-agents finish first, set
// [Options.WaitForBackgroundAgents] and read [Client.ReceiveResponse] to the
// end before closing.
//
// Close blocks until the mirror batcher (if any) has finished draining.
// In pathological cases — an unhealthy SessionStore adapter, e.g. a
// remote store that hangs — that wait can be up to ~3 minutes. Use
// [CloseContext] to bound the wait with a caller-provided deadline.
func (c *Client) Close() error {
	return c.CloseContext(context.Background())
}

// CloseContext is the cancellable variant of [Close]. When ctx is canceled
// or its deadline expires while the mirror batcher is still draining,
// CloseContext returns immediately and the batcher worker continues in
// the background — pending mirror writes still get a chance to land.
// Subprocess teardown and resume cleanup proceed regardless.
func (c *Client) CloseContext(ctx context.Context) error {
	var err error
	if c.q != nil {
		err = c.q.closeContext(ctx)
		c.q = nil
		c.transport = nil
	} else if c.transport != nil {
		err = c.transport.Close()
		c.transport = nil
	}
	if c.resumeCleanup != nil {
		c.resumeCleanup()
		c.resumeCleanup = nil
	}
	return err
}
