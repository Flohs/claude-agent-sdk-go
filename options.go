package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Model string constants for use with Options.Model.
// Callers may also pass any valid model identifier string directly.
const (
	// ModelFable5 is the full identifier for Claude Fable 5.
	ModelFable5 = "claude-fable-5"
	// ModelFable is the short alias for claude-fable-5.
	ModelFable = "fable"
	// ModelOpus48 is the full identifier for Claude Opus 4.8.
	ModelOpus48 = "claude-opus-4-8"
	// ModelOpus is the short alias for Opus.
	ModelOpus = "opus"
	// ModelSonnet46 is the full identifier for Claude Sonnet 4.6.
	ModelSonnet46 = "claude-sonnet-4-6"
	// ModelSonnet is the short alias for Sonnet.
	ModelSonnet = "sonnet"
	// ModelHaiku45 is the full identifier for Claude Haiku 4.5.
	ModelHaiku45 = "claude-haiku-4-5-20251001"
	// ModelHaiku is the short alias for Haiku.
	ModelHaiku = "haiku"
)

// PermissionMode controls tool execution permissions.
type PermissionMode string

const (
	PermissionModeDefault           PermissionMode = "default"
	PermissionModeAcceptEdits       PermissionMode = "acceptEdits"
	PermissionModePlan              PermissionMode = "plan"
	PermissionModeBypassPermissions PermissionMode = "bypassPermissions"
	PermissionModeDontAsk           PermissionMode = "dontAsk"
	PermissionModeAuto              PermissionMode = "auto"
	// PermissionModeManual is an accepted alias for PermissionModeDefault.
	PermissionModeManual PermissionMode = "manual"
)

// SetPermissionModeResponse is the success payload answering a
// set_permission_mode control request, returned by
// [Client.SetPermissionModeWithResult]. Port of TypeScript SDK v0.3.332.
type SetPermissionModeResponse struct {
	// Mode is the permission mode now in effect, which can differ from the
	// one asked for.
	Mode PermissionMode `json:"mode,omitempty"`
}

// validPermissionModes enumerates every value validatePermissionMode accepts,
// used both for the membership check and to render the error message's list
// of valid values.
var validPermissionModes = []PermissionMode{
	PermissionModeDefault,
	PermissionModeAcceptEdits,
	PermissionModePlan,
	PermissionModeBypassPermissions,
	PermissionModeDontAsk,
	PermissionModeAuto,
	PermissionModeManual,
}

// validatePermissionMode rejects a PermissionMode value that is neither the
// empty string (unset — the CLI's own default applies) nor one of the known
// PermissionMode* constants. Callers should validate before forwarding the
// mode to the CLI subprocess (as a --permission-mode flag) or a live
// set_permission_mode control request, so a typo surfaces as an immediate,
// actionable Go error instead of an opaque CLI failure.
func validatePermissionMode(mode PermissionMode) error {
	if mode == "" {
		return nil
	}
	for _, valid := range validPermissionModes {
		if mode == valid {
			return nil
		}
	}
	valid := make([]string, len(validPermissionModes))
	for i, v := range validPermissionModes {
		valid[i] = string(v)
	}
	return &SDKError{Message: fmt.Sprintf(
		"invalid PermissionMode %q: must be one of %s",
		string(mode), strings.Join(valid, ", "),
	)}
}

// validateSkills rejects an Options.Skills value that isn't nil, "all", or
// []string, and validates every name in a []string. Names are formatted by
// applySkillsDefaults into "Skill(name)" rules joined into the CLI's
// --allowedTools argument, which is tokenized on commas and spaces outside
// parentheses with no escape sequences — a name carrying one of those
// delimiters cannot be passed through reliably. Names that tokenize cleanly
// but can never match the listed skill (surrounding whitespace, a leading
// "/", a wildcard suffix) are rejected too, so a dead rule fails loudly here
// instead of silently granting nothing. Port of Python SDK PR
// anthropics/claude-agent-sdk-python#1145, mirrored in TypeScript SDK
// v0.3.221. ([#557](https://github.com/Flohs/claude-agent-sdk-go/issues/557))
func validateSkills(skills any) error {
	if skills == nil {
		return nil
	}
	switch s := skills.(type) {
	case string:
		if s == "all" {
			return nil
		}
		return &SDKError{Message: fmt.Sprintf(
			`Options.Skills must be []string or "all", got %q. Did you mean []string{%q}?`,
			s, s,
		)}
	case []string:
		for _, name := range s {
			if err := validateSkillName(name); err != nil {
				return err
			}
		}
		return nil
	default:
		return &SDKError{Message: fmt.Sprintf(
			`Options.Skills must be []string or "all", got %T`, skills,
		)}
	}
}

// validateSkillName rejects a single skill name unsafe for or unable to
// match through a "Skill(name)" --allowedTools rule. See validateSkills.
func validateSkillName(name string) error {
	if strings.TrimSpace(name) == "" {
		return &SDKError{Message: "skill names must be non-empty strings"}
	}
	if !utf8.ValidString(name) {
		return &SDKError{Message: fmt.Sprintf(
			"invalid skill name %q: not valid UTF-8, which can never match a skill the CLI discovered",
			name,
		)}
	}
	if strings.TrimSpace(name) != name {
		return &SDKError{Message: fmt.Sprintf(
			"invalid skill name %q: leading or trailing whitespace can never match — the Skill tool trims the invoked name",
			name,
		)}
	}
	for _, r := range name {
		if r == '(' || r == ')' || r == ',' || r == '\ufeff' || unicode.IsControl(r) {
			return &SDKError{Message: fmt.Sprintf(
				"invalid skill name %q: parentheses, commas, control characters, and byte-order marks are not allowed. Names match the skill's directory name, or \"plugin:skill\" for plugin-qualified skills",
				name,
			)}
		}
	}
	if name == "*" {
		return &SDKError{Message: `invalid skill name "*": use Skills: "all" to enable every skill`}
	}
	if strings.HasSuffix(name, ":*") || strings.HasSuffix(name, " *") {
		return &SDKError{Message: fmt.Sprintf(
			"invalid skill name %q: wildcard-suffix names are not allowed; list each skill by its exact name",
			name,
		)}
	}
	if strings.HasPrefix(name, "/") {
		return &SDKError{Message: fmt.Sprintf(
			`invalid skill name %q: skill names may not start with "/". The Skills option takes the canonical name, not the slash-command form`,
			name,
		)}
	}
	if strings.Contains(name, `\\`) {
		return &SDKError{Message: fmt.Sprintf(
			"invalid skill name %q: consecutive backslashes are not allowed — the per-rule parser collapses them, so the rule would name a different skill",
			name,
		)}
	}
	if strings.HasSuffix(name, `\`) {
		return &SDKError{Message: fmt.Sprintf(
			"invalid skill name %q: names may not end with an unpaired backslash",
			name,
		)}
	}
	return nil
}

// SdkBeta represents beta feature flags.
type SdkBeta string

const (
	SdkBetaContext1M SdkBeta = "context-1m-2025-08-07"
)

// SessionStoreFlushMode controls how the transcript mirror batcher delivers
// frames to a [SessionStore].
type SessionStoreFlushMode string

const (
	// SessionStoreFlushModeBatched is the default: frames are flushed at
	// turn boundaries (before each result message) and when internal thresholds
	// are reached ([MirrorMaxPendingEntries] / [MirrorMaxPendingBytes]).
	SessionStoreFlushModeBatched SessionStoreFlushMode = "batched"
	// SessionStoreFlushModeEager delivers every frame to the store in
	// near-real-time: each [transcriptMirrorBatcher.Enqueue] call triggers an
	// immediate background flush. Suitable for live-tail UIs, cross-process
	// resume, and crash-durability use cases.
	SessionStoreFlushModeEager SessionStoreFlushMode = "eager"
)

// SettingSource indicates where a setting comes from.
type SettingSource string

const (
	SettingSourceUser    SettingSource = "user"
	SettingSourceProject SettingSource = "project"
	SettingSourceLocal   SettingSource = "local"
)

// Effort controls thinking depth.
type Effort string

const (
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
	EffortMax    Effort = "max"
	EffortXHigh  Effort = "xhigh"
)

// EffortLevel is an alias for [Effort] for compatibility with the Python SDK
// naming convention. Both names resolve to the same underlying type and are
// interchangeable in all contexts.
type EffortLevel = Effort

// SystemPrompt is the interface for system prompt configuration.
type SystemPrompt interface {
	systemPromptMarker()
}

// StringPrompt is a plain string system prompt.
type StringPrompt string

func (StringPrompt) systemPromptMarker() {}

// PresetPrompt is a preset system prompt (e.g. "claude_code") with optional appended text.
type PresetPrompt struct {
	Preset                 string `json:"preset"` // e.g. "claude_code"
	Append                 string `json:"append,omitempty"`
	ExcludeDynamicSections bool   `json:"excludeDynamicSections,omitempty"`
	// Snapshot records the conversation's system prompt once (in the session
	// transcript) and reuses it verbatim on every later request and
	// resume/continue, instead of rendering it fresh each time. Recommended
	// for stability with extended thinking and the API's prompt cache, since
	// a re-rendered prompt invalidates both. A mid-session change to the
	// model or the system prompt (e.g. a different Append) then has no
	// effect until the next compaction or a new session.
	//
	// As of Claude Code CLI v2.1.265+, omitting Snapshot (the Go zero value,
	// false) behaves the same as setting it to true: the CLI records on the
	// first request and reuses that record. Earlier CLI versions instead
	// rendered fresh on every request when Snapshot was omitted/false. Go
	// has no way to request the pre-v2.1.265 "always render fresh" behavior
	// explicitly — Snapshot is only ever sent as `true` or omitted, never
	// `false` — see https://github.com/Flohs/claude-agent-sdk-go/issues/685.
	Snapshot bool `json:"snapshot,omitempty"`
}

func (PresetPrompt) systemPromptMarker() {}

// CustomPrompt is a custom system prompt with the option to record it in
// the session transcript (Snapshot) for reuse across requests and resume,
// instead of re-rendering it fresh every time — see PresetPrompt.Snapshot,
// including the CLI v2.1.265+ default-flip note.
// A bare StringPrompt follows the same CLI default as an omitted Snapshot.
type CustomPrompt struct {
	Prompt   string
	Snapshot bool
}

func (CustomPrompt) systemPromptMarker() {}

// ContentBlocksPrompt is a system prompt expressed as an array of content blocks,
// matching the Anthropic API's list-form system parameter.
// Each block is a map with at minimum {"type": "text", "text": "..."}.
type ContentBlocksPrompt []map[string]any

func (ContentBlocksPrompt) systemPromptMarker() {}

// ToolsPreset represents a tools preset configuration.
type ToolsPreset struct {
	Preset string `json:"preset"` // e.g. "claude_code"
}

// AdvisorToolConfig configures the advisor tool for an AgentDefinition.
// It mirrors the API's BetaAdvisorTool20260301Param shape.
type AdvisorToolConfig struct {
	// Model is the advisor model to consult (e.g. "claude-opus-4-5").
	Model string `json:"model,omitempty"`
	// MaxUses limits how many times the advisor may be consulted per turn.
	MaxUses *int `json:"max_uses,omitempty"`
	// Caching, when true, enables prompt caching for advisor calls.
	Caching *bool `json:"caching,omitempty"`
	// AllowedCallers restricts which agent IDs may invoke this advisor.
	AllowedCallers []string `json:"allowed_callers,omitempty"`
}

// AskUserQuestionToolConfig configures the AskUserQuestion built-in tool.
// Port of TypeScript SDK v0.2.69.
type AskUserQuestionToolConfig struct {
	// PreviewFormat sets the content format used for the preview field.
	// Typical values: "markdown", "text".
	PreviewFormat string `json:"previewFormat,omitempty"`
}

// BuiltinToolConfig configures individual built-in tools. Pass a pointer to
// Options.ToolConfig to enable per-tool configuration.
// Port of TypeScript SDK v0.2.69.
type BuiltinToolConfig struct {
	// AskUserQuestion configures the AskUserQuestion tool.
	AskUserQuestion *AskUserQuestionToolConfig `json:"askUserQuestion,omitempty"`
}

// AgentDefinition is an agent definition configuration.
type AgentDefinition struct {
	Description string   `json:"description"`
	Prompt      string   `json:"prompt"`
	Tools       []string `json:"tools,omitempty"`
	Model       string   `json:"model,omitempty"` // "sonnet", "opus", "haiku", "inherit"
	Skills      []string `json:"skills,omitempty"`
	Memory      string   `json:"memory,omitempty"` // "user" | "project" | "local"
	// MCPServers lists MCP servers for this agent, each by name (a string)
	// or as inline config (a map[string]McpServerConfig or map[string]any).
	// Putting an in-process server from [NewSdkMcpServer] here is
	// deprecated: Claude Code ignores it, the SDK writes a warning to stderr,
	// and upstream will make it an error in a later release. Put it in
	// Options.McpServers instead and, if the agent has a Tools list, add
	// "mcp__<name>" to it. Deprecation per TypeScript SDK v0.3.327.
	MCPServers []any `json:"mcpServers,omitempty"`
	Background bool  `json:"background,omitempty"`
	// OmitClaudeMd runs this agent without the user, project and local
	// CLAUDE.md instruction files when it runs as a subagent; managed policy
	// files are kept. For agents that take everything they need from the
	// delegation prompt. No effect on the main session agent.
	OmitClaudeMd    bool     `json:"omitClaudeMd,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	PermissionMode  string   `json:"permissionMode,omitempty"`
	DisallowedTools []string `json:"disallowedTools,omitempty"`
	MaxTurns        *int     `json:"maxTurns,omitempty"`
	InitialPrompt   string   `json:"initialPrompt,omitempty"`
	// AutoCompactWindow is the token count at which this agent compacts its
	// own conversation when it runs as a subagent. It only lowers the window
	// the subagent would otherwise inherit. No effect on the main session
	// agent.
	AutoCompactWindow *int `json:"autoCompactWindow,omitempty"`
	// Advisor enables the advisor tool for this agent definition.
	// Set to true to enable with default config, or provide an *AdvisorToolConfig
	// for fine-grained control. When nil (default), the field is omitted.
	Advisor any `json:"advisor,omitempty"`
}

// ThinkingConfig is the interface for thinking configuration.
type ThinkingConfig interface {
	thinkingConfigMarker()
}

// ThinkingDisplay controls whether thinking text is shown. Opus 4.7 defaults
// to "omitted"; callers can opt in to "summarized" to receive summarized
// thinking text.
type ThinkingDisplay string

const (
	ThinkingDisplaySummarized ThinkingDisplay = "summarized"
	ThinkingDisplayOmitted    ThinkingDisplay = "omitted"
)

// ThinkingConfigAdaptive enables adaptive thinking.
type ThinkingConfigAdaptive struct {
	// Display overrides the default thinking display behavior.
	Display ThinkingDisplay `json:"display,omitempty"`
}

func (ThinkingConfigAdaptive) thinkingConfigMarker() {}

// ThinkingConfigEnabled enables thinking with a specific budget.
type ThinkingConfigEnabled struct {
	BudgetTokens int `json:"budget_tokens"`
	// Display overrides the default thinking display behavior.
	Display ThinkingDisplay `json:"display,omitempty"`
}

func (ThinkingConfigEnabled) thinkingConfigMarker() {}

// ThinkingConfigDisabled disables thinking.
type ThinkingConfigDisabled struct{}

func (ThinkingConfigDisabled) thinkingConfigMarker() {}

// SdkPluginConfig is an SDK plugin configuration.
type SdkPluginConfig struct {
	Type string `json:"type"` // "local"
	Path string `json:"path"`
	// SkipMcpDiscovery, when true, prevents the CLI from re-reading the
	// plugin's .mcp.json during plugin load. Use this when the SDK host
	// manages the plugin's MCP server connections independently. Port of
	// TypeScript SDK v0.3.172.
	SkipMcpDiscovery bool `json:"skipMcpDiscovery,omitempty"`
}

// WorkflowSizeGuideline is an advisory size guideline for the dynamic
// workflows Claude writes, set via Options.WorkflowSizeGuideline. Port of
// TypeScript SDK v0.3.219.
type WorkflowSizeGuideline string

const (
	// WorkflowSizeGuidelineUnrestricted sends no size guideline.
	WorkflowSizeGuidelineUnrestricted WorkflowSizeGuideline = "unrestricted"
	// WorkflowSizeGuidelineSmall aims for fewer than 5 agents.
	WorkflowSizeGuidelineSmall WorkflowSizeGuideline = "small"
	// WorkflowSizeGuidelineMedium aims for fewer than 10 agents. Unset
	// defaults to this, or to WorkflowSizeGuidelineSmall on Pro plans.
	WorkflowSizeGuidelineMedium WorkflowSizeGuideline = "medium"
	// WorkflowSizeGuidelineLarge aims for fewer than 50 agents.
	WorkflowSizeGuidelineLarge WorkflowSizeGuideline = "large"
)

// SandboxDefault is what the sandbox does with whatever no list names. See
// [SandboxSettings.Default], [SandboxFilesystemConfig.Default] and
// [SandboxNetworkConfig.Default]. Port of TypeScript SDK v0.3.352.
//
// Deprecated: Claude Code v2.1.353 renamed these keys to limits; use
// [SandboxLimits] instead.
type SandboxDefault string

const (
	// SandboxDefaultAllow leaves what no list names open.
	//
	// Deprecated: use SandboxLimitsNetwork instead.
	SandboxDefaultAllow SandboxDefault = "allow"
	// SandboxDefaultDeny closes what no list names.
	//
	// Deprecated: use SandboxLimitsAll instead.
	SandboxDefaultDeny SandboxDefault = "deny"
)

// SandboxNetworkAppliesTo selects what the sandbox's network rules hold. See
// [SandboxNetworkConfig.AppliesTo]. Port of TypeScript SDK v0.3.352.
//
// Deprecated: use [SandboxNetworkCovers] instead.
type SandboxNetworkAppliesTo string

const (
	// SandboxNetworkAppliesToCommands holds sandboxed commands only, Claude
	// Code's default.
	//
	// Deprecated: use SandboxNetworkCoversCommands instead.
	SandboxNetworkAppliesToCommands SandboxNetworkAppliesTo = "commands"
	// SandboxNetworkAppliesToEverything also holds WebFetch, Claude in
	// Chrome, language servers and plugin programs (macOS only).
	//
	// Deprecated: use SandboxNetworkCoversEverything instead.
	SandboxNetworkAppliesToEverything SandboxNetworkAppliesTo = "everything"
)

// SandboxNetworkConfig contains network configuration for sandbox.
type SandboxNetworkConfig struct {
	// Default, when SandboxDefaultDeny, means a host that no list names is
	// never allowed by default. Needed beside SandboxSettings.Default
	// SandboxDefaultAllow. Claude Code ignores any other value. Port of
	// TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 ignores network.default; use
	// SandboxSettings.Limits instead. It is still sent, for Claude Code
	// v2.1.352.
	Default SandboxDefault `json:"default,omitempty"`
	// Covers (macOS only) selects what the network rules hold.
	// SandboxNetworkCoversEverything turns the sandbox on unless Enabled
	// is false, and holds sandboxed commands, WebFetch, Claude in Chrome,
	// language servers and plugin programs to AllowedDomains; hook
	// commands, MCP servers and sign-in helpers are not held. Anything else
	// is refused at once, and you are asked on a prompt that does not
	// block; a yes has Claude try again. Computer use is off. Cloud
	// sessions and Claude Desktop's own tools are not held. A program has
	// to use the proxy in HTTPS_PROXY (Node 22.21 or later, or 24.5 or
	// later). Takes effect at the next start. Only honored from managed,
	// --settings or user settings. Empty leaves Claude Code's default,
	// SandboxNetworkCoversCommands. Claude Code v2.1.352 reads AppliesTo
	// instead. Port of TypeScript SDK v0.3.353.
	Covers SandboxNetworkCovers `json:"covers,omitempty"`
	// AppliesTo (macOS only) selects what the network rules hold.
	// SandboxNetworkAppliesToEverything turns the sandbox on unless Enabled
	// is false, and holds sandboxed commands, WebFetch, Claude in Chrome,
	// language servers and plugin programs to AllowedDomains; hook
	// commands, MCP servers and sign-in helpers are not held. Anything else
	// is refused at once, and you are asked on a prompt that does not
	// block; a yes has Claude try again. Computer use is off. Cloud
	// sessions and Claude Desktop's own tools are not held. A program has
	// to use the proxy in HTTPS_PROXY (Node 22.21 or later, or 24.5 or
	// later). Takes effect at the next start. Only honored from managed,
	// --settings or user settings. Empty leaves Claude Code's default,
	// SandboxNetworkAppliesToCommands. Port of TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 renamed network.appliesTo to
	// network.covers; use Covers instead. When Covers is empty, AppliesTo
	// is also sent as covers. It is still sent as appliesTo, for Claude
	// Code v2.1.352.
	AppliesTo SandboxNetworkAppliesTo `json:"appliesTo,omitempty"`
	// AllowUnixSockets (macOS only) lists Unix socket paths to allow; it is
	// ignored on Linux. Where the sandbox limits only the network, the path
	// of Listeners in the folder "/var/run/com.apple.launchd.*" (under
	// /tmp on older macOS) names the system SSH agent: commands can then use
	// its keys and, where /usr/local/lib is writable, have it run code
	// outside the sandbox (TypeScript SDK v0.3.352).
	AllowUnixSockets    []string `json:"allowUnixSockets,omitempty"`
	AllowAllUnixSockets *bool    `json:"allowAllUnixSockets,omitempty"`
	AllowLocalBinding   *bool    `json:"allowLocalBinding,omitempty"`
	// AllowLocalPorts (macOS only) lists localhost TCP ports (1 to 65535)
	// that sandboxed commands can connect to directly. The sandbox does not
	// filter what the program on that port does for them. A local address
	// in DeniedDomains closes the port. Read from user, managed/policy or
	// --settings settings only, and from managed settings alone under
	// StrictAllowlist, AllowManagedDomainsOnly or a managed
	// AllowLocalBinding of false; project settings are ignored. Port of
	// TypeScript SDK v0.3.352.
	AllowLocalPorts []int `json:"allowLocalPorts,omitempty"`
	HTTPProxyPort   *int  `json:"httpProxyPort,omitempty"`
	SOCKSProxyPort  *int  `json:"socksProxyPort,omitempty"`
	// AllowedDomains restricts outbound connections to the listed hostnames.
	AllowedDomains []string `json:"allowedDomains,omitempty"`
	// DeniedDomains blocks outbound connections to the listed hostnames.
	DeniedDomains []string `json:"deniedDomains,omitempty"`
	// Allow lists where sandboxed commands may make requests without a
	// prompt: reads and writes, or with Access SandboxAccessRead only reads.
	// Other requests to a domain named here are asked about, whatever
	// AllowedDomains says. It opens nothing on this computer. A deny beats
	// an ask, and an ask beats an allow. The request rules (Allow, Ask and
	// Deny) work only on macOS; on other platforms Claude Code ignores
	// them, except a Deny of a whole domain, so use AllowedDomains there.
	// They need TLSTerminate from the start of the session: a site that a
	// rule has to look into is refused without it. A connection to such a
	// site that can't be read, such as SSH, is asked about, or refused
	// where a deny rule names the site; for git, see TrustGitOverSsh.
	// Values from project settings are ignored for Allow, and with
	// AllowManagedDomainsOnly only managed settings supply it. A rule
	// Claude Code can't read opens nothing. Replaces AllowRead and
	// AllowWrite. Port of TypeScript SDK v0.3.353.
	Allow []SandboxNetworkAllowRule `json:"allow,omitempty"`
	// Ask lists what is refused until you allow it on a prompt: reads and
	// writes, or with Access SandboxAccessWrite only writes. With Covers
	// SandboxNetworkCoversEverything, an app on the Agent SDK is asked
	// through Options.CanUseTool about a domain listed here only as a
	// whole. With StrictAllowlist or AllowManagedDomainsOnly, or where nobody can be
	// asked, it stays refused. On macOS, the rules in a
	// .claude/settings.json that sets network.covers to "everything" count
	// only while it or another source with that value is in effect, and
	// under another source they hold commands only if HTTPS inspection is
	// set or the session started with it; one on a whole domain always
	// counts. Merged from all settings sources. A rule Claude Code can't
	// read holds the whole site, and a yes to it lasts one request.
	// Replaces AskRead and AskWrite. Port of TypeScript SDK v0.3.353.
	Ask []SandboxNetworkRequestRule `json:"ask,omitempty"`
	// Deny lists what is always refused: reads and writes, or with Access
	// SandboxAccessWrite only writes. A domain alone is the same as one in
	// DeniedDomains. Merged from all settings sources. Replaces DenyRead and
	// DenyWrite. Port of TypeScript SDK v0.3.353.
	Deny []SandboxNetworkRequestRule `json:"deny,omitempty"`
	// AllowRead lists where sandboxed commands may read without a prompt.
	// A read is a GET or HEAD request with no body, and anything else is a
	// write. Other requests to a host named here are asked about, whatever
	// AllowedDomains says. It opens nothing on this computer. A deny beats
	// an ask, and an ask beats an allow. The request rules (AllowRead,
	// AllowWrite, AskRead, AskWrite, DenyRead and DenyWrite) need
	// TLSTerminate from the start of the session: a site that a rule has to
	// look into is refused without it. A connection to such a site that
	// can't be read, such as SSH, is asked about, or refused where a deny
	// rule names the site; for git, see TrustGitOverSsh. Values from
	// project settings are ignored for AllowRead and AllowWrite, and with
	// AllowManagedDomainsOnly only managed settings supply them. Port of
	// TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 ignores network.allowRead; use
	// Allow with Access SandboxAccessRead instead, where a pattern such as
	// "example.com/api/**" becomes Domain "example.com" and Path "/api/**".
	// It is still sent, for Claude Code v2.1.352.
	AllowRead []SandboxNetworkRule `json:"allowRead,omitempty"`
	// AllowWrite lists where sandboxed commands may read and write without
	// a prompt, as AllowRead does. Port of TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 ignores network.allowWrite; use
	// Allow instead. It is still sent, for Claude Code v2.1.352.
	AllowWrite []SandboxNetworkRule `json:"allowWrite,omitempty"`
	// AskRead lists where reads and writes are refused until you allow them
	// on a prompt. With StrictAllowlist or AllowManagedDomainsOnly, or
	// where nobody can be asked, they stay refused. Merged from all
	// settings sources. Port of TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 ignores network.askRead; use
	// Ask instead. It is still sent, for Claude Code v2.1.352.
	AskRead []SandboxNetworkRestrictionRule `json:"askRead,omitempty"`
	// AskWrite lists where writes are refused until you allow them on a
	// prompt, as AskRead does. Port of TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 ignores network.askWrite; use
	// Ask with Access SandboxAccessWrite instead. It is still sent, for Claude Code v2.1.352.
	AskWrite []SandboxNetworkRestrictionRule `json:"askWrite,omitempty"`
	// DenyRead lists where reads and writes are always refused. Merged from
	// all settings sources. Port of TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 ignores network.denyRead; use
	// Deny instead. It is still sent, for Claude Code v2.1.352.
	DenyRead []SandboxNetworkRestrictionRule `json:"denyRead,omitempty"`
	// DenyWrite lists where writes are always refused. Merged from all
	// settings sources. Port of TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 ignores network.denyWrite; use
	// Deny with Access SandboxAccessWrite instead. It is still sent, for Claude Code v2.1.352.
	DenyWrite []SandboxNetworkRestrictionRule `json:"denyWrite,omitempty"`
	// TrustGitOverSsh (macOS only) lists git hosts, each an exact host and
	// port such as "github.com:22", where the network rules judge git over
	// SSH by repository. It allows no host by itself. A fetch counts as one
	// POST to git-upload-pack under the repository's path, and a push or a
	// Git LFS upload as one to git-receive-pack. Where the sandbox cannot
	// run ssh itself, such as behind another proxy or for a rule that reads
	// headers, the connection is asked about. A deny rule on the host and
	// port still refuses all SSH there. List only a host where a
	// repository has the same path over SSH as over HTTPS: GitHub and
	// GitLab.com do, and Bitbucket Data Center and a plain SSH server
	// don't. An entry counts only if each settings source with rules on
	// that host lists it too, or is overridden by one that does. Values
	// from project settings are ignored. Port of TypeScript SDK v0.3.352.
	TrustGitOverSsh []string `json:"trustGitOverSsh,omitempty"`
	// StrictAllowlist, when true, makes the sandbox runtime deterministically
	// deny hosts not in AllowedDomains instead of prompting. Enforced for
	// sandboxed commands only — in-process tools such as WebFetch are not
	// gated by this setting. Only honored from user, managed/policy, or CLI
	// (--settings) settings; project settings (.claude/settings.json and
	// .claude/settings.local.json) are ignored. Port of TypeScript SDK
	// v0.3.219.
	StrictAllowlist *bool `json:"strictAllowlist,omitempty"`
	// AllowManagedDomainsOnly restricts traffic to organization-managed domains.
	AllowManagedDomainsOnly *bool `json:"allowManagedDomainsOnly,omitempty"`
	// AllowMachLookup is ignored and no longer sent.
	//
	// Deprecated: Claude Code takes allowMachLookup as a list of service
	// names, and a bool there failed its settings validation, which rejected
	// all of the settings. Use AllowMachLookupServices instead.
	AllowMachLookup *bool `json:"-"`
	// AllowMachLookupServices (macOS only) lists additional XPC/Mach service
	// names sandboxed commands may look up, with trailing-wildcard prefix
	// matching (e.g. "com.apple.CoreSimulator.*"). Needed by tools that
	// communicate via XPC, such as the iOS Simulator or Playwright. Each
	// entry lets sandboxed commands reach a service outside the sandbox, and
	// the sandbox does not confine what that service does for them. Sent as
	// allowMachLookup.
	AllowMachLookupServices []string `json:"allowMachLookup,omitempty"`
	// TLSTerminate (experimental) turns on TLS termination in the sandbox's
	// network proxy, so its per-request filter can see HTTPS request bodies.
	// Only honored from user, managed/policy or CLI (--settings) settings.
	// Port of Python SDK v0.2.191.
	TLSTerminate *SandboxTLSTerminateConfig `json:"tlsTerminate,omitempty"`
}

// SandboxTLSTerminateConfig is the CA certificate and key the sandbox's
// network proxy uses for TLS termination. Leave both empty to have the
// sandbox generate a certificate for the session (on native Windows, a
// persistent CA the sandbox runtime manages). Port of Python SDK v0.2.191.
type SandboxTLSTerminateConfig struct {
	// CACertPath is the path to the CA certificate.
	CACertPath string `json:"caCertPath,omitempty"`
	// CAKeyPath is the path to the CA private key.
	CAKeyPath string `json:"caKeyPath,omitempty"`
	// ExcludeDomains lists hosts whose HTTPS is left as it is, for programs
	// that pin certificates or present their own. Ignored on native
	// Windows. A pointer so the struct stays comparable; nil when unset.
	// Port of TypeScript SDK v0.3.352.
	ExcludeDomains *[]string `json:"excludeDomains,omitempty"`
	// OnlyWhereNeeded, when true, inspects HTTPS only where a network rule
	// has to read or ask about requests (a DenyWrite on a whole host too),
	// or a masked credential can be sent (for a credential with no
	// InjectHosts, all of
	// AllowedDomains). Other allowed hosts pass through, so WebSockets and
	// programs with their own certificate authorities work there. Their
	// Host header is not checked, so a command can reach another host on
	// the same servers, even one with rules. Programs that use the sandbox
	// certificate bundle need any private certificate authority of those
	// hosts in ExtraCACertPaths. On macOS this has programs built with Go
	// 1.27 or later use that bundle in place of the keychain. Where managed
	// settings set the sandbox's network, only they can turn this on.
	// Default false. Ignored on native Windows. Port of TypeScript SDK
	// v0.3.352.
	OnlyWhereNeeded *bool `json:"onlyWhereNeeded,omitempty"`
	// ExtraCACertPaths lists PEM files of certificate authorities that
	// sandboxed commands trust too. Ignored on native Windows. A pointer so
	// the struct stays comparable; nil when unset. Port of TypeScript SDK
	// v0.3.352.
	ExtraCACertPaths *[]string `json:"extraCaCertPaths,omitempty"`
}

// SandboxRipgrepConfig is a custom ripgrep command for the sandbox. Port of
// Python SDK v0.2.191.
type SandboxRipgrepConfig struct {
	// Command is the ripgrep executable to run.
	Command string `json:"command"`
	// Args are the arguments to pass to it.
	Args []string `json:"args,omitempty"`
}

// SandboxCredentialsPreset selects the built-in list of credential stores
// that sandboxed commands may not read. See
// [SandboxCredentialsConfig.Preset].
type SandboxCredentialsPreset string

const (
	// SandboxCredentialsPresetStandard denies the known credential stores,
	// as Filesystem.DenyRead would. Claude Code's default.
	SandboxCredentialsPresetStandard SandboxCredentialsPreset = "standard"
	// SandboxCredentialsPresetNone turns the built-in list off.
	SandboxCredentialsPresetNone SandboxCredentialsPreset = "none"
)

// SandboxIgnoreViolations specifies sandbox violations to leave unreported.
// It maps a command pattern ("*" matches every command) to substrings of the
// violation text: a violation is left unreported when the command's text
// contains the pattern and the violation's text contains one of the strings.
// Both checks are plain substring matches, not globs. Example:
//
//	SandboxIgnoreViolations{"*": {"/etc/hosts"}}
//
// This only affects which violations are reported, not what the sandbox
// blocks. Matches Python SDK v0.2.166 and the TypeScript SDK's
// SandboxSettings.ignoreViolations.
type SandboxIgnoreViolations map[string][]string

// SandboxFilesystemConfig configures filesystem access restrictions for sandboxed commands.
type SandboxFilesystemConfig struct {
	// AllowWrite lists additional paths that sandboxed commands may write to.
	AllowWrite []string `json:"allowWrite,omitempty"`
	// DenyWrite lists paths that sandboxed commands may not write to.
	DenyWrite []string `json:"denyWrite,omitempty"`
	// DenyRead lists paths that sandboxed commands may not read from.
	DenyRead []string `json:"denyRead,omitempty"`
	// AllowRead re-allows reading specific paths within DenyRead regions.
	AllowRead []string `json:"allowRead,omitempty"`
	// AllowManagedReadPathsOnly, when true, restricts reads to AllowRead entries only.
	AllowManagedReadPathsOnly *bool `json:"allowManagedReadPathsOnly,omitempty"`
	// Disabled (macOS and Linux/WSL only), when true, turns off filesystem
	// isolation while keeping network isolation. That also drops the read
	// protection of DenyRead and of credentials file deny entries. Only
	// honored from user, managed/policy or CLI (--settings) settings, and
	// only managed settings can set it when they configure the sandbox's
	// filesystem, a credentials file deny entry or a "standard" credentials
	// preset. Port of Python SDK v0.2.191.
	Disabled *bool `json:"disabled,omitempty"`
	// Default (macOS and Linux/WSL only) is whether sandboxed commands can
	// write a path that no list names. Empty falls back to
	// SandboxSettings.Default. Under SandboxDefaultAllow, DenyRead,
	// DenyWrite and Read and Edit deny rules still hold. Files stay closed
	// where any settings say SandboxDefaultDeny, list credentials files,
	// set a credentials preset or blockReadsOutsideWorkingDirectories, or
	// where --settings sets enabled without it. SandboxDefaultAllow is read
	// from the same settings as for SandboxSettings.Default. Port of
	// TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 renamed filesystem.default to
	// limits; use SandboxSettings.Limits instead. When Limits is empty, it
	// is also sent as limits, as SandboxSettings.Default says. It is still
	// sent as filesystem.default, for Claude Code v2.1.352.
	Default SandboxDefault `json:"default,omitempty"`
	// Allow lists paths sandboxed commands may write, as AllowWrite does.
	// Port of TypeScript SDK v0.3.353.
	Allow []SandboxFilesystemAllowRule `json:"allow,omitempty"`
	// Deny lists paths sandboxed commands may neither read nor write, as
	// DenyRead and DenyWrite together do, or with Access SandboxAccessWrite
	// only may not write, as DenyWrite does. Merged from all settings
	// sources. Port of TypeScript SDK v0.3.353.
	Deny []SandboxFilesystemDenyRule `json:"deny,omitempty"`
	// Ask lists paths that stay closed to sandboxed commands until you
	// allow them on a prompt, written as in Deny. The prompt comes after a
	// command failed on the path and its words or its error name it.
	// Otherwise, on Windows, or where nobody can be asked, the path stays
	// closed. A yes opens the path for reading and writing, but one to a
	// project's entry lasts for the session and opens no more than would
	// be open without the entry. A deny beats an ask, and an ask beats an
	// allow. Merged from all settings sources. Port of TypeScript SDK
	// v0.3.354.
	Ask []SandboxFilesystemAskRule `json:"ask,omitempty"`
}

// SandboxCredentialFileEntry declares a single file or directory path to
// protect inside sandboxed commands. Mode "deny" blocks reads inside the
// sandbox. Mode "mask" substitutes a sentinel (whole-file, or only the spans
// captured by Extract) and the host proxy swaps sentinel for the real value
// on egress to InjectHosts; on macOS and Windows, "mask" currently degrades
// to "deny".
type SandboxCredentialFileEntry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	// Extract is an optional regex for structured masking when Mode is
	// "mask". Applied globally to the file; capture group 1 of each match is
	// a credential value, and only those captured spans are replaced with
	// sentinels — the rest of the file is preserved so a tool that parses it
	// (.netrc, JSON, YAML) still succeeds. Without Extract, the entire file
	// content is replaced with one sentinel (whole-file masking, suited to
	// single-secret files). Accepted but ignored for "deny". Port of
	// TypeScript SDK v0.3.224.
	Extract string `json:"extract,omitempty"`
	// OnExtractNoMatch controls behavior when Extract matches nothing in the
	// file — or, with Decode, when no candidate survives verification.
	// "warn" (default) emits a stderr warning and leaves the file readable
	// as-is (fail-open); "deny" degrades the entry to Mode "deny"
	// (fail-closed); "error" aborts at sandbox setup. Only meaningful when
	// Mode is "mask" and Extract or Decode is set; accepted but ignored
	// otherwise. Port of TypeScript SDK v0.3.224.
	OnExtractNoMatch string `json:"onExtractNoMatch,omitempty"`
	// Decode is an optional encoded-credential format for Mode "mask". "jwt":
	// candidates are located with a built-in JWT regex (or Extract, if set),
	// verified to actually be JWTs, and replaced with a structurally valid
	// fake JWT so client-side token parsing inside the sandbox keeps
	// working. Accepted but ignored for "deny". Port of TypeScript SDK
	// v0.3.224.
	Decode string `json:"decode,omitempty"`
	// MaskClaims names top-level JWT payload claims to mask inside each
	// decoded value, instead of replacing the whole token; all other claims
	// are preserved. Requires Decode. Only meaningful when Mode is "mask";
	// accepted but ignored for "deny". Port of TypeScript SDK v0.3.224.
	MaskClaims []string `json:"maskClaims,omitempty"`
	// MaskDuplicates, when true, also replaces verbatim occurrences of each
	// captured credential value outside the regex-matched spans (e.g. a
	// secret repeated where the regex does not reach). Matches raw
	// substrings, so short or common values may corrupt unrelated content;
	// intended for long, high-entropy secrets. Only meaningful when Mode is
	// "mask" and Extract or Decode is set; accepted but ignored otherwise.
	// Port of TypeScript SDK v0.3.224.
	MaskDuplicates *bool `json:"maskDuplicates,omitempty"`
	// InjectHosts optionally narrows where the proxy substitutes this
	// credential. Only meaningful when Mode is "mask"; accepted but ignored
	// for "deny". If unset, defaults to the sandbox's allowed network
	// domains. Port of TypeScript SDK v0.3.224.
	InjectHosts []string `json:"injectHosts,omitempty"`
}

// SandboxCredentialEnvVarEntry declares a single environment variable to protect
// inside sandboxed commands. Mode "deny" unsets the variable for sandboxed
// commands. Mode "mask" shows sandboxed commands a sentinel value instead,
// and the host proxy swaps sentinel for the real value on egress to
// InjectHosts. InjectHosts is only meaningful when Mode is "mask"; it is
// accepted but ignored for "deny". If InjectHosts is unset, the credential
// is injected at every host reachable via the sandbox's allowed network
// domains, except a masked AWS secret key that signs requests, which is
// never injected without an InjectHosts list (TypeScript SDK v0.3.329).
// Port of TypeScript SDK v0.3.199.
type SandboxCredentialEnvVarEntry struct {
	Name        string   `json:"name"`
	Mode        string   `json:"mode"`
	InjectHosts []string `json:"injectHosts,omitempty"`
	// Extract is an optional regex for structured masking when Mode is
	// "mask". Applied globally to the value; capture group 1 of each match
	// is a credential value, and only those captured spans are replaced with
	// sentinels — the rest of the value is preserved so a tool that parses
	// it (e.g. a DATABASE_URL connection string) still succeeds. Without
	// Extract, the entire value is replaced with one sentinel. Cannot be
	// combined with Decode. Accepted but ignored for "deny". Port of
	// TypeScript SDK v0.3.224.
	Extract string `json:"extract,omitempty"`
	// OnExtractNoMatch controls behavior when Extract matches nothing in the
	// value. "warn" (default) lets the variable pass through unmasked
	// (fail-open); "deny" unsets the variable (fail-closed); "error" aborts
	// at sandbox setup. Only meaningful when Mode is "mask" and Extract is
	// set without Decode. Port of TypeScript SDK v0.3.224.
	OnExtractNoMatch string `json:"onExtractNoMatch,omitempty"`
	// Decode is an optional encoded-credential format for Mode "mask". "jwt":
	// the variable's whole value is verified to actually be a JWT and
	// replaced with a structurally valid fake JWT. Cannot be combined with
	// Extract. Accepted but ignored for "deny". Port of TypeScript SDK
	// v0.3.224.
	Decode string `json:"decode,omitempty"`
	// MaskClaims names top-level JWT payload claims to mask inside the
	// decoded value, instead of replacing the whole token. Requires Decode.
	// Only meaningful when Mode is "mask"; accepted but ignored for "deny".
	// Port of TypeScript SDK v0.3.224.
	MaskClaims []string `json:"maskClaims,omitempty"`
}

// SandboxAwsCredentialPair explicitly groups masked env vars into an AWS
// credential pair for SigV4 re-signing, for non-standard variable names. The
// conventional AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY / AWS_SESSION_TOKEN
// trio is paired automatically when masked. Only honored from user,
// managed/policy, or CLI (--settings) settings — project settings are
// ignored. Port of TypeScript SDK v0.3.224.
type SandboxAwsCredentialPair struct {
	AccessKeyIDVar     string `json:"accessKeyIdVar"`
	SecretAccessKeyVar string `json:"secretAccessKeyVar"`
	// SessionTokenVar optionally names the masked env var holding the AWS
	// session token (temporary credentials).
	SessionTokenVar string `json:"sessionTokenVar,omitempty"`
}

// SandboxSigv4Policy sets policies for AWS SigV4 request shapes the sandbox
// proxy cannot re-sign (streaming, presigned, sigv4a) when they reference a
// masked credential pair. Each field is "deny" (default) or "passthrough".
// Only honored from user, managed/policy, or CLI (--settings) settings —
// project settings are ignored. Port of TypeScript SDK v0.3.224.
type SandboxSigv4Policy struct {
	// Streaming policies aws-chunked streaming uploads, whose per-chunk
	// signatures chain off a seed signature that can't be recomputed without
	// rewriting the body.
	Streaming string `json:"streaming,omitempty"`
	// Presigned policies presigned URLs, where the signature lives in the
	// query string itself.
	Presigned string `json:"presigned,omitempty"`
	// Sigv4a policies SigV4A (AWS4-ECDSA-P256-SHA256) asymmetric signatures,
	// which have no shared-key HMAC to recompute.
	Sigv4a string `json:"sigv4a,omitempty"`
}

// SandboxCredentialsConfig declares credential sources to protect in sandboxed commands.
// Files listed in Files and variables listed in EnvVars are unset ("deny")
// or masked with a sentinel value ("mask"); see SandboxCredentialFileEntry
// and SandboxCredentialEnvVarEntry. Only explicitly listed entries are
// restricted by these lists; Preset controls Claude Code's built-in list of
// credential stores.
type SandboxCredentialsConfig struct {
	// Preset controls whether sandboxed commands are kept from reading the
	// known credential stores: SSH, AWS, Google Cloud, Azure, Okta, Vault,
	// Terraform, GnuPG and Claude Code's sign-in tokens, in their default
	// places in the home folder and, on Windows, %APPDATA% (in ~/.ssh,
	// known_hosts, allowed_signers and up to 100 *.pub files stay readable).
	// SandboxCredentialsPresetStandard, the default, denies them as
	// Filesystem.DenyRead would, so Filesystem.AllowRead can open one store
	// again; SandboxCredentialsPresetNone turns the list off. Environment
	// variables, the macOS Keychain and Windows Credential Manager are not
	// covered. In managed settings, "standard" also keeps users from setting
	// Filesystem.Disabled. Only honored from user, managed/policy or CLI
	// (--settings) settings. Empty leaves it out. Port of TypeScript SDK
	// v0.3.341.
	Preset  SandboxCredentialsPreset       `json:"preset,omitempty"`
	Files   []SandboxCredentialFileEntry   `json:"files,omitempty"`
	EnvVars []SandboxCredentialEnvVarEntry `json:"envVars,omitempty"`
	// AllowPlaintextInject allows sentinel-to-real substitution on the
	// plain-HTTP proxy path for "mask" mode entries. Defaults to false:
	// without TLS termination the upstream identity is unverified and the
	// credential travels in cleartext. Set only for trusted-network test
	// fixtures. Only honored from user, managed/policy, or CLI settings —
	// project settings are ignored. Port of TypeScript SDK v0.3.199.
	AllowPlaintextInject *bool `json:"allowPlaintextInject,omitempty"`
	// AwsPairs explicitly groups masked env vars into AWS credential pairs
	// for SigV4 re-signing, for non-standard variable names. Port of
	// TypeScript SDK v0.3.224.
	AwsPairs []SandboxAwsCredentialPair `json:"awsPairs,omitempty"`
	// Sigv4 sets policies for AWS SigV4 request shapes the proxy cannot
	// re-sign when they reference a masked credential pair. Port of
	// TypeScript SDK v0.3.224.
	Sigv4 *SandboxSigv4Policy `json:"sigv4,omitempty"`
}

// SandboxSettings controls bash command sandboxing.
type SandboxSettings struct {
	Enabled *bool `json:"enabled,omitempty"`
	// Default is what the sandbox does with whatever no list names.
	// SandboxDefaultDeny, Claude Code's default, is the full sandbox.
	// SandboxDefaultAllow is macOS only and needs Network.Default
	// SandboxDefaultDeny: sandboxed commands are held in what could reach
	// the network, and files are open. Where there are managed settings,
	// only they can set SandboxDefaultAllow; otherwise it is read from
	// --settings if that sets it, else from user settings.
	// SandboxDefaultDeny in any other settings keeps files closed. Port of
	// TypeScript SDK v0.3.352.
	//
	// Deprecated: Claude Code v2.1.353 renamed default to limits; use Limits
	// instead. When Limits is empty, Filesystem.Default, else Default, is
	// also sent as limits: SandboxDefaultDeny as SandboxLimitsAll and
	// SandboxDefaultAllow as SandboxLimitsNetwork. It is still sent as
	// default, for Claude Code v2.1.352.
	Default SandboxDefault `json:"default,omitempty"`
	// Limits is what the sandbox limits. SandboxLimitsAll, Claude Code's
	// default, is the full sandbox. SandboxLimitsNetwork limits only the
	// network: sandboxed commands are held to what could reach the
	// network, and files are open, except for Claude Code's native install,
	// configuration and private folders, Filesystem.DenyRead, DenyWrite and
	// Deny, and Read and Edit deny rules. Claude Code v2.1.352 reads
	// Default instead. Port of TypeScript SDK v0.3.353 and v0.3.354.
	Limits SandboxLimits `json:"limits,omitempty"`
	// AutoAllowBashIfSandboxed (macOS and Linux/WSL only) approves a Bash
	// command that will run inside the sandbox without a permission prompt,
	// unless a deny rule, a command-specific ask rule or a safety check stops
	// it. The CLI default is false, so sandboxed commands go through the same
	// permission flow as any other command; set it to true to skip the
	// prompt. Approves nothing in auto mode (TypeScript SDK v0.3.346), and
	// has no effect on native Windows. Documented per TypeScript SDK
	// v0.3.324.
	AutoAllowBashIfSandboxed *bool `json:"autoAllowBashIfSandboxed,omitempty"`
	// ExcludedCommands lists command patterns (Bash permission-rule syntax)
	// for commands to run outside the sandbox. Excluded commands still go
	// through the permission flow. With AllowManagedExcludedCommandsOnly
	// set in managed settings, only managed settings supply it.
	ExcludedCommands []string `json:"excludedCommands,omitempty"`
	// AllowManagedExcludedCommandsOnly, when true in managed settings, makes
	// only the ExcludedCommands entries from managed settings count:
	// entries from user, project, local and --settings sources are ignored,
	// and /sandbox exclude is refused. It neither turns the sandbox on nor
	// closes dangerouslyDisableSandbox. Port of TypeScript SDK v0.3.346.
	AllowManagedExcludedCommandsOnly *bool                   `json:"allowManagedExcludedCommandsOnly,omitempty"`
	AllowUnsandboxedCommands         *bool                   `json:"allowUnsandboxedCommands,omitempty"`
	Network                          *SandboxNetworkConfig   `json:"network,omitempty"`
	IgnoreViolations                 SandboxIgnoreViolations `json:"ignoreViolations,omitempty"`
	EnableWeakerNestedSandbox        *bool                   `json:"enableWeakerNestedSandbox,omitempty"`
	// AllowNestedUserNamespaces (Linux/WSL only) lets sandboxed commands create
	// user namespaces of their own, which the sandbox refuses by default.
	// Needed by tools that sandbox themselves that way (Chromium/Electron,
	// a nested bubblewrap, unshare). Removes
	// code-execution isolation: a hostile command can then bypass the
	// filesystem deny lists and write-protected paths. Default false. Only
	// honored from user, managed/policy or CLI settings; true from project
	// settings is ignored. Port of TypeScript SDK v0.3.305 (doc wording per v0.3.308).
	AllowNestedUserNamespaces *bool `json:"allowNestedUserNamespaces,omitempty"`
	// AllowNewRepositories (macOS only) lets sandboxed commands clone or
	// create a git repository in a new folder, in the working directory or
	// one folder down; folders whose name begins with a dot are not
	// covered. The sandbox otherwise stops them, because it keeps git hooks
	// and git config there read-only; Linux and WSL do not need this.
	// Reduces security: git hooks and config in deeper folders, and files
	// such as .mcp.json and .vscode in folders with no repository, are
	// protected less well. Default false. Only honored from user,
	// managed/policy or CLI (--settings) settings. Port of TypeScript SDK
	// v0.3.346.
	AllowNewRepositories *bool `json:"allowNewRepositories,omitempty"`
	// FailIfUnavailable controls behavior when sandboxing is requested but the
	// platform's sandbox mechanism is unavailable (no bwrap on Linux, no
	// Seatbelt on macOS, etc). When true (the CLI default when Enabled is
	// true), the CLI emits an error result message instead of silently running
	// commands unsandboxed. A Claude Code on the web, scheduled-task or Cowork
	// cloud session (Anthropic's cloud container, which has no command
	// sandbox) starts anyway with a warning: the container isolates it, and
	// the Filesystem and Network rules are not enforced there (TypeScript SDK
	// v0.3.324).
	FailIfUnavailable *bool `json:"failIfUnavailable,omitempty"`
	// Filesystem configures filesystem access restrictions for sandboxed commands.
	Filesystem *SandboxFilesystemConfig `json:"filesystem,omitempty"`
	// EnableWeakerNetworkIsolation allows system TLS access on macOS when
	// network isolation is enabled. Has no effect on Linux.
	EnableWeakerNetworkIsolation *bool `json:"enableWeakerNetworkIsolation,omitempty"`
	// Credentials configures credential sources to protect in sandboxed commands.
	// File paths are denied for reads; environment variables are unset.
	// Port of TypeScript SDK v0.3.187.
	Credentials *SandboxCredentialsConfig `json:"credentials,omitempty"`
	// AllowAppleEvents (macOS only) lets sandboxed commands send Apple
	// Events, as open, osascript and browser-based sign-in flows need. This
	// removes code-execution isolation: sandboxed commands can then launch
	// other applications unsandboxed with no prompt. Default false. Only
	// honored from user, managed/policy or CLI (--settings) settings. Port
	// of Python SDK v0.2.191.
	AllowAppleEvents *bool `json:"allowAppleEvents,omitempty"`
	// Ripgrep sets a custom ripgrep command. Only honored from user,
	// managed/policy or CLI (--settings) settings. Port of Python SDK
	// v0.2.191.
	Ripgrep *SandboxRipgrepConfig `json:"ripgrep,omitempty"`
}

// Options configures a Claude SDK query or client.
type Options struct {
	// Tools is the base set of tools. Use []string for explicit list or *ToolsPreset for preset.
	Tools any // []string | *ToolsPreset | nil
	// AllowedTools is a permission allowlist that auto-approves the listed tools
	// without invoking the CanUseTool callback. Tools not in this list fall through
	// to PermissionMode + CanUseTool evaluation. This is NOT an availability filter —
	// it does not restrict which tools are available, only which are pre-approved.
	//
	// Deprecated: adding "Skill" to AllowedTools directly is deprecated. Use
	// Options.Skills instead, which automatically injects the appropriate
	// AllowedTools entries and defaults SettingSources.
	AllowedTools []string
	// SystemPrompt configures the system prompt. Use StringPrompt or PresetPrompt.
	SystemPrompt SystemPrompt
	// SystemPromptFile is a path to a file containing the system prompt.
	// Mutually exclusive with SystemPrompt.
	SystemPromptFile string
	// McpServers maps server names to their config. Use map[string]McpServerConfig or a string/path.
	//
	// See McpServersDelivery for how the servers that Claude Code runs or
	// connects to (stdio, SSE, HTTP) reach it.
	McpServers any // map[string]McpServerConfig | string | nil
	// McpServersDelivery controls how the McpServers that Claude Code runs or
	// connects to (stdio, SSE, HTTP) reach it. In-process SDK servers
	// (*McpSdkServerConfig) are not affected.
	//
	//   - McpServersDeliveryArgv ("argv", the Go SDK's default; empty
	//     behaves the same): sent in one --mcp-config flag. Works with any
	//     Claude Code version, but puts server Env and Headers on the
	//     command line, where other users of the machine can read them.
	//   - McpServersDeliveryInitialize ("initialize"): sent over stdin in the
	//     initialize control request, with the CLI started with
	//     --await-initialize, so Env and Headers stay off the command line.
	//     Connect waits for Claude Code's answer, and fails if Claude Code
	//     fails to start or is too old to read them. Requires Claude Code
	//     2.1.326 or newer: an older binary exits at startup with an
	//     unknown-option error (the *ProcessError then names this option),
	//     or answers initialize without "mcp_servers_applied", in which case
	//     Connect fails with a *ConnectionError naming this option.
	//     Client.GetServerInfo's "mcp_servers_applied" key is true when
	//     Claude Code took the servers at launch, which does not mean each
	//     one connected; on false the session may run without them, and a
	//     warning is written to stderr. Claude Code does not pass them on to
	//     Claude Code processes it starts, such as a background session. A
	//     wrapper (CLIPath) that reads or filters --mcp-config on the command
	//     line does not see these servers and cannot remove them that way.
	//
	// With either delivery, servers other than in-process SDK servers are
	// read when Client.Connect or Query starts Claude Code, so a later
	// change to the map is not sent (use Client.SetMcpServers instead).
	//
	// McpServers given as a string (a JSON document or file path), and a
	// launch whose ExtraArgs include "sdk-url", always use --mcp-config.
	//
	// The TypeScript SDK made "initialize" its default in v0.3.333, since it
	// ships a Claude Code new enough to read it. The Go SDK starts whichever
	// Claude Code is installed, so it keeps "argv" as the default; set
	// "initialize" once the Claude Code you start is 2.1.326 or newer. Port
	// of TypeScript SDK v0.3.326 and v0.3.333.
	McpServersDelivery McpServersDelivery
	// SettingsDelivery controls how inline settings reach Claude Code: the
	// JSON object the SDK would otherwise put on the --settings flag, that
	// is, inline Options.Settings, or any Options.Settings once merged with
	// Options.Sandbox or Options.WorkflowSizeGuideline. A bare settings file
	// path always goes on the command line.
	//
	//   - SettingsDeliveryArgv ("argv", the default; empty behaves the
	//     same): one --settings flag. Works with any Claude Code version,
	//     but other users of the machine can read it, and settings can hold
	//     credentials (env).
	//   - SettingsDeliveryInitialize ("initialize"): sent over stdin in the
	//     initialize control request, with Claude Code started with
	//     --await-initialize and --initialize-fields=settings, so they stay
	//     off the command line of the Claude Code the SDK starts (Claude
	//     Code still puts them on the command line of a Claude Code it
	//     starts itself). Needs Claude Code 2.1.327 or newer: an older one
	//     exits at startup with an unknown-option error (the *ProcessError
	//     then names this option). Connect waits for Claude Code to confirm
	//     the settings ("settings_applied" in the initialize response) and
	//     fails with a *ConnectionError otherwise, before any prompt is
	//     sent. A launch whose ExtraArgs include "sdk-url" keeps --settings.
	//     Use "argv" for launches that end under "initialize": a cloud
	//     session (no confirmation), "bg" or "worktree" with "tmux" in
	//     ExtraArgs (the settings go unread), and a "settings" in ExtraArgs
	//     that the SDK does not merge (Claude Code refuses --settings
	//     beside settings on stdin).
	//
	// Either way, a limit needed before the session does anything (a
	// permission mode, deny rules) belongs in Options, not in a request made
	// after Connect: a session can begin work by itself (a resumed tool
	// call, a due scheduled task) before Claude Code handles that request.
	// And cap any settings env value taken from a user: Linux cannot start a
	// program with an argument or environment variable over 128 KiB, so a
	// command hook, Bash command or stdio MCP server that inherits one
	// cannot start, nor, under "argv", can Claude Code; and a command hook
	// that cannot start blocks nothing unless it sets OnFailure "block".
	//
	// The TypeScript SDK plans to make "initialize" its default. The Go SDK
	// starts whichever Claude Code is installed, so it keeps "argv"; set
	// "initialize" once the Claude Code you start is 2.1.327 or newer. Port
	// of TypeScript SDK v0.3.346.
	SettingsDelivery SettingsDelivery
	// PermissionMode controls tool execution permissions. Used as the fallback
	// for tools not matched by AllowedTools or DisallowedTools.
	PermissionMode PermissionMode
	// ContinueConversation continues the most recent conversation. With a
	// SessionStore, that is the store's most recent session, and a store
	// with none starts a new session (the local transcripts are not used).
	ContinueConversation bool
	// Resume resumes a specific session by ID.
	Resume string
	// ResumeSessionAt truncates a Resume'd session to a specific chain-entry
	// UUID instead of loading the full transcript — only messages up to and
	// including this UUID are resumed. Use together with Resume. Accepts any
	// chain-entry UUID, typically an AssistantMessage's UUID. Print/headless
	// lane only: interactive `--resume` and background-job worker boots
	// ignore this option and load the full chain unmodified. Port of
	// TypeScript SDK v0.3.212. ([#561])
	//
	// [#561]: https://github.com/Flohs/claude-agent-sdk-go/issues/561
	ResumeSessionAt string
	// ResumeDropsTurn declares, together with ResumeSessionAt, the prompt
	// UUID of the turn a truncating resume intends to discard. The CLI
	// validates at fork time that every entry past ResumeSessionAt is
	// attributable to that turn and refuses the resume — an
	// error_during_execution result whose message starts with "Resume
	// rejected by --resume-drops-turn:" — if the discarded range contains
	// anything else (e.g. a queued user message the caller hadn't yet
	// observed). The refusal is deterministic: map it to a rewind-recovery
	// path rather than retrying the same fork request. Print/headless lane
	// only, same as ResumeSessionAt. Port of TypeScript SDK v0.3.223.
	// ([#561])
	ResumeDropsTurn string
	// SessionID specifies a custom session ID for the conversation.
	SessionID string
	// Title sets the session title and skips auto-generation.
	Title string
	// MaxTurns limits the number of conversation turns.
	MaxTurns *int
	// MaxBudgetUSD limits the total cost.
	MaxBudgetUSD *float64
	// TaskBudget sets a token budget per task.
	TaskBudget *int
	// DisallowedTools lists tools to explicitly deny. Takes precedence over
	// AllowedTools — a tool in both lists will be denied.
	DisallowedTools []string
	// Model specifies the AI model to use.
	Model string
	// FallbackModel specifies a fallback model.
	FallbackModel string
	// Betas enables beta features.
	Betas []SdkBeta
	// PermissionPromptToolName sets the permission prompt tool name.
	PermissionPromptToolName string
	// PermissionPrompts controls who answers permission prompts: "host"
	// (default) routes them to this process via CanUseTool or
	// PermissionPromptToolName; "none" means nobody — the permission mode
	// (including auto mode's classifier), rules and hooks still decide, and
	// anything that would otherwise prompt is denied immediately with a
	// message telling Claude the session has no approval surface, without
	// ever invoking CanUseTool. Empty leaves the CLI's default in effect.
	// The settings key permissions.denyInsteadOfPrompting does the same as
	// "none" in every kind of session; the CLI reads it only from user
	// settings, --settings (Options.Settings) and managed settings, and true
	// in any of those wins (TypeScript SDK v0.3.319). Port of TypeScript SDK
	// v0.3.259.
	PermissionPrompts string
	// Cwd sets the working directory for the CLI process.
	Cwd string
	// CLIPath overrides the path to the Claude CLI binary.
	CLIPath string
	// Settings is a JSON string or file path for settings. When Sandbox or
	// WorkflowSizeGuideline is also set, the SDK merges them into these
	// settings itself: a file path is then read relative to Cwd when Cwd is
	// set (as the CLI reads it), with or without a UTF-8 BOM, and settings
	// that cannot be read or parsed make Connect fail with a
	// *ConnectionError instead of being dropped (Python SDK v0.2.181).
	// Claude Code then gets the file's content, not its path, so the SDK
	// does for it what it does for a file it reads itself: the file's
	// relative sandbox.filesystem allowRead, allowWrite, denyRead and
	// denyWrite paths and sandbox.credentials.files paths, and its
	// permissions rules Read(/path) and Edit(/path), start from the
	// file's folder, and those in the allow lists are dropped instead when
	// Sandbox closes any path to reading (Filesystem.DenyRead, or a
	// Filesystem.Deny or Filesystem.Ask entry without Access); and the file
	// is added to sandbox.filesystem.denyWrite and gets an Edit ask rule,
	// unless PermissionMode, ExtraArgs or the file's
	// permissions.defaultMode start the session in bypassPermissions mode
	// (Python SDK v0.2.204).
	// A relative path that begins with "-" is passed as "./<path>", the same
	// file, so the CLI cannot read it as an option (Python SDK v0.2.190).
	Settings string
	// ManagedSettings is a JSON string of policy-tier settings forwarded to the
	// spawned CLI in-memory. Honored below IT-controlled managed sources.
	// Two hook keys are filtered by value rather than kept as written:
	// disableAllHooks (any value but false/"false") binds as
	// allowManagedHooksOnly: true so the administrator's own hooks keep
	// running, and allowedHttpHookUrls / httpHookAllowedEnvVars bind only as
	// the empty list (a non-empty one is dropped, since these lists union
	// across settings sources and would widen an admin's). An empty list
	// binds only where no other source sets one; pair it with
	// allowManagedHooksOnly to stop a project's HTTP hooks outright.
	// Port of TypeScript SDK v0.3.309.
	ManagedSettings string
	// AddDirs adds additional directories.
	AddDirs []string
	// Env sets additional environment variables for the CLI subprocess. Entries
	// are merged with the inherited process environment using a four-layer order:
	//   1. SDK defaults (e.g. CLAUDE_CODE_ENTRYPOINT=sdk-go)
	//   2. Inherited os.Environ() (CLAUDECODE is stripped to prevent nested-SDK interference)
	//   3. Entries from Env (these override step 2)
	//   4. SDK-controlled vars appended last (CLAUDE_AGENT_SDK_VERSION is always set
	//      by the SDK and cannot be overridden via Env)
	//
	// Note: unlike the TypeScript SDK (where options.env replaces the subprocess
	// environment), the Go SDK merges Env on top of the inherited environment.
	//
	// The CLI also honors two subagent-limiting env vars (set here, not via a
	// typed Options field, since the TS SDK exposes no corresponding schema
	// change either): CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH (default 1) caps
	// subagent nesting depth, and CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS (default
	// 20) caps concurrently-running subagents.
	Env map[string]string
	// InheritEnv controls whether the CLI subprocess inherits the parent process
	// environment. Defaults to true when nil. When set to false, the subprocess
	// starts with a clean environment containing only SDK-required variables
	// (ANTHROPIC_API_KEY, CLAUDE_CODE_ENTRYPOINT, CLAUDE_AGENT_SDK_VERSION)
	// plus any entries from Options.Env.
	InheritEnv *bool
	// Debug enables verbose debug logging from the CLI subprocess.
	Debug bool
	// DebugFile writes debug output to the specified file path instead of stderr.
	// Has no effect when Debug is false.
	DebugFile string
	// ExtraArgs passes arbitrary CLI flags. Keys are flag names, values are flag values (empty string for boolean flags).
	ExtraArgs map[string]string
	// MaxBufferSize sets the maximum bytes when buffering CLI stdout.
	MaxBufferSize *int
	// Stderr is a callback for stderr output from the CLI.
	Stderr func(string)
	// CanUseTool is invoked when the CLI's permission decision is "ask" for a
	// tool call, replacing the interactive permission prompt. It is NOT called for
	// tools already permitted by AllowedTools, PermissionMode, or
	// permissions.allow rules in settings — use a PreToolUse hook for universal
	// interception regardless of permission state. Port of Python SDK PR
	// anthropics/claude-agent-sdk-python#912.
	CanUseTool CanUseToolFunc
	// Hooks configures hook callbacks.
	Hooks map[HookEvent][]HookMatcher
	// User sets the user for the CLI process.
	User string
	// IncludePartialMessages enables partial message streaming.
	IncludePartialMessages bool
	// IncludeHookEvents enables hook lifecycle system messages
	// (hook_started, hook_progress, hook_response) for all hook event types.
	// The SessionStart and Setup hook events are emitted regardless of this
	// setting.
	IncludeHookEvents bool
	// AgentProgressSummaries enables periodic AI-generated progress summaries
	// on task_progress messages. When set, task progress messages carry a
	// Summary field describing the subagent's current activity.
	//
	// Summaries are not a heartbeat. None is made while the conversation is
	// unchanged, and one can be delayed by up to 5 minutes while the
	// subagent is waiting for a model response and its prompt cache is
	// likely cold (no response yet, or none begun in the last 4.5 minutes).
	// If the subagent finishes first, that summary is not sent. Documented
	// in TypeScript SDK v0.3.318.
	//
	// CLAUDE_CODE_DISABLE_AGENT_PROGRESS_SUMMARIES=1 in the CLI's
	// environment turns summaries off even when this option is true
	// (TypeScript SDK v0.3.323).
	AgentProgressSummaries bool
	// StrictMcpConfig, when true, tells the CLI to only use MCP servers passed
	// via McpServers, ignoring project, user, and global MCP configurations.
	// Enables fully deterministic server sets for reproducible deployments.
	StrictMcpConfig bool
	// ForwardSubagentText, when true, asks the CLI to forward subagent text and
	// thinking blocks as messages in the stream, not just tool_use/tool_result
	// blocks. By default only tool_use/tool_result blocks from subagents
	// (spawned via the Agent tool) are emitted as AssistantMessage/UserMessage
	// values whose ParentToolUseID is the spawning Agent tool_use id — enough
	// for a progress heartbeat; when true, the subagent's text and thinking
	// blocks are forwarded the same way, so consumers can render the full
	// nested transcript. Matches the TypeScript SDK's forwardSubagentText.
	// Port of Python SDK commit c97420c (anthropics/claude-agent-sdk-python#1206).
	ForwardSubagentText bool
	// AskWhenAutoModeCannotCheck, when true, asks Claude Code to send a tool
	// call to CanUseTool, with ToolPermissionContext.AutoModeUnchecked set,
	// where auto mode's safety check isn't available (such as behind a
	// gateway that drops it), instead of refusing the call. Set it only if a
	// person answers: a callback that allows everything runs the call with no
	// check. Calls stay refused when the check fails or times out, and under
	// auto mode deny rules. Needs CanUseTool. Sent as
	// askWhenAutoModeCannotCheck in the initialize request; on a session with
	// several clients, the first client to attach decides, and later
	// initializes do not change it. Older CLIs ignore it. Port of TypeScript
	// SDK v0.3.339.
	AskWhenAutoModeCannotCheck bool
	// WaitForBackgroundAgents makes [Client.ReceiveResponse] wait for
	// background sub-agents. By default it stops at the first main-session
	// [ResultMessage]. A sub-agent Claude started in the background can still
	// be running then; when it finishes, Claude runs a turn of its own to
	// handle the result, and that turn's messages wait for the next read. If
	// the app calls [Client.Close] while the sub-agent is still running, the
	// sub-agent is stopped and its work is lost.
	//
	// When true, ReceiveResponse keeps delivering messages, including those
	// later turns' ResultMessages, until Claude reports that it is idle. The
	// wait ends early if another prompt is sent after the answer to this
	// call's prompt has arrived. It has no time limit while a background
	// sub-agent or workflow that the SDK saw start is still running.
	// Anything else that keeps Claude busy between turns ends the wait once
	// CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS passes with no new turn starting:
	// milliseconds, read from Env and then the process environment, 10
	// minutes by default, 0 for no limit. That clock stops while Claude waits
	// for CanUseTool to answer a permission request. A response can then hold
	// several ResultMessages, can end on another message, and can hold no
	// ResultMessage at all if [Client.Interrupt] is called between turns.
	//
	// This does not wait for a background shell command (Bash with
	// run_in_background): Claude Code does not count one as keeping it busy.
	// It needs Claude Code 2.1.284 or later, and has no effect if
	// CLAUDE_CODE_BG_TASKS_REPORT_RUNNING=0 or
	// CLAUDE_CODE_SDK_READS_SESSION_STATE=0 is set; ReceiveResponse then
	// stops at the first result as before. To match results to prompts,
	// every prompt the Client sends gets a uuid ([UserInput.UUID] is kept
	// when set). [Query] ignores this option. Port of Python SDK v0.2.194.
	WaitForBackgroundAgents bool
	// VerbatimPrompts, when true, marks every outgoing user message (a string
	// prompt or a message from a streamed prompt, including AppendMessage)
	// "client_composed" so Claude Code delivers the text exactly as given: no
	// "@path" file-mention expansion and no slash-command dispatch. Use this
	// when the prompt text is assembled from content the end user did not
	// type (prior turns, tool results, third-party text), so a stray
	// "@/absolute/path" inside it cannot make Claude Code read a local file.
	// A "/name" in the text does not count as the user typing it, so Claude
	// cannot run a skill set to disable-model-invocation or
	// user-invocable-only on the strength of it, except under
	// "claude -p --cloud", which drops the field (TypeScript SDK v0.3.352).
	//
	// On current Claude Code versions a turn delivered this way also skips
	// the turn-start attachment pass as a whole: "@server:resource" MCP
	// mentions are not expanded either, and the prompt is sent without the
	// context Claude Code normally attaches alongside it (nested CLAUDE.md
	// and rules files, skill and tool listings, other per-turn reminders).
	// The pass Claude Code runs between tool calls is unaffected.
	//
	// Requires Claude Code 2.1.248 or later; older versions ignore the
	// field, so prompts are still expanded there and a warning is logged.
	// Port of Python SDK v0.2.157 (anthropics/claude-agent-sdk-python#1269).
	VerbatimPrompts bool
	// ForkSession forks resumed sessions to a new session ID.
	ForkSession bool
	// Agents defines custom agent configurations.
	Agents map[string]AgentDefinition
	// Skills enables skills on the main session without manually configuring
	// AllowedTools and SettingSources. Use []string for named skills,
	// the string "all" for every discovered skill, or leave nil to disable.
	// When set, the SDK automatically injects Skill tool entries into
	// AllowedTools and defaults SettingSources to [user, project] if unset.
	// Any other value, and any []string name containing delimiters
	// (parentheses, commas, control characters), a leading "/", a wildcard
	// suffix, surrounding whitespace, or invalid UTF-8, is rejected with an
	// error at connect time.
	Skills any // []string | "all" | nil
	// SettingSources specifies which setting sources to load. Nil leaves
	// the choice to Claude Code, which loads every source; an empty,
	// non-nil slice loads none of them.
	//
	// Warning: "project" and "local" load by default, and let files in or
	// above Cwd run commands, such as hooks, without asking. In a folder
	// you don't trust, pass []SettingSource{} so that neither loads. This
	// isn't a sandbox: Claude can still run tools there. (TypeScript SDK
	// v0.3.348.)
	SettingSources []SettingSource
	// Sandbox configures bash command isolation.
	//
	// The SDK sends it inside the --settings value, so one value there that
	// fails the CLI's validation rejects all of the settings, Sandbox
	// included. With Enabled true the run then ends with the same error
	// result as a sandbox that cannot start, unless FailIfUnavailable is
	// false (TypeScript SDK v0.3.323).
	//
	// When Settings also has a sandbox block, Sandbox is merged over it key
	// by key: a key Sandbox sets replaces the value from Settings, and keys
	// it leaves out keep it. The lists filesystem.deny,
	// filesystem.denyRead, filesystem.denyWrite, network.deniedDomains,
	// network.ask, network.deny, credentials.files and credentials.envVars
	// (and the deprecated network.askRead, network.askWrite,
	// network.denyRead and network.denyWrite) are combined instead, and
	// ripgrep and network.tlsTerminate are replaced whole. Values from
	// Settings are dropped where they would undo this option:
	// network.allow and network.allowedDomains, when Sandbox sets
	// Network.Allow or Network.AllowedDomains, and filesystem.allow and
	// filesystem.allowWrite, when Sandbox sets Filesystem.Allow or
	// Filesystem.AllowWrite (TypeScript SDK v0.3.353);
	// filesystem.disabled: true, when Sandbox sets Filesystem, a
	// credentials file entry, the "standard" credentials preset or Limits
	// SandboxLimitsAll but not Filesystem.Disabled; limits "network", in
	// the same case unless Sandbox sets Limits (TypeScript SDK v0.3.353);
	// the deprecated default and filesystem.default "allow", in the same
	// case unless Sandbox chooses SandboxDefaultAllow itself
	// (Filesystem.Default, else Default), with default kept when Sandbox
	// sets Default (TypeScript SDK v0.3.352);
	// network.httpProxyPort, network.socksProxyPort or
	// network.trustGitOverSsh, when Sandbox sets Network.AllowedDomains,
	// Network.DeniedDomains, a network request rule (Network.Allow, Ask or
	// Deny, or a deprecated one) or Network.StrictAllowlist true but not
	// that key (TypeScript SDK v0.3.352 and v0.3.353); and a
	// filesystem.allowRead entry at or inside a path in
	// Filesystem.DenyRead, or in a Filesystem.Deny entry without Access,
	// when Sandbox sets no Filesystem.AllowRead (an empty one counts as
	// unset). To keep such a path readable, list it in
	// Filesystem.AllowRead. The deprecated Default and Filesystem.Default
	// are also sent as limits, and Network.AppliesTo as network.covers,
	// where Limits or Network.Covers is empty (TypeScript SDK v0.3.353). An entry that is not an absolute path is
	// dropped too. A wildcard entry is judged by the folder before the
	// wildcard, and is also dropped when that folder contains a denied path,
	// even one the wildcard cannot match; a trailing "/**" only names the
	// folder. Paths are compared case-insensitively after expanding a
	// leading "~" to HOME (USERPROFILE on Windows) from Env, else this
	// process's home folder (Python SDK v0.2.204); links are not followed, and wildcards in DenyRead are not
	// expanded (TypeScript SDK v0.3.346). ExtraArgs["settings"]
	// is used in place of an empty Settings and is not sent as a second
	// --settings flag, which would replace the merged value; the same holds
	// with WorkflowSizeGuideline. Port of Python SDK v0.2.191.
	Sandbox *SandboxSettings
	// WorkflowSizeGuideline sets an advisory size guideline for the dynamic
	// workflows Claude writes: WorkflowSizeGuidelineSmall aims for fewer than
	// 5 agents, WorkflowSizeGuidelineMedium fewer than 10,
	// WorkflowSizeGuidelineLarge fewer than 50, and WorkflowSizeGuidelineUnrestricted
	// sends no guideline. Unset defaults to WorkflowSizeGuidelineMedium, or
	// WorkflowSizeGuidelineSmall on Pro plans. This is a guideline, not an
	// enforced limit. Empty leaves the CLI/managed-settings default in
	// place. Port of TypeScript SDK v0.3.219, doc corrected per v0.3.271.
	WorkflowSizeGuideline WorkflowSizeGuideline
	// Plugins configures custom plugins.
	Plugins []SdkPluginConfig
	// PluginDelivery controls how Plugins reach the Claude Code process.
	// "argv" (default) emits one --plugin-dir flag per plugin. Works with
	// any Claude Code version, but the command line grows with the plugin
	// count and Windows refuses to start a process whose command line
	// exceeds 32,767 characters. "initialize" sends the list over stdin in
	// the initialize control request instead and starts the CLI with
	// --await-initialize, so the command line does not depend on the
	// plugin count; loading is otherwise identical. Requires Claude Code
	// 2.1.261 or newer (the binary bundled with this SDK qualifies); an
	// older binary exits at startup with an unknown-option error.
	// Client.GetServerInfo's "plugins_applied" key then reports whether
	// every listed plugin is loaded in the process. Empty behaves as
	// "argv". Port of TypeScript SDK v0.3.261.
	PluginDelivery string
	// MaxThinkingTokens limits thinking block tokens. Deprecated: use Thinking instead.
	MaxThinkingTokens *int
	// Thinking controls extended thinking behavior. Takes precedence over MaxThinkingTokens.
	Thinking ThinkingConfig
	// Effort controls thinking depth.
	Effort Effort
	// OutputFormat configures structured output format.
	OutputFormat map[string]any
	// ToolConfig configures individual built-in tools. Currently supports
	// AskUserQuestion.PreviewFormat to control the content format of the
	// preview field. Port of TypeScript SDK v0.2.69.
	ToolConfig *BuiltinToolConfig
	// EnableFileCheckpointing enables file change tracking for rewind support.
	// An administrator's managed fileCheckpointingEnabled: false keeps it off
	// (TypeScript SDK v0.3.331).
	EnableFileCheckpointing bool
	// ClientApp is your app or library identifier (e.g. "my-app/1.0.0"),
	// sent on requests to the API. When non-empty it sets the
	// CLAUDE_AGENT_SDK_CLIENT_APP environment variable for the CLI
	// subprocess and wins over a value in Env. The value must be valid in an
	// HTTP header: a character above U+00FF stops every request. Empty
	// leaves CLAUDE_AGENT_SDK_CLIENT_APP to Env and the inherited
	// environment. The SDK always removes CLAUDE_AGENT_SDK_DERIVED_CLIENT_APP
	// (an app label the Python SDK derives) from the subprocess environment,
	// since one inherited from an outer SDK session names that session's
	// app. Port of Python SDK v0.2.181.
	ClientApp string
	// TraceParent is the W3C `traceparent` header value to propagate to the
	// CLI subprocess (forwarded as the `TRACEPARENT` env var). Callers using
	// OpenTelemetry can obtain it via `propagation.TraceContext{}` or format
	// the span context manually. When empty, the parent process environment
	// is inherited unchanged — so an externally-set `TRACEPARENT` env var
	// still reaches the subprocess.
	TraceParent string
	// TraceState is the W3C `tracestate` header value paired with TraceParent.
	// Set together with TraceParent when forwarding a specific span.
	TraceState string
	// SessionStore, when non-nil, enables active mirroring: every transcript
	// line the CLI writes to disk is parallel-copied to the store. Terminal
	// mirror failures surface on the normal message channel as
	// *MirrorErrorMessage. Mutually exclusive with EnableFileCheckpointing —
	// see [validateSessionStoreOptions]. Forwarded to the CLI as
	// `--session-mirror`.
	SessionStore SessionStore
	// LoadTimeoutMs bounds [SessionStore.Load] during resume (Sub-C) and the
	// flush-before-result wait used by the transcript mirror batcher. Zero
	// means the internal default (10s) is used.
	LoadTimeoutMs int
	// SessionStoreFlush controls how the transcript mirror batcher delivers
	// frames to the [SessionStore]. Defaults to [SessionStoreFlushModeBatched]
	// when empty. Set to [SessionStoreFlushModeEager] for near-real-time
	// delivery. Has no effect when SessionStore is nil.
	SessionStoreFlush SessionStoreFlushMode
	// FastMode enables fast inference mode for supported models (e.g. Opus).
	// When true, the SDK merges {"isFast": true} into the managed-settings
	// layer so that settingSources cannot reset the flag between turns.
	// Port of TypeScript SDK v0.3.191.
	FastMode bool
}

// McpServersDelivery selects how Options.McpServers that Claude Code runs or
// connects to reach it. Port of TypeScript SDK v0.3.326.
type McpServersDelivery string

const (
	// McpServersDeliveryArgv sends the servers in one --mcp-config flag (the
	// Go SDK's default).
	McpServersDeliveryArgv McpServersDelivery = "argv"
	// McpServersDeliveryInitialize sends the servers over stdin in the
	// initialize control request. Requires Claude Code 2.1.326 or newer.
	McpServersDeliveryInitialize McpServersDelivery = "initialize"
)

// SettingsDelivery selects how inline settings reach Claude Code; see
// Options.SettingsDelivery. Port of TypeScript SDK v0.3.346.
type SettingsDelivery string

const (
	// SettingsDeliveryArgv sends the settings in one --settings flag (the
	// default).
	SettingsDeliveryArgv SettingsDelivery = "argv"
	// SettingsDeliveryInitialize sends inline settings over stdin in the
	// initialize control request. Requires Claude Code 2.1.327 or newer.
	SettingsDeliveryInitialize SettingsDelivery = "initialize"
)

// settingsViaInit returns the settings object sent in the initialize request
// under SettingsDelivery "initialize", or nil when the settings go on the
// --settings flag: another delivery, ExtraArgs passing --sdk-url, no
// settings, a settings file path the SDK does not merge, a value that is not
// a JSON object, or settings that cannot be loaded (Connect reports that
// error before spawning).
func settingsViaInit(opts *Options) map[string]any {
	if opts == nil || opts.SettingsDelivery != SettingsDeliveryInitialize || hasSdkURLExtraArg(opts.ExtraArgs) {
		return nil
	}
	value, err := (&SubprocessTransport{options: opts, cwd: opts.Cwd}).settingsValue()
	if err != nil {
		return nil
	}
	return inlineSettingsObject(value)
}

// inlineSettingsObject parses value as an inline JSON object, or returns nil
// when it is a file path or not a JSON object.
func inlineSettingsObject(value string) map[string]any {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj == nil {
		return nil
	}
	return obj
}

// splitMcpServersForDelivery splits opts.McpServers (when it is a map) into
// the entries that go on the --mcp-config flag and the entries sent in the
// initialize request. viaInit is non-nil only when McpServersDelivery is
// "initialize", at least one server Claude Code runs or connects to is
// configured, and ExtraArgs do not pass --sdk-url (that session cannot read
// the request at launch). SDK servers always stay on the flag.
func splitMcpServersForDelivery(opts *Options) (argv, viaInit map[string]any) {
	servers, ok := opts.McpServers.(map[string]McpServerConfig)
	if !ok || len(servers) == 0 {
		return nil, nil
	}
	initialize := opts.McpServersDelivery == McpServersDeliveryInitialize && !hasSdkURLExtraArg(opts.ExtraArgs)
	argv = make(map[string]any, len(servers))
	for name, config := range servers {
		switch config.(type) {
		case *McpSdkServerConfig, McpSdkServerConfig:
			argv[name] = config
		default:
			if initialize {
				if viaInit == nil {
					viaInit = make(map[string]any)
				}
				viaInit[name] = config
			} else {
				argv[name] = config
			}
		}
	}
	return argv, viaInit
}

// hasSdkURLExtraArg reports whether ExtraArgs pass --sdk-url.
func hasSdkURLExtraArg(extra map[string]string) bool {
	for flag := range extra {
		if flag == "sdk-url" || strings.HasPrefix(flag, "sdk-url=") {
			return true
		}
	}
	return false
}

// warnCanUseToolPermissionConflicts emits a non-fatal stderr warning when
// CanUseTool is configured alongside AllowedTools or
// PermissionModeBypassPermissions, since either can silently short-circuit
// the CanUseTool callback for matching tools. Port of TypeScript SDK v0.3.198.
func warnCanUseToolPermissionConflicts(opts *Options) {
	if opts.CanUseTool == nil {
		return
	}
	if len(opts.AllowedTools) > 0 {
		fmt.Fprintln(os.Stderr,
			"Warning: CanUseTool is configured alongside AllowedTools. "+
				"Tools matched by AllowedTools are auto-approved without invoking CanUseTool.")
	}
	if opts.PermissionMode == PermissionModeBypassPermissions {
		fmt.Fprintln(os.Stderr,
			"Warning: CanUseTool is configured alongside PermissionMode "+
				"PermissionModeBypassPermissions. Tool calls will bypass CanUseTool entirely.")
	}
}

// warnAgentSdkMcpServers writes a stderr warning for each in-process SDK MCP
// server (*McpSdkServerConfig or McpSdkServerConfig) listed in an
// AgentDefinition's MCPServers, which Claude Code ignores: such a server
// works only in Options.McpServers. Agents and servers are reported in name
// order. Port of TypeScript SDK v0.3.327.
func warnAgentSdkMcpServers(opts *Options) {
	if len(opts.Agents) == 0 {
		return
	}
	agentNames := make([]string, 0, len(opts.Agents))
	for name := range opts.Agents {
		agentNames = append(agentNames, name)
	}
	sort.Strings(agentNames)
	for _, agentName := range agentNames {
		for _, entry := range opts.Agents[agentName].MCPServers {
			for _, serverName := range sdkMcpServerNames(entry) {
				fmt.Fprintf(os.Stderr,
					"Warning: Agent %q: MCP server %q in its MCPServers was ignored, because an SDK MCP server "+
						"(NewSdkMcpServer) works only in Options.McpServers. Move it there and, if the agent has a "+
						"Tools list, add mcp__%s to it. This will be an error in a later release.\n",
					agentName, serverName, serverName)
			}
		}
	}
}

// sdkMcpServerNames returns, in sorted order, the keys of an inline
// AgentDefinition.MCPServers entry whose value is an in-process SDK server.
func sdkMcpServerNames(entry any) []string {
	var names []string
	add := func(name string, config any) {
		switch config.(type) {
		case *McpSdkServerConfig, McpSdkServerConfig:
			names = append(names, name)
		}
	}
	switch m := entry.(type) {
	case map[string]McpServerConfig:
		for name, config := range m {
			add(name, config)
		}
	case map[string]any:
		for name, config := range m {
			add(name, config)
		}
	case map[string]*McpSdkServerConfig:
		for name, config := range m {
			add(name, config)
		}
	}
	sort.Strings(names)
	return names
}

// mcpServersViaInit returns the McpServers sent in the initialize request
// under McpServersDelivery "initialize", or nil.
func mcpServersViaInit(opts *Options) map[string]any {
	_, viaInit := splitMcpServersForDelivery(opts)
	return viaInit
}
