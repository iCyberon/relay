package rex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	StateIdle    = "idle"
	StateWorking = "working"
	StateDone    = "done"
	StateBlocked = "blocked"
	StateError   = "error"
	StateClear   = "clear"

	KindPermission = "permission"
	KindQuestion   = "question"
	KindAuth       = "auth"

	defaultTimeout = 3 * time.Second
)

type Env struct {
	InRex       bool   `json:"in_rex"`
	TermProgram string `json:"term_program,omitempty"`
	TermVersion string `json:"term_version,omitempty"`
	BlockID     string `json:"block_id,omitempty"`
	Server      string `json:"server,omitempty"`
	ResumeReady bool   `json:"resume_ready"`
	BinaryPath  string `json:"binary_path,omitempty"`
}

func Detect() Env {
	tp := strings.TrimSpace(os.Getenv("TERM_PROGRAM"))
	block := strings.TrimSpace(os.Getenv("REX_BLOCK"))
	bin, _ := exec.LookPath("rex")
	return Env{
		InRex:       strings.EqualFold(tp, "rex") || block != "",
		TermProgram: tp,
		TermVersion: strings.TrimSpace(os.Getenv("TERM_PROGRAM_VERSION")),
		BlockID:     block,
		Server:      strings.TrimSpace(os.Getenv("REX_SERVER")),
		ResumeReady: os.Getenv("OSC7577_TOKEN") != "",
		BinaryPath:  bin,
	}
}

func InRex() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("TERM_PROGRAM")), "rex") ||
		strings.TrimSpace(os.Getenv("REX_BLOCK")) != ""
}

type StatusReport struct {
	State    string
	ID       string
	Kind     string
	App      string
	Title    string
	Msg      string
	Progress int
}

func FormatOSC7501(r StatusReport) string {
	state := strings.TrimSpace(strings.ToLower(r.State))
	if state == "" {
		state = StateIdle
	}
	switch state {
	case StateIdle, StateWorking, StateDone, StateBlocked, StateError, StateClear:
	default:
		return ""
	}

	parts := []string{"state=" + state}
	id := sanitizeID(r.ID)
	if id != "" {
		parts = append(parts, "id="+id)
	}
	if state != StateClear {
		if state == StateBlocked {
			switch strings.TrimSpace(strings.ToLower(r.Kind)) {
			case KindPermission, KindQuestion, KindAuth:
				parts = append(parts, "kind="+strings.TrimSpace(strings.ToLower(r.Kind)))
			}
		}
		if (state == StateWorking || state == StateBlocked) && r.Progress >= 0 && r.Progress <= 100 {
			parts = append(parts, "progress="+strconv.Itoa(r.Progress))
		}
		app := sanitizeToken(r.App, 32)
		if app == "" && id == "" {
			app = "relay"
		}
		if app != "" {
			parts = append(parts, "app="+app)
		}
		if title := encodeSingleLineB64(r.Title, 192); title != "" {
			parts = append(parts, "title="+title)
		}
		if msg := encodeSingleLineB64(r.Msg, 512); msg != "" {
			parts = append(parts, "msg="+msg)
		}
	}
	return "\x1b]7501;" + strings.Join(parts, ":") + "\x1b\\"
}

func ClearOSC7501(id string) string {
	return FormatOSC7501(StatusReport{State: StateClear, ID: id, Progress: -1})
}

func FormatOSC7577(argv []string, cwd string, pid int, now time.Time, token string) string {
	if token == "" || pid <= 0 || len(argv) == 0 {
		return ""
	}
	first := cleanControlChars(argv[0])
	if first == "" || strings.HasPrefix(first, "-") {
		return ""
	}
	if strings.ContainsRune(first, '/') && !filepath.IsAbs(first) {
		return ""
	}

	encodedArgs := make([]string, 0, len(argv))
	for i, arg := range argv {
		clean := cleanControlChars(arg)
		if i == 0 && clean == "" {
			return ""
		}
		encodedArgs = append(encodedArgs, base64.StdEncoding.EncodeToString([]byte(clean)))
	}

	body := fmt.Sprintf("pid=%d:time=%d:argv=%s", pid, now.Unix(), strings.Join(encodedArgs, ","))
	if cleanCwd := cleanControlChars(cwd); cleanCwd != "" && filepath.IsAbs(cleanCwd) {
		body += ":cwd=" + base64.StdEncoding.EncodeToString([]byte(cleanCwd))
	}
	return signOSC7577(body, token)
}

func ClearOSC7577(pid int, now time.Time, token string) string {
	if token == "" || pid <= 0 {
		return ""
	}
	body := fmt.Sprintf("pid=%d:time=%d:clear=1", pid, now.Unix())
	return signOSC7577(body, token)
}

// spec uses plain SHA-256(body + ":" + token), not HMAC
func signOSC7577(body, token string) string {
	sum := sha256.Sum256([]byte(body + ":" + token))
	return "\x1b]7577;" + body + ":mac=" + hex.EncodeToString(sum[:]) + "\x1b\\"
}

func cleanControlChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if r <= 0x1F || r == 0x7F || (r >= 0x80 && r <= 0x9F) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func encodeSingleLineB64(s string, maxBytes int) string {
	clean := cleanControlChars(s)
	if clean == "" {
		return ""
	}
	if maxBytes > 0 && len(clean) > maxBytes {
		clean = truncateUTF8Bytes(clean, maxBytes)
	}
	return base64.StdEncoding.EncodeToString([]byte(clean))
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimSpace(s[:n])
}

func sanitizeToken(s string, maxLen int) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '+' || r == '-' {
			b.WriteRune(r)
			if maxLen > 0 && b.Len() >= maxLen {
				break
			}
		}
	}
	return b.String()
}

func sanitizeID(s string) string {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "/")
	var kept []string
	total := 0
	for _, p := range parts {
		seg := sanitizeToken(p, 32)
		if seg == "" {
			continue
		}
		addLen := len(seg)
		if len(kept) > 0 {
			addLen++
		}
		if total+addLen > 128 || len(kept) >= 8 {
			break
		}
		kept = append(kept, seg)
		total += addLen
	}
	return strings.Join(kept, "/")
}

func ShortBlockID(blockID string) string {
	s := strings.TrimSpace(blockID)
	s = strings.TrimPrefix(s, "block:")
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

var runRex = defaultRunRex

func defaultRunRex(ctx context.Context, args ...string) ([]byte, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	bin, err := exec.LookPath("rex")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("rex %s: %s", strings.Join(args, " "), msg)
		}
		return nil, fmt.Errorf("rex %s: %w", strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

type WhoamiInfo struct {
	SessionID    string `json:"session_id"`
	WindowID     string `json:"window_id"`
	BlockID      string `json:"block_id"`
	RexVersion   string `json:"rex_version"`
	Endpoint     string `json:"endpoint"`
	Account      string `json:"account"`
	SessionCount int    `json:"session_count"`
}

func Whoami(ctx context.Context) (WhoamiInfo, error) {
	out, err := runRex(ctx, "whoami", "--json")
	if err != nil {
		return WhoamiInfo{}, err
	}
	var info WhoamiInfo
	if err := json.Unmarshal(out, &info); err != nil {
		return WhoamiInfo{}, fmt.Errorf("parse rex whoami: %w", err)
	}
	return info, nil
}

func FocusBlock(ctx context.Context, blockID string) error {
	blockID = strings.TrimSpace(blockID)
	if blockID == "" {
		return errors.New("rex block id is required")
	}
	_, err := runRex(ctx, "focus", blockID)
	return err
}

type OpenOptions struct {
	Split       string
	Ratio       int
	TargetBlock string
	Cwd         string
	Label       string
	Focus       bool
	Argv        []string
}

type OpenResult struct {
	BlockID  string `json:"block_id"`
	WindowID string `json:"window_id,omitempty"`
}

func Open(ctx context.Context, opts OpenOptions) (OpenResult, error) {
	if len(opts.Argv) == 0 {
		return OpenResult{}, errors.New("command argv is required")
	}
	split := strings.ToLower(strings.TrimSpace(opts.Split))
	if split == "" {
		split = "right"
	}
	label := strings.TrimSpace(opts.Label)
	if label == "" {
		label = "Relay"
	}

	var args []string
	if split == "tab" {
		args = append(args, "window", "new", label)
		if cwd := strings.TrimSpace(opts.Cwd); cwd != "" {
			args = append(args, "-c", cwd)
		}
		if !opts.Focus {
			args = append(args, "--focus=false")
		}
		args = append(args, "--json", "--")
		args = append(args, opts.Argv...)
	} else {
		switch split {
		case "right", "left", "above", "below":
		default:
			return OpenResult{}, fmt.Errorf("invalid split direction %q (want right|left|above|below|tab)", split)
		}
		ratio := opts.Ratio
		if ratio <= 0 || ratio >= 100 {
			ratio = 35
		}
		args = append(args, "split")
		target := strings.TrimSpace(opts.TargetBlock)
		if target == "" {
			target = strings.TrimSpace(os.Getenv("REX_BLOCK"))
		}
		if target != "" {
			args = append(args, "-b", target)
		}
		args = append(args, "--split="+split, "--ratio", strconv.Itoa(ratio), "--label", label)
		if cwd := strings.TrimSpace(opts.Cwd); cwd != "" {
			args = append(args, "-c", cwd)
		}
		if !opts.Focus {
			args = append(args, "--focus=false")
		}
		args = append(args, "--json", "--")
		args = append(args, opts.Argv...)
	}

	out, err := runRex(ctx, args...)
	if err != nil {
		return OpenResult{}, err
	}
	var parsed struct {
		BlockIDs []string `json:"block_ids"`
		WindowID string   `json:"window_id"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return OpenResult{}, fmt.Errorf("parse rex open output: %w", err)
	}
	res := OpenResult{WindowID: parsed.WindowID}
	if len(parsed.BlockIDs) > 0 {
		res.BlockID = parsed.BlockIDs[0]
	}
	return res, nil
}

func CaptureBlock(ctx context.Context, blockID string, maxLines int) (string, error) {
	blockID = strings.TrimSpace(blockID)
	if blockID == "" {
		return "", errors.New("rex block id is required")
	}
	out, err := runRex(ctx, "capture", "-b", blockID, "--trim", "--unwrap")
	if err != nil {
		return "", err
	}
	text := strings.TrimRight(string(out), "\n")
	if maxLines > 0 && text != "" {
		lines := strings.Split(text, "\n")
		if len(lines) > maxLines {
			lines = lines[len(lines)-maxLines:]
		}
		text = strings.Join(lines, "\n")
	}
	return text, nil
}
