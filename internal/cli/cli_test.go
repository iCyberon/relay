package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCLIEndToEnd(t *testing.T) {
	storeDir := t.TempDir()

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(args, strings.NewReader(""), &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	code, out, errOut := run("join", "--store", storeDir, "--room", "demo", "--name", "claude", "--harness", "claude-code", "--model", "opus", "--role", "backend")
	if code != ExitOK {
		t.Fatalf("join claude failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, "as=claude") || !strings.Contains(out, "[claude/opus]") {
		t.Fatalf("unexpected join output (expected alias normalization to claude): %s", out)
	}

	code, out, errOut = run("join", "--store", storeDir, "--room", "demo", "--name", "codex", "--harness", "codex", "--model", "gpt-5")
	if code != ExitOK {
		t.Fatalf("join codex failed (%d): %s %s", code, out, errOut)
	}

	code, out, _ = run("who", "--store", storeDir, "--room", "demo")
	if code != ExitOK || !strings.Contains(out, "claude") || !strings.Contains(out, "codex") {
		t.Fatalf("unexpected who output (%d): %s", code, out)
	}

	code, out, errOut = run("send", "claude", "ready", "for", "review", "--store", storeDir, "--room", "demo", "--from", "codex", "--kind", "handoff", "--no-reply")
	if code != ExitOK {
		t.Fatalf("send failed (%d): %s %s", code, out, errOut)
	}

	code, out, _ = run("inbox", "--store", storeDir, "--room", "demo", "--as", "claude", "--peek", "--exit-if-unread")
	if code != ExitUnread || !strings.Contains(out, "ready for review") {
		t.Fatalf("expected exit %d with message, got %d: %s", ExitUnread, code, out)
	}

	done := make(chan struct {
		code int
		out  string
	}, 1)
	go func() {
		c, o, _ := run("wait", "--store", storeDir, "--room", "demo", "--as", "codex", "--after", "3", "--timeout", "2s")
		done <- struct {
			code int
			out  string
		}{c, o}
	}()
	time.Sleep(40 * time.Millisecond)
	_, _, _ = run("send", "codex", "looks good", "--store", storeDir, "--room", "demo", "--from", "claude", "--kind", "answer")

	res := <-done
	if res.code != ExitOK || !strings.Contains(res.out, "looks good") {
		t.Fatalf("unexpected wait result (%d): %s", res.code, res.out)
	}

	code, _, _ = run("wait", "--store", storeDir, "--room", "demo", "--as", "codex", "--after", "10", "--timeout", "50ms")
	if code != ExitTimeout {
		t.Fatalf("expected timeout exit %d, got %d", ExitTimeout, code)
	}

	code, out, _ = run("log", "--store", storeDir, "--room", "demo", "--last", "10")
	if code != ExitOK || !strings.Contains(out, "looks good") {
		t.Fatalf("unexpected log (%d): %s", code, out)
	}
	code, out, _ = run("rooms", "--store", storeDir)
	if code != ExitOK || !strings.Contains(out, "room-demo") {
		t.Fatalf("unexpected rooms (%d): %s", code, out)
	}

	code, out, errOut = run("install-skill", "--dry-run")
	if code != ExitOK || !strings.Contains(out, "SKILL.md") {
		t.Fatalf("install-skill dry-run failed (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("install-skill", "--target", "cursor,opencode", "--dry-run")
	if code != ExitOK || !strings.Contains(out, "cursor") || !strings.Contains(out, "opencode") {
		t.Fatalf("install-skill subset dry-run failed (%d): %s %s", code, out, errOut)
	}

	code, out, errOut = run("harnesses", "--json")
	if code != ExitOK || !strings.Contains(out, `"pi"`) || !strings.Contains(out, `"grok"`) || !strings.Contains(out, `"meta"`) || !strings.Contains(out, `"vibe"`) {
		t.Fatalf("harnesses json failed (%d): %s %s", code, out, errOut)
	}

	code, out, errOut = run("skills", "status", "--json")
	if code != ExitOK || !strings.Contains(out, `"current_version"`) {
		t.Fatalf("skills status failed (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("skills", "install", "--target", "pi,grok,meta", "--dry-run")
	if code != ExitOK || !strings.Contains(out, "pi") || !strings.Contains(out, "grok") || !strings.Contains(out, "meta") {
		t.Fatalf("skills install subset dry-run failed (%d): %s %s", code, out, errOut)
	}
	code, _, errOut = run("skills", "update", "--dry-run")
	if code != ExitOK {
		t.Fatalf("skills update dry-run failed (%d): %s", code, errOut)
	}
	code, out, errOut = run("ping", "codex", "--store", storeDir, "--room", "demo", "--from", "claude")
	if code != ExitOK || !strings.Contains(out, "ping seq=") {
		t.Fatalf("ping failed (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("pong", "--store", storeDir, "--room", "demo", "--as", "codex", "--note", "running build")
	if code != ExitOK || !strings.Contains(out, "running build") {
		t.Fatalf("pong failed (%d): %s %s", code, out, errOut)
	}

	code, out, errOut = run("claim", "internal/auth/", "--store", storeDir, "--room", "demo", "--as", "claude", "--note", "jwt")
	if code != ExitOK || !strings.Contains(out, "claimed") {
		t.Fatalf("claim failed (%d): %s %s", code, out, errOut)
	}
	code, _, _ = run("claim", "internal/auth/jwt.go", "--store", storeDir, "--room", "demo", "--as", "codex")
	if code != ExitUnread {
		t.Fatalf("expected conflict exit %d, got %d", ExitUnread, code)
	}
	code, out, _ = run("claims", "--store", storeDir, "--room", "demo")
	if code != ExitOK || !strings.Contains(out, "internal/auth/") {
		t.Fatalf("claims failed (%d): %s", code, out)
	}
	code, out, _ = run("release", "--store", storeDir, "--room", "demo", "--as", "claude", "--all")
	if code != ExitOK || !strings.Contains(out, "released") {
		t.Fatalf("release failed (%d): %s", code, out)
	}

	code, out, errOut = run("pin", "set", "branch", "feat/v030", "--store", storeDir, "--room", "demo", "--from", "claude")
	if code != ExitOK || !strings.Contains(out, "feat/v030") {
		t.Fatalf("pin set failed (%d): %s %s", code, out, errOut)
	}
	code, out, _ = run("pin", "list", "--store", storeDir, "--room", "demo")
	if code != ExitOK || !strings.Contains(out, "branch") {
		t.Fatalf("pin list failed (%d): %s", code, out)
	}
	code, out, _ = run("export", "--store", storeDir, "--room", "demo", "--format", "md")
	if code != ExitOK || !strings.Contains(out, "# Relay Transcript:") || !strings.Contains(out, "feat/v030") {
		t.Fatalf("export md failed (%d): %s", code, out)
	}
	code, out, _ = run("pin", "rm", "branch", "--store", storeDir, "--room", "demo")
	if code != ExitOK {
		t.Fatalf("pin rm failed (%d): %s", code, out)
	}

	code, out, errOut = run("clean", "--store", storeDir, "--auto-clean", "on")
	if code != ExitOK || !strings.Contains(out, "auto-clean=true") {
		t.Fatalf("clean auto-clean failed (%d): %s %s", code, out, errOut)
	}
	code, _, errOut = run("clean", "--store", storeDir, "--dry-run", "--older-than", "7d")
	if code != ExitOK {
		t.Fatalf("clean dry-run failed (%d): %s", code, errOut)
	}
	code, out, errOut = run("doctor", "--store", storeDir, "--json")
	if code != ExitOK || !strings.Contains(out, `"store_writable": true`) {
		t.Fatalf("doctor failed (%d): %s %s", code, out, errOut)
	}

	code, out, errOut = run("version", "--json")
	if code != ExitOK || !strings.Contains(out, `"version"`) || !strings.Contains(out, `"repo"`) {
		t.Fatalf("version json failed (%d): %s %s", code, out, errOut)
	}
}

func TestRexEnvAndJoinBlock(t *testing.T) {
	storeDir := t.TempDir()
	t.Setenv("TERM_PROGRAM", "rex")
	t.Setenv("REX_BLOCK", "block:test-123456")

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(args, strings.NewReader(""), &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	code, out, errOut := run("join", "--store", storeDir, "--room", "rex-room", "--name", "claude", "--harness", "claude", "--json")
	if code != ExitOK || !strings.Contains(out, `"rex_block": "block:test-123456"`) {
		t.Fatalf("join should capture REX_BLOCK (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("who", "--store", storeDir, "--room", "rex-room", "--json")
	if code != ExitOK || !strings.Contains(out, `"rex_block": "block:test-123456"`) {
		t.Fatalf("who should report rex_block (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("rex", "status", "--json")
	if code != ExitOK || !strings.Contains(out, `"in_rex": true`) || !strings.Contains(out, `"block_id": "block:test-123456"`) {
		t.Fatalf("rex status failed (%d): %s %s", code, out, errOut)
	}
}

func TestMinamoConfigStatusAndAutoPublish(t *testing.T) {
	t.Setenv("RELAY_MINAMO_NO_KEYCHAIN", "1")
	t.Setenv("MINAMO_KEY", "mn_live_test_key")

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/events" {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"event":{"id":"evt_1","streamId":"s_1"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	storeDir := t.TempDir()
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(args, strings.NewReader(""), &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	code, out, errOut := run("minamo", "config", "--store", storeDir, "--enable", "--mode", "high-signal", "--api-url", srv.URL, "--json")
	if code != ExitOK || !strings.Contains(out, `"enabled": true`) || strings.Contains(out, "mn_live_test_key") {
		t.Fatalf("minamo config failed (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("minamo", "status", "--store", storeDir, "--json")
	if code != ExitOK || !strings.Contains(out, `"key_source": "env"`) || strings.Contains(out, "mn_live_test_key") {
		t.Fatalf("minamo status failed (%d): %s %s", code, out, errOut)
	}
	code, _, errOut = run("send", "@all", "fyi note", "--store", storeDir, "--room", "mtest", "--from", "claude", "--kind", "msg")
	if code != ExitOK || hits.Load() != 0 {
		t.Fatalf("normal msg should not auto-publish in high-signal: code=%d hits=%d err=%s", code, hits.Load(), errOut)
	}
	code, _, errOut = run("send", "codex", "ready for review", "--store", storeDir, "--room", "mtest", "--from", "claude", "--kind", "handoff")
	if code != ExitOK || hits.Load() != 1 {
		t.Fatalf("handoff should auto-publish once: code=%d hits=%d err=%s", code, hits.Load(), errOut)
	}
}

func TestMemoryBridgeCLIAndRoomEvent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	storeDir := t.TempDir()
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(args, strings.NewReader(""), &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	code, out, errOut := run("mem", "init", "--store", storeDir, "--room", "memroom", "--mode", "relay-md", "--write", "relay-md")
	if code != ExitOK || !strings.Contains(out, "mode=relay-md") {
		t.Fatalf("mem init failed (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("mem", "save", "--store", storeDir, "--room", "memroom", "--as", "claude", "--title", "Token TTL", "--body", "Use 5m cache TTL.", "--paths", "internal/auth/**")
	if code != ExitOK || !strings.Contains(out, "token-ttl") {
		t.Fatalf("mem save failed (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("log", "--store", storeDir, "--room", "memroom", "--last", "5")
	if code != ExitOK || !strings.Contains(out, "memory.updated") {
		t.Fatalf("expected memory.updated in log (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("claim", "internal/auth/jwt.go", "--store", storeDir, "--room", "memroom", "--as", "codex")
	if code != ExitOK || !strings.Contains(out, "Token TTL") {
		t.Fatalf("expected claim to surface memory note (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("mem", "supersede", "token-ttl", "--store", storeDir, "--room", "memroom", "--title", "Token TTL v2", "--body", "Use 2m cache TTL.")
	if code != ExitOK || !strings.Contains(out, "token-ttl-v2") {
		t.Fatalf("mem supersede failed (%d): %s %s", code, out, errOut)
	}
	code, out, errOut = run("mem", "recall", "--store", storeDir, "--room", "memroom", "--path", "internal/auth/jwt.go")
	if code != ExitOK || !strings.Contains(out, "Token TTL v2") || strings.Contains(out, "Token TTL —") {
		t.Fatalf("expected only active token-ttl-v2 (%d): %s %s", code, out, errOut)
	}
	code, _, errOut = run("mem", "lint", "--store", storeDir, "--room", "memroom")
	if code != ExitOK {
		t.Fatalf("mem lint failed (%d): %s", code, errOut)
	}
}

func TestDesktopCLICommands(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := Run(args, strings.NewReader(""), &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	code, out, errOut := run("desktop", "status", "--dir", dir, "--json")
	if code != ExitOK || !strings.Contains(out, `"installed": false`) {
		t.Fatalf("desktop status failed (%d): %s %s", code, out, errOut)
	}

	code, out, errOut = run("desktop", "install", "--dir", dir, "--dry-run", "--json")
	if code != ExitOK || !strings.Contains(out, `"dry_run": true`) {
		t.Fatalf("desktop install dry-run failed (%d): %s %s", code, out, errOut)
	}

	code, out, errOut = run("app", "status", "--dir", dir, "--json")
	if code != ExitOK || !strings.Contains(out, `"installed": false`) {
		t.Fatalf("app status alias failed (%d): %s %s", code, out, errOut)
	}

	code, out, errOut = run("install-app", "--dir", dir, "--dry-run", "--json")
	if code != ExitOK || !strings.Contains(out, `"action": "dry-run"`) {
		t.Fatalf("install-app alias dry-run failed (%d): %s %s", code, out, errOut)
	}
}
