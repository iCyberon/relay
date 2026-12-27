package rex

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFormatOSC7501(t *testing.T) {
	got := FormatOSC7501(StatusReport{
		State:    StateBlocked,
		Kind:     KindQuestion,
		App:      "relay",
		Progress: 42,
		Msg:      "claude\nasked\x07\x1b? need input",
	})
	if !strings.HasPrefix(got, "\x1b]7501;") || !strings.HasSuffix(got, "\x1b\\") {
		t.Fatalf("unexpected envelope: %q", got)
	}
	body := strings.TrimSuffix(strings.TrimPrefix(got, "\x1b]7501;"), "\x1b\\")
	kv := map[string]string{}
	for _, p := range strings.Split(body, ":") {
		k, v, ok := strings.Cut(p, "=")
		if !ok {
			t.Fatalf("bad pair %q in %q", p, body)
		}
		kv[k] = v
	}
	if kv["state"] != StateBlocked || kv["kind"] != KindQuestion || kv["progress"] != "42" || kv["app"] != "relay" {
		t.Fatalf("unexpected pairs: %+v", kv)
	}
	msgBytes, err := base64.StdEncoding.DecodeString(kv["msg"])
	if err != nil {
		t.Fatalf("invalid base64 msg: %v", err)
	}
	if string(msgBytes) != "claude asked? need input" {
		t.Fatalf("unexpected decoded msg: %q", string(msgBytes))
	}

	idle := FormatOSC7501(StatusReport{State: StateIdle, Kind: KindPermission, Progress: 90})
	if strings.Contains(idle, "kind=") || strings.Contains(idle, "progress=") {
		t.Fatalf("idle must not carry kind or progress: %q", idle)
	}

	workingNoPct := FormatOSC7501(StatusReport{State: StateWorking, Progress: -1})
	if strings.Contains(workingNoPct, "progress=") {
		t.Fatalf("negative progress should be omitted: %q", workingNoPct)
	}

	if clr := ClearOSC7501(""); clr != "\x1b]7501;state=clear\x1b\\" {
		t.Fatalf("unexpected clear seq: %q", clr)
	}
	if clr := ClearOSC7501("room/sub"); clr != "\x1b]7501;state=clear:id=room/sub\x1b\\" {
		t.Fatalf("unexpected scoped clear seq: %q", clr)
	}
	if bad := FormatOSC7501(StatusReport{State: "bogus"}); bad != "" {
		t.Fatalf("expected empty for unknown state, got %q", bad)
	}
}

func TestFormatOSC7577(t *testing.T) {
	ts := time.Unix(1795543200, 0)
	token := "dummy-token-replace-me"

	clr := ClearOSC7577(74877, ts, token)
	wantBody := "pid=74877:time=1795543200:clear=1"
	sum := sha256.Sum256([]byte(wantBody + ":" + token))
	want := "\x1b]7577;" + wantBody + ":mac=" + hex.EncodeToString(sum[:]) + "\x1b\\"
	if clr != want {
		t.Fatalf("clear mismatch:\n got: %q\nwant: %q", clr, want)
	}

	if got := FormatOSC7577([]string{"relay", "watch"}, "/tmp/repo", 123, ts, ""); got != "" {
		t.Fatalf("expected empty without token, got %q", got)
	}
	if got := FormatOSC7577([]string{"./relay"}, "/tmp/repo", 123, ts, token); got != "" {
		t.Fatalf("expected relative argv[0] to be rejected, got %q", got)
	}

	seq := FormatOSC7577([]string{"relay", "watch", "--room", "demo"}, "relative/cwd", 42, ts, token)
	if !strings.HasPrefix(seq, "\x1b]7577;") || !strings.HasSuffix(seq, "\x1b\\") {
		t.Fatalf("unexpected envelope: %q", seq)
	}
	body := strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b]7577;"), "\x1b\\")
	if strings.Contains(body, ":cwd=") {
		t.Fatalf("relative cwd should be omitted: %q", body)
	}
	if idx := strings.LastIndex(body, ":mac="); idx < 0 || len(body[idx+5:]) != 64 {
		t.Fatalf("mac must be last 64-hex key: %q", body)
	}
	seqAbs := FormatOSC7577([]string{"relay", "watch"}, "/Users/dev/app", 42, ts, token)
	if !strings.Contains(seqAbs, ":cwd="+base64.StdEncoding.EncodeToString([]byte("/Users/dev/app"))+":mac=") {
		t.Fatalf("expected encoded absolute cwd before mac: %q", seqAbs)
	}
}

func TestRexCLIWrappers(t *testing.T) {
	orig := runRex
	t.Cleanup(func() { runRex = orig })

	var lastArgs []string
	runRex = func(ctx context.Context, args ...string) ([]byte, error) {
		lastArgs = append([]string(nil), args...)
		switch args[0] {
		case "whoami":
			return []byte(`{"session_id":"session:1","window_id":"window:1","block_id":"block:abc","rex_version":"0.1.0-preview.25","session_count":3}`), nil
		case "split":
			return []byte(`{"block_ids":["block:new"],"window_id":"window:1"}`), nil
		case "window":
			return []byte(`{"block_ids":["block:tab"],"window_id":"window:2"}`), nil
		case "focus":
			return nil, nil
		case "capture":
			return []byte("l1\nl2\nl3\nl4\n"), nil
		default:
			return nil, nil
		}
	}

	info, err := Whoami(context.Background())
	if err != nil || info.BlockID != "block:abc" || info.SessionCount != 3 {
		t.Fatalf("unexpected whoami: %+v err=%v", info, err)
	}

	res, err := Open(context.Background(), OpenOptions{
		Split:       "right",
		Ratio:       35,
		TargetBlock: "block:src",
		Cwd:         "/tmp/repo",
		Label:       "Relay",
		Argv:        []string{"relay", "watch"},
	})
	if err != nil || res.BlockID != "block:new" {
		t.Fatalf("unexpected split res: %+v err=%v", res, err)
	}
	wantSplit := []string{"split", "-b", "block:src", "--split=right", "--ratio", "35", "--label", "Relay", "-c", "/tmp/repo", "--focus=false", "--json", "--", "relay", "watch"}
	if !reflect.DeepEqual(lastArgs, wantSplit) {
		t.Fatalf("split args mismatch:\n got: %v\nwant: %v", lastArgs, wantSplit)
	}

	resTab, err := Open(context.Background(), OpenOptions{
		Split: "tab",
		Cwd:   "/tmp/repo",
		Label: "Relay",
		Focus: true,
		Argv:  []string{"relay", "watch"},
	})
	if err != nil || resTab.BlockID != "block:tab" || resTab.WindowID != "window:2" {
		t.Fatalf("unexpected tab res: %+v err=%v", resTab, err)
	}
	wantTab := []string{"window", "new", "Relay", "-c", "/tmp/repo", "--json", "--", "relay", "watch"}
	if !reflect.DeepEqual(lastArgs, wantTab) {
		t.Fatalf("tab args mismatch:\n got: %v\nwant: %v", lastArgs, wantTab)
	}

	if err := FocusBlock(context.Background(), "block:abc"); err != nil {
		t.Fatalf("focus failed: %v", err)
	}
	if !reflect.DeepEqual(lastArgs, []string{"focus", "block:abc"}) {
		t.Fatalf("focus args mismatch: %v", lastArgs)
	}

	capOut, err := CaptureBlock(context.Background(), "block:abc", 2)
	if err != nil || capOut != "l3\nl4" {
		t.Fatalf("unexpected capture: %q err=%v", capOut, err)
	}
}
