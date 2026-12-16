package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ifokeev/open-software-factory/internal/scaffold"
)

func TestMCPStdioLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "factory")
	if _, err := scaffold.InitWithOptions(context.Background(), dir, scaffold.InitOptions{
		SkipDetect: true,
		Actor:      &scaffold.Actor{ID: 2017148, Login: "ifokeev"},
	}); err != nil {
		t.Fatalf("scaffold init: %v", err)
	}

	reqLines := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"osf_validate","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"osf_harnesses","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"osf_doctor","arguments":{"scope":"secrets"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"osf_resolve_dispatch","arguments":{"automation":"fix-issue","repo":"myorg/my-app","actorId":2017148}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"unknown_tool","arguments":{}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := Serve(context.Background(), strings.NewReader(reqLines), &out, Options{
		FactoryDir: dir,
		Version:    "test-v1",
	}); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	// 7 requests with IDs (notification has no response).
	if len(lines) != 7 {
		t.Fatalf("expected 7 JSON-RPC responses, got %d:\n%s", len(lines), out.String())
	}

	var initResp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatalf("decode init response: %v", err)
	}
	if initResp.Result.ProtocolVersion != protocolVersion || initResp.Result.ServerInfo.Version != "test-v1" {
		t.Fatalf("unexpected initialize result: %+v", initResp)
	}

	var listResp struct {
		Result struct {
			Tools []toolDefinition `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(listResp.Result.Tools) != 6 {
		t.Fatalf("expected 6 MCP tools, got %d", len(listResp.Result.Tools))
	}

	for _, idx := range []int{2, 3, 4, 5} {
		var toolResp struct {
			Result struct {
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(lines[idx]), &toolResp); err != nil {
			t.Fatalf("decode tool response %d: %v", idx, err)
		}
		if toolResp.Result.IsError {
			t.Fatalf("expected tool call %d to succeed, got: %s", idx, lines[idx])
		}
	}

	var errResp struct {
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[6]), &errResp); err != nil || !errResp.Result.IsError {
		t.Fatalf("expected unknown_tool to return isError=true, got: %s", lines[6])
	}
}
