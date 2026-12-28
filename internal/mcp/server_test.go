package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/icyberon/relay/internal/store"
)

func TestMCPServeRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	st := store.New(t.TempDir())

	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"relay_join","arguments":{"room":"mcp-demo","name":"claude","harness":"claude","model":"opus"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"relay_join","arguments":{"room":"mcp-demo","name":"codex","harness":"codex","model":"gpt-5"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"relay_send","arguments":{"room":"mcp-demo","from":"claude","to":"codex","kind":"handoff","body":"schema ready"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"relay_inbox","arguments":{"room":"mcp-demo","as":"codex"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"relay_who","arguments":{"room":"mcp-demo"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"relay_log","arguments":{"room":"mcp-demo","last":10}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"relay_wait","arguments":{"room":"mcp-demo","as":"codex","timeout":"40ms"}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"relay_ping","arguments":{"room":"mcp-demo","from":"claude","to":"codex"}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"relay_pong","arguments":{"room":"mcp-demo","as":"codex","note":"still working"}}}`,
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"relay_claim","arguments":{"room":"mcp-demo","as":"claude","path":"internal/auth/"}}}`,
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"relay_claims","arguments":{"room":"mcp-demo"}}}`,
		`{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"relay_release","arguments":{"room":"mcp-demo","as":"claude","all":true}}}`,
		`{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"relay_pin_set","arguments":{"room":"mcp-demo","from":"claude","key":"port","value":"8080"}}}`,
		`{"jsonrpc":"2.0","id":16,"method":"tools/call","params":{"name":"relay_pins","arguments":{"room":"mcp-demo"}}}`,
		`{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"relay_mem_init","arguments":{"room":"mcp-demo","mode":"relay-md","write_target":"relay-md"}}}`,
		`{"jsonrpc":"2.0","id":18,"method":"tools/call","params":{"name":"relay_mem_save","arguments":{"room":"mcp-demo","as":"claude","title":"API port","body":"Server runs on 8080"}}}`,
		`{"jsonrpc":"2.0","id":19,"method":"tools/call","params":{"name":"relay_mem_recall","arguments":{"room":"mcp-demo","query":"8080"}}}`,
	}

	input := strings.Join(requests, "\n") + "\n"
	var out bytes.Buffer
	if err := Serve(context.Background(), st, strings.NewReader(input), &out); err != nil {
		t.Fatalf("Serve error: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 19 {
		t.Fatalf("expected 19 JSON-RPC responses, got %d:\n%s", len(lines), out.String())
	}

	var initResp struct {
		ID     int `json:"id"`
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatalf("parse init resp: %v", err)
	}
	if initResp.Result.ServerInfo.Name != "relay" {
		t.Fatalf("unexpected serverInfo: %+v", initResp.Result)
	}

	var listResp struct {
		Result struct {
			Tools []toolDefinition `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("parse list resp: %v", err)
	}
	if len(listResp.Result.Tools) != 23 {
		t.Fatalf("expected 23 tools, got %d", len(listResp.Result.Tools))
	}

	if !strings.Contains(lines[5], "schema ready") {
		t.Fatalf("expected inbox response to contain 'schema ready', got: %s", lines[5])
	}
	if !strings.Contains(lines[8], "timeout") || !strings.Contains(lines[8], `"isError":false`) {
		t.Fatalf("expected clean timeout response, got: %s", lines[8])
	}
	if !strings.Contains(lines[9], "peer.ping") || !strings.Contains(lines[10], "still working") {
		t.Fatalf("expected ping/pong responses, got:\n%s\n%s", lines[9], lines[10])
	}
	if !strings.Contains(lines[12], "internal/auth/") || !strings.Contains(lines[15], "8080") {
		t.Fatalf("expected claims/pins responses, got:\n%s\n%s", lines[12], lines[15])
	}
	if !strings.Contains(lines[18], "API port") {
		t.Fatalf("expected memory recall response, got: %s", lines[18])
	}
}
