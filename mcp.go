package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
)

// McpServerConfig is the interface for MCP server configurations.
type McpServerConfig interface {
	mcpServerConfigMarker()
}

// McpStdioServerConfig configures an MCP server using stdio transport.
type McpStdioServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	// AlwaysLoad, when true, requires this server to connect before the first query is executed. By default servers connect in the background.
	AlwaysLoad bool `json:"alwaysLoad,omitempty"`
	// RequestTimeoutMs overrides the default request timeout for this server, in milliseconds. Port of TypeScript SDK v0.3.198.
	RequestTimeoutMs int `json:"requestTimeoutMs,omitempty"`
}

func (McpStdioServerConfig) mcpServerConfigMarker() {}

// MarshalJSON implements custom JSON marshaling for McpStdioServerConfig.
func (c McpStdioServerConfig) MarshalJSON() ([]byte, error) {
	type alias McpStdioServerConfig
	return json.Marshal(struct {
		Type string `json:"type,omitempty"`
		alias
	}{
		Type:  "stdio",
		alias: alias(c),
	})
}

// McpSSEServerConfig configures an MCP server using SSE transport.
type McpSSEServerConfig struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	// PermissionPolicy sets per-tool permission decisions for this server.
	// Keys are tool names; values are "allow", "ask", or "deny".
	PermissionPolicy map[string]string `json:"permissionPolicy,omitempty"`
	// AlwaysLoad, when true, requires this server to connect before the first query is executed. By default servers connect in the background.
	AlwaysLoad bool `json:"alwaysLoad,omitempty"`
	// RequestTimeoutMs overrides the default request timeout for this server, in milliseconds. Port of TypeScript SDK v0.3.198.
	RequestTimeoutMs int `json:"requestTimeoutMs,omitempty"`
}

func (McpSSEServerConfig) mcpServerConfigMarker() {}

// MarshalJSON implements custom JSON marshaling for McpSSEServerConfig.
func (c McpSSEServerConfig) MarshalJSON() ([]byte, error) {
	type alias McpSSEServerConfig
	return json.Marshal(struct {
		Type string `json:"type"`
		alias
	}{
		Type:  "sse",
		alias: alias(c),
	})
}

// McpHTTPServerConfig configures an MCP server using HTTP transport.
type McpHTTPServerConfig struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	// PermissionPolicy sets per-tool permission decisions for this server.
	// Keys are tool names; values are "allow", "ask", or "deny".
	PermissionPolicy map[string]string `json:"permissionPolicy,omitempty"`
	// AlwaysLoad, when true, requires this server to connect before the first query is executed. By default servers connect in the background.
	AlwaysLoad bool `json:"alwaysLoad,omitempty"`
	// RequestTimeoutMs overrides the default request timeout for this server, in milliseconds. Port of TypeScript SDK v0.3.198.
	RequestTimeoutMs int `json:"requestTimeoutMs,omitempty"`
}

func (McpHTTPServerConfig) mcpServerConfigMarker() {}

// MarshalJSON implements custom JSON marshaling for McpHTTPServerConfig.
func (c McpHTTPServerConfig) MarshalJSON() ([]byte, error) {
	type alias McpHTTPServerConfig
	return json.Marshal(struct {
		Type string `json:"type"`
		alias
	}{
		Type:  "http",
		alias: alias(c),
	})
}

// McpToolPermissionPolicy is the permission decision a host declares for one
// tool of an SDK MCP server.
type McpToolPermissionPolicy string

const (
	// McpToolPolicyAlwaysAsk makes the CLI ask the host (CanUseTool) before
	// each call, even where an allow rule covers the tool.
	McpToolPolicyAlwaysAsk McpToolPermissionPolicy = "always_ask"
	// McpToolPolicyAlwaysDeny denies every call to the tool.
	McpToolPolicyAlwaysDeny McpToolPermissionPolicy = "always_deny"
)

// McpServerToolPolicy is the permission policy for one tool of an SDK MCP
// server. Port of TypeScript SDK v0.3.301.
type McpServerToolPolicy struct {
	// Name is the tool name as the server lists it.
	Name string `json:"name"`
	// PermissionPolicy is the decision for this tool.
	PermissionPolicy McpToolPermissionPolicy `json:"permission_policy,omitempty"`
}

// McpSdkServerConfig configures an in-process SDK MCP server.
type McpSdkServerConfig struct {
	Name string
	// TimeoutMs overrides the MCP_TOOL_TIMEOUT environment variable for this
	// server's tool calls, in milliseconds. A hard wall-clock limit per call;
	// progress notifications do not extend it. Values below 1000 are ignored
	// (falls through to MCP_TOOL_TIMEOUT or the default). Applies when the
	// server is first registered; changing it for an already-registered
	// server has no effect until it is removed and re-added. Port of
	// TypeScript SDK v0.3.248.
	TimeoutMs int
	// Tools declares a per-tool permission policy for this server's tools,
	// sent on the initialize request and on mcp_set_servers. Only
	// [McpToolPolicyAlwaysAsk] and [McpToolPolicyAlwaysDeny] take effect on an
	// SDK server; grant allows with Options.AllowedTools or CanUseTool. Port
	// of TypeScript SDK v0.3.301.
	Tools []McpServerToolPolicy
	// ConnectorID is an opaque connector identifier for this server, sent on
	// the initialize request (sdkMcpServerConfigs), inline on mcp_set_servers
	// and in the serialized config. Empty is omitted. Applies when the server
	// is first registered; changing it for an already-registered server is
	// ignored until it is removed and re-added. Port of TypeScript SDK
	// v0.3.310.
	ConnectorID     string
	tools           []SdkMcpTool
	resources       []SdkMcpResource
	resourceHandler SdkMcpResourceHandler
	version         string
}

func (McpSdkServerConfig) mcpServerConfigMarker() {}

// MarshalJSON implements custom JSON marshaling for McpSdkServerConfig.
// Only serializes type, name, and timeout (not the in-process instance).
func (c McpSdkServerConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Type        string `json:"type"`
		Name        string `json:"name"`
		Timeout     int    `json:"timeout,omitempty"`
		ConnectorID string `json:"connectorId,omitempty"`
	}{
		Type:        "sdk",
		Name:        c.Name,
		Timeout:     c.TimeoutMs,
		ConnectorID: c.ConnectorID,
	})
}

// McpServerConnectionStatus represents the connection status of an MCP server.
type McpServerConnectionStatus string

const (
	McpServerConnectionStatusConnected  McpServerConnectionStatus = "connected"
	McpServerConnectionStatusFailed     McpServerConnectionStatus = "failed"
	McpServerConnectionStatusNeedsAuth  McpServerConnectionStatus = "needs-auth"
	McpServerConnectionStatusPending    McpServerConnectionStatus = "pending"
	McpServerConnectionStatusRequesting McpServerConnectionStatus = "requesting"
	McpServerConnectionStatusDisabled   McpServerConnectionStatus = "disabled"
)

// McpToolAnnotations contains tool annotations from MCP server status.
type McpToolAnnotations struct {
	ReadOnly    *bool `json:"readOnly,omitempty"`
	Destructive *bool `json:"destructive,omitempty"`
	OpenWorld   *bool `json:"openWorld,omitempty"`
}

// McpToolInfo describes a tool provided by an MCP server.
type McpToolInfo struct {
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Annotations *McpToolAnnotations `json:"annotations,omitempty"`
	// Meta carries a tool's MCP Apps "ui" metadata so a host can find its
	// ui:// resource: the "ui" key holds ResourceUri (a "ui://" string) and
	// Visibility (an array), and some servers still send the deprecated
	// flat "ui/resourceUri" variant instead. Gated behind CLI capability
	// mcp_tool_ui_meta_v1; nil/omitted on older CLIs or tools without UI
	// metadata. Port of TypeScript SDK v0.3.280.
	Meta map[string]any `json:"_meta,omitempty"`
}

// McpServerInfo contains server info from the MCP initialize handshake.
type McpServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// McpServerStatus contains status information for an MCP server connection.
type McpServerStatus struct {
	Name       string                    `json:"name"`
	Status     McpServerConnectionStatus `json:"status"`
	ServerInfo *McpServerInfo            `json:"serverInfo,omitempty"`
	Error      string                    `json:"error,omitempty"`
	Config     map[string]any            `json:"config,omitempty"`
	Scope      string                    `json:"scope,omitempty"`
	Tools      []McpToolInfo             `json:"tools,omitempty"`
	// Capabilities lists the SDK-driven channels this MCP server can activate.
	// Use Client.EnableChannel to activate one of the listed capabilities.
	Capabilities []string `json:"capabilities,omitempty"`
	// Source identifies how this server is hosted, e.g. "sdk" for an
	// in-process server created via [NewSdkMcpServer]. Empty when not
	// provided by the CLI. Port of TypeScript SDK v0.3.274.
	Source string `json:"source,omitempty"`
}

// ToolMcpServerRef identifies the MCP server a tool call belongs to,
// surfaced on [PreToolUseHookInput], [PostToolUseHookInput], and
// [ToolPermissionContext] so a host can key trust on Source == "sdk" (an
// in-process server the host itself defined via [NewSdkMcpServer]) versus an
// externally configured one. Port of TypeScript SDK v0.3.274.
type ToolMcpServerRef struct {
	Name   string `json:"name"`
	Source string `json:"source,omitempty"`
	// BuiltIn is set only on tool hook inputs: Claude Desktop or the VS Code
	// extension started this session and says that this server is its own.
	// Some of these servers run commands or control the computer, so check
	// Name and the tool name too before allowing a call. False means
	// unknown: cloud sessions, most nested ones, older versions and some of
	// the app's own servers leave it out. Port of TypeScript SDK v0.3.337.
	BuiltIn bool `json:"built_in,omitempty"`
}

// McpStatusResponse is the response from GetMcpStatus.
type McpStatusResponse struct {
	McpServers []McpServerStatus `json:"mcpServers"`
}

// McpReadResourceResponse is the response from Client.ReadMcpResource,
// mirroring the Model Context Protocol's standard ReadResourceResult shape.
//
// WARNING: This API is alpha/experimental and may change or be removed
// without notice. Port of TypeScript SDK v0.3.280 (readMcpResource, alpha).
type McpReadResourceResponse struct {
	Contents []McpResourceContent `json:"contents"`
}

// McpResourceContent is one item of McpReadResourceResponse.Contents: either
// text (Text set) or binary (Blob set, base64-encoded), per the MCP spec.
type McpResourceContent struct {
	URI      string         `json:"uri"`
	MimeType string         `json:"mimeType,omitempty"`
	Text     string         `json:"text,omitempty"`
	Blob     string         `json:"blob,omitempty"`
	Meta     map[string]any `json:"_meta,omitempty"`
}

// SdkMcpToolHandler is the handler function for an SDK MCP tool.
type SdkMcpToolHandler func(ctx context.Context, arguments map[string]any) (map[string]any, error)

// SdkMcpToolAnnotations contains tool annotations for SDK MCP tools.
type SdkMcpToolAnnotations struct {
	ReadOnly           *bool `json:"readOnly,omitempty"`
	Destructive        *bool `json:"destructive,omitempty"`
	OpenWorld          *bool `json:"openWorld,omitempty"`
	MaxResultSizeChars *int  `json:"maxResultSizeChars,omitempty"`
}

// SdkMcpTool defines an SDK MCP tool.
type SdkMcpTool struct {
	Name        string
	Description string
	InputSchema map[string]any
	Annotations *SdkMcpToolAnnotations
	Handler     SdkMcpToolHandler
}

// SdkMcpResource defines an SDK MCP resource.
type SdkMcpResource struct {
	URI         string
	Name        string
	Description string
	MimeType    string
}

// SdkMcpResourceHandler is the handler function for reading an SDK MCP resource.
type SdkMcpResourceHandler func(ctx context.Context, uri string) (string, string, error) // content, mimeType, error

// NewSdkMcpServer creates an in-process MCP server configuration.
func NewSdkMcpServer(name string, version string, tools []SdkMcpTool) *McpSdkServerConfig {
	if version == "" {
		version = "1.0.0"
	}
	return &McpSdkServerConfig{
		Name:    name,
		tools:   tools,
		version: version,
	}
}

// NewSdkMcpServerWithResources creates an in-process MCP server configuration with tools and resources.
func NewSdkMcpServerWithResources(name string, version string, tools []SdkMcpTool, resources []SdkMcpResource, resourceHandler SdkMcpResourceHandler) *McpSdkServerConfig {
	if version == "" {
		version = "1.0.0"
	}
	return &McpSdkServerConfig{
		Name:            name,
		tools:           tools,
		resources:       resources,
		resourceHandler: resourceHandler,
		version:         version,
	}
}

// sdkMcpRouter handles JSONRPC requests for SDK MCP servers.
type sdkMcpRouter struct {
	servers map[string]*McpSdkServerConfig
	mu      sync.RWMutex
}

func newSdkMcpRouter() *sdkMcpRouter {
	return &sdkMcpRouter{
		servers: make(map[string]*McpSdkServerConfig),
	}
}

func (r *sdkMcpRouter) addServer(name string, server *McpSdkServerConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.servers[name] = server
}

// buildManifests captures the initialize and tools/list handshake results
// for every currently registered SDK MCP server, keyed by server name, for
// use as the initialize control request's sdkMcpServerManifests field. This
// lets the CLI answer its own MCP client's initialize/tools-list from a
// one-shot cache instead of round-tripping through mcp_message for each
// in-process server before the first turn. Only servers registered before
// this call (i.e. before the initialize control request is sent) are
// captured; servers added later via mcp_set_servers still handshake over
// mcp_message as before.
func (r *sdkMcpRouter) buildManifests(ctx context.Context) map[string]any {
	r.mu.RLock()
	names := make([]string, 0, len(r.servers))
	for name := range r.servers {
		names = append(names, name)
	}
	r.mu.RUnlock()

	manifests := make(map[string]any, len(names))
	for _, name := range names {
		initResp := r.handleRequest(ctx, name, map[string]any{
			"jsonrpc": "2.0",
			"id":      "sdk-manifest-initialize",
			"method":  "initialize",
		})
		initResult, ok := initResp["result"].(map[string]any)
		if !ok {
			continue
		}
		entry := map[string]any{"initializeResult": initResult}

		listResp := r.handleRequest(ctx, name, map[string]any{
			"jsonrpc": "2.0",
			"id":      "sdk-manifest-tools-list",
			"method":  "tools/list",
		})
		if listResult, ok := listResp["result"].(map[string]any); ok {
			entry["toolsListResult"] = listResult
		}
		manifests[name] = entry
	}
	return manifests
}

// buildToolPolicies returns the sorted names of every registered SDK MCP
// server (initialize's sdkMcpServers) and, keyed by name, the tool policies of
// those that declare any (sdkMcpServerConfigs).
func (r *sdkMcpRouter) buildToolPolicies() ([]string, map[string]any) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.servers))
	configs := map[string]any{}
	for name, server := range r.servers {
		names = append(names, name)
		entry := map[string]any{}
		if len(server.Tools) > 0 {
			entry["tools"] = server.Tools
		}
		if server.ConnectorID != "" {
			entry["connectorId"] = server.ConnectorID
		}
		if len(entry) > 0 {
			configs[name] = entry
		}
	}
	sort.Strings(names)
	return names, configs
}

func (r *sdkMcpRouter) handleRequest(ctx context.Context, serverName string, message map[string]any) map[string]any {
	r.mu.RLock()
	server, ok := r.servers[serverName]
	r.mu.RUnlock()

	if !ok {
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      message["id"],
			"error": map[string]any{
				"code":    -32601,
				"message": fmt.Sprintf("Server '%s' not found", serverName),
			},
		}
	}

	method, _ := message["method"].(string)
	params, _ := message["params"].(map[string]any)

	switch method {
	case "initialize":
		capabilities := map[string]any{
			"tools": map[string]any{},
		}
		if len(server.resources) > 0 {
			capabilities["resources"] = map[string]any{}
		}
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      message["id"],
			"result": map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    capabilities,
				"serverInfo": map[string]any{
					"name":    server.Name,
					"version": server.version,
				},
			},
		}

	case "tools/list":
		toolsList := make([]map[string]any, len(server.tools))
		for i, tool := range server.tools {
			toolData := map[string]any{
				"name":        tool.Name,
				"description": tool.Description,
				"inputSchema": tool.InputSchema,
			}
			if tool.Annotations != nil {
				annotations := map[string]any{}
				if tool.Annotations.ReadOnly != nil {
					annotations["readOnly"] = *tool.Annotations.ReadOnly
				}
				if tool.Annotations.Destructive != nil {
					annotations["destructive"] = *tool.Annotations.Destructive
				}
				if tool.Annotations.OpenWorld != nil {
					annotations["openWorld"] = *tool.Annotations.OpenWorld
				}
				if len(annotations) > 0 {
					toolData["annotations"] = annotations
				}
				if tool.Annotations.MaxResultSizeChars != nil {
					toolData["_meta"] = map[string]any{
						"anthropic/maxResultSizeChars": *tool.Annotations.MaxResultSizeChars,
					}
				}
			}
			toolsList[i] = toolData
		}
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      message["id"],
			"result": map[string]any{
				"tools": toolsList,
			},
		}

	case "tools/call":
		toolName, _ := params["name"].(string)
		arguments, _ := params["arguments"].(map[string]any)

		var matchedTool *SdkMcpTool
		for i := range server.tools {
			if server.tools[i].Name == toolName {
				matchedTool = &server.tools[i]
				break
			}
		}

		if matchedTool == nil {
			return map[string]any{
				"jsonrpc": "2.0",
				"id":      message["id"],
				"error": map[string]any{
					"code":    -32601,
					"message": fmt.Sprintf("Tool '%s' not found", toolName),
				},
			}
		}

		result, err := matchedTool.Handler(ctx, arguments)
		if err != nil {
			return map[string]any{
				"jsonrpc": "2.0",
				"id":      message["id"],
				"result": map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": err.Error()},
					},
					"isError": true,
				},
			}
		}
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      message["id"],
			"result":  result,
		}

	case "resources/list":
		resourcesList := make([]map[string]any, len(server.resources))
		for i, res := range server.resources {
			resData := map[string]any{
				"uri":  res.URI,
				"name": res.Name,
			}
			if res.Description != "" {
				resData["description"] = res.Description
			}
			if res.MimeType != "" {
				resData["mimeType"] = res.MimeType
			}
			resourcesList[i] = resData
		}
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      message["id"],
			"result": map[string]any{
				"resources": resourcesList,
			},
		}

	case "resources/read":
		uri, _ := params["uri"].(string)
		if server.resourceHandler == nil {
			return map[string]any{
				"jsonrpc": "2.0",
				"id":      message["id"],
				"error": map[string]any{
					"code":    -32601,
					"message": "No resource handler configured",
				},
			}
		}
		content, mimeType, err := server.resourceHandler(ctx, uri)
		if err != nil {
			return map[string]any{
				"jsonrpc": "2.0",
				"id":      message["id"],
				"error": map[string]any{
					"code":    -32603,
					"message": err.Error(),
				},
			}
		}
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      message["id"],
			"result": map[string]any{
				"contents": []map[string]any{
					{
						"uri":      uri,
						"mimeType": mimeType,
						"text":     content,
					},
				},
			},
		}

	case "notifications/initialized":
		return map[string]any{
			"jsonrpc": "2.0",
			"result":  map[string]any{},
		}

	default:
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      message["id"],
			"error": map[string]any{
				"code":    -32601,
				"message": fmt.Sprintf("Method '%s' not found", method),
			},
		}
	}
}
