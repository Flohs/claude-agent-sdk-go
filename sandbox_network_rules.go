package claude

import (
	"bytes"
	"encoding/json"
)

// SandboxPlatform names a platform a sandbox network rule applies on. See
// [SandboxNetworkRule.Platforms]. Port of TypeScript SDK v0.3.352.
//
// Deprecated: Claude Code v2.1.353 dropped platforms from the network
// rules, which work only on macOS; [SandboxNetworkAllowRule] and
// [SandboxNetworkRequestRule] have none.
type SandboxPlatform string

const (
	// SandboxPlatformMacOS is macOS.
	SandboxPlatformMacOS SandboxPlatform = "macos"
	// SandboxPlatformLinux is Linux.
	SandboxPlatformLinux SandboxPlatform = "linux"
	// SandboxPlatformWSL is the Windows Subsystem for Linux.
	SandboxPlatformWSL SandboxPlatform = "wsl"
	// SandboxPlatformWindows is native Windows.
	SandboxPlatformWindows SandboxPlatform = "windows"
)

// SandboxNetworkYesLasts is how long a yes to a network ask rule lasts. See
// [SandboxNetworkRequestRule.YesLasts]. Port of TypeScript SDK v0.3.352.
type SandboxNetworkYesLasts string

const (
	// SandboxNetworkYesLastsRequest covers one request.
	SandboxNetworkYesLastsRequest SandboxNetworkYesLasts = "request"
	// SandboxNetworkYesLastsSession covers the rest of the session.
	SandboxNetworkYesLastsSession SandboxNetworkYesLasts = "session"
)

// SandboxNetworkRule is an entry of [SandboxNetworkConfig.AllowRead] or
// [SandboxNetworkConfig.AllowWrite].
//
// Each pattern is a host as in AllowedDomains, then an optional path, such
// as "example.com/api/**". The globs are those of the filesystem lists, and
// a glob in an allow list matches exactly. The path is read decoded, in any
// letter case and without the query. A rule with one pattern and nothing
// else is sent as that pattern alone. Port of TypeScript SDK v0.3.352.
//
// Deprecated: Claude Code v2.1.353 ignores the lists that take it; use
// [SandboxNetworkAllowRule] in [SandboxNetworkConfig.Allow] instead.
type SandboxNetworkRule struct {
	// Path is one pattern or several. It must not be empty.
	Path []string `json:"path"`
	// When is a condition in a subset of CEL over request_method,
	// request_host, request_port, request_path, request_query and
	// request_headers, such as request_path.matches('^/v[0-9]+/'). One that
	// fails to run refuses the request.
	When string `json:"when,omitempty"`
	// Platforms is where the rule applies. Nil means everywhere.
	Platforms []SandboxPlatform `json:"platforms,omitempty"`
}

// MarshalJSON sends a rule with one pattern and nothing else as that
// pattern alone.
func (r SandboxNetworkRule) MarshalJSON() ([]byte, error) {
	if len(r.Path) == 1 && r.When == "" && r.Platforms == nil {
		return json.Marshal(r.Path[0])
	}
	type plain SandboxNetworkRule
	return json.Marshal(plain(r))
}

// UnmarshalJSON accepts a pattern alone or a rule object whose path is one
// pattern or several.
func (r *SandboxNetworkRule) UnmarshalJSON(data []byte) error {
	var aux struct {
		Path      sandboxPatterns   `json:"path"`
		When      string            `json:"when"`
		Platforms []SandboxPlatform `json:"platforms"`
	}
	if err := unmarshalSandboxRule(data, &aux.Path, &aux); err != nil {
		return err
	}
	*r = SandboxNetworkRule{Path: aux.Path, When: aux.When, Platforms: aux.Platforms}
	return nil
}

// SandboxNetworkRestrictionRule is an entry of
// [SandboxNetworkConfig.AskRead], AskWrite, DenyRead or DenyWrite: a
// [SandboxNetworkRule] that can also leave requests alone (Unless) and
// explain itself (Reason). In these lists a host takes * anywhere, and an
// entry covers what is under it, but a glob in Unless matches exactly. A
// rule with one pattern and nothing else is sent as that pattern alone.
// Port of TypeScript SDK v0.3.352.
//
// Deprecated: Claude Code v2.1.353 ignores the lists that take it; use
// [SandboxNetworkRequestRule] in [SandboxNetworkConfig.Ask] or
// [SandboxNetworkConfig.Deny] instead.
type SandboxNetworkRestrictionRule struct {
	// Path is one pattern or several. It must not be empty.
	Path []string `json:"path"`
	// When is a condition, as in [SandboxNetworkRule.When].
	When string `json:"when,omitempty"`
	// Platforms is where the rule applies. Nil means everywhere.
	Platforms []SandboxPlatform `json:"platforms,omitempty"`
	// Unless is what the rule leaves alone.
	Unless []SandboxNetworkRuleException `json:"unless,omitempty"`
	// Reason is why, for Claude and for the prompt, which shows the first
	// sentence.
	Reason string `json:"reason,omitempty"`
	// YesLasts (AskRead and AskWrite only) makes a yes never saved, and
	// covering one request or this session. A yes to a whole address lasts
	// the session.
	YesLasts SandboxNetworkYesLasts `json:"yesLasts,omitempty"`
}

// MarshalJSON sends a rule with one pattern and nothing else as that
// pattern alone.
func (r SandboxNetworkRestrictionRule) MarshalJSON() ([]byte, error) {
	if len(r.Path) == 1 && r.When == "" && r.Platforms == nil && r.Unless == nil && r.Reason == "" && r.YesLasts == "" {
		return json.Marshal(r.Path[0])
	}
	type plain SandboxNetworkRestrictionRule
	return json.Marshal(plain(r))
}

// UnmarshalJSON accepts a pattern alone or a rule object whose path is one
// pattern or several.
func (r *SandboxNetworkRestrictionRule) UnmarshalJSON(data []byte) error {
	var aux struct {
		Path      sandboxPatterns               `json:"path"`
		When      string                        `json:"when"`
		Platforms []SandboxPlatform             `json:"platforms"`
		Unless    []SandboxNetworkRuleException `json:"unless"`
		Reason    string                        `json:"reason"`
		YesLasts  SandboxNetworkYesLasts        `json:"yesLasts"`
	}
	if err := unmarshalSandboxRule(data, &aux.Path, &aux); err != nil {
		return err
	}
	*r = SandboxNetworkRestrictionRule{
		Path:      aux.Path,
		When:      aux.When,
		Platforms: aux.Platforms,
		Unless:    aux.Unless,
		Reason:    aux.Reason,
		YesLasts:  aux.YesLasts,
	}
	return nil
}

// SandboxNetworkRuleException is an entry of
// [SandboxNetworkRestrictionRule.Unless]: requests the rule leaves alone. An
// exception with one pattern and nothing else is sent as that pattern
// alone. Port of TypeScript SDK v0.3.352.
//
// Deprecated: use [SandboxNetworkRequestException] instead.
type SandboxNetworkRuleException struct {
	// Path is one pattern or several. Nil leaves the path unchecked.
	Path []string `json:"path,omitempty"`
	// When is a condition, as in [SandboxNetworkRule.When].
	When string `json:"when,omitempty"`
	// Mutations matches a plain GraphQL POST whose mutations are all on
	// this list, so an empty, non-nil slice matches queries. Nil leaves
	// GraphQL unchecked. The prompt names the mutations, and a request that
	// could hide one is refused.
	Mutations []string `json:"-"`
}

// MarshalJSON sends an exception with one pattern and nothing else as that
// pattern alone, and sends an empty, non-nil Mutations as [].
func (e SandboxNetworkRuleException) MarshalJSON() ([]byte, error) {
	if len(e.Path) == 1 && e.When == "" && e.Mutations == nil {
		return json.Marshal(e.Path[0])
	}
	type plain SandboxNetworkRuleException
	var mutations *[]string
	if e.Mutations != nil {
		mutations = &e.Mutations
	}
	return json.Marshal(struct {
		plain
		Mutations *[]string `json:"mutations,omitempty"`
	}{plain(e), mutations})
}

// UnmarshalJSON accepts a pattern alone or an exception object whose path
// is one pattern or several.
func (e *SandboxNetworkRuleException) UnmarshalJSON(data []byte) error {
	var aux struct {
		Path      sandboxPatterns `json:"path"`
		When      string          `json:"when"`
		Mutations *[]string       `json:"mutations"`
	}
	if err := unmarshalSandboxRule(data, &aux.Path, &aux); err != nil {
		return err
	}
	*e = SandboxNetworkRuleException{Path: aux.Path, When: aux.When}
	if aux.Mutations != nil {
		e.Mutations = *aux.Mutations
		if e.Mutations == nil {
			e.Mutations = []string{}
		}
	}
	return nil
}

// sandboxPatterns decodes one pattern or several.
type sandboxPatterns []string

func (p *sandboxPatterns) UnmarshalJSON(data []byte) error {
	var one string
	if err := json.Unmarshal(data, &one); err == nil {
		*p = sandboxPatterns{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*p = many
	return nil
}

// unmarshalSandboxRule decodes data, a pattern alone or an object, into
// obj, setting path for a pattern alone.
func unmarshalSandboxRule(data []byte, path *sandboxPatterns, obj any) error {
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '"' {
		var pattern string
		if err := json.Unmarshal(trimmed, &pattern); err != nil {
			return err
		}
		*path = sandboxPatterns{pattern}
		return nil
	}
	return json.Unmarshal(data, obj)
}
