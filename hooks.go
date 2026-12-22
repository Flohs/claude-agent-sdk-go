package claude

import "context"

// HookEvent represents the type of hook event.
type HookEvent string

const (
	HookEventPreToolUse         HookEvent = "PreToolUse"
	HookEventPostToolUse        HookEvent = "PostToolUse"
	HookEventPostToolUseFailure HookEvent = "PostToolUseFailure"
	HookEventUserPromptSubmit   HookEvent = "UserPromptSubmit"
	HookEventStop               HookEvent = "Stop"
	HookEventSubagentStop       HookEvent = "SubagentStop"
	HookEventPreCompact         HookEvent = "PreCompact"
	HookEventNotification       HookEvent = "Notification"
	HookEventSubagentStart      HookEvent = "SubagentStart"
	HookEventPermissionRequest  HookEvent = "PermissionRequest"
	// HookEventTeammateIdle fires when a sub-agent idles waiting for input.
	// Port of TypeScript SDK v0.2.33.
	HookEventTeammateIdle HookEvent = "TeammateIdle"
	// HookEventTaskCompleted fires when a Task-spawned sub-agent completes.
	// Port of TypeScript SDK v0.2.33.
	HookEventTaskCompleted HookEvent = "TaskCompleted"
	// HookEventConfigChange fires when session configuration changes (e.g.
	// permission mode switch, model change). Port of TypeScript SDK v0.2.49.
	HookEventConfigChange HookEvent = "ConfigChange"
	// HookEventElicitation fires when an MCP server requests user input via
	// the MCP elicitation protocol (MCP 2025-11-05). The hook callback can
	// return a response map to provide the input programmatically, skipping
	// any interactive prompt. Port of TypeScript SDK v0.2.76.
	HookEventElicitation HookEvent = "Elicitation"
	// HookEventMessageDisplay fires during assistant message streaming, allowing
	// hooks to transform or hide the displayed text. The Delta field contains
	// newly completed lines since the prior flush. Display-only: the stored
	// message and what the model sees are untouched.
	// Port of TypeScript SDK v0.3.152.
	HookEventMessageDisplay HookEvent = "MessageDisplay"
	// HookEventSessionStart fires at the beginning of a session, before the first
	// user turn. Port of TypeScript SDK v0.3.152.
	HookEventSessionStart HookEvent = "SessionStart"
	// HookEventSessionEnd fires when a session ends.
	HookEventSessionEnd HookEvent = "SessionEnd"
	// HookEventStopFailure fires when the Stop hook itself encounters an error.
	HookEventStopFailure HookEvent = "StopFailure"
	// HookEventPostCompact fires after a context compaction completes.
	HookEventPostCompact HookEvent = "PostCompact"
	// HookEventPostToolBatch fires after a batch of tool calls completes.
	// Unlike PostToolUse (which fires per tool), this fires once for the whole batch.
	HookEventPostToolBatch HookEvent = "PostToolBatch"
	// HookEventPermissionDenied fires when a tool call is blocked by a permission check.
	HookEventPermissionDenied HookEvent = "PermissionDenied"
	// HookEventElicitationResult fires when an MCP server elicitation request
	// completes (complements [HookEventElicitation] which fires when received).
	HookEventElicitationResult HookEvent = "ElicitationResult"
	// HookEventInstructionsLoaded fires when Claude loads a CLAUDE.md or
	// equivalent instructions file during session initialization or directory
	// traversal. Observability only — output is not acted on.
	HookEventInstructionsLoaded HookEvent = "InstructionsLoaded"
	// HookEventCwdChanged fires when the working directory changes during a
	// session. Observability only — output is not acted on.
	HookEventCwdChanged HookEvent = "CwdChanged"
	// HookEventFileChanged fires when a watched file is modified, created, or
	// deleted. Watch paths are registered via the SessionStart hook output.
	// Observability only — output is not acted on.
	HookEventFileChanged HookEvent = "FileChanged"
	// HookEventWorktreeCreate fires when the CLI is creating a git worktree
	// (used in parallel agent and isolated-workspace workflows). The hook
	// callback can supply a custom worktree path via its output.
	HookEventWorktreeCreate HookEvent = "WorktreeCreate"
	// HookEventWorktreeRemove fires when the CLI is removing a git worktree.
	// Observability only — output is not acted on.
	HookEventWorktreeRemove HookEvent = "WorktreeRemove"
	// HookEventUserPromptExpansion fires when a slash command or MCP prompt
	// expands into a full prompt before being sent to the model. Matcher value
	// is the command name (e.g. "build", "test").
	HookEventUserPromptExpansion HookEvent = "UserPromptExpansion"
	// HookEventSetup fires during one-time session initialization triggered by
	// --init-only or the -p --init/--maintenance flags. Matcher value is the
	// trigger type: "init" or "maintenance".
	HookEventSetup HookEvent = "Setup"
	// HookEventTaskCreated fires when a new task is being created (e.g. via
	// the TaskCreate tool). Returning decision:"block" rolls back the creation.
	HookEventTaskCreated HookEvent = "TaskCreated"
	// HookEventDirectoryAdded fires when a new working directory is
	// registered mid-session, via the /add-dir slash command or the SDK's
	// register_repo_root control request. Observability only — output is
	// not acted on. Port of TypeScript SDK v0.3.219.
	HookEventDirectoryAdded HookEvent = "DirectoryAdded"
	// HookEventPreModelSwitch fires before the session's model changes. A
	// hook can allow, deny, or ask the user to confirm the switch via
	// [PreModelSwitchHookOutput]. Port of TypeScript SDK v0.3.251.
	HookEventPreModelSwitch HookEvent = "PreModelSwitch"
	// HookEventPostModelSwitch fires after the session's model changes.
	// Port of TypeScript SDK v0.3.251.
	HookEventPostModelSwitch HookEvent = "PostModelSwitch"
	// HookEventPreSkillShellCommand fires before a shell command written in a
	// skill's or command's text runs, when the skill or command loads. A hook
	// can refuse it via [PreSkillShellCommandHookOutput]. Matcher value is the
	// shell tool (Bash or PowerShell). Port of TypeScript SDK v0.3.332.
	HookEventPreSkillShellCommand HookEvent = "PreSkillShellCommand"
	// HookEventInterrupt fires once when an interrupt ends the main
	// conversation's turn, except where the work goes on by itself or Claude
	// Code is exiting. See [InterruptHookInput]. Its output is ignored.
	// Port of TypeScript SDK v0.3.335.
	HookEventInterrupt HookEvent = "Interrupt"
)

// HookInput represents the input data for a hook callback.
// The map contains fields specific to each hook event type.
// Common fields: session_id, transcript_path, cwd, permission_mode, hook_event_name.
//
// Use [ParseHookInput] to convert a HookInput into a typed struct.
type HookInput map[string]any

// TypedHookInput is a marker interface implemented by all typed hook input structs.
// Use [ParseHookInput] to obtain a TypedHookInput from a raw [HookInput] map.
type TypedHookInput interface {
	hookInputMarker()
}

// BaseHookInput contains fields common to all hook events.
type BaseHookInput struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	PermissionMode string `json:"permission_mode"`
	HookEventName  string `json:"hook_event_name"`
	// PromptID is a UUID that correlates all hook events emitted during a
	// single user prompt with each other and with OpenTelemetry prompt-level
	// spans. The same value is emitted as the prompt.id OTel attribute, so
	// hook output can be joined to OTel traces at prompt grain. Empty until
	// the first user input of the process lifetime; absent on SessionStart.
	// Port of TypeScript SDK v0.3.196.
	PromptID string `json:"prompt_id,omitempty"`
	// Effort is the reasoning effort in effect when the hook fires. Present
	// for hooks that fire within a tool-use context (PreToolUse,
	// PostToolUse, Stop, SubagentStop, etc.) on models that support effort;
	// nil otherwise. Port of Python SDK v0.2.166.
	Effort *HookEffort `json:"effort,omitempty"`
	// Model is the ID of the model in use, including any "[1m]" suffix; in
	// a subagent, the subagent's model. Present on events such as
	// PreToolUse, PostToolUse, PermissionRequest, Stop and SubagentStop, and
	// on SessionStart when known; empty otherwise. Port of TypeScript SDK
	// v0.3.346.
	Model string `json:"model,omitempty"`
	// ContextWindow is the context window of Model. Present on the same
	// events as Model, except SessionStart; nil otherwise. Port of
	// TypeScript SDK v0.3.346.
	ContextWindow *HookContextWindow `json:"context_window,omitempty"`
}

// HookContextWindow is the context window of the model in use when a hook
// fires ([BaseHookInput.ContextWindow]).
type HookContextWindow struct {
	// ContextWindowSize is the size of the model's context window, in tokens.
	ContextWindowSize int `json:"context_window_size"`
}

// HookEffort is the reasoning effort in effect when a hook fires.
type HookEffort struct {
	// Level is the effort level for the current turn (e.g. "low", "high",
	// "max"), after any downgrade for the selected model.
	Level string `json:"level"`
}

// SubagentContext carries optional sub-agent attribution fields.
// Present only when a hook fires from inside a Task-spawned sub-agent.
// The AgentID matches the value emitted by that sub-agent's SubagentStart/SubagentStop hooks.
type SubagentContext struct {
	AgentID   string `json:"agent_id,omitempty"`
	AgentType string `json:"agent_type,omitempty"`
}

// PreToolUseHookInput is the typed input for PreToolUse hook events.
type PreToolUseHookInput struct {
	BaseHookInput
	SubagentContext
	ToolName string `json:"tool_name"`
	// ToolInput contains the tool call arguments. For well-known tools, dedicated
	// typed structs are available (e.g. [ExitPlanModeToolInput] for ExitPlanMode).
	ToolInput map[string]any `json:"tool_input"`
	ToolUseID string         `json:"tool_use_id"`
	// McpServer identifies the MCP server this tool belongs to. Nil for
	// built-in tools. Port of TypeScript SDK v0.3.274.
	McpServer *ToolMcpServerRef `json:"mcp_server,omitempty"`
}

func (*PreToolUseHookInput) hookInputMarker() {}

// PostToolUseHookInput is the typed input for PostToolUse hook events.
type PostToolUseHookInput struct {
	BaseHookInput
	SubagentContext
	ToolName     string         `json:"tool_name"`
	ToolInput    map[string]any `json:"tool_input"`
	ToolResponse any            `json:"tool_response"`
	ToolUseID    string         `json:"tool_use_id"`
	// McpServer identifies the MCP server this tool belongs to. Nil for
	// built-in tools. Port of TypeScript SDK v0.3.274.
	McpServer *ToolMcpServerRef `json:"mcp_server,omitempty"`
	// DurationMs is the tool execution time in milliseconds, excluding
	// permission-prompt and hook time. Nil when not provided. Port of
	// Python SDK v0.2.166.
	DurationMs *int `json:"duration_ms,omitempty"`
}

func (*PostToolUseHookInput) hookInputMarker() {}

// PostToolUseFailureHookInput is the typed input for PostToolUseFailure hook events.
type PostToolUseFailureHookInput struct {
	BaseHookInput
	SubagentContext
	ToolName    string         `json:"tool_name"`
	ToolInput   map[string]any `json:"tool_input"`
	ToolUseID   string         `json:"tool_use_id"`
	Error       string         `json:"error"`
	IsInterrupt bool           `json:"is_interrupt,omitempty"`
	// DurationMs is the tool execution time in milliseconds, excluding
	// permission-prompt and hook time. Nil when not provided. Port of
	// Python SDK v0.2.166.
	DurationMs *int `json:"duration_ms,omitempty"`
}

func (*PostToolUseFailureHookInput) hookInputMarker() {}

// PermissionRequestHookInput is the typed input for PermissionRequest hook events.
type PermissionRequestHookInput struct {
	BaseHookInput
	SubagentContext
	ToolName              string           `json:"tool_name"`
	ToolInput             map[string]any   `json:"tool_input"`
	PermissionSuggestions []map[string]any `json:"permission_suggestions,omitempty"`
}

func (*PermissionRequestHookInput) hookInputMarker() {}

// UserPromptSubmitHookInput is the typed input for UserPromptSubmit hook events.
type UserPromptSubmitHookInput struct {
	BaseHookInput
	Prompt string `json:"prompt"`
	// Source is who authored or injected the prompt. Empty when Claude Code
	// does not send it: payloads may omit it while the field rolls out.
	// Port of TypeScript SDK v0.3.210.
	Source UserPromptSource `json:"source,omitempty"`
	// SessionTitle is the session's title. Empty when there is none.
	// Port of TypeScript SDK v0.3.142.
	SessionTitle string `json:"session_title,omitempty"`
	// Attachments lists the images and documents sent with the prompt. Nil
	// when there are none and from Claude Code versions that predate it.
	// Files that the prompt names by path are not listed. It is a pointer
	// so that UserPromptSubmitHookInput stays comparable. Port of
	// TypeScript SDK v0.3.348.
	Attachments *[]UserPromptAttachment `json:"attachments,omitempty"`
}

// UserPromptSource identifies who authored or injected a prompt, as reported
// in [UserPromptSubmitHookInput.Source]. New values may appear. Port of
// TypeScript SDK v0.3.210.
type UserPromptSource string

const (
	// UserPromptSourceUser is a prompt submitted from the interactive
	// composer.
	UserPromptSourceUser UserPromptSource = "user"
	// UserPromptSourceSDK is a prompt from a non-interactive entrypoint
	// (-p or the Agent SDK).
	UserPromptSourceSDK UserPromptSource = "sdk"
	// UserPromptSourceSystem is another machine-injected turn (peer or
	// channel messages, task notifications, auto-continuation).
	UserPromptSourceSystem UserPromptSource = "system"
	// UserPromptSourceLoopWakeup is a dynamic /loop wakeup.
	UserPromptSourceLoopWakeup UserPromptSource = "loop_wakeup"
	// UserPromptSourceScheduleWakeup is a scheduled-task fire (CronCreate or
	// a cloud scheduled task).
	UserPromptSourceScheduleWakeup UserPromptSource = "schedule_wakeup"
	// UserPromptSourcePollEvent is the poll-event channel's enqueue-time
	// pass: the hook fires when the host submits an event, before its
	// delivery ack exists, and a blocking verdict rejects the event.
	UserPromptSourcePollEvent UserPromptSource = "poll_event"
)

// UserPromptAttachmentType is the kind of a [UserPromptAttachment].
// Port of TypeScript SDK v0.3.348.
type UserPromptAttachmentType string

const (
	// UserPromptAttachmentImage is an image sent with the prompt.
	UserPromptAttachmentImage UserPromptAttachmentType = "image"
	// UserPromptAttachmentDocument is a document sent with the prompt.
	UserPromptAttachmentDocument UserPromptAttachmentType = "document"
)

// UserPromptAttachment is an image or document sent with a prompt, as
// listed in [UserPromptSubmitHookInput.Attachments]. Port of TypeScript SDK
// v0.3.348.
type UserPromptAttachment struct {
	// Type is "image" or "document".
	Type UserPromptAttachmentType `json:"type"`
	// MediaType is the attachment's media type (for example "image/png").
	// Empty when Claude Code does not report one.
	MediaType string `json:"media_type,omitempty"`
	// FilePath is the path of a saved copy of the image. Empty for
	// documents, and for an image that Claude Code could not save.
	FilePath string `json:"file_path,omitempty"`
}

func (*UserPromptSubmitHookInput) hookInputMarker() {}

// BackgroundTaskSummary describes one piece of in-flight background work
// (running/pending or backgrounded) registered in a session, as reported by
// [StopHookInput.BackgroundTasks]. Only the fields relevant to Type are
// populated: Command for "shell" tasks, AgentType for "subagent" tasks,
// Server/Tool for "monitor"/"MCP task" tasks, and Name for "workflow" tasks.
// Not to be confused with [BackgroundTaskInfo], a differently-shaped type
// used by [BackgroundTasksChangedMessage].
// Port of TypeScript SDK sdk.d.ts (undocumented in the changelog prose).
type BackgroundTaskSummary struct {
	ID string `json:"id"`
	// Type is a friendly task-type label (e.g. "shell", "subagent",
	// "monitor", "workflow"). Falls back to the raw discriminant for unknown
	// types.
	Type   string `json:"type"`
	Status string `json:"status"`
	// Description is free-text, capped at 1000 chars; clipped values append
	// an in-string "… [+N chars]" marker.
	Description string `json:"description"`
	// Command is the shell command line. Only present for "shell" tasks.
	Command string `json:"command,omitempty"`
	// AgentType is the subagent type name. Only present for "subagent" tasks.
	AgentType string `json:"agent_type,omitempty"`
	// Server is the MCP server name. Only present for "monitor"/"MCP task" tasks.
	Server string `json:"server,omitempty"`
	// Tool is the MCP tool name. Only present for "monitor"/"MCP task" tasks.
	Tool string `json:"tool,omitempty"`
	// Name is the workflow name. Only present for "workflow" tasks.
	Name string `json:"name,omitempty"`
}

// SessionCronSummary describes one session-scoped cron task (CronCreate,
// ScheduleWakeup, /loop) that will wake the session later, as reported by
// [StopHookInput.SessionCrons].
// Port of TypeScript SDK sdk.d.ts (undocumented in the changelog prose).
type SessionCronSummary struct {
	ID string `json:"id"`
	// Schedule is a cron expression, e.g. "0 9 * * 1-5".
	Schedule string `json:"schedule"`
	// Recurring is false for one-shot wakeups whose cron field encodes a
	// single fire time, true for tasks that re-fire on every match.
	Recurring bool `json:"recurring"`
	// Prompt is the text submitted when the cron fires, capped at 1000
	// chars; clipped values append an in-string "… [+N chars]" marker.
	Prompt string `json:"prompt"`
}

// StopHookInput is the typed input for Stop hook events.
type StopHookInput struct {
	BaseHookInput
	StopHookActive bool `json:"stop_hook_active"`
	// LastAssistantMessage is the text content of the last assistant message
	// before stopping, avoiding the need to read and parse the transcript
	// file. With Options.OutputFormat and a main agent whose tools list
	// omits StructuredOutput, its first line can be the JSON answer.
	LastAssistantMessage string `json:"last_assistant_message,omitempty"`
	// BackgroundTasks lists in-flight background work (running/pending +
	// backgrounded) registered in this session, letting hooks distinguish
	// "session is done" from "session is paused waiting for background work
	// to wake it". Empty when nothing is in flight.
	BackgroundTasks []BackgroundTaskSummary `json:"background_tasks,omitempty"`
	// SessionCrons lists session-scoped cron tasks (CronCreate,
	// ScheduleWakeup, /loop) that will wake this session later. Empty when
	// none are scheduled.
	SessionCrons []SessionCronSummary `json:"session_crons,omitempty"`
}

func (*StopHookInput) hookInputMarker() {}

// SubagentStopHookInput is the typed input for SubagentStop hook events.
type SubagentStopHookInput struct {
	BaseHookInput
	StopHookActive      bool   `json:"stop_hook_active"`
	AgentID             string `json:"agent_id"`
	AgentTranscriptPath string `json:"agent_transcript_path"`
	AgentType           string `json:"agent_type"`
	// LastAssistantMessage is the text content of the subagent's last
	// assistant message before stopping, avoiding the need to read and
	// parse the transcript file. If the subagent ended by reporting through
	// the SubagentHandback tool, this is that report instead. Port of
	// TypeScript SDK v0.3.354 and Python SDK v0.2.202.
	LastAssistantMessage string `json:"last_assistant_message,omitempty"`
	// BackgroundTasks lists in-flight background work (running/pending +
	// backgrounded) registered in the session, as in
	// [StopHookInput.BackgroundTasks]. A pointer so the struct stays
	// comparable; nil when Claude Code did not send it. Port of TypeScript
	// SDK v0.3.354 and Python SDK v0.2.202.
	BackgroundTasks *[]BackgroundTaskSummary `json:"background_tasks,omitempty"`
	// SessionCrons lists session-scoped cron tasks (CronCreate,
	// ScheduleWakeup, /loop) that will wake the session later, as in
	// [StopHookInput.SessionCrons]. A pointer so the struct stays
	// comparable; nil when Claude Code did not send it. Port of TypeScript
	// SDK v0.3.354 and Python SDK v0.2.202.
	SessionCrons *[]SessionCronSummary `json:"session_crons,omitempty"`
}

func (*SubagentStopHookInput) hookInputMarker() {}

// StopHookOutput is the typed output for [HookEventStop] callbacks.
// Returning a non-empty AdditionalContext provides non-error feedback that
// continues the turn instead of halting it. Port of TypeScript SDK v0.3.163.
type StopHookOutput struct {
	// AdditionalContext, when non-empty, is injected as context after the stop
	// decision, continuing the turn instead of halting it.
	AdditionalContext string
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o StopHookOutput) ToHookJSONOutput() HookJSONOutput {
	out := HookJSONOutput{}
	if o.AdditionalContext != "" {
		out["hookSpecificOutput"] = map[string]any{"additionalContext": o.AdditionalContext}
	}
	return out
}

// SubagentStopHookOutput is the typed output for [HookEventSubagentStop] callbacks.
// Returning a non-empty AdditionalContext provides non-error feedback that
// continues the turn instead of halting it. Port of TypeScript SDK v0.3.163.
type SubagentStopHookOutput struct {
	// AdditionalContext, when non-empty, is injected as context after the stop
	// decision, continuing the turn instead of halting it.
	AdditionalContext string
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o SubagentStopHookOutput) ToHookJSONOutput() HookJSONOutput {
	out := HookJSONOutput{}
	if o.AdditionalContext != "" {
		out["hookSpecificOutput"] = map[string]any{"additionalContext": o.AdditionalContext}
	}
	return out
}

// SubagentStartHookInput is the typed input for SubagentStart hook events.
type SubagentStartHookInput struct {
	BaseHookInput
	AgentID   string `json:"agent_id"`
	AgentType string `json:"agent_type"`
}

func (*SubagentStartHookInput) hookInputMarker() {}

// PreCompactHookInput is the typed input for PreCompact hook events.
type PreCompactHookInput struct {
	BaseHookInput
	Trigger            string `json:"trigger"`
	CustomInstructions string `json:"custom_instructions,omitempty"`
}

func (*PreCompactHookInput) hookInputMarker() {}

// NotificationHookInput is the typed input for Notification hook events.
type NotificationHookInput struct {
	BaseHookInput
	Message          string `json:"message"`
	Title            string `json:"title,omitempty"`
	NotificationType string `json:"notification_type"`
}

func (*NotificationHookInput) hookInputMarker() {}

// TeammateIdleHookInput is the typed input for TeammateIdle hook events.
type TeammateIdleHookInput struct {
	BaseHookInput
	SubagentContext
}

func (*TeammateIdleHookInput) hookInputMarker() {}

// TaskCompletedHookInput is the typed input for TaskCompleted hook events.
type TaskCompletedHookInput struct {
	BaseHookInput
	SubagentContext
	TaskID    string `json:"task_id,omitempty"`
	ToolUseID string `json:"tool_use_id,omitempty"`
}

func (*TaskCompletedHookInput) hookInputMarker() {}

// ConfigChangeHookInput is the typed input for ConfigChange hook events.
type ConfigChangeHookInput struct {
	BaseHookInput
	// Changes carries the set of configuration keys that changed with their
	// new values (e.g. {"permission_mode": "acceptEdits"}). The shape is
	// preserved as a raw map to allow forward compatibility with new fields.
	Changes map[string]any `json:"changes,omitempty"`
}

func (*ConfigChangeHookInput) hookInputMarker() {}

// ElicitationHookInput is the typed input for Elicitation hook events.
// Fired when an MCP server requests user input via the MCP elicitation
// protocol (MCP 2025-11-05). Port of TypeScript SDK v0.2.76.
type ElicitationHookInput struct {
	BaseHookInput
	// RequestID is the identifier of the elicitation request.
	RequestID string `json:"request_id,omitempty"`
	// ServerName is the name of the MCP server requesting input.
	ServerName string `json:"server_name,omitempty"`
	// Message is the human-readable prompt from the MCP server.
	Message string `json:"message,omitempty"`
	// RequestedSchema is the JSON schema describing the form fields the server
	// expects the user to fill in. Nil when no schema was provided.
	RequestedSchema map[string]any `json:"requestedSchema,omitempty"`
}

func (*ElicitationHookInput) hookInputMarker() {}

// MessageDisplayHookInput is the typed input for MessageDisplay hook events.
// Fires during assistant message streaming. Delta contains newly completed
// lines since the prior flush. Display-only: the stored message and what the
// model sees are untouched. Port of TypeScript SDK v0.3.152.
type MessageDisplayHookInput struct {
	BaseHookInput
	// TurnID identifies the current conversation turn.
	TurnID string `json:"turn_id"`
	// MessageID identifies the specific message being displayed.
	MessageID string `json:"message_id"`
	// Index is the position of this delta within the message stream.
	Index int `json:"index"`
	// Final indicates this is the last delta for the message.
	Final bool `json:"final"`
	// Delta contains the newly completed lines since the prior flush.
	Delta string `json:"delta"`
}

func (*MessageDisplayHookInput) hookInputMarker() {}

// MessageDisplayHookOutput is the typed output for [HookEventMessageDisplay]
// callbacks. Port of TypeScript SDK v0.3.152.
type MessageDisplayHookOutput struct {
	// DisplayContent, when non-nil, replaces the text shown to the user.
	// Display-only: does not affect the stored message or what the model sees.
	DisplayContent *string
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map suitable
// for returning from a [HookCallback]. Fields with a nil value are omitted.
func (o MessageDisplayHookOutput) ToHookJSONOutput() HookJSONOutput {
	out := HookJSONOutput{}
	if o.DisplayContent != nil {
		out["displayContent"] = *o.DisplayContent
	}
	return out
}

// SessionStartSource identifies how a session was started, for
// [SessionStartHookInput.Source]. Port of TypeScript SDK v0.3.152 (values)
// and v0.3.214 (SessionStartSourceFork).
type SessionStartSource string

const (
	SessionStartSourceStartup SessionStartSource = "startup"
	SessionStartSourceResume  SessionStartSource = "resume"
	SessionStartSourceClear   SessionStartSource = "clear"
	SessionStartSourceCompact SessionStartSource = "compact"
	// SessionStartSourceFork indicates the session began as a fork of another
	// session. Previously reported as SessionStartSourceResume. Port of
	// TypeScript SDK v0.3.214.
	SessionStartSourceFork SessionStartSource = "fork"
)

// SessionStartHookInput is the typed input for SessionStart hook events.
// Fires at session initialization before the first user turn.
// Port of TypeScript SDK v0.3.152.
type SessionStartHookInput struct {
	BaseHookInput
	// Source identifies how the session was started (startup, resume, clear,
	// compact, or fork). Empty when not provided by the CLI.
	Source SessionStartSource `json:"source,omitempty"`
	// SecondsSinceLastResponse is the number of seconds since the resumed
	// transcript's last assistant response. Set only when Source is
	// [SessionStartSourceResume] or [SessionStartSourceFork]. Port of
	// TypeScript SDK v0.3.251.
	SecondsSinceLastResponse *float64 `json:"seconds_since_last_response,omitempty"`
	// ContextTokens is the resumed transcript's last response input +
	// cache_read + cache_creation + output tokens (for a server-side tool
	// loop, its last iteration's window, not the summed totals). Set only
	// when Source is [SessionStartSourceResume] or [SessionStartSourceFork].
	// Port of TypeScript SDK v0.3.251.
	ContextTokens *int `json:"context_tokens,omitempty"`
	// PromptCacheLikelyExpired reports whether SecondsSinceLastResponse
	// exceeds the prompt-cache TTL, so the first request re-caches
	// ContextTokens. Set only when Source is [SessionStartSourceResume] or
	// [SessionStartSourceFork]. Port of TypeScript SDK v0.3.251.
	PromptCacheLikelyExpired *bool `json:"prompt_cache_likely_expired,omitempty"`
	// EstimatedCacheWriteUSD is the estimated cost of re-caching
	// ContextTokens on the session model — the managed modelPricing when
	// set, otherwise list price; excludes the response. Set only when
	// Source is [SessionStartSourceResume] or [SessionStartSourceFork].
	// Port of TypeScript SDK v0.3.251.
	EstimatedCacheWriteUSD *float64 `json:"estimated_cache_write_usd,omitempty"`
	// SessionTitle is the session's title. Empty when there is none.
	// Port of TypeScript SDK v0.3.152.
	SessionTitle string `json:"session_title,omitempty"`
}

func (*SessionStartHookInput) hookInputMarker() {}

// SessionStartHookOutput is the typed output for [HookEventSessionStart]
// callbacks. Port of TypeScript SDK v0.3.152.
type SessionStartHookOutput struct {
	// ReloadSkills, when true, triggers a skill re-scan during session start.
	ReloadSkills bool
	// SessionTitle, when non-empty, sets the session title during initialization.
	SessionTitle string
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o SessionStartHookOutput) ToHookJSONOutput() HookJSONOutput {
	out := HookJSONOutput{}
	if o.ReloadSkills {
		out["reloadSkills"] = true
	}
	if o.SessionTitle != "" {
		out["hookSpecificOutput"] = map[string]any{"sessionTitle": o.SessionTitle}
	}
	return out
}

// PermissionDeniedHookInput is the typed input for PermissionDenied hook events.
// Fires when a tool call is blocked by a permission check.
type PermissionDeniedHookInput struct {
	BaseHookInput
	// ToolName is the name of the tool that was denied.
	ToolName string `json:"tool_name"`
	// ToolInput contains the tool call arguments.
	ToolInput map[string]any `json:"tool_input"`
	// ToolUseID is the ID of the tool use that was denied.
	ToolUseID string `json:"tool_use_id"`
	// Reason is the human-readable reason for the denial.
	Reason string `json:"reason"`
	// DenialReason is the machine-readable denial category.
	DenialReason DenialReason `json:"denial_reason,omitempty"`
}

func (*PermissionDeniedHookInput) hookInputMarker() {}

// PermissionDeniedHookOutput is the typed output for [HookEventPermissionDenied] callbacks.
type PermissionDeniedHookOutput struct {
	// Retry, when true, asks the CLI to retry the permission check.
	Retry bool
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o PermissionDeniedHookOutput) ToHookJSONOutput() HookJSONOutput {
	out := HookJSONOutput{}
	if o.Retry {
		out["retry"] = true
	}
	return out
}

// SessionEndHookInput is the typed input for SessionEnd hook events.
// Fires when a session ends.
type SessionEndHookInput struct {
	BaseHookInput
}

func (*SessionEndHookInput) hookInputMarker() {}

// StopFailureHookInput is the typed input for StopFailure hook events.
// Fires when the Stop hook itself encounters an error.
type StopFailureHookInput struct {
	BaseHookInput
	// Error is the machine-readable reason the Stop hook failed.
	Error AssistantMessageError `json:"error"`
	// ErrorDetails is optional human-readable detail about the failure.
	ErrorDetails string `json:"error_details,omitempty"`
	// LastAssistantMessage is the text content of the last assistant message
	// before stopping.
	LastAssistantMessage string `json:"last_assistant_message,omitempty"`
}

func (*StopFailureHookInput) hookInputMarker() {}

// InterruptSource says who stopped the turn behind an
// [InterruptHookInput]. Port of TypeScript SDK v0.3.335.
type InterruptSource string

const (
	// InterruptSourceUser is a person, and any client request or denial that
	// does not say who sent it, such as an SDK program's interrupt (for
	// example [Client.Interrupt]).
	InterruptSourceUser InterruptSource = "user"
	// InterruptSourceSession is another session's Claude.
	InterruptSourceSession InterruptSource = "session"
	// InterruptSourceSystem is a PermissionRequest hook, a plugin, a
	// permission check, or an app or service that says it acted by itself.
	InterruptSourceSystem InterruptSource = "system"
)

// InterruptReason says what ended the turn behind an [InterruptHookInput].
// Port of TypeScript SDK v0.3.335.
type InterruptReason string

const (
	// InterruptReasonStop is a Stop: Esc, Ctrl+C, or an interrupt request.
	InterruptReasonStop InterruptReason = "stop"
	// InterruptReasonPermissionDenied is a denied permission.
	InterruptReasonPermissionDenied InterruptReason = "permission_denied"
	// InterruptReasonRewind is a return to an earlier message or to edit
	// the prompt.
	InterruptReasonRewind InterruptReason = "rewind"
	// InterruptReasonOther is anything else.
	InterruptReasonOther InterruptReason = "other"
)

// InterruptVia says how the stop behind an [InterruptHookInput] arrived.
// Port of TypeScript SDK v0.3.335.
type InterruptVia string

const (
	// InterruptViaTerminal is a stop at the Claude Code terminal.
	InterruptViaTerminal InterruptVia = "terminal"
	// InterruptViaClient is a request from an app, a phone, an SDK program
	// or a service.
	InterruptViaClient InterruptVia = "client"
)

// InterruptHookInput is the typed input for Interrupt hook events. Fires
// once when an interrupt ends the main conversation's turn, except where
// the work goes on by itself or Claude Code is exiting. The hook's output
// is ignored. Port of TypeScript SDK v0.3.335.
type InterruptHookInput struct {
	BaseHookInput
	// Source is who stopped the turn: user, session, or system.
	Source InterruptSource `json:"source"`
	// Reason is what ended the turn: stop, permission_denied, rewind, or
	// other.
	Reason InterruptReason `json:"reason"`
	// Via is how the stop arrived (terminal or client). Empty when not
	// known.
	Via InterruptVia `json:"via,omitempty"`
}

func (*InterruptHookInput) hookInputMarker() {}

// PostCompactHookInput is the typed input for PostCompact hook events.
// Fires after a context compaction completes.
type PostCompactHookInput struct {
	BaseHookInput
	// Trigger indicates how the compaction was triggered: "manual" or "auto".
	Trigger string `json:"trigger"`
	// CompactSummary is the summary generated by the compaction.
	CompactSummary string `json:"compact_summary"`
}

func (*PostCompactHookInput) hookInputMarker() {}

// PostToolBatchToolCall describes a single tool call in a [PostToolBatchHookInput].
type PostToolBatchToolCall struct {
	ToolName     string         `json:"tool_name"`
	ToolInput    map[string]any `json:"tool_input"`
	ToolUseID    string         `json:"tool_use_id"`
	ToolResponse any            `json:"tool_response,omitempty"`
}

// PostToolBatchHookInput is the typed input for PostToolBatch hook events.
// Fires once after a batch of tool calls completes.
type PostToolBatchHookInput struct {
	BaseHookInput
	// ToolCalls is the list of tool calls that completed in this batch.
	ToolCalls []PostToolBatchToolCall `json:"tool_calls"`
}

func (*PostToolBatchHookInput) hookInputMarker() {}

// ElicitationResultHookInput is the typed input for ElicitationResult hook events.
// Fires when an MCP server elicitation request completes.
type ElicitationResultHookInput struct {
	BaseHookInput
	// McpServerName is the name of the MCP server that initiated elicitation.
	McpServerName string `json:"mcp_server_name"`
	// ElicitationID is the identifier of the elicitation request (optional).
	ElicitationID string `json:"elicitation_id,omitempty"`
	// Mode is the elicitation mode: "form" or "url" (optional).
	Mode string `json:"mode,omitempty"`
	// Action is the user's response: "accept", "decline", or "cancel".
	Action string `json:"action"`
	// Content contains the user-provided form content when Action is "accept" (optional).
	Content map[string]any `json:"content,omitempty"`
}

func (*ElicitationResultHookInput) hookInputMarker() {}

// InstructionsLoadedHookInput is the typed input for InstructionsLoaded hook
// events. Fires when Claude loads a CLAUDE.md or rules file during session
// initialization or directory traversal.
type InstructionsLoadedHookInput struct {
	BaseHookInput
	// FilePath is the absolute path to the loaded instructions file.
	FilePath string `json:"file_path"`
	// MemoryType describes the configuration tier: "User", "Project", "Local",
	// or "Managed".
	MemoryType string `json:"memory_type"`
	// LoadReason explains why the file was loaded: "session_start",
	// "nested_traversal", "path_glob_match", "include", or "compact".
	LoadReason string `json:"load_reason"`
	// Globs lists glob patterns that triggered the load (optional).
	Globs []string `json:"globs,omitempty"`
	// TriggerFilePath is the file whose presence triggered loading (optional).
	TriggerFilePath string `json:"trigger_file_path,omitempty"`
	// ParentFilePath is the file that included this one via an include directive
	// (optional).
	ParentFilePath string `json:"parent_file_path,omitempty"`
}

func (*InstructionsLoadedHookInput) hookInputMarker() {}

// CwdChangedHookInput is the typed input for CwdChanged hook events.
// Fires when the working directory changes during a session.
type CwdChangedHookInput struct {
	BaseHookInput
	// OldCwd is the previous working directory.
	OldCwd string `json:"old_cwd"`
	// NewCwd is the new working directory.
	NewCwd string `json:"new_cwd"`
}

func (*CwdChangedHookInput) hookInputMarker() {}

// FileChangedHookInput is the typed input for FileChanged hook events.
// Fires when a watched file is modified, created, or deleted. Watch paths are
// registered via the SessionStart hook output's WatchPaths field.
type FileChangedHookInput struct {
	BaseHookInput
	// FilePath is the absolute path of the file that changed.
	FilePath string `json:"file_path"`
	// ChangeType describes the change: "modified", "created", or "deleted".
	ChangeType string `json:"change_type"`
}

func (*FileChangedHookInput) hookInputMarker() {}

// DirectoryAddedHookInput is the typed input for DirectoryAdded hook events.
// Fires when a new working directory is registered mid-session.
type DirectoryAddedHookInput struct {
	BaseHookInput
	// Directory is the absolute path of the directory that was added.
	Directory string `json:"directory"`
	// Source describes how the directory was added: "slash_command" for
	// /add-dir, or "register_repo_root" for the SDK control request.
	Source string `json:"source"`
}

func (*DirectoryAddedHookInput) hookInputMarker() {}

// WorktreeCreateHookInput is the typed input for WorktreeCreate hook events.
// Fires when the CLI is about to create a git worktree for a parallel agent
// or isolated workspace. The hook may return a custom worktree path.
type WorktreeCreateHookInput struct {
	BaseHookInput
	// WorktreeName is the proposed name for the new worktree.
	WorktreeName string `json:"worktree_name"`
	// IsolationLevel describes the scope of isolation: "worktree" or "project".
	IsolationLevel string `json:"isolation_level"`
}

func (*WorktreeCreateHookInput) hookInputMarker() {}

// WorktreeCreateHookOutput is the typed output for [HookEventWorktreeCreate]
// callbacks. A non-empty WorktreePath overrides the CLI-chosen worktree
// location.
type WorktreeCreateHookOutput struct {
	// WorktreePath, when non-empty, tells the CLI where to create the worktree.
	// The CLI uses this path instead of its default location.
	WorktreePath string
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o WorktreeCreateHookOutput) ToHookJSONOutput() HookJSONOutput {
	out := HookJSONOutput{}
	if o.WorktreePath != "" {
		out["hookSpecificOutput"] = map[string]any{"worktreePath": o.WorktreePath}
	}
	return out
}

// WorktreeRemoveHookInput is the typed input for WorktreeRemove hook events.
// Fires when the CLI is removing a git worktree. Observability only.
type WorktreeRemoveHookInput struct {
	BaseHookInput
	// WorktreePath is the absolute path of the worktree being removed.
	WorktreePath string `json:"worktree_path"`
}

func (*WorktreeRemoveHookInput) hookInputMarker() {}

// UserPromptExpansionHookInput is the typed input for UserPromptExpansion hook
// events. Fires when a slash command or MCP prompt expands before reaching the
// model. The hook can block the expansion or inject additional context.
type UserPromptExpansionHookInput struct {
	BaseHookInput
	// ExpansionType is "slash_command" or "mcp_prompt".
	ExpansionType string `json:"expansion_type"`
	// CommandName is the name of the slash command or MCP prompt being expanded.
	CommandName string `json:"command_name"`
	// CommandArgs is the raw argument string following the command name.
	CommandArgs string `json:"command_args"`
	// CommandSource describes where the command is defined: "plugin", "user",
	// "project", or "mcp_server".
	CommandSource string `json:"command_source"`
	// Prompt is the full original prompt text (e.g. "/build --flag").
	Prompt string `json:"prompt"`
}

func (*UserPromptExpansionHookInput) hookInputMarker() {}

// UserPromptExpansionHookOutput is the typed output for
// [HookEventUserPromptExpansion] callbacks. Port of TypeScript SDK v0.3.238.
type UserPromptExpansionHookOutput struct {
	// AdditionalContext, when non-empty, is injected as extra context
	// alongside the expansion.
	AdditionalContext string
	// SuppressOriginalPrompt, when true, omits the original prompt from the
	// block message shown to the user. Only meaningful combined with a
	// "block" decision (see [HookOutputKeyDecision]).
	SuppressOriginalPrompt bool
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o UserPromptExpansionHookOutput) ToHookJSONOutput() HookJSONOutput {
	out := HookJSONOutput{}
	specific := map[string]any{}
	if o.AdditionalContext != "" {
		specific["additionalContext"] = o.AdditionalContext
	}
	if o.SuppressOriginalPrompt {
		specific["suppressOriginalPrompt"] = true
	}
	if len(specific) > 0 {
		out["hookSpecificOutput"] = specific
	}
	return out
}

// SetupHookInput is the typed input for Setup hook events. Fires during
// one-time session initialization (--init-only or -p --init/--maintenance).
// Hook output is written to the debug log only; the hook cannot block setup.
type SetupHookInput struct {
	BaseHookInput
	// Trigger is "init" or "maintenance".
	Trigger string `json:"trigger"`
}

func (*SetupHookInput) hookInputMarker() {}

// TaskCreatedHookInput is the typed input for TaskCreated hook events. Fires
// when a new task is being created (e.g. via the TaskCreate tool). Returning
// decision:"block" rolls back the creation.
type TaskCreatedHookInput struct {
	BaseHookInput
	SubagentContext
	// TaskName is the name assigned to the new task.
	TaskName string `json:"task_name"`
	// TaskDescription is the human-readable description of the task.
	TaskDescription string `json:"task_description"`
}

func (*TaskCreatedHookInput) hookInputMarker() {}

// ModelSwitchSource identifies what triggered a model switch, for
// [PreModelSwitchHookInput.Source] and [PostModelSwitchHookInput.Source].
// Port of TypeScript SDK v0.3.251.
type ModelSwitchSource string

const (
	// ModelSwitchSourceCommand is `/model <name>`, the /config Model row, or
	// enabling fast mode when that promotes the model.
	ModelSwitchSourceCommand ModelSwitchSource = "command"
	// ModelSwitchSourcePicker is an interactive model picker.
	ModelSwitchSourcePicker ModelSwitchSource = "picker"
	// ModelSwitchSourceSDK is a headless set_model call (SDK, Remote Control, IDE).
	ModelSwitchSourceSDK ModelSwitchSource = "sdk"
	// ModelSwitchSourceAuto is automatic fallback or other programmatic
	// change. PostModelSwitch only.
	ModelSwitchSourceAuto ModelSwitchSource = "auto"
	// ModelSwitchSourceResume is the model restored while resuming a
	// session. PostModelSwitch only.
	ModelSwitchSourceResume ModelSwitchSource = "resume"
)

// PreModelSwitchHookInput is the typed input for PreModelSwitch hook events.
// Fires before the session's model changes, letting a hook allow, deny, or
// ask the user to confirm the switch. Port of TypeScript SDK v0.3.251.
type PreModelSwitchHookInput struct {
	BaseHookInput
	// FromModel is the resolved model id the session was running before the switch.
	FromModel string `json:"from_model"`
	// ToModel is the resolved model id the session runs after the switch.
	ToModel string `json:"to_model"`
	// RequestedModel is what was asked for: an alias such as "opus", a full
	// model id, or empty for "default".
	RequestedModel string `json:"requested_model,omitempty"`
	// Source is what triggered the switch: command, picker, or sdk.
	Source ModelSwitchSource `json:"source,omitempty"`
	// ContextTokens is the prompt tokens the next request re-sends: the last
	// main-thread response's input + cache_read + cache_creation + output
	// tokens (0 before the first response; for a server-side tool loop, its
	// last iteration's window, not the summed totals).
	ContextTokens int `json:"context_tokens"`
	// PromptCacheWarm reports whether the current model's prompt cache is
	// likely still warm; a switch then forfeits it.
	PromptCacheWarm bool `json:"prompt_cache_warm"`
	// CacheTTL is the current model's prompt-cache TTL: "5m" or "1h".
	CacheTTL string `json:"cache_ttl,omitempty"`
	// EstimatedCacheWriteUSD is the estimated cost of re-caching
	// ContextTokens on ToModel at its cache-write rate — the managed
	// modelPricing when set, otherwise list price; excludes the response.
	EstimatedCacheWriteUSD float64 `json:"estimated_cache_write_usd"`
	// Pricing indicates how EstimatedCacheWriteUSD was priced: "configured"
	// (the managed modelPricing setting), "catalog" (list price), or
	// "default" (ToModel unknown, the default tier was assumed).
	Pricing string `json:"pricing,omitempty"`
}

func (*PreModelSwitchHookInput) hookInputMarker() {}

// PreModelSwitchHookOutput is the typed output for [HookEventPreModelSwitch]
// callbacks. Port of TypeScript SDK v0.3.251.
type PreModelSwitchHookOutput struct {
	// PermissionDecision follows the same contract as PreToolUse: "allow"
	// proceeds (skipping the interactive cache-miss confirm), "deny" cancels
	// the switch, "ask" asks the user to confirm (a headless session
	// refuses instead).
	PermissionDecision string
	// PermissionDecisionReason is the human-readable reason for the decision.
	PermissionDecisionReason string
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o PreModelSwitchHookOutput) ToHookJSONOutput() HookJSONOutput {
	specific := map[string]any{"hookEventName": "PreModelSwitch"}
	if o.PermissionDecision != "" {
		specific["permissionDecision"] = o.PermissionDecision
	}
	if o.PermissionDecisionReason != "" {
		specific["permissionDecisionReason"] = o.PermissionDecisionReason
	}
	return HookJSONOutput{"hookSpecificOutput": specific}
}

// PostModelSwitchHookInput is the typed input for PostModelSwitch hook
// events. Fires after the session's model changes. Port of TypeScript SDK
// v0.3.251.
type PostModelSwitchHookInput struct {
	BaseHookInput
	// FromModel is the resolved model id the session was running before the switch.
	FromModel string `json:"from_model"`
	// ToModel is the resolved model id the session runs after the switch.
	ToModel string `json:"to_model"`
	// RequestedModel is what was asked for: an alias such as "opus", a full
	// model id, or empty for "default".
	RequestedModel string `json:"requested_model,omitempty"`
	// Source is what triggered the switch: command, picker, sdk, auto, or resume.
	Source ModelSwitchSource `json:"source,omitempty"`
	// ContextTokens is the prompt tokens the next request re-sends: the last
	// main-thread response's input + cache_read + cache_creation + output
	// tokens (0 before the first response; for a server-side tool loop, its
	// last iteration's window, not the summed totals).
	ContextTokens int `json:"context_tokens"`
	// PromptCacheWarm reports whether the current model's prompt cache is
	// likely still warm; a switch then forfeits it.
	PromptCacheWarm bool `json:"prompt_cache_warm"`
	// CacheTTL is the current model's prompt-cache TTL: "5m" or "1h".
	CacheTTL string `json:"cache_ttl,omitempty"`
	// EstimatedCacheWriteUSD is the estimated cost of re-caching
	// ContextTokens on ToModel at its cache-write rate — the managed
	// modelPricing when set, otherwise list price; excludes the response.
	EstimatedCacheWriteUSD float64 `json:"estimated_cache_write_usd"`
	// Pricing indicates how EstimatedCacheWriteUSD was priced: "configured"
	// (the managed modelPricing setting), "catalog" (list price), or
	// "default" (ToModel unknown, the default tier was assumed).
	Pricing string `json:"pricing,omitempty"`
}

func (*PostModelSwitchHookInput) hookInputMarker() {}

// PostModelSwitchHookOutput is the typed output for
// [HookEventPostModelSwitch] callbacks. Port of TypeScript SDK v0.3.251.
type PostModelSwitchHookOutput struct {
	// AdditionalContext, when non-empty, reaches the model with the next
	// request the new model serves.
	AdditionalContext string
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o PostModelSwitchHookOutput) ToHookJSONOutput() HookJSONOutput {
	specific := map[string]any{"hookEventName": "PostModelSwitch"}
	if o.AdditionalContext != "" {
		specific["additionalContext"] = o.AdditionalContext
	}
	return HookJSONOutput{"hookSpecificOutput": specific}
}

// SkillShellCommandInvokedBy identifies who started the skill or command
// load behind a [PreSkillShellCommandHookInput]. Port of TypeScript SDK
// v0.3.332.
type SkillShellCommandInvokedBy string

const (
	// SkillShellCommandInvokedByUser is a load the user typed, or one an SDK
	// host sent.
	SkillShellCommandInvokedByUser SkillShellCommandInvokedBy = "user"
	// SkillShellCommandInvokedByClaude is a load by the Skill tool, or by a
	// turn that Claude scheduled.
	SkillShellCommandInvokedByClaude SkillShellCommandInvokedBy = "claude"
	// SkillShellCommandInvokedByOther is anything else, such as a subagent's
	// preload or a channel message, or a load whose origin is not known.
	SkillShellCommandInvokedByOther SkillShellCommandInvokedBy = "other"
)

// PreSkillShellCommandHookInput is the typed input for PreSkillShellCommand
// hook events. Fires before a shell command written in a skill's or
// command's text runs. Port of TypeScript SDK v0.3.332.
type PreSkillShellCommandHookInput struct {
	BaseHookInput
	// ToolName is the shell tool that runs the command: "Bash" or "PowerShell".
	ToolName string `json:"tool_name"`
	// ToolInput holds the command as it would run, with arguments filled
	// in, under the key "command" (see [PreSkillShellCommandHookInput.Command]).
	ToolInput map[string]any `json:"tool_input"`
	// ToolUseID identifies this command. It names no tool call in the transcript.
	ToolUseID string `json:"tool_use_id"`
	// CommandName is the skill or command whose text holds the shell command.
	CommandName string `json:"command_name"`
	// CommandSource is where that skill or command is defined, when known.
	CommandSource string `json:"command_source,omitempty"`
	// InvokedBy is who started the load: user, claude, or other.
	InvokedBy SkillShellCommandInvokedBy `json:"invoked_by"`
}

func (*PreSkillShellCommandHookInput) hookInputMarker() {}

// Command returns the shell command from ToolInput, or "" when absent.
func (i *PreSkillShellCommandHookInput) Command() string {
	return stringField(i.ToolInput, "command")
}

// PreSkillShellCommandHookOutput is the typed output for
// [HookEventPreSkillShellCommand] callbacks. Port of TypeScript SDK v0.3.332.
type PreSkillShellCommandHookOutput struct {
	// PermissionDecision is "allow", "deny", "ask" or "defer". "allow" adds
	// nothing: the command runs unless a hook refuses it. "deny", "ask" and
	// "defer" all keep it from running.
	PermissionDecision string
	// PermissionDecisionReason is the human-readable reason for the decision.
	PermissionDecisionReason string
	// UpdatedInput is never applied: any non-nil value keeps the command
	// from running.
	UpdatedInput map[string]any
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map.
func (o PreSkillShellCommandHookOutput) ToHookJSONOutput() HookJSONOutput {
	specific := map[string]any{"hookEventName": "PreSkillShellCommand"}
	if o.PermissionDecision != "" {
		specific["permissionDecision"] = o.PermissionDecision
	}
	if o.PermissionDecisionReason != "" {
		specific["permissionDecisionReason"] = o.PermissionDecisionReason
	}
	if o.UpdatedInput != nil {
		specific["updatedInput"] = o.UpdatedInput
	}
	return HookJSONOutput{"hookSpecificOutput": specific}
}

// HookContext provides context for hook callbacks.
type HookContext struct {
	Signal any // Reserved for future abort signal support
}

// Well-known keys for [HookJSONOutput].
//
// PreToolUse hooks may return:
//   - [HookOutputKeyDecision] — "approve", "block", or "defer".
//   - [HookOutputKeyReason] — human-readable reason shown to the user on block.
//
// PostToolUse hooks may return, nested under a "hookSpecificOutput" object
// (see [PostToolUseHookOutput] for a typed helper that builds this shape):
//   - [HookOutputKeyUpdatedToolOutput] — replacement value for the tool's
//     output before it reaches the model. Works for any tool type (Bash,
//     Write, MCP tools, …). Supersedes [HookOutputKeyUpdatedMCPToolOutput].
//   - [HookOutputKeyUpdatedMCPToolOutput] — deprecated; use
//     [HookOutputKeyUpdatedToolOutput] instead.
const (
	// HookOutputKeyDecision is the output key for PreToolUse hook permission
	// decisions ("approve", "block", "defer").
	HookOutputKeyDecision = "decision"
	// HookOutputKeyReason is the optional human-readable message shown when a
	// PreToolUse hook blocks a tool call.
	HookOutputKeyReason = "reason"
	// HookOutputKeyUpdatedToolOutput is the PostToolUse output key for
	// replacing a tool's output before the model sees it. Works for any tool
	// type (Bash, Write, MCP servers, …).
	// Port of TypeScript SDK v0.2.121 / Python SDK v0.1.74 PR #911.
	HookOutputKeyUpdatedToolOutput = "updatedToolOutput"
	// HookOutputKeyUpdatedMCPToolOutput is the legacy PostToolUse key for
	// replacing MCP tool output. Deprecated — use
	// [HookOutputKeyUpdatedToolOutput] instead, which works for all tools.
	//
	// Deprecated: use [HookOutputKeyUpdatedToolOutput].
	HookOutputKeyUpdatedMCPToolOutput = "updatedMCPToolOutput"
)

// HookJSONOutput represents the output of a hook callback.
//
// Return nil (or an empty map) to take no action. Use the [HookOutputKey…]
// constants for the well-known keys so callers avoid hard-coding strings:
//
//	// Block a tool call from a PreToolUse hook:
//	return claude.HookJSONOutput{
//	    claude.HookOutputKeyDecision: "block",
//	    claude.HookOutputKeyReason:   "not allowed in this context",
//	}, nil
//
//	// Replace tool output from a PostToolUse hook (or use [PostToolUseHookOutput]):
//	return claude.HookJSONOutput{
//	    "hookSpecificOutput": map[string]any{
//	        "hookEventName":                       "PostToolUse",
//	        claude.HookOutputKeyUpdatedToolOutput: sanitized,
//	    },
//	}, nil
//
// See https://code.claude.com/docs/en/hooks#advanced%3A-json-output
type HookJSONOutput map[string]any

// PostToolUseHookOutput is the typed output for [HookEventPostToolUse] callbacks.
// Use [PostToolUseHookOutput.ToHookJSONOutput] to convert to the [HookJSONOutput] map
// that [HookCallback] must return.
//
// Port of TypeScript SDK v0.2.121, plus AdditionalContext/ClassifierContext from v0.3.236.
type PostToolUseHookOutput struct {
	// UpdatedToolOutput, when non-nil, replaces the tool's output that the model sees.
	// Applies to all tool types (Bash, Write, MCP tools, etc.). Port of TypeScript SDK v0.2.121.
	UpdatedToolOutput any
	// UpdatedMCPToolOutput is deprecated: use UpdatedToolOutput instead.
	// When non-nil and UpdatedToolOutput is nil, replaces the output for MCP tools only.
	//
	// Deprecated: Use UpdatedToolOutput.
	UpdatedMCPToolOutput any
	// AdditionalContext, when non-empty, is injected as extra context for the model
	// alongside the tool's result. Port of TypeScript SDK v0.3.236.
	AdditionalContext string
	// ClassifierContext, when non-empty, is a short host-asserted note about the tool
	// call's result that the auto-mode permission classifier reads alongside that
	// result. Only the classifier inside Claude Code reads it; the API's
	// server-side check does not receive it, so pass on what a person typed
	// as a user message instead. Honored on synchronous hook responses only.
	// Port of TypeScript SDK v0.3.236 and v0.3.347.
	ClassifierContext string
}

// ToHookJSONOutput converts the typed struct to a [HookJSONOutput] map suitable for
// returning from a [HookCallback]. Fields with a nil/empty value are omitted.
func (o PostToolUseHookOutput) ToHookJSONOutput() HookJSONOutput {
	specific := map[string]any{"hookEventName": "PostToolUse"}
	if o.UpdatedToolOutput != nil {
		specific["updatedToolOutput"] = o.UpdatedToolOutput
	}
	if o.UpdatedMCPToolOutput != nil {
		specific["updatedMCPToolOutput"] = o.UpdatedMCPToolOutput
	}
	if o.AdditionalContext != "" {
		specific["additionalContext"] = o.AdditionalContext
	}
	if o.ClassifierContext != "" {
		specific["classifierContext"] = o.ClassifierContext
	}
	return HookJSONOutput{"hookSpecificOutput": specific}
}

// HookCallback is the function type for hook callbacks.
//
// When multiple callbacks match the same event — either via multiple [HookMatcher]
// entries for the same [HookEvent] or multiple callbacks in a single matcher's
// Hooks slice — the CLI dispatches them concurrently. Each callback is invoked in
// its own goroutine from the SDK's perspective (the SDK handles each
// hook_callback control request in a separate goroutine). Callbacks that share
// mutable state must use appropriate synchronisation (e.g. sync.Mutex).
//
// Port of Python SDK v0.2.82 PR #956.
type HookCallback func(ctx context.Context, input HookInput, toolUseID string, hookCtx HookContext) (HookJSONOutput, error)

// HookMatcher configures which hooks run for which events.
//
// # Dispatch order
//
// All matchers registered for a given event are dispatched **concurrently**
// (in parallel). Total execution time is approximately the latency of the
// slowest single hook, not the sum. Registration order does not determine
// execution order, and hooks do not "gate" each other.
//
// This means designs that depend on sequential ordering are not supported.
// For example, a rate-limiter placed first in the list cannot block
// subsequent hooks from starting, because all hooks for the event begin at
// the same time.
type HookMatcher struct {
	// Matcher is a tool name pattern (e.g., "Bash", "Write|MultiEdit|Edit").
	Matcher string
	// Hooks is the list of hook callbacks to run.
	Hooks []HookCallback
	// Timeout in seconds for all hooks in this matcher (default: 60).
	Timeout *float64
	// OnFailure sets what a failure of a callback in this matcher does: the
	// callback returns an error, panics, or returns output the CLI rejects
	// (such as an unknown permissionDecision). Empty (unset) or
	// [HookOnFailureContinue] reports the failure and lets the action go
	// ahead. [HookOnFailureBlock] blocks the action the event guards (a tool
	// call, a permission request, a prompt), so a callback with no opinion
	// must return an empty [HookJSONOutput] and a nil error. Unrecognized
	// output keys are not a failure. Stop, SubagentStop, TaskCompleted and
	// TeammateIdle ignore it, and a PermissionRequest block counts only if it
	// lands before CanUseTool answers.
	//
	// With any value other than empty or [HookOnFailureContinue] (the CLI
	// reads an unknown value as "block"), connecting fails with a
	// [*ConnectionError] when the process answering initialize does not
	// report honoring the option (a CLI that predates it would let the
	// action run), and when the first initialize reports that the session
	// was already running and did not register the hooks. Port of
	// TypeScript SDK v0.3.317 (HookCallbackMatcher.onFailure) and Python SDK
	// v0.2.177 (HookMatcher.on_failure).
	OnFailure HookOnFailure
}

// HookOnFailure is the value of [HookMatcher.OnFailure].
type HookOnFailure string

const (
	// HookOnFailureContinue reports a failed hook callback and lets the
	// action go ahead. It is the CLI's default.
	HookOnFailureContinue HookOnFailure = "continue"
	// HookOnFailureBlock counts a failed hook callback as a block, as for
	// a command hook, so the action the event guards is blocked.
	HookOnFailureBlock HookOnFailure = "block"
)
