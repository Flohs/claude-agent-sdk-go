package claude

import (
	"encoding/json"
	"strings"
)

// Message is the interface implemented by all message types returned from the SDK.
type Message interface {
	messageMarker()
}

// ContentBlock is the interface implemented by all content block types.
type ContentBlock interface {
	contentBlockMarker()
}

// TextBlock represents a text content block.
type TextBlock struct {
	Text string `json:"text"`
}

func (TextBlock) contentBlockMarker() {}

// Base64Source describes a base64-encoded source for image and document content blocks.
type Base64Source struct {
	Type      string `json:"type"`       // "base64"
	MediaType string `json:"media_type"` // e.g. "image/png", "application/pdf", "text/plain"
	Data      string `json:"data"`       // base64-encoded data
}

// Base64Block represents an image or document content block for multimodal messages.
// The Type field distinguishes block kinds: "image" for images, "document" for PDFs and text files.
type Base64Block struct {
	Type   string       `json:"type"` // "image" or "document"
	Source Base64Source `json:"source"`
}

func (Base64Block) contentBlockMarker() {}

// NewTextContent creates a text content block for use with [Client.SendQueryWithContent].
func NewTextContent(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

// NewBase64Content creates a base64-encoded content block for use with [Client.SendQueryWithContent].
// The block type is inferred from the media type: image/* media types produce an "image" block,
// all others (application/pdf, text/plain, text/html, text/csv, etc.) produce a "document" block.
// Both mediaType and base64Data must be non-empty.
func NewBase64Content(mediaType, base64Data string) map[string]any {
	if mediaType == "" {
		panic("claude: NewBase64Content called with empty mediaType")
	}
	if base64Data == "" {
		panic("claude: NewBase64Content called with empty base64Data")
	}
	blockType := "document"
	if strings.HasPrefix(mediaType, "image/") {
		blockType = "image"
	}
	return map[string]any{
		"type": blockType,
		"source": map[string]any{
			"type":       "base64",
			"media_type": mediaType,
			"data":       base64Data,
		},
	}
}

// ThinkingBlock represents a thinking content block.
type ThinkingBlock struct {
	Thinking  string `json:"thinking"`
	Signature string `json:"signature"`
}

func (ThinkingBlock) contentBlockMarker() {}

// ToolUseBlock represents a tool use content block.
type ToolUseBlock struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

func (ToolUseBlock) contentBlockMarker() {}

// ToolResultBlock represents a tool result content block.
type ToolResultBlock struct {
	ToolUseID string `json:"tool_use_id"`
	Content   any    `json:"content,omitempty"` // string | []map[string]any | nil
	IsError   *bool  `json:"is_error,omitempty"`
}

func (ToolResultBlock) contentBlockMarker() {}

// ServerToolName names one of the server-side tools the API can invoke on
// the model's behalf. Callers branch on Name to know which tool was used.
type ServerToolName string

const (
	ServerToolAdvisor                 ServerToolName = "advisor"
	ServerToolWebSearch               ServerToolName = "web_search"
	ServerToolWebFetch                ServerToolName = "web_fetch"
	ServerToolCodeExecution           ServerToolName = "code_execution"
	ServerToolBashCodeExecution       ServerToolName = "bash_code_execution"
	ServerToolTextEditorCodeExecution ServerToolName = "text_editor_code_execution"
	ServerToolSearchRegex             ServerToolName = "tool_search_tool_regex"
	ServerToolSearchBM25              ServerToolName = "tool_search_tool_bm25"
	// ServerToolReadMcpResource is the server tool name for reading a single MCP
	// resource by URI. Port of TypeScript SDK v0.3.186.
	ServerToolReadMcpResource ServerToolName = "read_mcp_resource"
	// ServerToolReadMcpResourceDir is the server tool name for listing MCP
	// resource directory contents by URI. A dedicated tool as of TypeScript SDK
	// v0.3.186; previously a fallback inside ReadMcpResourceTool.
	ServerToolReadMcpResourceDir ServerToolName = "read_mcp_resource_dir"
)

// ServerToolUseBlock represents a server-side tool use (e.g. advisor,
// web_search, web_fetch). These tools execute server-side on the model's
// behalf; the caller never needs to return a result.
type ServerToolUseBlock struct {
	ID    string         `json:"id"`
	Name  ServerToolName `json:"name"`
	Input map[string]any `json:"input"`
}

func (ServerToolUseBlock) contentBlockMarker() {}

// ServerToolResultBlock represents the result of a server-side tool call
// (e.g. advisor_tool_result). Content is the raw payload from the API;
// callers that care about a specific tool's result schema can inspect
// Content["type"].
type ServerToolResultBlock struct {
	ToolUseID string         `json:"tool_use_id"`
	Content   map[string]any `json:"content,omitempty"`
}

func (ServerToolResultBlock) contentBlockMarker() {}

// UserMessage represents a user message.
type UserMessage struct {
	Content         any    `json:"content"` // string | []ContentBlock
	UUID            string `json:"uuid,omitempty"`
	ParentToolUseID string `json:"parent_tool_use_id,omitempty"`
	// ToolUseResult is the tool's own result when Claude Code sent it as a
	// JSON object, which built-in tools usually do. Nil when the result is
	// absent or is not an object; ToolUseResultValue holds it either way.
	ToolUseResult map[string]any `json:"tool_use_result,omitempty"`
	// ToolUseResultValue is the tool's own result as Claude Code sent it:
	// a map[string]any for most built-in tools, a []any for MCP tools, a
	// string for a failed or denied call, or another JSON value. Check its
	// type before reading it. Nil when the message carries no result. It is
	// not marshaled to JSON; ToolUseResult carries the object form. Port of
	// Python SDK v0.2.198 (the TypeScript SDK types the field as unknown).
	ToolUseResultValue any    `json:"-"`
	Timestamp          string `json:"timestamp,omitempty"`
	// IsMeta indicates this message is metadata rather than visible
	// conversation content (e.g. a synthetic message generated internally by
	// the SDK or CLI). Port of TypeScript SDK v0.3.198.
	IsMeta bool `json:"isMeta,omitempty"`
	// IsReplay marks the CLI's echo of a user message it took from stdin,
	// sent when the session runs with the replay-user-messages extra arg
	// (Options.ExtraArgs["replay-user-messages"] = ""). The echo carries the
	// uuid the message was sent with and arrives when the CLI dequeues it,
	// so it is proof the CLI took the prompt; it is not a new message.
	// Observed with Claude Code CLI 2.1.312.
	IsReplay bool `json:"isReplay,omitempty"`
	// Origin identifies what triggered this message (e.g. a direct human
	// prompt vs. a peer relay or task-notification replay). Nil when the CLI
	// omits the field. Port of TypeScript SDK bundled sdk.d.ts
	// (SDKMessageOrigin).
	Origin *MessageOrigin `json:"origin,omitempty"`
	// ToolResultMeta carries classification metadata alongside a
	// tool_use_result (e.g. distinguishing a denied, interrupted, or
	// cancelled tool call). Nil when the CLI omits the field. Port of
	// TypeScript SDK v0.3.216.
	ToolResultMeta *ToolResultMeta `json:"tool_result_meta,omitempty"`
	// PastedContent holds text the user pasted rather than typed, appended
	// after the typed prompt. Each element is parsed the same way Content
	// is (a string, or a []ContentBlock for a structured entry). Nil when
	// the turn had no pasted content or the CLI omits the field. Port of
	// TypeScript SDK v0.3.277.
	PastedContent []any `json:"pasted_content,omitempty"`
	// InlinePastes holds text that is still standing inline in Content,
	// as opposed to PastedContent, which is appended after the typed
	// prompt. Nil when the turn had no inline paste or the CLI omits the
	// field. Port of TypeScript SDK v0.3.277.
	InlinePastes []string `json:"inline_pastes,omitempty"`
	// AgentID is the ID of the subagent that produced this message: the
	// task_id of its task events, unchanged when the subagent is resumed.
	// Empty on main-thread messages and from older CLIs. Port of TypeScript
	// SDK v0.3.290.
	AgentID string `json:"agent_id,omitempty"`
}

func (UserMessage) messageMarker() {}

// ToolResultMeta carries classification metadata alongside a
// tool_use_result, letting consumers distinguish denied, interrupted, or
// cancelled tool calls without string-matching the result text.
//
// Field shape is not present in the TypeScript SDK's public sdk.d.ts as of
// v0.3.216 (also checked sdk-tools.d.ts and bridge.d.ts, and the
// claude-agent-sdk-python source tree — not found in either). It is modeled
// directly from the upstream changelog's prose description only; field
// types are our best-effort interpretation and may need adjustment once a
// typed source becomes available.
type ToolResultMeta struct {
	NonExecutionKind string `json:"non_execution_kind,omitempty"`
	UserFeedback     string `json:"user_feedback,omitempty"`
}

// AssistantMessageError represents possible error types on assistant messages.
type AssistantMessageError string

const (
	AssistantMessageErrorAuthFailed         AssistantMessageError = "authentication_failed"
	AssistantMessageErrorOAuthOrgNotAllowed AssistantMessageError = "oauth_org_not_allowed"
	AssistantMessageErrorAccountOnHold      AssistantMessageError = "account_on_hold"
	AssistantMessageErrorBilling            AssistantMessageError = "billing_error"
	AssistantMessageErrorRateLimit          AssistantMessageError = "rate_limit"
	AssistantMessageErrorOverloaded         AssistantMessageError = "overloaded"
	AssistantMessageErrorInvalidRequest     AssistantMessageError = "invalid_request"
	AssistantMessageErrorModelNotFound      AssistantMessageError = "model_not_found"
	AssistantMessageErrorServer             AssistantMessageError = "server_error"
	AssistantMessageErrorUnknown            AssistantMessageError = "unknown"
	AssistantMessageErrorMaxOutputTokens    AssistantMessageError = "max_output_tokens"
	AssistantMessageErrorCloudCredential    AssistantMessageError = "cloud_credential_error"
	// AssistantMessageErrorVerificationRequired indicates the account needs
	// additional verification before the request can proceed. Port of
	// TypeScript SDK v0.3.268.
	AssistantMessageErrorVerificationRequired AssistantMessageError = "verification_required"
)

// ToolUseMetaEntry holds display-friendly metadata for a single tool call.
// Port of TypeScript SDK v0.3.179.
type ToolUseMetaEntry struct {
	// Name is the human-readable display name for the tool call (e.g. the MCP
	// tool's user-facing label instead of its wire name).
	Name string `json:"name,omitempty"`
	// IconURL is an optional icon URL sourced from the MCP server's directory
	// metadata. Empty when not provided.
	IconURL string `json:"icon_url,omitempty"`
}

// ToolUseMeta maps tool-use IDs to their display-friendly metadata.
// Port of TypeScript SDK v0.3.179.
type ToolUseMeta map[string]ToolUseMetaEntry

// AssistantMessage represents an assistant message with content blocks.
type AssistantMessage struct {
	Content         []ContentBlock        `json:"content"`
	Model           string                `json:"model"`
	ParentToolUseID string                `json:"parent_tool_use_id,omitempty"`
	Error           AssistantMessageError `json:"error,omitempty"`
	Usage           map[string]any        `json:"usage,omitempty"`
	// MessageID is the API-side message identifier (from the nested message
	// object). Empty when not provided by the CLI.
	MessageID string `json:"message_id,omitempty"`
	// SessionID is the session this message belongs to.
	SessionID string `json:"session_id,omitempty"`
	// UUID uniquely identifies this message in the session transcript.
	UUID string `json:"uuid,omitempty"`
	// StopReason is why the model stopped generating (e.g. "end_turn",
	// "tool_use", "max_tokens"). Empty when not provided.
	StopReason string `json:"stop_reason,omitempty"`
	// Aborted is true when this message was truncated by an interrupt/abort
	// before the stream completed: StopReason was never received and Content
	// may end mid-word. False on normally completed messages. Port of
	// TypeScript SDK v0.3.214.
	Aborted bool `json:"aborted,omitempty"`
	// StopDetails contains structured metadata when StopReason is "refusal" or
	// another stop condition that carries additional context. Nil when not
	// provided by the CLI.
	StopDetails map[string]any `json:"stop_details,omitempty"`
	// RequestID is the API request identifier for this message.
	RequestID string `json:"request_id,omitempty"`
	// Timestamp is the ISO-8601 datetime when this message was recorded in the
	// CLI transcript. Empty when not provided by the CLI.
	Timestamp string `json:"timestamp,omitempty"`
	// ToolUseMeta is an optional sidecar carrying display-friendly names and
	// icon URLs for each tool call in Content, keyed by tool-use ID. Nil when
	// not provided by the CLI. Port of TypeScript SDK v0.3.179.
	ToolUseMeta ToolUseMeta `json:"tool_use_meta,omitempty"`
	// ContextUsage is a structured twin of the /context report, carried on
	// the synthetic assistant message that delivers the markdown table. Nil
	// except on /context results from CLIs new enough to attach it; the
	// markdown in Content remains the canonical fallback. Distinct from
	// [Client.GetContextUsage]'s [ContextUsage] return type, which is a
	// different, on-demand control-request/response shape. Port of
	// TypeScript SDK v0.3.232.
	ContextUsage *AssistantContextUsage `json:"context_usage,omitempty"`
	// UsageReport is a structured twin of the /usage report, carried on the
	// synthetic assistant message that delivers its text: the session
	// totals, the plan's usage rows and extra-usage spend, for remote
	// clients that render a card from data. Nil except on /usage results
	// from CLIs new enough to attach it and from claude.ai-subscriber
	// sessions; the text in Content remains the canonical fallback.
	// Experimental — the shape may change upstream. Port of TypeScript SDK
	// v0.3.273.
	UsageReport *AssistantUsageReport `json:"usage_report,omitempty"`
	// UserMessageUUID is the client uuid of the user message that triggered
	// this turn, stamped on the turn's first reply frame only — a turn that
	// produces no stream events still stamps its first assistant message —
	// so a consumer can bind the reply to the send it answers without
	// waiting for the result. Empty on every later frame of the turn, on
	// subagent frames, on synthetic/scheduled (meta) turns, on turns
	// without a client uuid, and from older CLIs. Port of TypeScript SDK
	// v0.3.246.
	UserMessageUUID string `json:"user_message_uuid,omitempty"`
	// UserMessageUUIDs lists the client uuids of every user message this
	// turn's prompt batch has consumed so far, in consumption order — a host
	// that merges several close-together sends into one turn stamps
	// UserMessageUUID with the last member's uuid alone, while this lists
	// every member, so a consumer that sent any of them can bind this
	// message to its own send by finding its uuid anywhere in the list.
	// Always contains UserMessageUUID when either is populated; at most 64
	// entries. Present exactly when UserMessageUUID is, on the same frame;
	// nil from older CLIs (fall back to UserMessageUUID). Port of
	// TypeScript SDK v0.3.259. One exception: over Remote Control, the
	// answer to a slash command sent while a turn is still running carries
	// this list without UserMessageUUID, holding only the command message's
	// uuid, which the turn did not consume (TypeScript SDK v0.3.353).
	UserMessageUUIDs []string `json:"user_message_uuids,omitempty"`
	// ResumeReason explains why this frame's turn is the automatic re-run of
	// a turn a worker restart interrupted: the host's
	// CLAUDE_CODE_RESUME_REASON when it set one (e.g. "host_draining",
	// "checkpoint_restore", "container_recreated"), else "interrupted_turn".
	// Stamped on the same frames as UserMessageUUID. Empty on every other
	// turn and from older CLIs. Port of TypeScript SDK v0.3.268.
	ResumeReason string `json:"resume_reason,omitempty"`
	// RawData contains the full raw message data for forward compatibility
	// with fields not yet modeled by the SDK.
	RawData map[string]any `json:"-"`
	// AgentID is the ID of the subagent that produced this message: the
	// task_id of its task events, unchanged when the subagent is resumed.
	// Empty on main-thread messages and from older CLIs. Port of TypeScript
	// SDK v0.3.290.
	AgentID string `json:"agent_id,omitempty"`
}

// AssistantContextUsageOverLimit describes how far current usage exceeds the
// resolved context window, present only when over it.
type AssistantContextUsageOverLimit struct {
	TokensOver int `json:"tokens_over"`
	// Kind is "hard_limit" when the window is the model's believed limit
	// (the API will refuse past it), or "compaction_window" when it's a
	// compaction-policy window that may or may not coincide with the
	// model's hard limit.
	Kind string `json:"kind"`
}

// Known values of [AssistantContextUsageCategory.ID] and
// [ContextUsageCategory.ID]. A later Claude Code may add values: treat an
// unknown value as absent. Port of TypeScript SDK v0.3.352.
const (
	ContextUsageCategoryIDSystemPrompt        = "system_prompt"
	ContextUsageCategoryIDSystemTools         = "system_tools"
	ContextUsageCategoryIDMCPTools            = "mcp_tools"
	ContextUsageCategoryIDMCPInstructions     = "mcp_instructions"
	ContextUsageCategoryIDMCPToolsDeferred    = "mcp_tools_deferred"
	ContextUsageCategoryIDSystemToolsDeferred = "system_tools_deferred"
	ContextUsageCategoryIDCustomAgents        = "custom_agents"
	ContextUsageCategoryIDMemoryFiles         = "memory_files"
	ContextUsageCategoryIDSkills              = "skills"
	ContextUsageCategoryIDMessages            = "messages"
	ContextUsageCategoryIDAutocompactBuffer   = "autocompact_buffer"
	ContextUsageCategoryIDCompactBuffer       = "compact_buffer"
	ContextUsageCategoryIDFreeSpace           = "free_space"
)

// AssistantContextUsageCategory is one row of the /context usage-by-category
// breakdown.
type AssistantContextUsageCategory struct {
	// ID is which row this is, one of the ContextUsageCategoryID constants.
	// Stable where Name is not: match a particular row on this. Empty from
	// a CLI that predates it; treat an unknown value as absent. Port of
	// TypeScript SDK v0.3.352.
	ID string `json:"id,omitempty"`
	// Name is the display name of the row as the CLI renders it (e.g.
	// "Messages" or "MCP tools (deferred)"); use Kind, not Name, to classify
	// the row.
	Name   string `json:"name"`
	Tokens int    `json:"tokens"`
	// Kind is "used" (occupies the window), "free" (remaining window),
	// "buffer" (compaction reserve), or "deferred" (out-of-window tool
	// schemas, excluded from usage math).
	Kind string `json:"kind"`
}

// AssistantContextUsageMCPTool is one MCP tool's contribution to context
// usage.
type AssistantContextUsageMCPTool struct {
	// Name is the wire tool name, e.g. "mcp__linear__create_issue".
	Name       string `json:"name"`
	ServerName string `json:"server_name"`
	Tokens     int    `json:"tokens"`
}

// AssistantContextUsageMemoryFile is one memory file's contribution to
// context usage.
type AssistantContextUsageMemoryFile struct {
	Path string `json:"path"`
	// Type is the display label of the memory-file source, e.g. "Project" or
	// "User".
	Type   string `json:"type"`
	Tokens int    `json:"tokens"`
}

// AssistantContextUsageAgent is one subagent definition's contribution to
// context usage.
type AssistantContextUsageAgent struct {
	AgentType string `json:"agent_type"`
	// Source is the raw source identifier, e.g. "projectSettings",
	// "userSettings", or "plugin". Built-in agents are excluded.
	Source string `json:"source"`
	Tokens int    `json:"tokens"`
}

// AssistantContextUsageSkill is one skill's contribution to context usage.
type AssistantContextUsageSkill struct {
	Name string `json:"name"`
	// Source is the raw source identifier, e.g. "userSettings", "plugin", or
	// "syncedSkills".
	Source     string `json:"source"`
	PluginName string `json:"plugin_name,omitempty"`
	Tokens     int    `json:"tokens"`
}

// AssistantContextUsage is a structured twin of the /context report,
// carried on [AssistantMessage.ContextUsage]. Evolves additively (new
// optional fields). Port of TypeScript SDK v0.3.232 (SDKContextUsage).
type AssistantContextUsage struct {
	// Model is the main-loop model the usage was computed for.
	Model string `json:"model"`
	// TotalTokens is the estimated tokens in use, unclamped — may exceed
	// RawMaxTokens when over limit.
	TotalTokens int `json:"total_tokens"`
	// RawMaxTokens is the window usage is measured against: the resolved
	// autocompact window (the model's believed limit, or a smaller
	// compaction-policy window).
	RawMaxTokens int `json:"raw_max_tokens"`
	// Percentage is the rounded TotalTokens / RawMaxTokens, 0-100+.
	Percentage int `json:"percentage"`
	// OverLimit is set when TotalTokens exceeds RawMaxTokens.
	OverLimit   *AssistantContextUsageOverLimit   `json:"over_limit,omitempty"`
	Categories  []AssistantContextUsageCategory   `json:"categories"`
	MCPTools    []AssistantContextUsageMCPTool    `json:"mcp_tools"`
	MemoryFiles []AssistantContextUsageMemoryFile `json:"memory_files"`
	Agents      []AssistantContextUsageAgent      `json:"agents"`
	// Skills is nil when no skills contribute tokens.
	Skills []AssistantContextUsageSkill `json:"skills,omitempty"`
}

// AssistantUsageReportSession holds the session's accumulated cost and
// usage, carried on [AssistantUsageReport.Session].
type AssistantUsageReportSession struct {
	TotalCostUSD       float64 `json:"total_cost_usd"`
	TotalAPIDurationMs int     `json:"total_api_duration_ms"`
	TotalDurationMs    int     `json:"total_duration_ms"`
	TotalLinesAdded    int     `json:"total_lines_added"`
	TotalLinesRemoved  int     `json:"total_lines_removed"`
	// ModelUsage reuses the same [ModelUsage] shape as
	// [ResultMessage.ModelUsage], keyed by model name.
	ModelUsage map[string]ModelUsage `json:"model_usage"`
}

// AssistantUsageReportScopeLabel names what a scoped rate-limit row is for.
type AssistantUsageReportScopeLabel struct {
	DisplayName string `json:"display_name"`
}

// AssistantUsageReportScope identifies what a scoped rate-limit row
// measures: a model or a surface, each with the server's display label.
type AssistantUsageReportScope struct {
	Model   *AssistantUsageReportScopeLabel `json:"model,omitempty"`
	Surface *AssistantUsageReportScopeLabel `json:"surface,omitempty"`
}

// AssistantUsageReportLimit is one row of the plan's usage meters, as the
// server sent it: which meters apply, their scope, labels, severity, and
// order are the server's, so a client renders them verbatim and a new
// meter needs no client release.
type AssistantUsageReportLimit struct {
	// Kind is the server's meter kind, e.g. "session", "weekly_all", or
	// "weekly_scoped". Classify a row on this, never on a label.
	Kind string `json:"kind"`
	// Group is the server's row group, e.g. "session" or "weekly"; rows
	// render grouped under it, in the server's order.
	Group string `json:"group"`
	// Percent is the share of the window used, 0-100.
	Percent float64 `json:"percent"`
	// ResetsAt is the ISO 8601 timestamp when the window resets. Empty when
	// the server sent null.
	ResetsAt string `json:"resets_at,omitempty"`
	// Scope is what a scoped row is for. Nil for an unscoped row.
	Scope *AssistantUsageReportScope `json:"scope,omitempty"`
	// Severity is the server's reading of the row for a meter's colour,
	// e.g. "normal", "warning", or "critical". Empty when the server sent
	// none; a client falls back to its own thresholds.
	Severity string `json:"severity,omitempty"`
	// IsActive is the server's headline pick: the row a single-value
	// indicator shows. Nil when the server sent none.
	IsActive *bool `json:"is_active,omitempty"`
}

// AssistantUsageReportExtraUsage is the extra-usage (overage) spend for the
// billing period, when the plan has it. Amounts are in minor units of
// Currency (cents for USD).
type AssistantUsageReportExtraUsage struct {
	// IsEnabled is false while extra usage cannot cover sends.
	IsEnabled    bool     `json:"is_enabled"`
	MonthlyLimit *int     `json:"monthly_limit,omitempty"`
	UsedCredits  *int     `json:"used_credits,omitempty"`
	Utilization  *float64 `json:"utilization,omitempty"`
	Currency     string   `json:"currency,omitempty"`
}

// AssistantUsageReportRateLimits carries the plan's usage rows and
// extra-usage spend from the claude.ai usage endpoint.
type AssistantUsageReportRateLimits struct {
	// Limits are the server's usage rows (the usage endpoint's limits[]),
	// as sent. Nil when the server reported no meters, or when the usage
	// fetch failed and no fallback row could be synthesized from
	// rate-limit response headers.
	Limits []AssistantUsageReportLimit `json:"limits,omitempty"`
	// ExtraUsage is nil when the plan has none.
	ExtraUsage *AssistantUsageReportExtraUsage `json:"extra_usage,omitempty"`
}

// AssistantUsageReport is a structured twin of a /usage result, carried on
// [AssistantMessage.UsageReport]: the session's totals, the plan's usage
// rows as the server sent them, and the extra-usage spend — nothing else
// from the usage body (the get_usage control reply carries the rest).
// Experimental — the shape may change upstream. Port of TypeScript SDK
// v0.3.273 (SDKUsageReport).
type AssistantUsageReport struct {
	Session AssistantUsageReportSession `json:"session"`
	// RateLimits is nil when the CLI could not fetch plan usage rows (no
	// plan on this lane, or a token without the profile scope).
	RateLimits *AssistantUsageReportRateLimits `json:"rate_limits"`
}

func (AssistantMessage) messageMarker() {}

// SystemMessage represents a system message with metadata.
type SystemMessage struct {
	Subtype   string         `json:"subtype"`
	Data      map[string]any `json:"data"`
	Timestamp string         `json:"timestamp,omitempty"`
}

func (SystemMessage) messageMarker() {}

// TaskUsage contains usage statistics for task messages.
type TaskUsage struct {
	TotalTokens int `json:"total_tokens"`
	ToolUses    int `json:"tool_uses"`
	DurationMs  int `json:"duration_ms"`
}

// TaskNotificationStatus represents the status of a task notification.
type TaskNotificationStatus string

const (
	TaskNotificationStatusCompleted TaskNotificationStatus = "completed"
	TaskNotificationStatusFailed    TaskNotificationStatus = "failed"
	TaskNotificationStatusStopped   TaskNotificationStatus = "stopped"
)

// TaskNotificationReason is a machine-readable cause for a task notification,
// set only when a resumed process closed the task. Port of TypeScript SDK
// v0.3.273.
type TaskNotificationReason string

const (
	// TaskNotificationReasonWorkerRestart means the worker process restarted
	// and the resumed process found the task orphaned (always paired with
	// [TaskNotificationStatusStopped]).
	TaskNotificationReasonWorkerRestart TaskNotificationReason = "worker_restart"
	// TaskNotificationReasonUnfinishedAtResume means a resumed process found,
	// in the transcript, a task with no record of its end, and closed it
	// (status [TaskNotificationStatusStopped] or
	// [TaskNotificationStatusFailed]). The task may have stopped earlier with
	// no record. Claude Code starts no turn for this notification. Port of
	// TypeScript SDK v0.3.337.
	TaskNotificationReasonUnfinishedAtResume TaskNotificationReason = "unfinished_at_resume"
)

// TaskStartedMessage is emitted when a task starts.
type TaskStartedMessage struct {
	SystemMessage
	TaskID      string `json:"task_id"`
	Description string `json:"description"`
	UUID        string `json:"uuid"`
	SessionID   string `json:"session_id"`
	ToolUseID   string `json:"tool_use_id,omitempty"`
	TaskType    string `json:"task_type,omitempty"`
	// SubagentType identifies the type of subagent that started this task.
	SubagentType string `json:"subagent_type,omitempty"`
	// TaskDescription is a human-readable description of the task.
	TaskDescription string `json:"task_description,omitempty"`
	// IsBackgrounded reports whether the task was registered in the
	// background (true) or in the foreground with the spawning tool call
	// blocking on it (false). A resumed subagent is usually registered in
	// the background; a later move to the background arrives as a task_updated
	// patch, not a change to this field. Set for local_agent and local_bash
	// tasks. Port of TypeScript SDK v0.3.238.
	IsBackgrounded *bool `json:"is_backgrounded,omitempty"`
	// SpawnDepth is the nesting depth of a spawned subagent (local_agent)
	// task: 1 for a top-level spawn, N+1 when spawned from inside a depth-N
	// agent. Not set on other tasks. Port of TypeScript SDK v0.3.238.
	SpawnDepth *int `json:"spawn_depth,omitempty"`
	// Ambient reports whether this is a housekeeping task the CLI does not
	// surface as user work (every skip_transcript task, plus auto-started
	// live-update watchers); hosts should exclude these from activity
	// indicators. Port of TypeScript SDK v0.3.247.
	Ambient *bool `json:"ambient,omitempty"`
	// RunID identifies one run of the task: equal on every task_* event,
	// background_tasks_changed entry, and saved notification of that run. A
	// resumed task keeps its TaskID and gets a new RunID. Run IDs of one
	// task sort, by plain string comparison, in the order the runs opened.
	// Empty for a task the CLI did not register and from older CLIs. Port of
	// TypeScript SDK v0.3.290.
	RunID string `json:"run_id,omitempty"`
	// ParentTaskID is the TaskID of the subagent (local_agent) task whose
	// agent launched this subagent, shell, monitor, or workflow task. Empty
	// when the launcher is the main thread, has no task ID of its own, or is
	// no longer tracked. Port of TypeScript SDK v0.3.290.
	ParentTaskID string `json:"parent_task_id,omitempty"`
	// WorkflowName is meta.name from the workflow script (e.g. "spec").
	// Set only when TaskType is "local_workflow". Port of TypeScript SDK
	// v0.3.327.
	WorkflowName string `json:"workflow_name,omitempty"`
	// Prompt is text describing what this run was asked. Empty on a subagent
	// run that Claude Code resumed with text of its own (such as a background
	// task's notice): keep the Prompt an earlier TaskStartedMessage for the
	// same TaskID gave. On a run that continues an interrupted turn, it is the
	// task's description. Port of TypeScript SDK v0.3.327.
	Prompt string `json:"prompt,omitempty"`
	// SkipTranscript reports a housekeeping task that consumers should hide
	// from the inline transcript; it may still appear in a tasks panel. Every
	// such task is also Ambient. Nil when the CLI does not send the field.
	// Port of TypeScript SDK v0.3.327.
	SkipTranscript *bool `json:"skip_transcript,omitempty"`
}

// TaskProgressMessage is emitted while a task is in progress.
type TaskProgressMessage struct {
	SystemMessage
	TaskID       string    `json:"task_id"`
	Description  string    `json:"description"`
	Usage        TaskUsage `json:"usage"`
	UUID         string    `json:"uuid"`
	SessionID    string    `json:"session_id"`
	ToolUseID    string    `json:"tool_use_id,omitempty"`
	LastToolName string    `json:"last_tool_name,omitempty"`
	// Summary is an AI-generated progress summary when AgentProgressSummaries
	// is enabled in Options. Summaries are not a heartbeat: see
	// [Options.AgentProgressSummaries].
	Summary string `json:"summary,omitempty"`
	// SubagentType identifies the type of subagent that owns this task.
	SubagentType string `json:"subagent_type,omitempty"`
	// TaskDescription is a human-readable description of the task.
	TaskDescription string `json:"task_description,omitempty"`
	// Blocked indicates the agent was blocked by the auto-mode safety
	// classifier. Port of TypeScript SDK v0.3.199.
	Blocked bool `json:"blocked,omitempty"`
	// RunID identifies one run of the task: equal on every task_* event,
	// background_tasks_changed entry, and saved notification of that run. A
	// resumed task keeps its TaskID and gets a new RunID. Run IDs of one
	// task sort, by plain string comparison, in the order the runs opened.
	// Empty for a task the CLI did not register and from older CLIs. Port of
	// TypeScript SDK v0.3.290.
	RunID string `json:"run_id,omitempty"`
}

// McpResourceLink is a resource_link content block an MCP tool result
// returned, referencing a file by URI rather than embedding its content.
// Carried on [TaskNotificationMessage.ResourceLinks].
type McpResourceLink struct {
	URI         string         `json:"uri"`
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	MimeType    string         `json:"mimeType,omitempty"`
	Size        *int           `json:"size,omitempty"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

// TaskNotificationMessage is emitted when a task completes, fails, or is stopped.
type TaskNotificationMessage struct {
	SystemMessage
	TaskID string                 `json:"task_id"`
	Status TaskNotificationStatus `json:"status"`
	// Reason is a machine-readable cause, set only when a resumed process
	// closed the task. Empty from older CLIs and on ordinary notifications.
	// Port of TypeScript SDK v0.3.273.
	Reason TaskNotificationReason `json:"reason,omitempty"`
	// TaskType is the task's type, as on [TaskStartedMessage]. Set only with
	// [TaskNotificationReasonUnfinishedAtResume], where this process sent no
	// task_started: "local_agent" or "local_workflow". Empty for a shell
	// command or a Monitor, and from older CLIs. Port of TypeScript SDK
	// v0.3.337.
	TaskType   string     `json:"task_type,omitempty"`
	OutputFile string     `json:"output_file"`
	Summary    string     `json:"summary"`
	UUID       string     `json:"uuid"`
	SessionID  string     `json:"session_id"`
	ToolUseID  string     `json:"tool_use_id,omitempty"`
	Usage      *TaskUsage `json:"usage,omitempty"`
	// SubagentType identifies the type of subagent that completed this task.
	SubagentType string `json:"subagent_type,omitempty"`
	// TaskDescription is a human-readable description of the completed task.
	TaskDescription string `json:"task_description,omitempty"`
	// Ambient reports whether this is a housekeeping task the CLI does not
	// surface as user work (every skip_transcript task, plus auto-started
	// live-update watchers); hosts should exclude these from activity
	// indicators. Port of TypeScript SDK v0.3.247.
	Ambient *bool `json:"ambient,omitempty"`
	// ResourceLinks holds the resource_link content blocks from the final
	// result of a backgrounded MCP tool call (task_type mcp_task) that
	// completed — the files it returned by reference — collected before the
	// CLI renders the result as text; a backgrounded task's tool_result is
	// only placeholder text, so this is where a host learns which files that
	// call produced. Join to the originating call via ToolUseID. Same caps as
	// the analogous tool_use_result.resourceLinks field on user messages (at
	// most 50 links, 64 KiB serialized). Nil when the result had none or the
	// task is any other type. Port of TypeScript SDK v0.3.257.
	ResourceLinks []McpResourceLink `json:"resource_links,omitempty"`
	// RunID identifies one run of the task: equal on every task_* event,
	// background_tasks_changed entry, and saved notification of that run. A
	// resumed task keeps its TaskID and gets a new RunID. Run IDs of one
	// task sort, by plain string comparison, in the order the runs opened.
	// Empty for a task the CLI did not register and from older CLIs. Port of
	// TypeScript SDK v0.3.290.
	RunID string `json:"run_id,omitempty"`
	// DurationMs is how long a shell task's command ran, in milliseconds:
	// from its launch, including any time in the foreground before it moved
	// to the background, until it exited or Claude Code stopped it. It can
	// leave out time the computer slept. Nil on other task types, for a
	// command that could not start, that another process started or that
	// runs on another machine, and from older CLIs. Not the same as
	// Usage.DurationMs. Port of TypeScript SDK v0.3.334.
	DurationMs *int `json:"duration_ms,omitempty"`
}

// TaskUpdatedStatus represents the lifecycle status reported in a task_updated patch.
// Port of Python SDK v0.2.101.
type TaskUpdatedStatus string

const (
	TaskUpdatedStatusPending   TaskUpdatedStatus = "pending"
	TaskUpdatedStatusRunning   TaskUpdatedStatus = "running"
	TaskUpdatedStatusPaused    TaskUpdatedStatus = "paused"
	TaskUpdatedStatusCompleted TaskUpdatedStatus = "completed"
	TaskUpdatedStatusFailed    TaskUpdatedStatus = "failed"
	TaskUpdatedStatusKilled    TaskUpdatedStatus = "killed"
)

// TerminalTaskStatuses is the set of [TaskUpdatedStatus] values that indicate
// a task has finished. A background task may reach a terminal state only via a
// task_updated message (with no accompanying TaskNotificationMessage); callers
// tracking active tasks should check this set to avoid hanging.
// Port of Python SDK v0.2.101.
var TerminalTaskStatuses = map[TaskUpdatedStatus]bool{
	TaskUpdatedStatusCompleted: true,
	TaskUpdatedStatusFailed:    true,
	TaskUpdatedStatusKilled:    true,
	// "stopped" appears in TaskNotificationMessage.Status but may also surface
	// in task_updated patches; include it for cross-vocabulary completeness.
	"stopped": true,
}

// TaskUpdatedMessage is emitted as a system/task_updated event when a
// background task's state changes. Background tasks may report a terminal
// state only via this message — with no accompanying
// [TaskNotificationMessage] — so consumers tracking active tasks must check
// [TerminalTaskStatuses] on this message to avoid hanging.
// Port of Python SDK v0.2.101.
type TaskUpdatedMessage struct {
	SystemMessage
	// TaskID is the identifier of the task that changed.
	TaskID string `json:"task_id"`
	// Patch contains the changed fields (e.g. {"status": "completed"}).
	Patch map[string]any `json:"patch"`
	// Status is extracted from Patch["status"] for convenience. Empty when
	// the patch does not contain a status change.
	Status TaskUpdatedStatus `json:"status,omitempty"`
	// SessionID is the session this event belongs to.
	SessionID string `json:"session_id,omitempty"`
	// UUID uniquely identifies this event.
	UUID string `json:"uuid,omitempty"`
	// RunID identifies one run of the task: equal on every task_* event,
	// background_tasks_changed entry, and saved notification of that run. A
	// resumed task keeps its TaskID and gets a new RunID. Run IDs of one
	// task sort, by plain string comparison, in the order the runs opened.
	// Empty for a task the CLI did not register and from older CLIs. Port of
	// TypeScript SDK v0.3.290.
	RunID string `json:"run_id,omitempty"`
}

// CommandLifecycleState is the lifecycle state of a queued command reported
// by a [CommandLifecycleMessage].
// Port of TypeScript SDK v0.3.206.
type CommandLifecycleState string

const (
	CommandLifecycleStateQueued    CommandLifecycleState = "queued"
	CommandLifecycleStateStarted   CommandLifecycleState = "started"
	CommandLifecycleStateCompleted CommandLifecycleState = "completed"
	CommandLifecycleStateCancelled CommandLifecycleState = "cancelled"
	CommandLifecycleStateDiscarded CommandLifecycleState = "discarded"
	// CommandLifecycleStateRefused is a command the CLI declined to run.
	// Accepted by Claude Desktop 3.6556.2's lifecycle parser.
	CommandLifecycleStateRefused CommandLifecycleState = "refused"
)

// CommandLifecycleMessage reports the lifecycle state of a previously-queued
// command. Claude Code CLI 2.1.312 sends it as a top-level command_lifecycle
// frame; older CLIs sent it as a system/command_lifecycle event, which is
// still parsed. CommandUUID identifies the queued message this event pertains
// to. A Cancelled state
// may result from an explicit cancel or from the turn that would have
// consumed the command dying (e.g. a ResultMessage with TerminalReason
// "tool_deferred_unavailable", "turn_setup_failed", "api_error",
// "malformed_tool_use_exhausted", "budget_exhausted", or
// "structured_output_retry_exhausted") — such turns previously reported
// "completed" for commands they consumed.
// Port of TypeScript SDK v0.3.204-v0.3.206.
type CommandLifecycleMessage struct {
	SystemMessage
	// CommandUUID is the uuid of the queued command this event reports on:
	// the uuid the user message was sent with.
	CommandUUID string `json:"command_uuid"`
	// UUID is this event's own id. Empty from CLIs that sent the system
	// subtype, where uuid carried the command's id instead.
	UUID string `json:"uuid,omitempty"`
	// State is the lifecycle state of the command.
	State CommandLifecycleState `json:"state"`
	// SessionID is the session this event belongs to.
	SessionID string `json:"session_id,omitempty"`
}

// BackgroundTaskInfo describes one live background task in a
// [BackgroundTasksChangedMessage] payload.
// Port of TypeScript SDK v0.3.203.
type BackgroundTaskInfo struct {
	TaskID      string `json:"task_id"`
	TaskType    string `json:"task_type"`
	Description string `json:"description"`
	// Ambient reports whether this is a housekeeping task the CLI does not
	// surface as user work (every skip_transcript task, plus auto-started
	// live-update watchers); hosts should exclude these from activity
	// indicators. Port of TypeScript SDK v0.3.247.
	Ambient *bool `json:"ambient,omitempty"`
	// RunID identifies one run of the task: equal on every task_* event,
	// background_tasks_changed entry, and saved notification of that run. A
	// resumed task keeps its TaskID and gets a new RunID. Run IDs of one
	// task sort, by plain string comparison, in the order the runs opened.
	// Empty for a task the CLI did not register and from older CLIs. Port of
	// TypeScript SDK v0.3.290.
	RunID string `json:"run_id,omitempty"`
	// ParentTaskID is the TaskID of the subagent (local_agent) task whose
	// agent launched this subagent, shell, monitor, or workflow task. Empty
	// when the launcher is the main thread, has no task ID of its own, or is
	// no longer tracked. Port of TypeScript SDK v0.3.290.
	ParentTaskID string `json:"parent_task_id,omitempty"`
	// SubagentType is the agent type of a local_agent task, such as
	// "general-purpose" or a custom agent's name; "main-session" for a
	// backgrounded main session. Empty on other tasks and from older CLIs.
	// Port of TypeScript SDK v0.3.293.
	SubagentType string `json:"subagent_type,omitempty"`
}

// BackgroundTasksChangedMessage is emitted as a system/background_tasks_changed
// event whenever background-task membership changes (a start, a completion, a
// kill, or a foreground agent being backgrounded) or an entry's Ambient flag
// flips. Unlike the
// [TaskStartedMessage]/[TaskNotificationMessage] edge bookends, this is a level
// signal — Tasks is the full set of live background tasks after the change, so
// consumers tracking "is background work running" should replace their tracked
// set with Tasks on every message rather than pairing edges, ensuring a missed
// bookend cannot wedge a stale indicator. The level is per-process: nothing is
// emitted at startup, so consumers must reset to the empty set whenever the
// session's CLI process (re)starts and let the next message repopulate it.
// Port of TypeScript SDK v0.3.203.
type BackgroundTasksChangedMessage struct {
	SystemMessage
	// Tasks is every live background task after the change. REPLACE
	// semantics: swap your tracked set for this payload.
	Tasks []BackgroundTaskInfo `json:"tasks"`
	// UUID uniquely identifies this event.
	UUID string `json:"uuid,omitempty"`
	// SessionID is the session this event belongs to.
	SessionID string `json:"session_id,omitempty"`
}

// TaskStatus represents the lifecycle state of a task managed by the Task tools.
type TaskStatus string

const (
	TaskStatusPending    TaskStatus = "pending"
	TaskStatusInProgress TaskStatus = "in_progress"
	TaskStatusCompleted  TaskStatus = "completed"
	TaskStatusDeleted    TaskStatus = "deleted"
)

// ExitPlanModeToolInput is the typed input for the ExitPlanMode tool.
// Accessible from [PreToolUseHookInput].ToolInput when ToolName is "ExitPlanMode".
// Port of TypeScript SDK v0.2.76.
type ExitPlanModeToolInput struct {
	// PlanFilePath is the filesystem path of the plan file written during plan
	// mode, if the user requested saving the plan. Empty string when no file
	// was written.
	PlanFilePath string `json:"planFilePath,omitempty"`
}

// NotebookEditOperation specifies which edit operation to perform on a notebook cell.
// Port of TypeScript SDK v0.3.191.
type NotebookEditOperation string

const (
	// NotebookEditOperationReplace replaces the content of an existing cell.
	NotebookEditOperationReplace NotebookEditOperation = "replace"
	// NotebookEditOperationInsert inserts a new cell before the target cell.
	NotebookEditOperationInsert NotebookEditOperation = "insert"
	// NotebookEditOperationInsertAfter inserts a new cell after the target cell.
	NotebookEditOperationInsertAfter NotebookEditOperation = "insert_after"
	// NotebookEditOperationDelete deletes the target cell.
	NotebookEditOperationDelete NotebookEditOperation = "delete"
)

// NotebookEditToolInput is the typed input for the NotebookEdit tool.
// Accessible from [PreToolUseHookInput].ToolInput when ToolName is "NotebookEdit".
// Port of TypeScript SDK v0.3.191.
type NotebookEditToolInput struct {
	// NotebookPath is the filesystem path to the Jupyter notebook file.
	NotebookPath string `json:"notebook_path"`
	// CellID identifies the target cell by its notebook-assigned identifier.
	CellID string `json:"cell_id"`
	// EditMode specifies the operation to perform on the cell.
	EditMode NotebookEditOperation `json:"edit_mode"`
	// NewSource is the replacement source text. Required for replace, insert, and insert_after.
	NewSource string `json:"new_source,omitempty"`
	// CellType is the type of cell to create ("code" or "markdown"). Used for insert/insert_after.
	CellType string `json:"cell_type,omitempty"`
}

// NotebookEditResult is the result returned by the NotebookEdit tool.
// Port of TypeScript SDK v0.3.191.
type NotebookEditResult struct {
	// OldSource contains the prior cell content before the edit. Present only for
	// replace and delete operations; empty for insert and insert_after.
	OldSource string `json:"old_source,omitempty"`
}

// SendFeedbackInput is the typed input for the SendFeedback tool.
// Accessible from [PreToolUseHookInput].ToolInput when ToolName is "SendFeedback".
// Port of TypeScript SDK v0.3.214.
type SendFeedbackInput struct {
	// Type classifies the feedback: "bug", "idea", or "missing_capability".
	Type string `json:"type"`
	// Title is a short, specific one-line summary of the issue.
	Title string `json:"title"`
	// Details is a factual, reproducible report: what was attempted, what
	// happened, exact error text if short, repro steps.
	Details string `json:"details"`
	// Area is an optional short tag naming the part of Claude Code this is
	// about (e.g. "hooks config", "/help", "file editing").
	Area string `json:"area,omitempty"`
}

// SendFeedbackOutput is the result returned by the SendFeedback tool.
// Accessible from [PostToolUseHookInput].ToolResponse when ToolName is
// "SendFeedback" (decode the map[string]any with json.Marshal/Unmarshal, as
// with [NotebookEditResult]). Port of TypeScript SDK v0.3.214.
type SendFeedbackOutput struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// SkillProposal describes a single proposed new or improved skill, part of
// [ProposeSkillsInput.Proposals]. Port of TypeScript SDK v0.3.214.
type SkillProposal struct {
	// Name is the kebab-case skill slug.
	Name string `json:"name"`
	// Kind is "new" or "improvement".
	Kind string `json:"kind"`
	// Target is the existing skill name to amend. Required when Kind is
	// "improvement"; empty for "new".
	Target string `json:"target,omitempty"`
	// Description is the one-line summary shown on the review card.
	Description string `json:"description"`
	// Evidence lists memory file paths where this procedure was observed.
	Evidence []string `json:"evidence,omitempty"`
	// SkillMd is the complete SKILL.md draft (frontmatter + body), for a
	// new skill or a full rewrite. When the user saves, the body below the
	// frontmatter becomes the skill's entire instructions and the name and
	// description come from the fields above; other frontmatter keys are not
	// kept. For an improvement it replaces the existing SKILL.md entirely.
	// Empty when the proposal carries Edits instead (TypeScript SDK
	// v0.3.324, which made it optional).
	SkillMd string `json:"skillMd,omitempty"`
	// Edits, for an improvement and in place of SkillMd, are changes to the
	// skill's current SKILL.md, applied in order (1-100 of them). They apply
	// to that file as it is now, not to an earlier proposal; the review card
	// shows the whole updated file. The name and description come from the
	// fields above, not from the frontmatter. Port of TypeScript SDK
	// v0.3.324.
	Edits []SkillMdEdit `json:"edits,omitempty"`
}

// SkillMdEdit is one change in [SkillProposal.Edits]. Port of TypeScript SDK
// v0.3.324.
type SkillMdEdit struct {
	// OldString is the text to replace. It must occur exactly once in that
	// SKILL.md.
	OldString string `json:"old_string"`
	// NewString is the text to put in its place.
	NewString string `json:"new_string"`
}

// ProposeSkillsInput is the typed input for the ProposeSkills tool.
// Accessible from [PreToolUseHookInput].ToolInput when ToolName is
// "ProposeSkills". Upstream models Proposals as a 1-3 item tuple union; a Go
// slice is sufficient. Port of TypeScript SDK v0.3.214.
type ProposeSkillsInput struct {
	Proposals []SkillProposal `json:"proposals"`
}

// ProposeSkillsOutput is the result returned by the ProposeSkills tool.
// Accessible from [PostToolUseHookInput].ToolResponse when ToolName is
// "ProposeSkills" (decode the map[string]any with json.Marshal/Unmarshal, as
// with [NotebookEditResult]). Port of TypeScript SDK v0.3.214.
type ProposeSkillsOutput struct {
	// ProposalCount is the number of proposals shown on the review card.
	ProposalCount int `json:"proposalCount"`
}

// ProposeGoalInput is the typed input for the goal tool. Accessible from
// [PreToolUseHookInput].ToolInput when ToolName is "SetGoal" (the tool's
// name as of TypeScript SDK v0.3.326) or "ProposeGoal" (older CLIs). Port of
// TypeScript SDK v0.3.227.
type ProposeGoalInput struct {
	// Condition is the completion condition to set, written so a
	// separate evaluator can verify it from the conversation (e.g. "all
	// tests in test/auth pass (bun test exits 0)"). At most 500 characters.
	Condition string `json:"condition"`
	// AskUser controls whether the user is asked for approval before the
	// goal is set. Upstream defaults this to true (an approval dialog is
	// shown) when omitted; false sets the goal directly, with a visible
	// notice in the transcript, and is only used when the user's own words
	// in the conversation stated the outcome directly. While a goal is
	// active the dialog is shown whatever this says (TypeScript SDK
	// v0.3.326).
	AskUser bool `json:"ask_user,omitempty"`
}

// ProposeGoalOutput is the result returned by the goal tool. Accessible from
// [PostToolUseHookInput].ToolResponse when ToolName is "SetGoal" or, on older
// CLIs, "ProposeGoal" (decode the map[string]any with json.Marshal/Unmarshal, as
// with [NotebookEditResult]). Port of TypeScript SDK v0.3.227.
type ProposeGoalOutput struct {
	// Condition is the condition shown to the user for approval, or set
	// directly.
	Condition string `json:"condition"`
	// AskUser is true when the user was asked for approval, false when the
	// goal was set directly.
	AskUser bool `json:"askUser"`
}

// SkillToolOutput is the result returned by the Skill tool.
// Accessible from [PostToolUseHookInput].ToolResponse when ToolName is "Skill"
// (decode the map[string]any with json.Marshal/Unmarshal, as with [NotebookEditResult]).
// Port of TypeScript SDK v0.3.218 — unlike most other TS-only wire types in
// this file, this struct does not appear in the published
// @anthropic-ai/claude-agent-sdk@0.3.220 npm package's bundled sdk-tools.d.ts
// (checked, no "Skill" occurrence at all); modeled directly from the upstream
// changelog's prose description only, so the field is a best-effort
// interpretation and may need revision once a typed source is available,
// consistent with how issue #530 (ToolResultMeta) handled the same situation.
type SkillToolOutput struct {
	// Background is true when the skill was dispatched as a detached
	// background agent (a "forked" skill) rather than run inline.
	Background bool `json:"background,omitempty"`
}

// BashToolOutput is the result returned by the Bash tool.
// Accessible from [PostToolUseHookInput].ToolResponse when ToolName is "Bash"
// (decode the map[string]any with json.Marshal/Unmarshal, as with [NotebookEditResult]).
// Port of TypeScript SDK v0.3.210, v0.3.227 and v0.3.314.
type BashToolOutput struct {
	// TimedOutAfterMs is set when the command was auto-backgrounded after
	// exceeding its timeout, giving the elapsed time in milliseconds at the
	// point of backgrounding. Nil when the command completed normally.
	TimedOutAfterMs *int `json:"timedOutAfterMs,omitempty"`
	// BackgroundEndsWithFinalResponse is true when this backgrounded command
	// is owned by a synchronous subagent and is therefore terminated when
	// that agent gives its final response. Nil when the command survives the
	// call that started it (main loop, async subagents).
	BackgroundEndsWithFinalResponse *bool `json:"backgroundEndsWithFinalResponse,omitempty"`
	// BackgroundWakesOwner is true when the subagent that owns this
	// backgrounded command parks until the command ends and is woken by its
	// completion. Nil when not set or from older CLIs. Port of TypeScript SDK
	// v0.3.314.
	BackgroundWakesOwner *bool `json:"backgroundWakesOwner,omitempty"`
}

// TaskCreateInput is the input schema for the TaskCreate tool.
type TaskCreateInput struct {
	Subject     string         `json:"subject"`
	Description string         `json:"description"`
	ActiveForm  string         `json:"activeForm,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

// TaskCreateOutput is the output schema for the TaskCreate tool.
type TaskCreateOutput struct {
	Task struct {
		ID      string `json:"id"`
		Subject string `json:"subject"`
	} `json:"task"`
	// TaskDescription is the task's description as saved (task.description
	// on the wire). It can differ from the tool_use input when Claude Code
	// corrects a malformed call or a PreToolUse hook changes the input.
	// Empty from older Claude Code versions. It is a sibling of Task rather
	// than a field of it so that the anonymous Task struct type stays
	// unchanged. Port of TypeScript SDK v0.3.317.
	TaskDescription string `json:"-"`
}

// taskCreateOutputWire is the wire shape of [TaskCreateOutput].
type taskCreateOutputWire struct {
	Task struct {
		ID          string `json:"id"`
		Subject     string `json:"subject"`
		Description string `json:"description,omitempty"`
	} `json:"task"`
}

// UnmarshalJSON decodes the wire shape, filling TaskDescription from
// task.description.
func (o *TaskCreateOutput) UnmarshalJSON(data []byte) error {
	var w taskCreateOutputWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	o.Task.ID = w.Task.ID
	o.Task.Subject = w.Task.Subject
	o.TaskDescription = w.Task.Description
	return nil
}

// MarshalJSON encodes the wire shape, writing TaskDescription as
// task.description when set.
func (o TaskCreateOutput) MarshalJSON() ([]byte, error) {
	var w taskCreateOutputWire
	w.Task.ID = o.Task.ID
	w.Task.Subject = o.Task.Subject
	w.Task.Description = o.TaskDescription
	return json.Marshal(w)
}

// TaskGetInput is the input schema for the TaskGet tool.
type TaskGetInput struct {
	TaskID string `json:"taskId"`
}

// TaskGetOutput is the output schema for the TaskGet tool. Task is nil when
// no task matches the requested ID.
type TaskGetOutput struct {
	Task *struct {
		ID          string     `json:"id"`
		Subject     string     `json:"subject"`
		Description string     `json:"description"`
		Status      TaskStatus `json:"status"`
		Blocks      []string   `json:"blocks"`
		BlockedBy   []string   `json:"blockedBy"`
	} `json:"task"`
}

// TaskUpdateInput is the input schema for the TaskUpdate tool.
type TaskUpdateInput struct {
	TaskID       string     `json:"taskId"`
	Subject      string     `json:"subject,omitempty"`
	Description  string     `json:"description,omitempty"`
	ActiveForm   string     `json:"activeForm,omitempty"`
	Status       TaskStatus `json:"status,omitempty"`
	AddBlocks    []string   `json:"addBlocks,omitempty"`
	AddBlockedBy []string   `json:"addBlockedBy,omitempty"`
	Owner        string     `json:"owner,omitempty"`
}

// TaskUpdateOutput is the output schema for the TaskUpdate tool.
type TaskUpdateOutput struct {
	Success       bool     `json:"success"`
	TaskID        string   `json:"taskId"`
	UpdatedFields []string `json:"updatedFields"`
	Error         string   `json:"error,omitempty"`
	StatusChange  *struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"statusChange,omitempty"`
}

// TaskListInput is the input schema for the TaskList tool. The CLI accepts
// no parameters; the struct exists for symmetry with the other Task tool
// schemas.
type TaskListInput struct{}

// TaskListOutput is the output schema for the TaskList tool.
type TaskListOutput struct {
	Tasks []struct {
		ID        string     `json:"id"`
		Subject   string     `json:"subject"`
		Status    TaskStatus `json:"status"`
		Owner     string     `json:"owner,omitempty"`
		BlockedBy []string   `json:"blockedBy"`
	} `json:"tasks"`
}

// AgentOutputStatus discriminates the shape of the structured result payload
// for the subagent-spawning "Agent" tool, which appears on the wire as
// "Task" (distinct from the task-management TaskCreate/TaskGet/TaskUpdate/
// TaskList family above). Port of TypeScript SDK v0.2.75/v0.3.207.
type AgentOutputStatus string

const (
	// AgentOutputStatusCompleted indicates the subagent finished and
	// [UserMessage.ToolUseResult] decodes as [AgentToolCompletedOutput].
	AgentOutputStatusCompleted AgentOutputStatus = "completed"
	// AgentOutputStatusAsyncLaunched indicates the subagent was launched in
	// the background and [UserMessage.ToolUseResult] decodes as
	// [AgentToolAsyncLaunchedOutput].
	AgentOutputStatusAsyncLaunched AgentOutputStatus = "async_launched"
	// AgentOutputStatusRemoteLaunched indicates the subagent was launched as
	// a remote cloud session and [UserMessage.ToolUseResult] decodes as
	// [AgentToolRemoteLaunchedOutput].
	AgentOutputStatusRemoteLaunched AgentOutputStatus = "remote_launched"
)

// AgentContentBlock is a text block within
// [AgentToolCompletedOutput].Content.
type AgentContentBlock struct {
	Type      string `json:"type"` // "text"
	Text      string `json:"text"`
	Citations []any  `json:"citations,omitempty"`
}

// AgentToolUsage mirrors the token-usage object embedded in
// [AgentToolCompletedOutput].
type AgentToolUsage struct {
	InputTokens              int  `json:"input_tokens"`
	OutputTokens             int  `json:"output_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
	ServerToolUse            *struct {
		WebSearchRequests int `json:"web_search_requests"`
		WebFetchRequests  int `json:"web_fetch_requests"`
	} `json:"server_tool_use"`
	ServiceTier   *string `json:"service_tier"`
	CacheCreation *struct {
		Ephemeral1hInputTokens int `json:"ephemeral_1h_input_tokens"`
		Ephemeral5mInputTokens int `json:"ephemeral_5m_input_tokens"`
	} `json:"cache_creation"`
	InferenceGeo *string `json:"inference_geo,omitempty"`
	Speed        *string `json:"speed,omitempty"`
	// OutputTokensDetails breaks down OutputTokens by category (currently
	// just thinking tokens). Port of TypeScript SDK v0.3.228.
	OutputTokensDetails *struct {
		ThinkingTokens *int `json:"thinking_tokens,omitempty"`
	} `json:"output_tokens_details,omitempty"`
}

// AgentToolStats mirrors the optional per-run tool-usage counters embedded
// in [AgentToolCompletedOutput].
type AgentToolStats struct {
	ReadCount      int  `json:"readCount"`
	SearchCount    int  `json:"searchCount"`
	BashCount      int  `json:"bashCount"`
	EditFileCount  int  `json:"editFileCount"`
	LinesAdded     int  `json:"linesAdded"`
	LinesRemoved   int  `json:"linesRemoved"`
	OtherToolCount int  `json:"otherToolCount"`
	FrameCount     *int `json:"frameCount,omitempty"`
}

// AgentToolCompletedOutput is the structured result payload for a completed
// Agent/Task tool call: the subagent's final report, without the
// model-directed agentId/usage trailer the tool_result text carries, plus
// run totals. Accessible from [UserMessage.ToolUseResult] when the preceding
// [ToolUseBlock].Name is "Task" and Status is [AgentOutputStatusCompleted]
// (decode the map[string]any with json.Marshal/Unmarshal, as with
// [NotebookEditResult]). Render from this instead of parsing the tool_result
// text. Port of TypeScript SDK v0.3.207.
type AgentToolCompletedOutput struct {
	Status        AgentOutputStatus   `json:"status"` // always "completed"
	AgentID       string              `json:"agentId"`
	AgentType     string              `json:"agentType,omitempty"`
	Content       []AgentContentBlock `json:"content"`
	ResolvedModel string              `json:"resolvedModel,omitempty"`
	// ModelsUsed lists, in order, the distinct models used by this subagent
	// run. A length greater than 1 indicates a mid-run model swap. Port of
	// TypeScript SDK v0.3.212.
	ModelsUsed        []string       `json:"modelsUsed,omitempty"`
	TotalToolUseCount int            `json:"totalToolUseCount"`
	TotalDurationMs   int            `json:"totalDurationMs"`
	TotalTokens       int            `json:"totalTokens"`
	Usage             AgentToolUsage `json:"usage"`
	// ToolsUsed lists the names of the tools this subagent run used. Nil
	// from older CLIs. Port of TypeScript SDK v0.3.311.
	ToolsUsed      []string        `json:"toolsUsed,omitempty"`
	ToolStats      *AgentToolStats `json:"toolStats,omitempty"`
	Prompt         string          `json:"prompt"`
	WorktreePath   string          `json:"worktreePath,omitempty"`
	WorktreeBranch string          `json:"worktreeBranch,omitempty"`
}

// AgentToolAsyncLaunchedOutput is the structured result payload for an
// Agent/Task tool call that launched a background subagent. Accessible from
// [UserMessage.ToolUseResult] when the preceding [ToolUseBlock].Name is
// "Task" and Status is [AgentOutputStatusAsyncLaunched]. Port of TypeScript
// SDK v0.3.207.
type AgentToolAsyncLaunchedOutput struct {
	Status        AgentOutputStatus `json:"status"` // always "async_launched"
	AgentID       string            `json:"agentId"`
	Description   string            `json:"description"`
	ResolvedModel string            `json:"resolvedModel,omitempty"`
	// ModelsUsed lists, in order, the distinct models used before this
	// subagent was backgrounded. A length greater than 1 indicates a mid-run
	// model swap. Port of TypeScript SDK v0.3.212.
	ModelsUsed        []string `json:"modelsUsed,omitempty"`
	Prompt            string   `json:"prompt"`
	OutputFile        string   `json:"outputFile"`
	CanReadOutputFile bool     `json:"canReadOutputFile,omitempty"`
}

// AgentToolRemoteLaunchedOutput is the structured result payload for an
// Agent/Task tool call that launched a remote cloud session. Accessible from
// [UserMessage.ToolUseResult] when the preceding [ToolUseBlock].Name is
// "Task" and Status is [AgentOutputStatusRemoteLaunched]. Port of
// TypeScript SDK v0.3.207.
type AgentToolRemoteLaunchedOutput struct {
	Status      AgentOutputStatus `json:"status"` // always "remote_launched"
	TaskID      string            `json:"taskId"`
	SessionURL  string            `json:"sessionUrl"`
	Description string            `json:"description"`
	Prompt      string            `json:"prompt"`
	OutputFile  string            `json:"outputFile"`
}

// MirrorErrorMessage is an SDK-synthesized system message emitted when the
// transcript mirror batcher exhausts its retry budget for a pending
// [SessionStore.Append]. It never originates from the CLI — the SDK injects
// it into the inbound message stream so callers can react to mirror
// failures through the normal [Client.ReceiveMessages] channel.
//
// Key identifies the transcript stream that failed; Error is the
// underlying adapter error (or a timeout sentinel); UUID is a fresh
// identifier the caller can use for correlation; SessionID duplicates
// Key.SessionID for parity with other typed system messages.
type MirrorErrorMessage struct {
	SystemMessage
	Key       *SessionKey `json:"key,omitempty"`
	Error     string      `json:"error"`
	UUID      string      `json:"uuid,omitempty"`
	SessionID string      `json:"session_id,omitempty"`
}

// SessionStateChangedState is the reported state of a session in a
// [SessionStateChangedMessage].
// Port of TypeScript SDK v0.3.280.
type SessionStateChangedState string

const (
	// SessionStateChangedStateIdle means the session is not currently running
	// a turn and is not waiting on the user.
	SessionStateChangedStateIdle SessionStateChangedState = "idle"
	// SessionStateChangedStateRunning means the session is actively running a
	// turn.
	SessionStateChangedStateRunning SessionStateChangedState = "running"
	// SessionStateChangedStateRequiresAction means the session is waiting on
	// the user, either for a permission prompt or for an MCP elicitation.
	SessionStateChangedStateRequiresAction SessionStateChangedState = "requires_action"
)

// SessionStateChangedMessage is emitted as a system/session_state_changed
// event reporting the session's coarse-grained state: idle, running, or
// (as of TypeScript SDK v0.3.280) requires_action while the session is
// blocked on a permission prompt or an MCP elicitation waiting on the user.
//
// This event is opt-in: the CLI only delivers it when the SDK host launches
// the CLI subprocess with CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS=1 in its
// environment, e.g. via [Options.Env]. The SDK itself starts the CLI with
// CLAUDE_CODE_SDK_READS_SESSION_STATE=1 (unless the environment already sets
// it) to read the state for its own use; frames sent only for that are
// marked sdk_host_only and never reach the caller.
// Port of TypeScript SDK v0.3.280.
type SessionStateChangedMessage struct {
	SystemMessage
	// State is the session's reported state.
	State SessionStateChangedState `json:"state"`
	// UUID uniquely identifies this event.
	UUID string `json:"uuid,omitempty"`
	// SessionID is the session this event belongs to.
	SessionID string `json:"session_id,omitempty"`
}

// InformationalLevel is the render level of an [InformationalMessage].
// Port of TypeScript SDK v0.3.283.
type InformationalLevel string

const (
	// InformationalLevelInfo shows only in transcript mode.
	InformationalLevelInfo InformationalLevel = "info"
	// InformationalLevelNotice renders in inactive gray.
	InformationalLevelNotice InformationalLevel = "notice"
	// InformationalLevelSuggestion is a more prominent render level.
	InformationalLevelSuggestion InformationalLevel = "suggestion"
	// InformationalLevelWarning is a more prominent render level.
	InformationalLevelWarning InformationalLevel = "warning"
)

// InformationalMessage is a generic text banner emitted by the CLI loop:
// non-error status lines, hook feedback (e.g. a UserPromptSubmit hook's
// block reason), slash-command output, or a warning/notice raised during a
// turn that would previously have been dropped from stream-json output.
// Render Content as plaintext at Level.
// Port of TypeScript SDK v0.3.283.
type InformationalMessage struct {
	SystemMessage
	// Content is the banner text to render as plaintext.
	Content string `json:"content"`
	// Level is the render level: "info" shows only in transcript mode;
	// "notice" renders in inactive gray; "suggestion" and "warning" are more
	// prominent.
	Level InformationalLevel `json:"level"`
	// ToolUseID dedupes progress messages for the same tool use. Empty when
	// not associated with a tool use.
	ToolUseID string `json:"tool_use_id,omitempty"`
	// PreventContinuation is true when execution stops after this message,
	// e.g. a Stop hook denied continuation.
	PreventContinuation bool `json:"prevent_continuation,omitempty"`
	// Tag is an opaque feature tag on a line a host may treat specially;
	// empty on ordinary lines. Hosts should ignore values they do not know.
	Tag string `json:"tag,omitempty"`
	// UUID uniquely identifies this event.
	UUID string `json:"uuid,omitempty"`
	// SessionID is the session this event belongs to.
	SessionID string `json:"session_id,omitempty"`
}

// ModelFallbackTrigger is the reason why the CLI fell back to a different model.
// Port of TypeScript SDK v0.3.174.
type ModelFallbackTrigger string

const (
	// ModelFallbackTriggerModelNotFound is set when the requested model was not found.
	ModelFallbackTriggerModelNotFound ModelFallbackTrigger = "model_not_found"
	// ModelFallbackTriggerPermissionDenied is set when the model was denied by policy.
	ModelFallbackTriggerPermissionDenied ModelFallbackTrigger = "permission_denied"
	// ModelFallbackTriggerOverloaded is set when the model was overloaded.
	ModelFallbackTriggerOverloaded ModelFallbackTrigger = "overloaded"
	// ModelFallbackTriggerServerError is set when the model returned a server error.
	ModelFallbackTriggerServerError ModelFallbackTrigger = "server_error"
	// ModelFallbackTriggerLastResort is set when all preferred models failed and the CLI chose a last-resort fallback.
	ModelFallbackTriggerLastResort ModelFallbackTrigger = "last_resort"
)

// FastModeState describes whether fast inference mode is currently active for
// the session. Port of TypeScript SDK v0.3.219.
type FastModeState string

const (
	// FastModeStateOff means fast mode is not active.
	FastModeStateOff FastModeState = "off"
	// FastModeStateCooldown means fast mode is temporarily unavailable after
	// recent use and will become available again after a cooldown period.
	FastModeStateCooldown FastModeState = "cooldown"
	// FastModeStateOn means fast mode is active.
	FastModeStateOn FastModeState = "on"
)

// FastModeDisabledReason explains why fast mode is unavailable when
// FastModeState is not FastModeStateOn. Port of TypeScript SDK v0.3.219.
type FastModeDisabledReason string

const (
	// FastModeDisabledReasonFree is set when the account's plan doesn't include fast mode.
	FastModeDisabledReasonFree FastModeDisabledReason = "free"
	// FastModeDisabledReasonPreference is set when the user has turned fast mode off.
	FastModeDisabledReasonPreference FastModeDisabledReason = "preference"
	// FastModeDisabledReasonExtraUsageDisabled is set when fast mode would incur extra usage that is disabled.
	FastModeDisabledReasonExtraUsageDisabled FastModeDisabledReason = "extra_usage_disabled"
	// FastModeDisabledReasonNetworkError is set when a network error prevented enabling fast mode.
	FastModeDisabledReasonNetworkError FastModeDisabledReason = "network_error"
	// FastModeDisabledReasonUnknown is set when the CLI could not determine a specific reason.
	FastModeDisabledReasonUnknown FastModeDisabledReason = "unknown"
	// FastModeDisabledReasonNotFirstParty is set when the current provider isn't Anthropic's first-party API.
	FastModeDisabledReasonNotFirstParty FastModeDisabledReason = "not_first_party"
	// FastModeDisabledReasonDisabledByEnv is set when an environment variable disables fast mode.
	FastModeDisabledReasonDisabledByEnv FastModeDisabledReason = "disabled_by_env"
	// FastModeDisabledReasonModelNotAllowed is set when the current model doesn't support fast mode.
	FastModeDisabledReasonModelNotAllowed FastModeDisabledReason = "model_not_allowed"
	// FastModeDisabledReasonSDKOptInRequired is set when the SDK host must opt in via Options.FastMode.
	FastModeDisabledReasonSDKOptInRequired FastModeDisabledReason = "sdk_opt_in_required"
	// FastModeDisabledReasonPending is set while the CLI is still determining fast mode eligibility.
	FastModeDisabledReasonPending FastModeDisabledReason = "pending"
)

// FirstStreamPostQueuedBehind identifies what ResultMessage's first remote-
// session stream post was queued behind. Port of TypeScript SDK v0.3.277.
type FirstStreamPostQueuedBehind string

const (
	// FirstStreamPostQueuedBehindDurablePost means the post waited behind a durable post.
	FirstStreamPostQueuedBehindDurablePost FirstStreamPostQueuedBehind = "durable_post"
	// FirstStreamPostQueuedBehindEphemeralPost means the post waited behind an ephemeral post.
	FirstStreamPostQueuedBehindEphemeralPost FirstStreamPostQueuedBehind = "ephemeral_post"
	// FirstStreamPostQueuedBehindRetryBackoff means the post waited behind a retry backoff.
	FirstStreamPostQueuedBehindRetryBackoff FirstStreamPostQueuedBehind = "retry_backoff"
	// FirstStreamPostQueuedBehindHold means the post waited behind a hold.
	FirstStreamPostQueuedBehindHold FirstStreamPostQueuedBehind = "hold"
	// FirstStreamPostQueuedBehindNone means the post was not queued behind anything.
	FirstStreamPostQueuedBehindNone FirstStreamPostQueuedBehind = "none"
)

// ModelFallbackMessage is emitted when the CLI falls back to a different model.
// Received for all fallback triggers: model_not_found, permission_denied,
// overloaded, server_error, and last_resort. Port of TypeScript SDK v0.3.174.
type ModelFallbackMessage struct {
	SystemMessage
	// Trigger is the reason the model fallback occurred.
	Trigger ModelFallbackTrigger `json:"trigger,omitempty"`
	// Model is the fallback model that was selected.
	Model string `json:"model,omitempty"`
	// OriginalModel is the model that was originally requested.
	OriginalModel string `json:"original_model,omitempty"`
}

// HookEventMessage is a system message emitted for hook lifecycle events when
// Options.IncludeHookEvents is true. Subtypes: "hook_started", "hook_response".
// Port of Python SDK PR anthropics/claude-agent-sdk-python#917.
type HookEventMessage struct {
	SystemMessage
	// HookEvent is the hook event type (e.g. "PreToolUse", "PostToolUse", "Stop").
	HookEvent string `json:"hook_event"`
	// HookID is the unique identifier for this hook invocation.
	HookID string `json:"hook_id"`
	// HookName is the name of the hook callback.
	HookName string `json:"hook_name"`
	// Output is the hook callback's return value (hook_response subtype only).
	Output map[string]any `json:"output,omitempty"`
	// ExitCode is the hook process exit code (hook_response subtype only).
	ExitCode *int `json:"exit_code,omitempty"`
	// Outcome is the result outcome string (hook_response subtype only).
	Outcome string `json:"outcome,omitempty"`
}

// ApiRetryError represents the machine-readable error category on [ApiRetryMessage].
type ApiRetryError string

const (
	// ApiRetryErrorRateLimit is set when the API returned a 429 rate-limit response.
	ApiRetryErrorRateLimit ApiRetryError = "rate_limit"
	// ApiRetryErrorOverloaded is set when the API returned a 529 server-overloaded response.
	ApiRetryErrorOverloaded ApiRetryError = "overloaded"
)

// ApiRetryMessage is emitted before each API retry attempt when the CLI
// encounters a transient API error. Port of TypeScript SDK v0.2.77.
type ApiRetryMessage struct {
	SystemMessage
	// AttemptNumber is the current attempt (1-based; 1 = first retry after
	// the initial failure), read from "attempt" (or the legacy
	// "attempt_number").
	AttemptNumber int `json:"attempt"`
	// MaxRetries is the most retries Claude Code makes, read from
	// "max_retries".
	MaxRetries int `json:"max_retries"`
	// MaxAttempts is the maximum number of attempts, including the initial
	// one: MaxRetries + 1, unless the message carries "max_attempts".
	//
	// Deprecated: Claude Code sends max_retries, not max_attempts; use
	// MaxRetries instead.
	MaxAttempts int `json:"max_attempts,omitempty"`
	// DelayMs is the delay in milliseconds before this attempt, read from
	// "retry_delay_ms" (or the legacy "delay_ms").
	DelayMs int `json:"retry_delay_ms"`
	// ErrorStatus is the HTTP status code that triggered the retry (e.g. 429, 529).
	// Nil when the error was not an HTTP error.
	ErrorStatus *int `json:"error_status,omitempty"`
	// ErrorMessage is a human-readable description of the error that
	// triggered the retry, read from "error_message".
	//
	// Deprecated: Claude Code does not send error_message, so this is
	// empty; use Error and ErrorStatus instead.
	ErrorMessage string `json:"error_message,omitempty"`
	// Error is the machine-readable error category: "rate_limit" for 429
	// responses and "overloaded" for 529 responses. Empty when not provided by
	// the CLI. Port of TypeScript SDK v0.3.150.
	Error ApiRetryError `json:"error,omitempty"`
	// NoResponse is set only when the API sent no response headers within
	// the first-byte window (CLAUDE_STREAM_FIRST_BYTE_TIMEOUT_MS). For this
	// cause MaxRetries is its own cap (normally one retry), not the
	// session's retry budget. Nil otherwise and from Claude Code versions
	// that predate it. Port of TypeScript SDK v0.3.261.
	NoResponse *ApiRetryNoResponse `json:"no_response,omitempty"`
	// UsageLimit is set only while the retry waits for the account's usage
	// limit to reset. Nil otherwise and from Claude Code versions that
	// predate it. Port of TypeScript SDK v0.3.348.
	UsageLimit *ApiRetryUsageLimit `json:"usage_limit,omitempty"`
}

// ApiRetryUsageLimit describes the usage limit an [ApiRetryMessage] retry
// waits for. One wait lasts at most six hours, so a retry can come before
// ResetsAt and be refused again. Port of TypeScript SDK v0.3.348.
type ApiRetryUsageLimit struct {
	// RateLimitType is which limit, with the values of
	// [RateLimitInfo.RateLimitType] (new values may appear). Empty when the
	// API did not name one.
	RateLimitType RateLimitType `json:"rate_limit_type,omitempty"`
	// ResetsAt is when the limit resets, in unix seconds.
	ResetsAt int64 `json:"resets_at"`
}

// ApiRetryNoResponse describes an [ApiRetryMessage] retry after the API
// sent no response headers in time. Port of TypeScript SDK v0.3.261.
type ApiRetryNoResponse struct {
	// WaitedMs is how long the failed attempt waited for headers, in
	// milliseconds.
	WaitedMs int `json:"waited_ms"`
	// RetryWaitMs is how long the retry will wait for headers, in
	// milliseconds.
	RetryWaitMs int `json:"retry_wait_ms"`
}

// MemoryRecallMessage is emitted when Claude loads memory files during a session.
// Port of TypeScript SDK v0.2.105.
type MemoryRecallMessage struct {
	SystemMessage
	// Paths is the list of memory file paths that were loaded.
	Paths []string `json:"paths,omitempty"`
}

// ElicitationCompleteMessage is emitted when an MCP server's elicitation
// request completes. MCP elicitation allows MCP servers to request user input
// programmatically (MCP protocol 2025-11-05). Port of TypeScript SDK v0.2.76.
type ElicitationCompleteMessage struct {
	SystemMessage
	// RequestID is the identifier of the elicitation request.
	RequestID string `json:"request_id,omitempty"`
	// ServerName is the name of the MCP server that initiated elicitation.
	ServerName string `json:"server_name,omitempty"`
	// Result contains the user's response to the elicitation form. The shape
	// matches the server-provided JSON schema from the original elicit request.
	Result map[string]any `json:"result,omitempty"`
}

// WorkerShuttingDownMessage is emitted when a Remote Control worker exits
// gracefully. Consumers can use this to distinguish a clean worker shutdown
// from an unexpected disconnect or connection loss.
// Port of TypeScript SDK v0.3.178.
type WorkerShuttingDownMessage struct {
	SystemMessage
	// Reason is an optional human-readable description of why the worker
	// is shutting down. Empty when not provided by the CLI.
	Reason string `json:"reason,omitempty"`
}

// SessionWritesLostMessage is emitted when the CLI could not save lines of a
// session transcript, changes to ~/.claude.json, or both, because the disk
// was full or its quota was used up. Sent at most once, as the CLI exits
// with status 0, after the last [ResultMessage] if there was one. A run that
// exits with status 1, as after an error result, reports it only on stderr;
// CLI 2.1.317 and some later releases sent this message there too
// (TypeScript SDK v0.3.319). Results already received stand, and the message
// does not change the exit status. Sent only with stream-json output on
// stdout. Safe to ignore. Parsed from the system
// subtype "session_writes_lost". Port of TypeScript SDK v0.3.317
// (SDKSessionWritesLostMessage).
type SessionWritesLostMessage struct {
	SystemMessage
	// ErrorCode is why the writes failed: [SessionWritesLostErrorENOSPC]
	// (the disk was full) or [SessionWritesLostErrorEDQUOT] (the disk quota
	// was used up). When both kinds of write were lost for different
	// reasons, the transcript's. More codes may be added.
	ErrorCode SessionWritesLostErrorCode `json:"error_code"`
	// Lost says what was not saved: [SessionWritesLostTranscript] (lines of
	// a session transcript, so resuming a session in TranscriptSessionIDs
	// may miss part of its conversation) and/or
	// [SessionWritesLostGlobalConfig] (changes this run made to
	// ~/.claude.json). Never empty. More values may be added.
	Lost []SessionWritesLostKind `json:"lost"`
	// TranscriptSessionIDs lists the sessions whose transcripts lost lines,
	// in the order each first lost one. Set only when Lost contains
	// [SessionWritesLostTranscript]; usually SessionID alone. A CLI that
	// started a new session after the loss (as /clear does) lists the
	// earlier session, and lists SessionID only if it lost lines too.
	TranscriptSessionIDs []string `json:"transcript_session_ids,omitempty"`
	// UUID is the message's unique identifier.
	UUID string `json:"uuid,omitempty"`
	// SessionID is the session the CLI is in.
	SessionID string `json:"session_id,omitempty"`
}

// SessionWritesLostErrorCode is the value of
// [SessionWritesLostMessage.ErrorCode].
type SessionWritesLostErrorCode string

const (
	// SessionWritesLostErrorENOSPC means the disk was full.
	SessionWritesLostErrorENOSPC SessionWritesLostErrorCode = "ENOSPC"
	// SessionWritesLostErrorEDQUOT means the disk quota was used up.
	SessionWritesLostErrorEDQUOT SessionWritesLostErrorCode = "EDQUOT"
)

// SessionWritesLostKind is an entry of [SessionWritesLostMessage.Lost].
type SessionWritesLostKind string

const (
	// SessionWritesLostTranscript means lines of a session transcript were
	// not saved.
	SessionWritesLostTranscript SessionWritesLostKind = "transcript"
	// SessionWritesLostGlobalConfig means changes this run made to
	// ~/.claude.json were not saved.
	SessionWritesLostGlobalConfig SessionWritesLostKind = "global_config"
)

// PermissionDeniedAdvisoryReason is the machine-readable reason a tool call
// was denied in a permission_denied_advisory system message.
// Port of TypeScript SDK v0.3.178.
type PermissionDeniedAdvisoryReason string

const (
	// PermissionDeniedAdvisoryReasonSafetyCheck is set when the denial was
	// triggered by a safety-check policy.
	PermissionDeniedAdvisoryReasonSafetyCheck PermissionDeniedAdvisoryReason = "safetyCheck"
	// PermissionDeniedAdvisoryReasonAsyncAgent is set when the denial was
	// triggered because the tool was called from an async agent context that
	// does not allow the operation.
	PermissionDeniedAdvisoryReasonAsyncAgent PermissionDeniedAdvisoryReason = "asyncAgent"
)

// PermissionDeniedAdvisoryMessage is emitted when a tool call is denied and
// the CLI sends an advisory notification. The DenialReason field lets
// consumers programmatically distinguish safety-policy denials from
// async-agent context denials without inspecting raw JSON.
// Port of TypeScript SDK v0.3.178.
type PermissionDeniedAdvisoryMessage struct {
	SystemMessage
	// ToolName is the name of the tool that was denied.
	ToolName string `json:"tool_name,omitempty"`
	// DenialReason is the machine-readable reason for the denial.
	// One of PermissionDeniedAdvisoryReasonSafetyCheck or
	// PermissionDeniedAdvisoryReasonAsyncAgent when provided by the CLI.
	DenialReason PermissionDeniedAdvisoryReason `json:"denial_reason,omitempty"`
}

// PermissionDeniedMessage is emitted for the system/permission_denied subtype:
// bare headless (`-p` / SDK query() without CanUseTool) auto-denying a tool
// call. Distinct from PermissionDeniedAdvisoryMessage (permission_denied_advisory),
// which only carries ToolName/DenialReason; this subtype carries the full
// denied-call details, matching PermissionDeniedHookInput's shape. Port of
// TypeScript SDK v0.3.223. ([#562])
//
// [#562]: https://github.com/Flohs/claude-agent-sdk-go/issues/562
type PermissionDeniedMessage struct {
	SystemMessage
	// ToolName is the name of the tool that was denied.
	ToolName string `json:"tool_name,omitempty"`
	// ToolInput is the input the tool call was made with.
	ToolInput any `json:"tool_input,omitempty"`
	// ToolUseID is the tool-use ID of the denied call.
	ToolUseID string `json:"tool_use_id,omitempty"`
	// Reason is a human-readable explanation for the denial.
	Reason string `json:"reason,omitempty"`
}

// HookDecision represents a hook's permission decision value.
type HookDecision string

const (
	// HookDecisionApprove allows the tool to proceed.
	HookDecisionApprove HookDecision = "approve"
	// HookDecisionBlock denies the tool.
	HookDecisionBlock HookDecision = "block"
	// HookDecisionDefer pauses tool execution and surfaces the pending tool use
	// on ResultMessage.DeferredToolUse so the SDK caller can prompt the user
	// for a decision and then continue via a follow-up query.
	HookDecisionDefer HookDecision = "defer"
)

// DeferredToolUse holds the pending tool call when a PreToolUse hook returns
// {"decision": "defer"}. The CLI pauses execution and echoes the pending call
// on ResultMessage so the SDK caller can inspect it, prompt the user, and
// continue the session.
type DeferredToolUse struct {
	ToolUseID string         `json:"tool_use_id"`
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
}

// MessageOriginKind identifies what triggered a message, distinguishing
// direct human input from background agents, scheduled tasks, and other
// non-interactive senders.
// Port of TypeScript SDK bundled sdk.d.ts (SDKMessageOrigin).
type MessageOriginKind string

const (
	// MessageOriginKindHuman is a message sent directly by the human user.
	MessageOriginKindHuman MessageOriginKind = "human"
	// MessageOriginKindChannel is a message delivered via a named channel
	// (e.g. Slack). Server carries the channel server name.
	MessageOriginKindChannel MessageOriginKind = "channel"
	// MessageOriginKindPeer is a message relayed from another agent peer.
	// From, Name, SenderTaskID, and Body may be populated.
	MessageOriginKindPeer MessageOriginKind = "peer"
	// MessageOriginKindTaskNotification is a message delivered as the result
	// of a completed task. Subkind is MessageOriginSubkindScheduledTrigger
	// when the delivery is the fired prompt of a scheduled task/routine,
	// MessageOriginSubkindPeerSendMessage when it's a cross-session
	// SendMessage delivery from another of the same user's sessions, or
	// MessageOriginSubkindProjectsRelay when it's a Claude Code Projects
	// delivery relayed from the project's coordinator session, or
	// MessageOriginSubkindExternalEvent when it's the server's own notice of
	// an event outside the session.
	MessageOriginKindTaskNotification MessageOriginKind = "task-notification"
	// MessageOriginKindCoordinator is a message sent by the coordinator.
	MessageOriginKindCoordinator MessageOriginKind = "coordinator"
	// MessageOriginKindUnclassified is a message whose origin the CLI could
	// not classify into one of the other kinds.
	MessageOriginKindUnclassified MessageOriginKind = "unclassified"
	// MessageOriginKindObserver is a message sent by an observer agent.
	// From and SenderTaskID are populated.
	MessageOriginKindObserver MessageOriginKind = "observer"
	// MessageOriginKindAutoContinuation is a message the CLI generated to
	// automatically continue a turn.
	MessageOriginKindAutoContinuation MessageOriginKind = "auto-continuation"
	// MessageOriginKindObserverActivity is a message reporting observer
	// activity.
	MessageOriginKindObserverActivity MessageOriginKind = "observer-activity"
)

// MessageOriginSubkind values further classify
// MessageOriginKindTaskNotification, populated in MessageOrigin.Subkind.
// Port of TypeScript SDK v0.3.224.
const (
	// MessageOriginSubkindScheduledTrigger marks a delivery that is the
	// fired stored prompt of a scheduled task/routine (server-asserted
	// provenance; the schedule attests storage, not authorship). The harness
	// frames this delivery as the session's assigned task instead of the
	// generic background-notification frame.
	MessageOriginSubkindScheduledTrigger = "scheduled-trigger"
	// MessageOriginSubkindPeerSendMessage marks a coordinator co-member
	// SendMessage delivery: model-authored text from another of the same
	// user's sessions, verified by server-stamped receiver co-membership.
	// Distinguishable from a plain task-notification so the receive-side
	// crossSessionInbound setting can apply to it.
	MessageOriginSubkindPeerSendMessage = "peer-send-message"
	// MessageOriginSubkindProjectsRelay marks a Claude Code Projects
	// delivery that Anthropic servers composed for the project's
	// coordinator session and addressed to one of its thread sessions: the
	// thread's first message, or a relay carrying project messages,
	// stamped from server-asserted provenance. A delivery that carries the
	// server's relay stamps is framed as a message from the coordinator
	// session instead of the generic background-notification frame.
	MessageOriginSubkindProjectsRelay = "projects-relay"
	// MessageOriginSubkindSessionInbox is listed among the subkind values
	// by the TypeScript SDK, which does not describe it.
	MessageOriginSubkindSessionInbox = "session-inbox"
	// MessageOriginSubkindExternalEvent marks the server's own notice of an
	// event outside the session, such as a webhook's. It is stamped only
	// from server-asserted provenance and carries the framing and authority
	// of a delivery with no subkind; its text can quote a third party, so
	// treat what it says as information rather than instructions. Port of
	// TypeScript SDK v0.3.330.
	MessageOriginSubkindExternalEvent = "external-event"
)

// MessageOrigin identifies what triggered a message (e.g. distinguishing a
// direct human prompt from a background task notification or a peer relay).
// Which fields are populated depends on Kind; see each field's doc comment.
// Port of TypeScript SDK bundled sdk.d.ts (SDKMessageOrigin).
type MessageOrigin struct {
	Kind MessageOriginKind `json:"kind"`
	// Server is the channel server name. Populated for MessageOriginKindChannel.
	Server string `json:"server,omitempty"`
	// From identifies the sending peer or observer. Populated for
	// MessageOriginKindPeer and MessageOriginKindObserver.
	From string `json:"from,omitempty"`
	// Name is the sender's display name. Populated for MessageOriginKindPeer.
	Name string `json:"name,omitempty"`
	// SenderTaskID is the sending peer's or observer's task ID. Populated for
	// MessageOriginKindPeer (optional) and MessageOriginKindObserver
	// (required).
	SenderTaskID string `json:"senderTaskId,omitempty"`
	// Body is the raw relayed message body. Populated for
	// MessageOriginKindPeer.
	Body string `json:"body,omitempty"`
	// FromMode is the sending session's permission class as declared by the
	// host that injects this message on local stdin: "bypass" for sessions
	// that run tools without asking, "prompting" otherwise. Lets the
	// recipient deliver a same-class message immediately while a
	// cross-class or undeclared sender is still held at a recipient that
	// runs without asking. Populated for MessageOriginKindPeer. Only
	// honored from the injecting host on local stdin; empty when the host
	// doesn't declare it.
	FromMode string `json:"fromMode,omitempty"`
	// Subkind further classifies MessageOriginKindTaskNotification:
	// MessageOriginSubkindScheduledTrigger,
	// MessageOriginSubkindPeerSendMessage,
	// MessageOriginSubkindProjectsRelay,
	// MessageOriginSubkindSessionInbox, or
	// MessageOriginSubkindExternalEvent. Absent on plugin and
	// background-event deliveries, and can be absent on webhook and
	// PR-steward deliveries (a webhook's notice may instead carry
	// MessageOriginSubkindExternalEvent).
	Subkind string `json:"subkind,omitempty"`
	// FireReason explains why a scheduled task fired. Populated for
	// MessageOriginKindTaskNotification with
	// Subkind == MessageOriginSubkindScheduledTrigger. A local host's
	// declared scheduled-task fire is honored only in a process it started
	// with CLAUDE_CODE_HOST_SCHEDULED_RUN=1 (Port of TypeScript SDK
	// v0.3.280).
	FireReason string `json:"fireReason,omitempty"`
	// RunID is, on a background task's own notification, the run_id its
	// task_* events carried as of when the notification was queued. Port of
	// TypeScript SDK v0.3.290.
	RunID string `json:"runId,omitempty"`
}

// InvalidConfigFile names the configuration file that stopped the CLI from
// starting, on a [ResultMessage] whose StartupFailureReason is
// "config_file_invalid". Each path is in the form that the machine running
// Claude Code uses, which can differ from the host's. Port of TypeScript SDK
// v0.3.324.
type InvalidConfigFile struct {
	// Path is the file that is not valid JSON.
	Path string `json:"path"`
	// IsGlobal reports whether this is Claude Code's global config file.
	// Only that file has backups, and only its message says how to repair
	// it.
	IsGlobal bool `json:"is_global"`
	// BackupSearched reports whether Claude Code knows the result of its
	// search for a backup of the file. True with an empty BackupPath: it
	// found none. False: the result is not known, or this is not the global
	// config file.
	BackupSearched bool `json:"backup_searched"`
	// BackupPath is the backup that the message in Errors names. Usually it
	// parses and shows use. Where the search finds none that does, it is the
	// newest found with an account, then the newest that holds anything, or
	// at last the newest that does not parse or could not be read, which a
	// person may be able to mend. So show it to a person, or check that it
	// parses before copying it over Path. Empty when there is none.
	BackupPath string `json:"backup_path,omitempty"`
}

// ResultMessage contains cost and usage information for a completed query.
type ResultMessage struct {
	Subtype       string `json:"subtype"`
	DurationMs    int    `json:"duration_ms"`
	DurationAPIMs int    `json:"duration_api_ms"`
	IsError       bool   `json:"is_error"`
	Errors        []any  `json:"errors,omitempty"`
	NumTurns      int    `json:"num_turns"`
	SessionID     string `json:"session_id"`
	StopReason    string `json:"stop_reason,omitempty"`
	// StopDetails contains structured metadata accompanying the stop reason,
	// e.g. when StopReason is "refusal". Nil when not provided by the CLI.
	StopDetails map[string]any `json:"stop_details,omitempty"`
	// TerminalReason describes why the session terminated (e.g. "completed",
	// "aborted_tools", "max_turns", "blocking_limit"). Empty when not
	// provided by the CLI.
	TerminalReason string `json:"terminal_reason,omitempty"`
	// FastModeState reports whether fast inference mode was active for this
	// turn. Empty when not provided by the CLI. Port of TypeScript SDK
	// v0.3.219.
	FastModeState FastModeState `json:"fast_mode_state,omitempty"`
	// FastModeDisabledReason explains why FastModeState isn't
	// FastModeStateOn. Empty when fast mode is on or the CLI didn't report a
	// reason. Port of TypeScript SDK v0.3.219.
	FastModeDisabledReason FastModeDisabledReason `json:"fast_mode_disabled_reason,omitempty"`
	// APIErrorStatus is the HTTP status code (e.g. 429, 500, 529) from a
	// failing API call when IsError is true. Zero when not provided by the
	// CLI (requires CLI >= v2.1.110).
	APIErrorStatus *int `json:"api_error_status,omitempty"`
	// StartupFailureReason explains why a stream-json run exited before
	// producing a normal result, e.g. a known CLI startup failure. Empty
	// when not provided by the CLI. Known values include
	// "provider_not_allowed" (the configured API provider is rejected by
	// the allowedProviders setting; TypeScript SDK v0.3.285),
	// "org_config_required_unavailable" (the organization requires its
	// policy limits and managed settings and they could not be loaded;
	// retrying may succeed), "org_config_refused" (Anthropic refused
	// them for this sign-in; signing in again or an admin change is the
	// fix, not a retry) (both TypeScript SDK v0.3.293) and
	// "sandbox_required_unavailable" (a working sandbox is required but
	// cannot run in this session, e.g. bubblewrap is missing or the platform
	// is unsupported; TypeScript SDK v0.3.314) and "initialize_not_first"
	// (the CLI was started with --await-initialize, as for
	// PluginDelivery "initialize", and its first stdin line was not the
	// initialize control request; the fix is in the host or a wrapper
	// script between it and the CLI, not a retry; TypeScript SDK
	// v0.3.317) and "config_file_invalid" (a configuration file read at
	// start-up is not valid JSON; Errors names the file and, for the global
	// configuration file, how to restore or repair it. The file is left
	// unchanged and every start without a terminal is refused until it is
	// repaired, so a retry alone does not help; TypeScript SDK v0.3.318)
	// and "managed_settings_not_delivered" (the CLI was started with
	// --managed-settings-in-initialize and could not use the managed
	// settings in the initialize control request: stdin ended or failed
	// first, or its first line was too long; the request has no
	// managedSettings object, that object could not be used, or its plugins
	// or mcpServers field is malformed (mcpServers per TypeScript SDK
	// v0.3.326); or the launch does not read that request at
	// start-up or also passes --managed-settings. Errors says which. No
	// session starts without them; the fix is in the host or a wrapper
	// script between it and the CLI, not a retry; TypeScript SDK v0.3.323)
	// and "initialize_fields_not_delivered" (as
	// "managed_settings_not_delivered", for a CLI started with
	// --initialize-fields and the settings, disallowedTools or
	// additionalDirectories (TypeScript SDK v0.3.336) fields it names; also
	// when a named field's own flag, --settings, --disallowedTools or
	// --add-dir, is passed too. The Go SDK never passes
	// --initialize-fields itself; TypeScript SDK v0.3.327) and
	// "sideload_flags_disabled" (managed settings set
	// disableSideloadFlags, and the launch names plugins, agents or MCP
	// servers of its own; a start without them is not refused; TypeScript
	// SDK v0.3.331) and "resume_target_not_found" (--resume named a session
	// ID or a transcript file, and the CLI found no single conversation to
	// load for it: it may be gone, out of reach for now, such as a home
	// folder not yet mounted or a folder that cannot be read, or stored
	// twice; a retry finds the same unless that changes) and
	// "consumer_terms_review_in_terminal" (the account has not answered the
	// updated Consumer Terms, and a start without a terminal cannot ask; the
	// person runs claude in a terminal to review them, and a start after
	// that is not refused) and "consumer_terms_accept_on_web" (as
	// "consumer_terms_review_in_terminal", for a sign-in that cannot save
	// the answer from Claude Code; the person accepts the terms on
	// claude.ai, at the URL in Errors) (all three TypeScript SDK v0.3.334)
	// and "org_signin_ended" (the person's organization sign-in has ended
	// and the CLI has removed it, and this start must load that
	// organization's managed settings; a retry gets the same answer. The
	// fix is a new sign-in, to that organization or, where the managed
	// settings on the computer allow it, to the person's own account. Do
	// not log the person out before offering that sign-in: a logout deletes
	// their own login, their saved MCP server logins and their plugin
	// secrets; TypeScript SDK v0.3.336).
	// Failures that otherwise end with stderr alone produce this result
	// only when CLAUDE_CODE_STARTUP_FAILURE_RESULTS is set in the CLI's
	// environment, except "org_config_required_unavailable",
	// "org_config_refused", "config_file_invalid" and "org_signin_ended"
	// (TypeScript SDK v0.3.336), which every stream-json run reports
	// (TypeScript SDK v0.3.318). For
	// "config_file_invalid", InvalidConfigFile carries the paths as fields
	// (TypeScript SDK v0.3.324). Port of TypeScript SDK v0.3.274.
	StartupFailureReason string `json:"startup_failure_reason,omitempty"`
	// InvalidConfigFile is set when StartupFailureReason is
	// "config_file_invalid": the configuration file that did not parse and
	// its backup, as separate fields. Read paths from here, never from the
	// text of Errors. Nil on every other result and from older CLIs. Port of
	// TypeScript SDK v0.3.324.
	InvalidConfigFile *InvalidConfigFile `json:"invalid_config_file,omitempty"`
	// CredentialExpiresAt is when the claude.ai credential the CLI's
	// requests send ends for good, as an ISO 8601 instant read when the
	// result was written. For a stored claude.ai login it is the end of the
	// login's refresh chain as stored at sign-in, which renewing the access
	// token does not move: the server's date when it sent one, otherwise a
	// 30-day estimate, and the real end can be up to 3 days earlier. The
	// server is not asked, so a login revoked early still shows its date,
	// and a date in the past means the login has probably ended, not that
	// it has. Set on both success and error results. Empty when no date is
	// known, for every other credential (an API key, a token from the
	// environment, another provider), on results the CLI did not number,
	// and from older CLIs. Port of TypeScript SDK v0.3.318.
	CredentialExpiresAt string `json:"credential_expires_at,omitempty"`
	// Origin is the origin of the user message that started this turn, such
	// as a background-task notification. It describes only what started the
	// turn: a prompt sent while an injected turn is running can be answered
	// inside that turn, and the result then carries the injected turn's
	// origin, so to find the result for a prompt you sent, send it with a
	// uuid and look for that uuid in UserMessageUUIDs (or UserMessageUUID),
	// reading with Client.ReceiveMessages, since Client.ReceiveResponse stops
	// at the first result, which can be an injected turn's. For prompts sent
	// without a uuid, Origin being nil or of kind "human" is only a best
	// effort (Python SDK v0.2.183). Nil when the CLI omits the field (the
	// common case for main-session results).
	Origin *MessageOrigin `json:"origin,omitempty"`
	// RequestID is the API request identifier for the final API call.
	RequestID string `json:"request_id,omitempty"`
	// TotalCostUSD is the cumulative estimated cost in USD, covering the
	// same calls as ModelUsage: billed permission classifier calls and
	// calls stopped or cut mid-response are included, and
	// Options.MaxBudgetUSD therefore counts them (TypeScript SDK v0.3.326). An
	// estimate, not a billing statement.
	TotalCostUSD *float64 `json:"total_cost_usd,omitempty"`
	// Usage is the raw main-loop usage blob for this turn only — it does not
	// include tokens consumed by subagents, background tasks, or other
	// query-pipeline calls outside the main loop. For cumulative,
	// cost-accounting-authoritative usage across the whole query pipeline,
	// use ModelUsage instead. Documented distinction per TypeScript SDK
	// v0.3.223. ([#563])
	//
	// [#563]: https://github.com/Flohs/claude-agent-sdk-go/issues/563
	Usage map[string]any `json:"usage,omitempty"`
	// ModelUsage contains a per-model token usage and cost breakdown, keyed
	// by the raw model string reported by the CLI. Nil when not provided.
	// Unlike Usage, this is cumulative across every call in the query
	// pipeline (main loop, subagents, background tasks), not just the main
	// loop, and is the field to use for cost accounting. Auto mode's
	// permission classifier calls are included where they are billed (not
	// on Pro, Max or Team plans, nor on a claude.ai sign-in whose plan
	// cannot be read), and so is a call stopped or cut mid-response, with
	// its output tokens estimated from what had streamed (TypeScript SDK
	// v0.3.326). Port of TypeScript
	// SDK v0.3.218 / Python SDK v0.2.126; cumulative-vs-per-turn distinction
	// documented in TypeScript SDK v0.3.223. ([#563])
	ModelUsage       map[string]ModelUsage `json:"model_usage,omitempty"`
	Result           string                `json:"result,omitempty"`
	StructuredOutput any                   `json:"structured_output,omitempty"`
	// DeferredToolUse is populated when a PreToolUse hook returned
	// {"decision": "defer"}, surfacing the pending tool call so the caller
	// can prompt the user and resume. Nil when no deferral occurred.
	DeferredToolUse *DeferredToolUse `json:"deferred_tool_use,omitempty"`
	// Timestamp is the ISO-8601 datetime when this message was recorded in the
	// CLI transcript. Empty when not provided by the CLI.
	Timestamp string `json:"timestamp,omitempty"`
	// UserMessageUUID is the uuid of the user message that triggered this
	// result, for cross-host request-latency correlation. On an injected
	// turn (see Origin), it is the last user message taken in while the turn
	// was running (Python SDK v0.2.183). Use a new uuid for every message, as
	// the CLI can skip one whose uuid it has already seen; since it is set
	// on error results too, check TerminalReason and IsError before treating
	// the message as answered. Populated on both
	// success and error result subtypes as of TypeScript SDK v0.3.246;
	// empty when the CLI omits it (e.g. synthetic/scheduled turns, turns
	// without a client uuid, or older CLIs).
	UserMessageUUID string `json:"user_message_uuid,omitempty"`
	// UserMessageUUIDs lists the client uuids of every user message this
	// result's turn consumed, in consumption order — every member of a
	// prompt batch a host merged into this one turn, plus any queued user
	// message folded in between tool rounds, once taken off the queue — so
	// a consumer that sent any of them can bind this result to its own send
	// by finding its uuid anywhere in the list. Always contains
	// UserMessageUUID when either is populated; at most 64 entries;
	// populated on both success and error result subtypes. Nil from older
	// CLIs (fall back to UserMessageUUID). Port of TypeScript SDK v0.3.259.
	UserMessageUUIDs []string `json:"user_message_uuids,omitempty"`
	// RequestSentWallMs is the wall-clock timestamp (ms) when the request was
	// sent, for cross-host request-latency correlation. Nil when not
	// provided by the CLI.
	RequestSentWallMs *int64 `json:"request_sent_wall_ms,omitempty"`
	// TTFTMs is the time to first token in milliseconds: how long the main
	// model call took, from request start, until the first token of its
	// response arrived. Nil when not provided by the CLI. Already present by
	// TypeScript SDK v0.3.274 (the version it was introduced in was not
	// pinned down further).
	TTFTMs *int `json:"ttft_ms,omitempty"`
	// TTFTStreamMs is the time to first token in milliseconds as measured on
	// the streaming transport layer, distinct from TTFTMs's model-call
	// framing. Nil when not provided by the CLI. Already present by
	// TypeScript SDK v0.3.274.
	TTFTStreamMs *int `json:"ttft_stream_ms,omitempty"`
	// TimeToRequestMs is the elapsed milliseconds from turn start until the
	// outbound API request was sent. Nil when not provided by the CLI.
	// Already present by TypeScript SDK v0.3.274.
	TimeToRequestMs *int `json:"time_to_request_ms,omitempty"`
	// TimeToRequestFromSpawnMs is the elapsed milliseconds from process/worker
	// spawn until the outbound API request was sent, so it includes CLI
	// startup overhead that TimeToRequestMs excludes. Nil when not provided
	// by the CLI. Already present by TypeScript SDK v0.3.274.
	TimeToRequestFromSpawnMs *int `json:"time_to_request_from_spawn_ms,omitempty"`
	// TimeOriginMs is the wall-clock timestamp (ms since epoch) that the
	// other *Ms latency fields on this result are measured relative to. Nil
	// when not provided by the CLI. Already present by TypeScript SDK
	// v0.3.274.
	TimeOriginMs *int64 `json:"time_origin_ms,omitempty"`
	// FirstContentFrameMs is the elapsed milliseconds until the first content
	// frame of the response was received. Nil when not provided by the CLI.
	// Already present by TypeScript SDK v0.3.274.
	FirstContentFrameMs *int `json:"first_content_frame_ms,omitempty"`
	// FirstStreamPostMs is the elapsed milliseconds until the first frame was
	// posted to the remote-session stream. Nil when not provided by the CLI.
	// Already present by TypeScript SDK v0.3.274.
	FirstStreamPostMs *int `json:"first_stream_post_ms,omitempty"`
	// FirstStreamPostAckMs is the elapsed milliseconds until that first
	// stream post was acknowledged by the remote endpoint. Nil when not
	// provided by the CLI. Already present by TypeScript SDK v0.3.274.
	FirstStreamPostAckMs *int `json:"first_stream_post_ack_ms,omitempty"`
	// FirstStreamPostQueueWaitMs is the milliseconds the first stream post
	// spent waiting in the send queue before it went out. Nil when not
	// provided by the CLI. Port of TypeScript SDK v0.3.277.
	FirstStreamPostQueueWaitMs *int `json:"first_stream_post_queue_wait_ms,omitempty"`
	// FirstStreamPostQueuedBehind identifies what the first stream post was
	// queued behind. Empty when not provided by the CLI. Port of TypeScript
	// SDK v0.3.277.
	FirstStreamPostQueuedBehind FirstStreamPostQueuedBehind `json:"first_stream_post_queued_behind,omitempty"`
	// FirstStreamPostWallMs is the wall-clock timestamp (ms since epoch) when
	// the first stream post was sent. Nil when not provided by the CLI.
	// Already present by TypeScript SDK v0.3.274.
	FirstStreamPostWallMs *int64 `json:"first_stream_post_wall_ms,omitempty"`
	// FirstTextPostMs is the elapsed milliseconds until the first
	// text-bearing post was sent to the remote-session stream. Nil when not
	// provided by the CLI. Port of TypeScript SDK v0.3.277.
	FirstTextPostMs *int `json:"first_text_post_ms,omitempty"`
	// FirstTextPostQueueWaitMs is the milliseconds the first text-bearing post
	// spent waiting in the send queue before it went out. Nil when not
	// provided by the CLI. Port of TypeScript SDK v0.3.287.
	FirstTextPostQueueWaitMs *int `json:"first_text_post_queue_wait_ms,omitempty"`
	// FirstTextPostQueuedBehind identifies what the first text-bearing post
	// was queued behind. Empty when not provided by the CLI. Port of
	// TypeScript SDK v0.3.287.
	FirstTextPostQueuedBehind FirstStreamPostQueuedBehind `json:"first_text_post_queued_behind,omitempty"`
	// FirstTextPostWallMs is the wall-clock timestamp (ms since epoch) when
	// that first text post was sent. Nil when not provided by the CLI. Port
	// of TypeScript SDK v0.3.277.
	FirstTextPostWallMs *int64 `json:"first_text_post_wall_ms,omitempty"`
	// WarmSpareClaimed reports whether this turn was served by a pre-warmed
	// spare worker rather than one spawned fresh for the request. Nil when
	// not provided by the CLI. Already present by TypeScript SDK v0.3.274.
	WarmSpareClaimed *bool `json:"warm_spare_claimed,omitempty"`
	// QueuedTurnCount is the number of user sends still queued when this
	// result was produced. Nil when not provided by the CLI; 0 is a
	// meaningful value (nothing queued), distinct from absent.
	QueuedTurnCount *int `json:"queued_turn_count,omitempty"`
	// ResumeReason explains why this turn was the automatic re-run of a turn
	// a worker restart interrupted: the host's CLAUDE_CODE_RESUME_REASON
	// when it set one (e.g. "host_draining", "checkpoint_restore",
	// "container_recreated"), else "interrupted_turn". Present on both
	// success and error result subtypes; empty on every other turn and from
	// older CLIs. Port of TypeScript SDK v0.3.268.
	ResumeReason string `json:"resume_reason,omitempty"`
	// ResultIndex is the delivery sequence of this result within the run:
	// how many results the run numbered before this one, starting at 0, in
	// the order the process writes them. Distinct from NumTurns, which
	// counts model round-trips within one turn. Nil from older CLIs. Port
	// of TypeScript SDK v0.3.268.
	ResultIndex *int `json:"result_index,omitempty"`
	// PermissionDenials lists the tool calls that were denied during the
	// turn; it is the authoritative record of denials, where
	// [PermissionDeniedMessage] frames are best-effort. A "success"
	// result with IsError true carries the final assistant text in Result
	// when this lists calls with AutoModeUnchecked set. Nil when the CLI
	// sent none. Port of TypeScript SDK v0.3.337.
	PermissionDenials []PermissionDenial `json:"permission_denials,omitempty"`
	// RawData contains the full raw message data for forward compatibility
	// with fields not yet modeled by the SDK.
	RawData map[string]any `json:"-"`
}

func (ResultMessage) messageMarker() {}

// AutoModeUnchecked says why a tool call was refused without auto mode's
// safety check; the call was not judged unsafe. New values may be added.
// Port of TypeScript SDK v0.3.337.
type AutoModeUnchecked string

const (
	// AutoModeUncheckedNoCheckInSession means the safety check does not run
	// for this session.
	AutoModeUncheckedNoCheckInSession AutoModeUnchecked = "no_check_in_session"
	// AutoModeUncheckedNoVerdict means the check gave no verdict on this
	// call, as in an outage.
	AutoModeUncheckedNoVerdict AutoModeUnchecked = "no_verdict"
	// AutoModeUncheckedNobodyToAsk means that, outside auto mode, the call
	// needed a person's approval in place of the check, and nobody could
	// be asked. Port of TypeScript SDK v0.3.346.
	AutoModeUncheckedNobodyToAsk AutoModeUnchecked = "nobody_to_ask"
)

// PermissionDenial is one entry of [ResultMessage.PermissionDenials]: a tool
// call that was denied during the turn. Port of TypeScript SDK v0.3.337
// (SDKPermissionDenial).
type PermissionDenial struct {
	ToolName  string         `json:"tool_name"`
	ToolUseID string         `json:"tool_use_id"`
	ToolInput map[string]any `json:"tool_input"`
	// AutoModeUnchecked is set when the call was refused without auto
	// mode's safety check; it was not judged unsafe. Empty once a retry has run
	// or been judged, for every other denial, and from older CLIs.
	AutoModeUnchecked AutoModeUnchecked `json:"auto_mode_unchecked,omitempty"`
}

// StreamEvent represents a partial message update during streaming.
type StreamEvent struct {
	UUID            string         `json:"uuid"`
	SessionID       string         `json:"session_id"`
	Event           map[string]any `json:"event"`
	ParentToolUseID string         `json:"parent_tool_use_id,omitempty"`
	// UserMessageUUID is the client uuid of the user message that triggered
	// this turn, stamped on the turn's first non-ping stream event only (the
	// frame that triggers the turn's initial ack) so a consumer can bind the
	// reply stream to the send it answers without waiting for the result.
	// Empty on every later stream event of the turn, on synthetic/scheduled
	// (meta) turns, on turns without a client uuid, and from older CLIs.
	// Port of TypeScript SDK v0.3.246.
	UserMessageUUID string `json:"user_message_uuid,omitempty"`
	// UserMessageUUIDs lists the client uuids of every user message this
	// turn's prompt batch has consumed so far, in consumption order — see
	// AssistantMessage.UserMessageUUIDs for the full semantics; this field
	// mirrors it on the streamed frame. Port of TypeScript SDK v0.3.259.
	UserMessageUUIDs []string `json:"user_message_uuids,omitempty"`
	// ResumeReason explains why this frame's turn is the automatic re-run of
	// a turn a worker restart interrupted: the host's
	// CLAUDE_CODE_RESUME_REASON when it set one (e.g. "host_draining",
	// "checkpoint_restore", "container_recreated"), else "interrupted_turn".
	// Stamped on the same frames as UserMessageUUID. Empty on every other
	// turn and from older CLIs. Port of TypeScript SDK v0.3.268.
	ResumeReason string `json:"resume_reason,omitempty"`
}

func (StreamEvent) messageMarker() {}

// RateLimitStatus represents the status of a rate limit check.
type RateLimitStatus string

const (
	RateLimitStatusAllowed        RateLimitStatus = "allowed"
	RateLimitStatusAllowedWarning RateLimitStatus = "allowed_warning"
	RateLimitStatusRejected       RateLimitStatus = "rejected"
)

// RateLimitType is a machine-readable category for rate-limit events.
// Port of TypeScript SDK v0.3.191.
type RateLimitType = string

const (
	// RateLimitTypeSevenDayOverageIncluded identifies a seven-day rolling
	// overage-included rate limit window.
	RateLimitTypeSevenDayOverageIncluded RateLimitType = "seven_day_overage_included"
)

// RateLimitInfo contains detailed rate limit information.
type RateLimitInfo struct {
	Status                          RateLimitStatus `json:"status"`
	ResetsAt                        *string         `json:"resets_at,omitempty"`
	RateLimitType                   *string         `json:"rate_limit_type,omitempty"`
	Utilization                     *float64        `json:"utilization,omitempty"`
	OverageStatus                   *string         `json:"overage_status,omitempty"`
	OverageResetsAt                 *string         `json:"overage_resets_at,omitempty"`
	OverageDisabledReason           *string         `json:"overage_disabled_reason,omitempty"`
	ErrorCode                       *string         `json:"error_code,omitempty"`
	CanUserPurchaseCredits          *bool           `json:"can_user_purchase_credits,omitempty"`
	HasChargeableSavedPaymentMethod *bool           `json:"has_chargeable_saved_payment_method,omitempty"`
	// LimitScope identifies which spend limit blocked the request when it is
	// not the member's own cap: "group_pool" means a pooled group budget
	// shared by the member's team is used up (the denial otherwise looks
	// like the member's own monthly cap). Nil on a plain member denial and
	// from older CLIs. Port of TypeScript SDK v0.3.268.
	LimitScope *string `json:"limit_scope,omitempty"`
	// OverageEnabled reports, on usage-limit warnings, whether the account
	// has extra usage turned on. Nil when absent and from older CLIs. Port
	// of TypeScript SDK v0.3.295.
	OverageEnabled *bool `json:"overage_enabled,omitempty"`
}

// RateLimitEvent represents a rate limit status change from the CLI.
type RateLimitEvent struct {
	Type          string        `json:"type"`
	RateLimitInfo RateLimitInfo `json:"rate_limit_info"`
	UUID          string        `json:"uuid,omitempty"`
	SessionID     string        `json:"session_id,omitempty"`
}

func (RateLimitEvent) messageMarker() {}

// ConversationResetMessage is emitted when the session's conversation is
// replaced without ending the connection — e.g. after "/clear", or any other
// flow that discards the transcript mid-session.
//
// In streaming input mode a single connection can carry many user turns, and
// a reset clears the conversation history *and* zeroes the running totals
// reported on subsequent [ResultMessage] values (e.g. TotalCostUSD). If a
// caller accumulates those totals across a long-lived session, it should
// snapshot them when this message arrives.
//
// Port of Python SDK commit 54dd3b4 (anthropics/claude-agent-sdk-python#1196);
// Trigger/UserMessageUUID/Timestamp are a port of TypeScript SDK v0.3.281.
type ConversationResetMessage struct {
	// NewConversationID is an opaque identifier for the fresh conversation,
	// for UIs to key an empty transcript on (and discard any cached session
	// title). This is NOT the new session ID: read that from the next
	// [ResultMessage] (Python SDK v0.2.195).
	NewConversationID string `json:"new_conversation_id"`
	// UUID is the unique ID of this message.
	UUID string `json:"uuid"`
	// SessionID is the ID of the session that was reset. Messages that
	// arrive right after this one can still carry it (Python SDK v0.2.195).
	SessionID string `json:"session_id"`
	// Trigger is what discarded the conversation. Informational: a caller
	// should reset on every ConversationResetMessage regardless of this
	// value, and treat an empty (older CLI) or unrecognized value as an
	// unspecified reset. Empty from older CLIs.
	Trigger ConversationResetTrigger `json:"trigger,omitempty"`
	// UserMessageUUID is, only when Trigger is
	// [ConversationResetTriggerClear], the UUID of the user message whose
	// "/clear" was executed — letting a caller match this frame to a
	// "/clear" message it has already seen, whichever arrives first,
	// instead of relying on arrival order. Empty for other triggers and
	// from older CLIs.
	UserMessageUUID string `json:"user_message_uuid,omitempty"`
	// Timestamp is when the reset happened, as an ISO 8601 string in UTC
	// read from the clock of the process that performed it. Meant for
	// display, not for ordering frames. Empty from older CLIs; a caller can
	// fall back to the time it received the frame.
	Timestamp string `json:"timestamp,omitempty"`
}

func (ConversationResetMessage) messageMarker() {}

// ConversationResetTrigger identifies what discarded the conversation on a
// [ConversationResetMessage].
type ConversationResetTrigger string

const (
	// ConversationResetTriggerClear is the "/clear" command, or its
	// "/reset"/"/new" aliases.
	ConversationResetTriggerClear ConversationResetTrigger = "clear"
	// ConversationResetTriggerPlanModeExit is leaving plan mode with the
	// clear-context option.
	ConversationResetTriggerPlanModeExit ConversationResetTrigger = "plan_mode_exit"
	// ConversationResetTriggerFreshSession is a flow that starts a fresh
	// session to implement an approved plan.
	ConversationResetTriggerFreshSession ConversationResetTrigger = "fresh_session"
	// ConversationResetTriggerOnboarding is an onboarding flow re-run
	// inside an existing session.
	ConversationResetTriggerOnboarding ConversationResetTrigger = "onboarding"
)

// SubagentRetryInfo carries retry-attempt bookkeeping for a subagent that is
// being retried after a failure. Populated on ToolProgressMessage.SubagentRetry
// when the CLI is currently retrying a subagent launch.
type SubagentRetryInfo struct {
	AgentID      string `json:"agent_id"`
	Attempt      int    `json:"attempt"`
	MaxRetries   int    `json:"max_retries"`
	RetryDelayMs int    `json:"retry_delay_ms"`
	// ErrorStatus is the HTTP status code from the failing attempt, when
	// available. Nil when not provided by the CLI.
	ErrorStatus   *int   `json:"error_status"`
	ErrorCategory string `json:"error_category"`
}

// ToolProgressMessage is a top-level "tool_progress" message emitted while a
// tool call (including subagent-spawning Task/Agent calls) is in progress.
// Unlike TaskProgressMessage (a "system"/"task_progress" subtype), this is
// its own top-level message type and does not embed SystemMessage.
// Port of TypeScript SDK bundled sdk-tools.d.ts (SDKToolProgressMessage).
type ToolProgressMessage struct {
	ToolUseID string `json:"tool_use_id"`
	ToolName  string `json:"tool_name"`
	// ParentToolUseID is the tool-use ID of the enclosing tool call, or nil
	// when this tool call is not nested inside another.
	ParentToolUseID    *string `json:"parent_tool_use_id"`
	ElapsedTimeSeconds float64 `json:"elapsed_time_seconds"`
	// TaskID identifies the task this progress report belongs to, when the
	// tool call is running as part of a task. Empty when not provided.
	TaskID    string `json:"task_id,omitempty"`
	UUID      string `json:"uuid"`
	SessionID string `json:"session_id"`
	// Heartbeat indicates this progress report is a periodic keep-alive
	// rather than a report tied to actual tool progress.
	Heartbeat bool `json:"heartbeat,omitempty"`
	// SubagentType identifies the type of subagent this progress report
	// belongs to, when the tool call is a subagent-spawning call. Empty when
	// not applicable.
	SubagentType string `json:"subagent_type,omitempty"`
	// SubagentRetry is populated when the CLI is currently retrying a
	// subagent launch after a failure. Nil when no retry is in progress.
	SubagentRetry *SubagentRetryInfo `json:"subagent_retry,omitempty"`
	// Description is a description of the tool call this progress report
	// belongs to, when Claude Code sends one. Empty when not provided.
	// The TypeScript SDK leaves its meaning undocumented. Port of
	// TypeScript SDK v0.3.333.
	Description string `json:"description,omitempty"`
}

func (ToolProgressMessage) messageMarker() {}

// ToolUseSummaryMessage is the CLI's short, model-written label for a batch
// of tool calls, such as "Listed files, counted a.txt lines". The CLI emits
// it only when started with CLAUDE_CODE_EMIT_TOOL_USE_SUMMARIES=true in its
// environment (settable via Options.Env), and it arrives after the assistant
// text that follows the calls, before the turn's ResultMessage. Claude
// Desktop titles its collapsed tool groups with it. Its own top-level message
// type; observed with Claude Code CLI 2.1.312. Matches the TypeScript SDK's
// SDKToolUseSummaryMessage.
type ToolUseSummaryMessage struct {
	Summary string `json:"summary"`
	// PrecedingToolUseIDs are the tool_use ids of the calls the summary
	// covers, in the order they were made.
	PrecedingToolUseIDs []string `json:"preceding_tool_use_ids"`
	UUID                string   `json:"uuid"`
	SessionID           string   `json:"session_id"`
}

func (ToolUseSummaryMessage) messageMarker() {}

// The following prefix buckets classify a rate-limit-related message string
// (e.g. surfaced in a ResultMessage or system message) by matching its
// leading text with strings.HasPrefix, without hand-mirroring the literal
// strings at each call site. They are plain []string, not arrays, so callers
// must treat them as read-only: Go has no way to enforce immutability on a
// slice. Port of TypeScript SDK v0.3.211 (published as @alpha exports;
// values confirmed from the npm package's bundled sdk.d.ts, since the
// TypeScript SDK's GitHub repository does not expose its .ts source).
var (
	// OrgPolicyLimitPrefixes matches messages indicating the org has
	// disabled this service via policy.
	OrgPolicyLimitPrefixes = []string{
		"This service is disabled for your org",
	}

	// UsageLimitErrorPrefixes matches messages indicating usage credits or
	// allocation have been exhausted or disabled, blocking further use.
	UsageLimitErrorPrefixes = []string{
		"You've hit your",
		"You've reached your",
		"You're out of usage credits",
		"Your org is out of usage · add funds to continue",
		"Your org is out of usage · contact your admin",
		"Your seat type doesn't include usage credits",
		"Your seat type doesn't include usage",
		"Your usage allocation has been disabled by your admin",
		"Your group's usage limit is set to $0",
		"Fable 5 requires usage credits",
		"You're out of extra usage",
		"Your seat type doesn't include extra usage",
	}

	// UsageTransitionPrefixes matches messages announcing a switch onto
	// usage credits or a usage allocation after a prior limit condition.
	UsageTransitionPrefixes = []string{
		"You're now using usage credits",
		"You're now using your usage allocation",
		"Now using your usage allocation",
		"Now using usage credits",
		"Now using credits",
		"You're now using extra usage",
		"Now using extra usage",
	}

	// UsageWarningPrefixes matches messages warning that usage is
	// approaching a limit, short of an outright rejection.
	UsageWarningPrefixes = []string{
		"You've used",
		"You're close to",
	}
)

// ContextUsageCategory is one row of the [ContextUsage] breakdown.
type ContextUsageCategory struct {
	// ID identifies which row this is, one of the ContextUsageCategoryID
	// constants. Stable where Name is not: match a particular row on this.
	// Empty from a CLI that predates it; treat an unknown value as absent.
	ID         string `json:"id,omitempty"`
	Name       string `json:"name"`
	Tokens     int    `json:"tokens"`
	Color      string `json:"color,omitempty"`
	IsDeferred bool   `json:"isDeferred,omitempty"`
	// Kind classifies the row: "used", "free", "buffer" or "deferred".
	Kind string `json:"kind,omitempty"`
}

// ContextUsageMemoryFile is one memory file's share of [ContextUsage].
type ContextUsageMemoryFile struct {
	Path   string `json:"path"`
	Type   string `json:"type"`
	Tokens int    `json:"tokens"`
}

// ContextUsageMCPTool is one MCP tool's share of [ContextUsage].
type ContextUsageMCPTool struct {
	Name       string `json:"name"`
	ServerName string `json:"serverName"`
	Tokens     int    `json:"tokens"`
	IsLoaded   *bool  `json:"isLoaded,omitempty"`
}

// ContextUsageMCPInstructions is one MCP server's estimated share of the
// "mcp_instructions" row. Only present where the CLI answers on its own
// stdio and no server stores or forwards the reply.
type ContextUsageMCPInstructions struct {
	// ServerName is as mcp_status reports it and mcp_toggle takes it (not
	// normalized, unlike [ContextUsageMCPTool.ServerName]).
	ServerName string `json:"serverName"`
	Tokens     int    `json:"tokens"`
}

// ContextUsageAgent is one subagent definition's share of [ContextUsage].
type ContextUsageAgent struct {
	AgentType string `json:"agentType"`
	Source    string `json:"source"`
	// PluginID is the providing plugin's id (name and marketplace), when
	// there is one and the CLI answers on its own stdio.
	PluginID string `json:"pluginId,omitempty"`
	// Path is the absolute path of the agent's file on the machine the CLI
	// runs on; absent for an agent with no file or where the reply is
	// forwarded.
	Path   string `json:"path,omitempty"`
	Tokens int    `json:"tokens"`
}

// ContextUsageSkill is one skill's frontmatter share of [ContextUsage].
type ContextUsageSkill struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	// PluginName is the providing plugin's name; not unique across
	// marketplaces ([ContextUsageSkill.PluginID] is).
	PluginName string `json:"pluginName,omitempty"`
	// PluginID is the providing plugin's id (name and marketplace), when
	// there is one and the CLI answers on its own stdio.
	PluginID string `json:"pluginId,omitempty"`
	// Path is the absolute path of the skill's file on the machine the CLI
	// runs on; absent for a skill with no file or where the reply is
	// forwarded.
	Path   string `json:"path,omitempty"`
	Tokens int    `json:"tokens"`
}

// ContextUsageSkills groups the skills row of [ContextUsage].
type ContextUsageSkills struct {
	TotalSkills      int                 `json:"totalSkills"`
	IncludedSkills   int                 `json:"includedSkills"`
	Tokens           int                 `json:"tokens"`
	SkillFrontmatter []ContextUsageSkill `json:"skillFrontmatter"`
}

// ContextUsageRecommendation is one recommended change in [ContextUsage].
type ContextUsageRecommendation struct {
	// Key is the behavior key, or "agent", "skill", "plugin" or "mcp_server"
	// for a named source.
	Key string `json:"key"`
	// Pct is the share of the weighted local usage this touches, 0-100.
	Pct float64 `json:"pct"`
	// Title says what to do, verb first.
	Title string `json:"title"`
	// Detail is a few words: what the scan saw, or the command to run.
	Detail string `json:"detail,omitempty"`
}

// ContextUsageFix is what one "fix" action does for [ContextUsage].
type ContextUsageFix struct {
	// Keys are the recommendations it covers.
	Keys []string `json:"keys"`
	// Messages are the user messages to send for the person, one each and in
	// order, at priority "later" so a running turn cannot reorder them: any
	// /effort commands first, then one prompt for the rest.
	Messages []string `json:"messages"`
}

// ContextUsage contains context window utilization broken down by category,
// as returned by [Client.GetContextUsage]. Port of TypeScript SDK
// SDKControlGetContextUsageResponse (stable row IDs, plugin IDs, file paths
// and MCP instruction shares: v0.3.304). Only the commonly used fields of
// the response are modeled.
type ContextUsage struct {
	Categories      []ContextUsageCategory        `json:"categories,omitempty"`
	TotalTokens     int                           `json:"totalTokens"`
	MaxTokens       int                           `json:"maxTokens,omitempty"`
	RawMaxTokens    int                           `json:"rawMaxTokens,omitempty"`
	Percentage      float64                       `json:"percentage,omitempty"`
	Model           string                        `json:"model,omitempty"`
	MemoryFiles     []ContextUsageMemoryFile      `json:"memoryFiles,omitempty"`
	MCPTools        []ContextUsageMCPTool         `json:"mcpTools,omitempty"`
	MCPInstructions []ContextUsageMCPInstructions `json:"mcpInstructions,omitempty"`
	Agents          []ContextUsageAgent           `json:"agents,omitempty"`
	Skills          *ContextUsageSkills           `json:"skills,omitempty"`
	// Recommendations lists one recommended change per notable behavior or
	// source, largest share first, worded for display. Port of TypeScript
	// SDK v0.3.305.
	Recommendations []ContextUsageRecommendation `json:"recommendations,omitempty"`
	// Fix describes what one "fix" action does; nil when nothing can be fixed
	// in the session that answered.
	Fix *ContextUsageFix `json:"fix,omitempty"`

	// Legacy fields; the CLI does not send them under these names.
	UsedTokens      int            `json:"used_tokens"`
	UsageByCategory map[string]int `json:"usage_by_category,omitempty"`
}

// SlashCommand describes one slash command available in the session
// (user-, project-, plugin- or MCP-server-defined, or built into Claude
// Code), as returned by [Client.SlashCommands] and [Client.SupportedCommands].
// Field names mirror the TypeScript SDK's SlashCommand shape verbatim. Port
// of TypeScript SDK v0.3.277 (Builtin).
type SlashCommand struct {
	// Name is the command's name, without the leading slash. A display name
	// with a space, other than a trailing " (MCP)", cannot be sent as /name,
	// so that command is listed under its own name. In a [Client.SlashCommands]
	// or [Client.SupportedCommands] list no two rows share a name: a command
	// whose display name runs another command is listed under its own name,
	// or not at all if it is hidden. An older Claude Code can list a name
	// twice; /name then runs the row with Builtin set, if there is one
	// (TypeScript SDK v0.3.334).
	Name string `json:"name"`
	// Description explains what the command does.
	Description string `json:"description"`
	// ArgumentHint hints at the command's expected arguments (e.g. "<file>").
	ArgumentHint string `json:"argumentHint,omitempty"`
	// Aliases lists alternate names that resolve to this command (e.g. /cost
	// and /stats both resolving to /usage).
	Aliases []string `json:"aliases,omitempty"`
	// Builtin is true when the command is Claude Code's own, and absent for
	// a command defined by a user, project, plugin or MCP server. Where rows
	// share a name (only in a list from an older Claude Code), running the
	// name invokes the marked row; an
	// unmarked row is only picked when no marked row shares its name. The
	// marker describes the row's name, not its aliases.
	Builtin bool `json:"builtin,omitempty"`
}

// PermissionRuleSource identifies where a permission rule entry returned by
// Client.ListPermissionRules came from.
type PermissionRuleSource string

const (
	// PermissionRuleSourceUserSettings is a rule from the user's settings file.
	PermissionRuleSourceUserSettings PermissionRuleSource = "userSettings"
	// PermissionRuleSourceProjectSettings is a rule from the project's shared settings file.
	PermissionRuleSourceProjectSettings PermissionRuleSource = "projectSettings"
	// PermissionRuleSourceLocalSettings is a rule from the project's local (gitignored) settings file.
	PermissionRuleSourceLocalSettings PermissionRuleSource = "localSettings"
	// PermissionRuleSourceFlagSettings is a rule from settings applied via a CLI flag.
	PermissionRuleSourceFlagSettings PermissionRuleSource = "flagSettings"
	// PermissionRuleSourcePolicySettings is a rule from managed/policy settings.
	PermissionRuleSourcePolicySettings PermissionRuleSource = "policySettings"
	// PermissionRuleSourceCliArg is a rule from a CLI argument such as --allowedTools.
	PermissionRuleSourceCliArg PermissionRuleSource = "cliArg"
	// PermissionRuleSourceCommand is a rule granted by a slash command.
	PermissionRuleSourceCommand PermissionRuleSource = "command"
	// PermissionRuleSourceSession is a rule granted for this session only (e.g. an interactive approval).
	PermissionRuleSourceSession PermissionRuleSource = "session"
	// PermissionRuleSourceMcpMount is a rule the CLI reports with the
	// "mcpMount" source (a rule tied to an MCP mount). Port of TypeScript SDK
	// v0.3.311.
	PermissionRuleSourceMcpMount PermissionRuleSource = "mcpMount"
	// PermissionRuleSourceToolsNarrowing is a rule derived from narrowing the available tool set.
	PermissionRuleSourceToolsNarrowing PermissionRuleSource = "toolsNarrowing"
	// PermissionRuleSourceMcpServerPolicy is a rule derived from an MCP server's own policy.
	PermissionRuleSourceMcpServerPolicy PermissionRuleSource = "mcpServerPolicy"
	// PermissionRuleSourceHostCredential is a rule derived from a host-supplied credential.
	PermissionRuleSourceHostCredential PermissionRuleSource = "hostCredential"
)

// PermissionRuleEditability indicates whether and how a permission rule
// entry returned by Client.ListPermissionRules can be changed.
type PermissionRuleEditability string

const (
	// PermissionRuleEditabilityPersistent means the rule can be edited and the change persists to disk.
	PermissionRuleEditabilityPersistent PermissionRuleEditability = "persistent"
	// PermissionRuleEditabilitySession means the rule can be edited, but the change lasts only for this session.
	PermissionRuleEditabilitySession PermissionRuleEditability = "session"
	// PermissionRuleEditabilityReadonly means the rule cannot be edited (e.g. it comes from managed policy).
	PermissionRuleEditabilityReadonly PermissionRuleEditability = "readonly"
)

// PermissionRuleDescription is a human-readable, structured description of a
// permission rule entry, split into a prefix, an optional emphasized
// segment, and an optional suffix so a host can render the emphasized part
// distinctly (e.g. bolded).
type PermissionRuleDescription struct {
	Prefix   string  `json:"prefix"`
	Emphasis *string `json:"emphasis,omitempty"`
	Suffix   *string `json:"suffix,omitempty"`
}

// PermissionRuleEntry is one live permission rule as returned by
// Client.ListPermissionRules — the same data the terminal's /permissions
// lists. Rule is stored verbatim by the CLI and may carry invisible or
// control characters.
type PermissionRuleEntry struct {
	// Behavior is the rule's effect: PermissionBehaviorAllow,
	// PermissionBehaviorDeny, or PermissionBehaviorAsk.
	Behavior PermissionBehavior `json:"behavior"`
	// Source identifies where this rule came from.
	Source PermissionRuleSource `json:"source"`
	// Rule is the rule text, stored verbatim (may carry invisible/control
	// characters). When [PermissionRulesState.Withheld] is true the text may
	// be cut (TypeScript SDK v0.3.324).
	Rule string `json:"rule"`
	// Description is an optional structured, human-readable description of the rule.
	Description *PermissionRuleDescription `json:"description,omitempty"`
	// Editability says whether and how this rule can be changed.
	Editability PermissionRuleEditability `json:"editability"`
	// NotInEffect, when true, means the rule is currently shadowed or otherwise not applied.
	NotInEffect *bool `json:"notInEffect,omitempty"`
}

// PermissionWorkspaceDirectory is one directory in the session's permission
// workspace, as returned by Client.ListPermissionRules.
type PermissionWorkspaceDirectory struct {
	Path string `json:"path"`
	// Source is a settings source (see PermissionRuleSource), "cliArg", or "session".
	Source string `json:"source"`
}

// PermissionRulesState is the session's live permission rules and workspace
// directories, as returned by Client.ListPermissionRules — the same data
// the terminal's /permissions command lists: rules from settings files plus
// session-only approvals, slash-command grants, and --allowedTools flag
// rules, each with its source.
type PermissionRulesState struct {
	Rules                []PermissionRuleEntry          `json:"rules"`
	WorkspaceDirectories []PermissionWorkspaceDirectory `json:"workspaceDirectories"`
	OriginalCwd          string                         `json:"originalCwd"`
	// ManagedOnly is true when allowManagedPermissionRulesOnly is pinned.
	ManagedOnly bool `json:"managedOnly"`
	// Errors carries any settings-parse errors encountered while assembling
	// this state. Its element shape (TypeScript's SDKSettingsParseError) is
	// not exposed in the bundled sdk.d.ts, so entries are passed through
	// untyped rather than modeled with an invented struct.
	Errors []map[string]any `json:"errors,omitempty"`
	// Withheld is true when this answer was cut because the connection
	// stores its answers (a cloud or self-hosted session): Rules holds only
	// rows from settings sources and mcpServerPolicy, WorkspaceDirectories
	// only folders from settings sources, each Errors entry only a fixed
	// "message" and an empty "path", and the response's
	// parentSettingsIncluded is absent. Where session folders are withheld,
	// WorkspaceDirectories is empty, OriginalCwd is "", and each rule other
	// than a bare tool name the session can send loses its Description and
	// goes as "Tool(withheld)", or as "(withheld)" where its tool name
	// cannot be sent. An ask or deny rule of that last kind goes as
	// "*(withheld)", so a client that matches rules by tool name treats it
	// as covering every tool. False for an answer that was not cut, and from
	// older CLIs. Port of TypeScript SDK v0.3.324.
	Withheld bool `json:"withheld,omitempty"`
}

// HookListingEvent summarizes one hook event in the CLI's /hooks menu
// listing: how many hooks are currently registered for it and whether it
// supports a matcher. Port of TypeScript SDK v0.3.269.
type HookListingEvent struct {
	Name            string `json:"name"`
	Summary         string `json:"summary"`
	SupportsMatcher bool   `json:"supportsMatcher"`
	HookCount       int    `json:"hookCount"`
}

// HookListingEditable describes the editable configuration backing a hook
// entry in the /hooks menu, present only for entries that support in-place
// editing. Port of TypeScript SDK v0.3.269.
type HookListingEditable struct {
	Matcher         string         `json:"matcher"`
	Config          map[string]any `json:"config"`
	HeadersRedacted *bool          `json:"headersRedacted,omitempty"`
}

// HookListingEntry describes a single registered hook as rendered by the
// CLI's read-only /hooks menu: display-ready strings with control
// characters revealed, its source and type, and any optional runtime
// metadata. Port of TypeScript SDK v0.3.269.
type HookListingEntry struct {
	Event            string               `json:"event"`
	Matcher          string               `json:"matcher"`
	Source           string               `json:"source"`
	SourceLabel      string               `json:"sourceLabel"`
	PluginName       *string              `json:"pluginName,omitempty"`
	Type             string               `json:"type"`
	DisplayText      string               `json:"displayText"`
	CommandText      string               `json:"commandText"`
	ContentLabel     string               `json:"contentLabel"`
	Condition        *string              `json:"condition,omitempty"`
	Timeout          *int                 `json:"timeout,omitempty"`
	StatusMessage    *string              `json:"statusMessage,omitempty"`
	RunsOnce         *bool                `json:"runsOnce,omitempty"`
	RunsInBackground *bool                `json:"runsInBackground,omitempty"`
	Disabled         *bool                `json:"disabled,omitempty"`
	Editable         *HookListingEditable `json:"editable,omitempty"`
}

// HookEventCatalogEntry describes one event in the full catalog of hookable
// events the CLI supports, independent of whether any hooks are currently
// registered for it. Port of TypeScript SDK v0.3.269.
type HookEventCatalogEntry struct {
	Name            string `json:"name"`
	Summary         string `json:"summary"`
	SupportsMatcher bool   `json:"supportsMatcher"`
}

// HooksListingPolicy reports managed-settings policy constraints on hooks
// for the running session, as rendered by the /hooks menu. Port of
// TypeScript SDK v0.3.269.
type HooksListingPolicy struct {
	DisabledByPolicy bool `json:"disabledByPolicy"`
	ManagedOnly      bool `json:"managedOnly"`
	PluginOnly       bool `json:"pluginOnly"`
	AllDisabled      bool `json:"allDisabled"`
	PolicyHookCount  int  `json:"policyHookCount"`
	// PolicyUnreadable is set when a managed settings source exists but
	// could not be read: what the organization configured is unknown, so
	// edit_hook refuses every edit (fail-closed) and a host should lock its
	// editing controls, as it does for the cases above. Port of TypeScript
	// SDK v0.3.271.
	PolicyUnreadable *bool `json:"policyUnreadable,omitempty"`
}

// HooksListingSafeMode reports the /hooks menu's safe-mode banner state.
// Port of TypeScript SDK v0.3.269.
type HooksListingSafeMode struct {
	ManagedHooksStillApply bool   `json:"managedHooksStillApply"`
	ExitHint               string `json:"exitHint"`
}

// HooksListingBareMode reports the /hooks menu's bare-mode banner state.
// Port of TypeScript SDK v0.3.269.
type HooksListingBareMode struct {
	ExitHint string `json:"exitHint"`
}

// HooksListing is the response to the get_hooks_listing control request: the
// same data the CLI's read-only /hooks menu renders — settings-file,
// session, and plugin hooks grouped by event and matcher, with
// display-ready strings and the policy/safe-mode/bare-mode state the menu
// banners on. It is a snapshot at request time; re-request when the
// consuming surface (re)opens. Errors carries the same untyped
// settings-parse-error shape GetSettings-adjacent responses already surface.
// Port of TypeScript SDK v0.3.269.
type HooksListing struct {
	Events       []HookListingEvent      `json:"events"`
	Hooks        []HookListingEntry      `json:"hooks"`
	EventCatalog []HookEventCatalogEntry `json:"eventCatalog"`
	Policy       HooksListingPolicy      `json:"policy"`
	SafeMode     *HooksListingSafeMode   `json:"safeMode,omitempty"`
	BareMode     *HooksListingBareMode   `json:"bareMode,omitempty"`
	Errors       []map[string]any        `json:"errors,omitempty"`
}

// ModelScopedUsage holds token usage counts for a single model within a session.
// Port of TypeScript SDK v0.3.191.
type ModelScopedUsage struct {
	// Model is the model identifier (e.g. "claude-opus-4-8").
	Model string `json:"model"`
	// InputTokens is the total number of input tokens consumed by this model.
	InputTokens int `json:"input_tokens"`
	// OutputTokens is the total number of output tokens generated by this model.
	OutputTokens int `json:"output_tokens"`
	// CacheCreationInputTokens is the number of tokens written to the prompt cache.
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
	// CacheReadInputTokens is the number of tokens read from the prompt cache.
	CacheReadInputTokens int `json:"cache_read_input_tokens,omitempty"`
}

// ModelUsage holds the per-model token usage and cost breakdown reported on
// ResultMessage.ModelUsage. Field names mirror the TypeScript SDK's
// ModelUsage shape verbatim, since the CLI's raw modelUsage entries are
// passed through as-is. Port of TypeScript SDK v0.3.218 / Python SDK
// v0.2.126.
type ModelUsage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
	// ThinkingTokens is the number of thinking tokens, already counted
	// inside OutputTokens. Populated only on turns run on CLI versions that
	// record this field: nil when none did, and a partial count for a
	// resumed session that began on an older version. Port of TypeScript
	// SDK v0.3.257.
	ThinkingTokens           *int `json:"thinkingTokens,omitempty"`
	CacheReadInputTokens     int  `json:"cacheReadInputTokens"`
	CacheCreationInputTokens int  `json:"cacheCreationInputTokens"`
	// CacheCreationEphemeral5mInputTokens is the number of cache writes with
	// a 5-minute lifetime, already counted inside CacheCreationInputTokens.
	// This and CacheCreationEphemeral1hInputTokens can add up to less than
	// CacheCreationInputTokens, because a response that does not report how
	// long its cache writes live adds to neither. CostUSD prices these writes
	// at the 5-minute rate. Counts only turns run on CLI versions that record
	// this field: nil when none did, and an undercount when part of the
	// session ran on an older version. Port of TypeScript SDK v0.3.311.
	CacheCreationEphemeral5mInputTokens *int `json:"cacheCreationEphemeral5mInputTokens,omitempty"`
	// CacheCreationEphemeral1hInputTokens is the number of cache writes with
	// a 1-hour lifetime, already counted inside CacheCreationInputTokens.
	// CostUSD prices them at the 1-hour rate when the model's price table has
	// one (the built-in list prices do; in a managed-settings modelPricing
	// row it is cacheWrite1h, or cacheWrite where that is not set, per
	// TypeScript SDK v0.3.334). CostUSD never uses the 1-hour rate for a
	// response that a fallback model served after a refusal. Nil or an
	// undercount in the same cases as CacheCreationEphemeral5mInputTokens.
	// Port of TypeScript SDK v0.3.311.
	CacheCreationEphemeral1hInputTokens *int    `json:"cacheCreationEphemeral1hInputTokens,omitempty"`
	WebSearchRequests                   int     `json:"webSearchRequests"`
	CostUSD                             float64 `json:"costUSD"`
	ContextWindow                       int     `json:"contextWindow"`
	MaxOutputTokens                     int     `json:"maxOutputTokens"`
	// CanonicalModel is the canonical model id used for the pricing lookup
	// (e.g. "claude-opus-4-8"), which may differ from the raw model string
	// this entry is keyed by (provider-specific ids, aliases). Empty when
	// not provided by the CLI.
	CanonicalModel string `json:"canonicalModel,omitempty"`
	// Provider is the API provider that served this model ("firstParty",
	// "bedrock", "vertex", "foundry", "anthropicAws", "anthropicGoogleCloud",
	// "mantle", "gateway"). Empty when not provided by the CLI.
	Provider string `json:"provider,omitempty"`
	// CostBasis is which price table the most recent request for this model
	// was priced at: "list" (Claude Code's built-in list prices), "managed"
	// (the organization's managed-settings modelPricing rates or
	// multiplier), or "unknown" (no pricing row and no built-in price
	// matched the model ID, so CostUSD is a guess at the default model's
	// rate). Overwritten per request like CanonicalModel, so a consumer
	// that differences the cumulative CostUSD per turn gets that turn's
	// basis. Empty until this process has priced a request for the model
	// (e.g. right after --resume) and on CLIs that predate the field; treat
	// as "list". Port of TypeScript SDK v0.3.246.
	CostBasis string `json:"costBasis,omitempty"`
}

// UsageDataExperimental contains session cost, plan rate-limit, and local
// usage data returned by Client.GetUsageExperimental.
//
// WARNING: This API shape is experimental and may change or be removed
// without notice. Port of TypeScript SDK v0.3.169.
type UsageDataExperimental struct {
	// TotalCostUSD is the cumulative cost for this session in US dollars.
	TotalCostUSD *float64 `json:"total_cost_usd,omitempty"`
	// PlanRateLimit contains plan-tier rate-limit status.
	PlanRateLimit map[string]any `json:"plan_rate_limit,omitempty"`
	// LocalUsage contains local usage-behavior data.
	LocalUsage map[string]any `json:"local_usage,omitempty"`
	// ModelScoped contains per-model token usage breakdowns for the session.
	// Port of TypeScript SDK v0.3.191.
	ModelScoped []ModelScopedUsage `json:"model_scoped,omitempty"`
	// SubscriptionType is the claude.ai subscription type (e.g. "pro",
	// "max", "team", "enterprise"). Nil for API key and third-party
	// provider sessions, and from CLIs that do not send it. Port of
	// TypeScript SDK v0.3.335.
	SubscriptionType *string `json:"subscription_type,omitempty"`
	// RateLimitsAvailable is false when plan rate limits do not apply (API
	// key, Bedrock, Vertex, or missing profile scope); RateLimits is then
	// nil. Nil when the CLI does not send it. Port of TypeScript SDK
	// v0.3.335.
	RateLimitsAvailable *bool `json:"rate_limits_available,omitempty"`
	// RateLimits holds the plan rate-limit utilization windows from the
	// claude.ai usage endpoint. Nil when unavailable. Port of TypeScript
	// SDK v0.3.335.
	RateLimits *UsageRateLimits `json:"rate_limits,omitempty"`
}

// UsageRateLimitWindow is one plan rate-limit window in
// [UsageRateLimits]. Experimental — the shape may change upstream. Port of
// TypeScript SDK v0.3.335.
type UsageRateLimitWindow struct {
	// Utilization is the percentage of the window used, 0-100. Use it to
	// tell whether the limit is reached. Nil when not known.
	Utilization *float64 `json:"utilization,omitempty"`
	// UtilizationPrecise is the same percentage to one decimal, for
	// display. Nil when not known. To tell whether the limit is reached,
	// use Utilization: a blocked account can read just under 100 here.
	UtilizationPrecise *float64 `json:"utilization_precise,omitempty"`
	// ResetsAt is the ISO 8601 timestamp when the window resets. Nil when
	// not known.
	ResetsAt *string `json:"resets_at,omitempty"`
}

// UsageModelScopedRateLimit is a per-model weekly rate-limit window in
// [UsageRateLimits.ModelScoped]. Experimental — the shape may change
// upstream. Port of TypeScript SDK v0.3.335.
type UsageModelScopedRateLimit struct {
	// DisplayName is the server-supplied label for the model bucket.
	DisplayName string `json:"display_name"`
	// Utilization is the percentage of the window used, 0-100. Nil when
	// not known.
	Utilization *float64 `json:"utilization,omitempty"`
	// UtilizationPrecise is the same percentage to one decimal, for
	// display. Nil when not known. To tell whether the limit is reached,
	// use Utilization.
	UtilizationPrecise *float64 `json:"utilization_precise,omitempty"`
	// ResetsAt is the ISO 8601 timestamp when the window resets. Nil when
	// not known.
	ResetsAt *string `json:"resets_at,omitempty"`
}

// UsageRateLimits holds the plan rate-limit utilization windows of a
// get_usage reply, carried on [UsageDataExperimental.RateLimits]. Each
// window is nil when the CLI sent none. Experimental — the shape may
// change upstream. Port of TypeScript SDK v0.3.335.
type UsageRateLimits struct {
	FiveHour          *UsageRateLimitWindow `json:"five_hour,omitempty"`
	SevenDay          *UsageRateLimitWindow `json:"seven_day,omitempty"`
	SevenDayOAuthApps *UsageRateLimitWindow `json:"seven_day_oauth_apps,omitempty"`
	SevenDayOpus      *UsageRateLimitWindow `json:"seven_day_opus,omitempty"`
	SevenDaySonnet    *UsageRateLimitWindow `json:"seven_day_sonnet,omitempty"`
	// ModelScoped are the per-model weekly windows. Nil when nothing is
	// known about them (an answer served from cached data, or rows the
	// server's allowlist hides); an empty, non-nil slice means the usage
	// endpoint answered and listed no per-model weekly window for this
	// account.
	ModelScoped []UsageModelScopedRateLimit `json:"model_scoped,omitempty"`
	// ExtraUsage is the extra-usage (overage) spend. Nil when the plan has
	// none.
	ExtraUsage *AssistantUsageReportExtraUsage `json:"extra_usage,omitempty"`
}

// SDKSessionInfo contains session metadata returned by ListSessions and GetSessionInfo.
type SDKSessionInfo struct {
	SessionID    string  `json:"session_id"`
	Summary      string  `json:"summary"`
	LastModified int64   `json:"last_modified"`
	FileSize     *int64  `json:"file_size,omitempty"`
	CustomTitle  string  `json:"custom_title,omitempty"`
	FirstPrompt  string  `json:"first_prompt,omitempty"`
	GitBranch    string  `json:"git_branch,omitempty"`
	Cwd          string  `json:"cwd,omitempty"`
	Tag          *string `json:"tag,omitempty"`
	CreatedAt    *int64  `json:"created_at,omitempty"`
	// Archived reports whether the session is archived (see
	// [ArchiveSession]): false if it was and has been unarchived, or a
	// prompt was sent in it since. Nil if it never was, and for sessions
	// listed from a [SessionStore]. Port of TypeScript SDK v0.3.324.
	Archived *bool `json:"archived,omitempty"`
}

// ReadStateEntry is a single file-state record used by
// [Client.SeedReadState]. It tells the CLI which files the caller has read
// out-of-band so that Edit-style tools can operate across context
// compactions without a fresh Read.
type ReadStateEntry struct {
	Path  string `json:"path"`
	Mtime int64  `json:"mtime"`
}

// InterruptReceipt is the result of [Client.Interrupt] on CLIs advertising
// the "interrupt_receipt_v1" protocol capability (see
// [ServerCapabilities.Capabilities]); older CLIs return a zero-value receipt
// with a nil StillQueued. Port of TypeScript SDK v0.3.205.
type InterruptReceipt struct {
	// StillQueued lists uuids of async user messages that survive this
	// interrupt: commands still in the queue, plus any batch already
	// dequeued for the imminent turn but not yet reachable by the abort,
	// plus any user message the CLI has read from its input stream but not
	// yet queued (held, for instance, while a model change is still being
	// checked or behind start-up work; TypeScript SDK v0.3.318).
	// These WILL run unless cancelled first via a mechanism outside this
	// SDK's current surface. Coverage caveats: only uuid-stamped messages
	// appear (a message enqueued without a uuid still runs but is never
	// listed, so an empty slice does not mean "nothing will run"); only
	// main-thread messages are listed; the list may include
	// internally-enqueued uuids the caller never sent (cron triggers,
	// auto-resume continuations) — treat unknown uuids as informational
	// rather than an error.
	//
	// A worker of a cloud session may treat a plain interrupt from a person
	// differently: if it reads the interrupt before its first turn, while
	// it holds a prompt from the worker before it, the interrupt stops the
	// turn of that prompt, and listed messages that no turn has started
	// then run (TypeScript SDK v0.3.323).
	StillQueued []string
	// Cancelled lists uuids of main-thread commands cancelled by this
	// interrupt, whether removed from the queue or dropped before it was
	// queued (a message the CLI had read and was still holding; TypeScript
	// SDK v0.3.318). Populated only by [Client.InterruptCancelQueued] on CLIs
	// advertising the "interrupt_cancel_queued_v1" protocol capability (see
	// [ServerCapabilities.Capabilities]); nil for [Client.Interrupt] and on
	// older CLIs, in which case StillQueued reports the same commands
	// instead. Port of TypeScript SDK v0.3.219.
	//
	// One exception: in a remote session, behind a flag, a plain
	// [Client.Interrupt] may also return Cancelled, listing only the
	// messages it cancelled that the server had sent again and the CLI was
	// holding aside to run later. No capability advertises this (TypeScript
	// SDK v0.3.321).
	Cancelled []string
}

// RewindFilesResult is the result of a [Client.RewindFiles] operation.
// Port of TypeScript SDK v0.3.216.
type RewindFilesResult struct {
	// CanRewind reports whether the rewind was (or, for a dry run, would be)
	// possible.
	CanRewind bool `json:"canRewind"`
	// Error contains a human-readable explanation when CanRewind is false.
	Error string `json:"error,omitempty"`
	// FilesChanged lists the tracked file paths that were restored or deleted.
	FilesChanged []string `json:"filesChanged,omitempty"`
	// Insertions is the number of lines inserted across all changed files.
	Insertions int `json:"insertions,omitempty"`
	// Deletions is the number of lines deleted across all changed files.
	Deletions int `json:"deletions,omitempty"`
	// SkippedLinks counts files that were NOT restored or deleted because a
	// symlink, hard link, or other non-regular file was detected at the
	// tracked path, its parent directory no longer resolves to where it
	// pointed when the checkpoint was taken, it is on another computer and
	// the session was resumed, it is behind a link in a folder that sandboxed
	// commands can write (TypeScript SDK v0.3.326), its backup could not be
	// safely read, or a backup failed (see SkippedForFailedBackup; TypeScript
	// SDK v0.3.347). Only populated by a real (non-dry-run) rewind — on a dry
	// run response the field is never set and the preview counts do not
	// reflect link-safety refusals. Absent or 0 on a real rewind means no
	// link-safety refusals occurred; other per-file failures (for example a
	// missing backup file) are logged and reported in telemetry but are not
	// counted here; when a file fails to restore and none changes, the
	// rewind itself fails (CanRewind false; TypeScript SDK v0.3.331).
	SkippedLinks int `json:"skippedLinks,omitempty"`
	// SkippedForFailedBackup counts files the rewind leaves as they are
	// because a backup failed: each file whose backup failed at the
	// checkpoint, every file created since such a failure (it may hold text
	// moved out of one), and each file edited since that could not be backed
	// up at all. A real rewind also counts them in SkippedLinks. A dry run
	// reports the count too, and leaves these files out of FilesChanged.
	// Zero when there are none, or from a Claude Code version that predates
	// it. Port of TypeScript SDK v0.3.347.
	SkippedForFailedBackup int `json:"skippedForFailedBackup,omitempty"`
}

// ServerCapabilities describes model-level capabilities reported by the CLI
// during session initialization. These fields allow callers to dynamically
// check which effort levels and thinking modes the currently active model
// supports, rather than hard-coding assumptions.
type ServerCapabilities struct {
	// SupportsEffort is true when the current model accepts the --effort flag.
	SupportsEffort bool `json:"supportsEffort"`
	// SupportedEffortLevels lists the effort values the model accepts.
	// Empty when SupportsEffort is false.
	SupportedEffortLevels []Effort `json:"supportedEffortLevels,omitempty"`
	// SupportsAdaptiveThinking is true when the model supports adaptive
	// thinking mode (ThinkingConfigAdaptive).
	SupportsAdaptiveThinking bool `json:"supportsAdaptiveThinking"`
	// SupportsFastMode is true when the current model supports fast mode
	// (e.g. Opus fast mode). Port of TypeScript SDK v0.2.69.
	SupportsFastMode bool `json:"supportsFastMode"`
	// FastModeState reports whether fast inference mode is currently active
	// for the session, distinct from SupportsFastMode's static per-model
	// capability bit. Empty on CLIs that predate this field. Port of
	// TypeScript SDK v0.3.219.
	FastModeState FastModeState `json:"fast_mode_state,omitempty"`
	// FastModeDisabledReason explains why FastModeState isn't
	// FastModeStateOn. Empty when fast mode is on or the CLI didn't report a
	// reason. Port of TypeScript SDK v0.3.219.
	FastModeDisabledReason FastModeDisabledReason `json:"fast_mode_disabled_reason,omitempty"`
	// MemoryPaths is the list of memory file paths loaded at session initialization.
	// Empty when no memory files are configured.
	MemoryPaths []string `json:"memoryPaths,omitempty"`
	// ClaudeCodeVersion is the version of the Claude Code CLI serving the
	// session, known before the first turn. Empty on CLIs that predate this
	// field. Port of TypeScript SDK v0.3.296.
	ClaudeCodeVersion string `json:"claude_code_version,omitempty"`
	// Capabilities lists protocol capabilities the CLI supports, letting
	// callers feature-detect instead of version-sniffing. This is an open
	// set: ignore unknown values and check only for the specific values you
	// use. Known values include "interrupt_receipt_v1" (the interrupt
	// control response's success payload carries a still_queued list of
	// uuids) and "interrupt_cancel_queued_v1" ([Client.InterruptCancelQueued]
	// is honored; cancelled commands are listed under the response's
	// cancelled field), "sdk_mcp_manifests" and
	// "sdk_mcp_tools_list_changed" (SDK MCP server tool manifests; TypeScript
	// SDK v0.3.286, which also adds an initialize response field
	// "sdk_mcp_manifests_parked" readable from the raw initialization
	// result) and "reload_plugins_refuse_if_busy_v1"
	// ([ReloadPluginsOptions.RefuseIfBusy] is honored; TypeScript SDK
	// v0.3.324). Empty on CLIs that predate this field. Port of
	// TypeScript SDK v0.3.205 / v0.3.219.
	Capabilities []string `json:"capabilities,omitempty"`
	// ResumesDeferredTool is true when this session (a resume) will start a
	// turn with no prompt for a tool call that a PreToolUse hook deferred,
	// and a result follows that turn. The call's hook callbacks answer over
	// stdin, which [Client] keeps open until Close. False otherwise and on
	// CLIs that predate the field. Port of TypeScript SDK v0.3.339.
	ResumesDeferredTool bool `json:"resumes_deferred_tool,omitempty"`
}

// SessionMessage represents a user or assistant message from a session transcript.
//
// For subagent transcripts (returned by [GetSubagentMessages] and
// [GetSubagentMessagesFromStore]), ParentToolUseID and ParentAgentID are
// populated from the subagent's metadata sidecar (the on-disk ".meta.json"
// file, or the synthetic "agent_metadata" entry in a [SessionStore]) and
// applied uniformly to every message in that subagent's transcript:
// ParentToolUseID identifies the tool call that spawned the subagent, and
// ParentAgentID identifies its immediate parent agent, which lets callers
// reconstruct depth-2+ agent trees when a subagent itself spawned further
// nested subagents. Both are empty for main-session messages.
type SessionMessage struct {
	Type            string `json:"type"` // "user" or "assistant"
	UUID            string `json:"uuid"`
	SessionID       string `json:"session_id"`
	Message         any    `json:"message"`
	ParentToolUseID string `json:"parent_tool_use_id,omitempty"`
	ParentAgentID   string `json:"parent_agent_id,omitempty"`
}

// SessionKey identifies a single transcript stream in a [SessionStore].
//
// ProjectKey is the per-project namespace (typically derived via
// [ProjectKeyForDirectory] from an absolute project directory). SessionID is
// the session's UUID. Subpath is empty for the main session transcript and
// non-empty for sibling streams such as subagent transcripts (e.g.
// "subagents/agent-xyz").
type SessionKey struct {
	ProjectKey string `json:"project_key"`
	SessionID  string `json:"session_id"`
	Subpath    string `json:"subpath,omitempty"`
}

// SessionStoreEntry is one JSONL line from a transcript, represented as a
// parsed JSON object. [SessionStore] adapters persist these verbatim —
// they must round-trip through [SessionStore.Append] and [SessionStore.Load]
// without the adapter interpreting individual fields.
type SessionStoreEntry = map[string]any

// SessionStoreListEntry is one row returned by
// [SessionStoreLister.ListSessions]. Mtime is the adapter's storage write
// time in Unix epoch milliseconds, and must share a clock with the mtime
// embedded in [SessionSummaryEntry] for the same session so the fast-path
// staleness check (summary.Mtime < list mtime) is meaningful.
type SessionStoreListEntry struct {
	SessionID string `json:"session_id"`
	Mtime     int64  `json:"mtime"`
}

// SessionSummaryEntry is a per-session summary sidecar maintained by
// adapters that implement [SessionStoreSummarizer]. Mtime is the storage
// write time in Unix epoch milliseconds. Data is opaque state produced by
// [FoldSessionSummary] — adapters persist it verbatim and do not interpret
// individual keys.
type SessionSummaryEntry struct {
	SessionID string         `json:"session_id"`
	Mtime     int64          `json:"mtime"`
	Data      map[string]any `json:"data"`
}

// SessionListSubkeysKey identifies the main transcript whose sibling
// subkeys (subagent transcripts and other sub-streams) should be listed
// via [SessionStoreSubkeys.ListSubkeys].
type SessionListSubkeysKey struct {
	ProjectKey string `json:"project_key"`
	SessionID  string `json:"session_id"`
}

// TaskOutput is the response from Client.GetTaskOutput: the tail of a
// background shell or Monitor task's output. Port of TypeScript SDK v0.3.287
// (SDKControlGetTaskOutputResponse).
type TaskOutput struct {
	// Output is the end of the output (at most the last 8 KiB), decoded as
	// UTF-8; empty when the command has written nothing yet.
	Output string `json:"output"`
	// TotalBytes is the size of the whole output in bytes.
	TotalBytes int `json:"total_bytes"`
	// Truncated reports whether Output holds only the end of a longer output.
	Truncated bool `json:"truncated"`
	// TaskID is the task_id of the request this answers. Clients that share
	// a session can send the same request_id, so if it differs from the
	// taskID passed to Client.GetTaskOutput, the reply was meant for another
	// client: ignore it. Empty from a Claude Code version that predates it.
	// Port of TypeScript SDK v0.3.347.
	TaskID string `json:"task_id,omitempty"`
}
