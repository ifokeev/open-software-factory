package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/doctor"
	"github.com/ifokeev/open-software-factory/internal/harness"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/ifokeev/open-software-factory/internal/status"
)

const protocolVersion = "2024-11-05"

// Options configures the read-only / dry-run `osf mcp` stdio JSON-RPC server.
type Options struct {
	FactoryDir string
	Version    string
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Serve runs a newline-delimited JSON-RPC 2.0 MCP server over in/out until EOF or ctx cancellation.
func Serve(ctx context.Context, in io.Reader, out io.Writer, opts Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Version == "" {
		opts.Version = "dev"
	}
	if opts.FactoryDir == "" {
		opts.FactoryDir = "."
	}

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			if writeErr := writeResponse(out, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: fmt.Sprintf("parse error: %v", err)},
			}); writeErr != nil {
				return writeErr
			}
			continue
		}

		// JSON-RPC notifications omit ID and expect no response.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}

		resp := handleRequest(ctx, req, opts)
		if err := writeResponse(out, resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func writeResponse(out io.Writer, resp rpcResponse) error {
	raw, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n", raw)
	return err
}

func handleRequest(ctx context.Context, req rpcRequest, opts Options) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "osf", "version": opts.Version},
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolCatalog()},
		}
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: fmt.Sprintf("invalid params: %v", err)},
			}
		}
		result, callErr := dispatchTool(ctx, p.Name, p.Arguments, opts)
		if callErr != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": callErr.Error()}},
				},
			}
		}
		raw, _ := json.MarshalIndent(result, "", "  ")
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(raw)}},
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		}
	}
}

func toolCatalog() []toolDefinition {
	strProp := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	intProp := func(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
	boolProp := func(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }

	return []toolDefinition{
		{
			Name:        "osf_validate",
			Description: "Validate an osfs/0.1 factory repository against JSON Schemas and cross-file invariants.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"factoryDir": strProp("Factory repository path (defaults to server working dir)")},
			},
		},
		{
			Name:        "osf_doctor",
			Description: "Run read-only, value-free preflight checks across secrets, secret providers, ingress manifest, and runtimes.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"factoryDir":   strProp("Factory repository path"),
					"scope":        strProp("Diagnostic scope: all | secrets | providers | ingress | runtimes"),
					"manifestPath": strProp("Optional compiled manifest.json path to verify against"),
				},
			},
		},
		{
			Name:        "osf_status",
			Description: "Return factory automations, upcoming UTC cron schedule, and optional recent GitHub Actions runs.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"factoryDir":  strProp("Factory repository path"),
					"controlRepo": strProp("Control repository (owner/name)"),
					"window":      strProp("Cron lookahead duration (default 24h)"),
					"noGitHub":    boolProp("Skip GitHub Actions API call"),
					"limit":       intProp("Maximum recent runs to fetch"),
				},
			},
		},
		{
			Name:        "osf_harnesses",
			Description: "List all built-in coding agent harness adapters, default binaries, aliases, and auth modes.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "osf_compile_manifest",
			Description: "Compile zero-knowledge Cloudflare ingress routing and UTC cron manifest from an osfs/0.1 factory repo.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"factoryDir": strProp("Factory repository path")},
			},
		},
		{
			Name:        "osf_resolve_dispatch",
			Description: "Dry-run dispatch resolution against factory.yaml, actor allowlists, runtime project lists, and automation triggers.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"automation", "repo", "actorId"},
				"properties": map[string]any{
					"factoryDir":    strProp("Factory repository path"),
					"automation":    strProp("Automation ID (automations/<id>.md)"),
					"repo":          strProp("Target repo owner/name"),
					"actorId":       intProp("Numeric GitHub user ID"),
					"triggerType":   strProp("manual | webhook | cron (default manual)"),
					"webhookSource": strProp("Trigger filename stem when triggerType=webhook"),
					"event":         strProp("Webhook event name"),
					"label":         strProp("Optional GitHub label"),
					"externalId":    strProp("Optional bounded external reference ID"),
					"itemNumber":    intProp("Optional issue/PR number"),
					"runtime":       strProp("Optional runtime override"),
				},
			},
		},
	}
}

func dispatchTool(ctx context.Context, name string, args map[string]any, opts Options) (any, error) {
	dir := stringArg(args, "factoryDir")
	if dir == "" {
		dir = opts.FactoryDir
	}

	switch name {
	case "osf_validate":
		tree, err := spec.ValidateDir(dir)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"valid":           true,
			"schemaVersion":   tree.Factory.SchemaVersion,
			"factoryName":     tree.Factory.Name,
			"secretProviders": len(tree.Factory.SecretProviders),
			"triggers":        len(tree.Triggers),
			"projects":        len(tree.Factory.Projects),
			"runtimes":        len(tree.Runtimes),
			"automations":     len(tree.Automations),
			"skills":          len(tree.Skills),
		}, nil

	case "osf_doctor":
		scope, err := doctor.ParseScope(stringArg(args, "scope"))
		if err != nil {
			return nil, err
		}
		return doctor.Run(ctx, doctor.Options{
			FactoryDir:   dir,
			Scope:        scope,
			ManifestPath: stringArg(args, "manifestPath"),
		})

	case "osf_status":
		tree, err := spec.ValidateDir(dir)
		if err != nil {
			return nil, err
		}
		window := 24 * time.Hour
		if wStr := stringArg(args, "window"); wStr != "" {
			parsed, err := time.ParseDuration(wStr)
			if err != nil {
				return nil, fmt.Errorf("invalid window %q: %w", wStr, err)
			}
			window = parsed
		}
		limit := intArg(args, "limit")
		if limit <= 0 {
			limit = 15
		}
		noGH, hasNoGH := boolArg(args, "noGitHub")
		if !hasNoGH {
			noGH = true
		}
		return status.Collect(ctx, tree, status.Options{
			ControlRepo: stringArg(args, "controlRepo"),
			Window:      window,
			Limit:       limit,
			NoGitHub:    noGH,
		})

	case "osf_harnesses":
		return harness.Catalog(), nil

	case "osf_compile_manifest":
		tree, err := spec.ValidateDir(dir)
		if err != nil {
			return nil, err
		}
		return spec.CompileManifest(tree)

	case "osf_resolve_dispatch":
		tree, err := spec.ValidateDir(dir)
		if err != nil {
			return nil, err
		}
		trigType := stringArg(args, "triggerType")
		if trigType == "" {
			trigType = "manual"
		}
		return spec.ResolveDispatch(tree, spec.DispatchRequest{
			AutomationID:    stringArg(args, "automation"),
			Repo:            stringArg(args, "repo"),
			TriggerType:     trigType,
			WebhookSource:   stringArg(args, "webhookSource"),
			Event:           stringArg(args, "event"),
			Label:           stringArg(args, "label"),
			ExternalID:      stringArg(args, "externalId"),
			ActorID:         int64(intArg(args, "actorId")),
			ItemNumber:      intArg(args, "itemNumber"),
			RuntimeOverride: stringArg(args, "runtime"),
		})

	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func stringArg(args map[string]any, k string) string {
	v, _ := args[k].(string)
	return strings.TrimSpace(v)
}

func intArg(args map[string]any, k string) int {
	switch n := args[k].(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}

func boolArg(args map[string]any, k string) (bool, bool) {
	v, ok := args[k].(bool)
	return v, ok
}
