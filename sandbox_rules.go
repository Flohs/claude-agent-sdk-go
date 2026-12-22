package claude

import (
	"encoding/json"
)

// SandboxLimits is what the sandbox limits. See [SandboxSettings.Limits].
// Port of TypeScript SDK v0.3.353.
type SandboxLimits string

const (
	// SandboxLimitsAll limits files and the network, the full sandbox and
	// Claude Code's default.
	SandboxLimitsAll SandboxLimits = "all"
	// SandboxLimitsNetwork limits only the network: sandboxed commands are
	// held to what could reach the network, and files are open, except
	// for Claude Code's own folders and the paths deny rules name.
	SandboxLimitsNetwork SandboxLimits = "network"
)

// SandboxNetworkCovers selects what the sandbox's network rules hold. See
// [SandboxNetworkConfig.Covers]. Port of TypeScript SDK v0.3.353.
type SandboxNetworkCovers string

const (
	// SandboxNetworkCoversCommands holds sandboxed commands only.
	SandboxNetworkCoversCommands SandboxNetworkCovers = "commands"
	// SandboxNetworkCoversEverything also holds WebFetch, Claude in Chrome,
	// language servers and plugin programs (macOS only).
	SandboxNetworkCoversEverything SandboxNetworkCovers = "everything"
)

// SandboxAccess narrows a sandbox rule to one kind of access. See
// [SandboxNetworkAllowRule.Access], [SandboxNetworkRequestRule.Access] and
// [SandboxFilesystemDenyRule.Access]. Port of TypeScript SDK v0.3.353.
type SandboxAccess string

const (
	// SandboxAccessRead is reading: for the network, a GET or HEAD request
	// with no body.
	SandboxAccessRead SandboxAccess = "read"
	// SandboxAccessWrite is writing: for the network, any request that is
	// not a read.
	SandboxAccessWrite SandboxAccess = "write"
)

// SandboxNetworkAllowRule is an entry of [SandboxNetworkConfig.Allow]:
// where sandboxed commands may make requests without a prompt.
//
// A rule with one domain and nothing else is sent as that domain alone.
// Port of TypeScript SDK v0.3.353.
type SandboxNetworkAllowRule struct {
	// Domain is one domain or several, each written as in
	// [SandboxNetworkConfig.AllowedDomains]. It must not be empty.
	Domain []string `json:"domain"`
	// Path is one path or several on those domains, each starting with "/"
	// and holding no "?" or "#", such as "/api/**". Nil covers every path.
	Path []string `json:"path,omitempty"`
	// When is a condition in a subset of CEL over request_method,
	// request_host, request_port, request_path, request_query and
	// request_headers, such as request_path.matches('^/v[0-9]+/'). One that
	// fails to run refuses the request.
	When string `json:"when,omitempty"`
	// Access, when SandboxAccessRead, allows reads only; other requests
	// there are asked about. Empty allows reads and writes. Claude Code
	// takes no other value here.
	Access SandboxAccess `json:"access,omitempty"`
}

// MarshalJSON sends a rule with one domain and nothing else as that domain
// alone.
func (r SandboxNetworkAllowRule) MarshalJSON() ([]byte, error) {
	if len(r.Domain) == 1 && r.Path == nil && r.When == "" && r.Access == "" {
		return json.Marshal(r.Domain[0])
	}
	type plain SandboxNetworkAllowRule
	return json.Marshal(plain(r))
}

// UnmarshalJSON accepts a domain alone or a rule object whose domain and
// path are each one value or several.
func (r *SandboxNetworkAllowRule) UnmarshalJSON(data []byte) error {
	var aux struct {
		Domain sandboxPatterns `json:"domain"`
		Path   sandboxPatterns `json:"path"`
		When   string          `json:"when"`
		Access SandboxAccess   `json:"access"`
	}
	if err := unmarshalSandboxRule(data, &aux.Domain, &aux); err != nil {
		return err
	}
	*r = SandboxNetworkAllowRule{Domain: aux.Domain, Path: aux.Path, When: aux.When, Access: aux.Access}
	return nil
}

// SandboxNetworkRequestRule is an entry of [SandboxNetworkConfig.Ask] or
// [SandboxNetworkConfig.Deny]: where requests are asked about or always
// refused.
//
// A rule with one domain and nothing else is sent as that domain alone.
// Port of TypeScript SDK v0.3.353.
type SandboxNetworkRequestRule struct {
	// Domain is one domain or several, each written as in
	// [SandboxNetworkConfig.AllowedDomains]. It must not be empty.
	Domain []string `json:"domain"`
	// Path is one path or several, as in [SandboxNetworkAllowRule.Path].
	// Nil covers every path.
	Path []string `json:"path,omitempty"`
	// When is a condition, as in [SandboxNetworkAllowRule.When].
	When string `json:"when,omitempty"`
	// Access, when SandboxAccessWrite, holds writes only. Empty holds reads
	// and writes. Claude Code takes no other value here.
	Access SandboxAccess `json:"access,omitempty"`
	// Unless is what the rule leaves alone.
	Unless []SandboxNetworkRequestException `json:"unless,omitempty"`
	// Reason is why, for Claude and for the prompt, which shows the first
	// sentence.
	Reason string `json:"reason,omitempty"`
	// YesLasts (Ask only) makes a yes never saved, and covering one request
	// or this session. A yes to a whole address lasts the session.
	YesLasts SandboxNetworkYesLasts `json:"yesLasts,omitempty"`
	// YesCovers (Ask only, with Access or Path) is one path or several,
	// such as "/buckets/*", under which a yes covers every HTTPS request
	// with the same host and method, with any query. A "*" alone stands for
	// the one segment asked about, so "/buckets/*" asks once for each
	// bucket. The longest match counts. It is ignored where a different
	// rule also asks, and with YesLasts SandboxNetworkYesLastsRequest or
	// Mutations. Nil covers one URL, query included. Port of TypeScript SDK
	// v0.3.354.
	YesCovers []string `json:"yesCovers,omitempty"`
}

// MarshalJSON sends a rule with one domain and nothing else as that domain
// alone.
func (r SandboxNetworkRequestRule) MarshalJSON() ([]byte, error) {
	if len(r.Domain) == 1 && r.Path == nil && r.When == "" && r.Access == "" && r.Unless == nil && r.Reason == "" && r.YesLasts == "" && r.YesCovers == nil {
		return json.Marshal(r.Domain[0])
	}
	type plain SandboxNetworkRequestRule
	return json.Marshal(plain(r))
}

// UnmarshalJSON accepts a domain alone or a rule object whose domain and
// path are each one value or several.
func (r *SandboxNetworkRequestRule) UnmarshalJSON(data []byte) error {
	var aux struct {
		Domain    sandboxPatterns                  `json:"domain"`
		Path      sandboxPatterns                  `json:"path"`
		When      string                           `json:"when"`
		Access    SandboxAccess                    `json:"access"`
		Unless    []SandboxNetworkRequestException `json:"unless"`
		Reason    string                           `json:"reason"`
		YesLasts  SandboxNetworkYesLasts           `json:"yesLasts"`
		YesCovers sandboxPatterns                  `json:"yesCovers"`
	}
	if err := unmarshalSandboxRule(data, &aux.Domain, &aux); err != nil {
		return err
	}
	*r = SandboxNetworkRequestRule{
		Domain:    aux.Domain,
		Path:      aux.Path,
		When:      aux.When,
		Access:    aux.Access,
		Unless:    aux.Unless,
		Reason:    aux.Reason,
		YesLasts:  aux.YesLasts,
		YesCovers: aux.YesCovers,
	}
	return nil
}

// SandboxNetworkRequestException is an entry of
// [SandboxNetworkRequestRule.Unless]: requests the rule leaves alone. An
// exception with one path and nothing else is sent as that path alone.
// Port of TypeScript SDK v0.3.353.
type SandboxNetworkRequestException struct {
	// Domain is one domain or several of the rule's. Nil leaves the domain
	// unchecked.
	Domain []string `json:"domain,omitempty"`
	// Path is one path or several, as in [SandboxNetworkAllowRule.Path].
	// Nil leaves the path unchecked.
	Path []string `json:"path,omitempty"`
	// When is a condition, as in [SandboxNetworkAllowRule.When].
	When string `json:"when,omitempty"`
	// Mutations matches a plain GraphQL POST whose mutations are all on
	// this list, so an empty, non-nil slice matches queries. Nil leaves
	// GraphQL unchecked. The prompt names the mutations, and a request that
	// could hide one is refused.
	Mutations []string `json:"-"`
}

// MarshalJSON sends an exception with one path and nothing else as that
// path alone, and sends an empty, non-nil Mutations as [].
func (e SandboxNetworkRequestException) MarshalJSON() ([]byte, error) {
	if len(e.Path) == 1 && e.Domain == nil && e.When == "" && e.Mutations == nil {
		return json.Marshal(e.Path[0])
	}
	type plain SandboxNetworkRequestException
	var mutations *[]string
	if e.Mutations != nil {
		mutations = &e.Mutations
	}
	return json.Marshal(struct {
		plain
		Mutations *[]string `json:"mutations,omitempty"`
	}{plain(e), mutations})
}

// UnmarshalJSON accepts a path alone or an exception object whose domain
// and path are each one value or several.
func (e *SandboxNetworkRequestException) UnmarshalJSON(data []byte) error {
	var aux struct {
		Domain    sandboxPatterns `json:"domain"`
		Path      sandboxPatterns `json:"path"`
		When      string          `json:"when"`
		Mutations *[]string       `json:"mutations"`
	}
	if err := unmarshalSandboxRule(data, &aux.Path, &aux); err != nil {
		return err
	}
	*e = SandboxNetworkRequestException{Domain: aux.Domain, Path: aux.Path, When: aux.When}
	if aux.Mutations != nil {
		e.Mutations = *aux.Mutations
		if e.Mutations == nil {
			e.Mutations = []string{}
		}
	}
	return nil
}

// SandboxFilesystemAllowRule is an entry of [SandboxFilesystemConfig.Allow]:
// paths sandboxed commands may write, as in
// [SandboxFilesystemConfig.AllowWrite]. A rule with one path is sent as
// that path alone. Port of TypeScript SDK v0.3.353.
type SandboxFilesystemAllowRule struct {
	// Path is one path or several. It must not be empty.
	Path []string `json:"path"`
}

// MarshalJSON sends a rule with one path as that path alone.
func (r SandboxFilesystemAllowRule) MarshalJSON() ([]byte, error) {
	if len(r.Path) == 1 {
		return json.Marshal(r.Path[0])
	}
	type plain SandboxFilesystemAllowRule
	return json.Marshal(plain(r))
}

// UnmarshalJSON accepts a path alone or a rule object whose path is one
// path or several.
func (r *SandboxFilesystemAllowRule) UnmarshalJSON(data []byte) error {
	var aux struct {
		Path sandboxPatterns `json:"path"`
	}
	if err := unmarshalSandboxRule(data, &aux.Path, &aux); err != nil {
		return err
	}
	*r = SandboxFilesystemAllowRule{Path: aux.Path}
	return nil
}

// SandboxFilesystemDenyRule is an entry of [SandboxFilesystemConfig.Deny]:
// paths sandboxed commands may not read or write, as in
// [SandboxFilesystemConfig.DenyRead] together with
// [SandboxFilesystemConfig.DenyWrite], or, with Access SandboxAccessWrite,
// only may not write. A rule with one path and nothing else is sent as
// that path alone. Port of TypeScript SDK v0.3.353.
type SandboxFilesystemDenyRule struct {
	// Path is one path or several. It must not be empty.
	Path []string `json:"path"`
	// Access, when SandboxAccessWrite, denies writes only. Empty denies
	// reads and writes. Claude Code takes no other value here.
	Access SandboxAccess `json:"access,omitempty"`
}

// MarshalJSON sends a rule with one path and nothing else as that path
// alone.
func (r SandboxFilesystemDenyRule) MarshalJSON() ([]byte, error) {
	if len(r.Path) == 1 && r.Access == "" {
		return json.Marshal(r.Path[0])
	}
	type plain SandboxFilesystemDenyRule
	return json.Marshal(plain(r))
}

// UnmarshalJSON accepts a path alone or a rule object whose path is one
// path or several.
func (r *SandboxFilesystemDenyRule) UnmarshalJSON(data []byte) error {
	var aux struct {
		Path   sandboxPatterns `json:"path"`
		Access SandboxAccess   `json:"access"`
	}
	if err := unmarshalSandboxRule(data, &aux.Path, &aux); err != nil {
		return err
	}
	*r = SandboxFilesystemDenyRule{Path: aux.Path, Access: aux.Access}
	return nil
}

// SandboxFilesystemYesLasts is how long a yes to a filesystem ask rule
// lasts. See [SandboxFilesystemAskRule.YesLasts]. Port of TypeScript SDK
// v0.3.354.
type SandboxFilesystemYesLasts string

const (
	// SandboxFilesystemYesLastsSession makes a yes never saved, and
	// covering the rest of the session.
	SandboxFilesystemYesLastsSession SandboxFilesystemYesLasts = "session"
)

// SandboxFilesystemAskRule is an entry of [SandboxFilesystemConfig.Ask]:
// paths that stay closed to sandboxed commands until you allow them on a
// prompt. A rule with one path and nothing else is sent as that path
// alone. Port of TypeScript SDK v0.3.354.
type SandboxFilesystemAskRule struct {
	// Path is one path or several, written as in
	// [SandboxFilesystemDenyRule.Path]. It must not be empty.
	Path []string `json:"path"`
	// Access, when SandboxAccessWrite, holds writes only. Empty holds reads
	// and writes. Claude Code takes no other value here.
	Access SandboxAccess `json:"access,omitempty"`
	// Reason is why, for the prompt. It is not shown from a project's
	// settings.
	Reason string `json:"reason,omitempty"`
	// YesLasts, when SandboxFilesystemYesLastsSession, makes a yes never
	// saved, and covering this session.
	YesLasts SandboxFilesystemYesLasts `json:"yesLasts,omitempty"`
}

// MarshalJSON sends a rule with one path and nothing else as that path
// alone.
func (r SandboxFilesystemAskRule) MarshalJSON() ([]byte, error) {
	if len(r.Path) == 1 && r.Access == "" && r.Reason == "" && r.YesLasts == "" {
		return json.Marshal(r.Path[0])
	}
	type plain SandboxFilesystemAskRule
	return json.Marshal(plain(r))
}

// UnmarshalJSON accepts a path alone or a rule object whose path is one
// path or several.
func (r *SandboxFilesystemAskRule) UnmarshalJSON(data []byte) error {
	var aux struct {
		Path     sandboxPatterns           `json:"path"`
		Access   SandboxAccess             `json:"access"`
		Reason   string                    `json:"reason"`
		YesLasts SandboxFilesystemYesLasts `json:"yesLasts"`
	}
	if err := unmarshalSandboxRule(data, &aux.Path, &aux); err != nil {
		return err
	}
	*r = SandboxFilesystemAskRule{Path: aux.Path, Access: aux.Access, Reason: aux.Reason, YesLasts: aux.YesLasts}
	return nil
}
