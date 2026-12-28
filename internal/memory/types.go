package memory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/store"
)

var (
	ErrRevConflict = errors.New("memory note revision conflict")
	ErrExists      = errors.New("memory note already exists (use --force to overwrite or --append)")
	ErrReadOnly    = errors.New("memory source is read-only")
	ErrNotFound    = errors.New("memory note not found")
)

const (
	StatusActive     = "active"
	StatusSuperseded = "superseded"

	ModeBridge   = "bridge"
	ModeRelayMD  = "relay-md"
	ModeDisabled = "disabled"

	WriteRelayMD = "relay-md"
	WriteFolder  = "folder"
	WriteCommand = "command"
	WriteNone    = "none"
)

type Note struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Body         string    `json:"body"`
	Summary      string    `json:"summary,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	Paths        []string  `json:"paths,omitempty"`
	Tags         []string  `json:"tags,omitempty"`
	Status       string    `json:"status,omitempty"`
	SupersededBy string    `json:"superseded_by,omitempty"`
	Source       string    `json:"source"`
	FilePath     string    `json:"file_path,omitempty"`
	Author       string    `json:"author,omitempty"`
	Rev          int       `json:"rev,omitempty"`
	UpdatedAt    time.Time `json:"updated_at,omitempty"`
}

type SaveRequest struct {
	ID          string
	Title       string
	Body        string
	Summary     string
	Scope       string
	Paths       []string
	Tags        []string
	Author      string
	ExpectedRev int
	Force       bool
	Append      bool
}

type RecallQuery struct {
	Query             string
	Path              string
	Tags              []string
	IncludeSuperseded bool
	Limit             int
}

type SourceInfo struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Path      string `json:"path,omitempty"`
	ReadOnly  bool   `json:"read_only"`
	Detected  bool   `json:"detected"`
	NoteCount int    `json:"note_count"`
	Error     string `json:"error,omitempty"`
}

type LintIssue struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Source   string `json:"source"`
	NoteID   string `json:"note_id,omitempty"`
	Message  string `json:"message"`
}

type Adapter interface {
	Info() SourceInfo
	List(ctx context.Context) ([]Note, error)
	Get(ctx context.Context, id string) (Note, error)
	Save(ctx context.Context, req SaveRequest) (Note, error)
	Supersede(ctx context.Context, oldID string, req SaveRequest) (Note, Note, error)
}

func NormalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeRelayMD, "md":
		return ModeRelayMD
	case ModeDisabled, "off", "none":
		return ModeDisabled
	default:
		return ModeBridge
	}
}

func NormalizeWriteTarget(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case WriteFolder:
		return WriteFolder
	case WriteCommand, "cmd":
		return WriteCommand
	case WriteNone, "off", "readonly":
		return WriteNone
	default:
		return WriteRelayMD
	}
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 64 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func projectSlug(room store.RoomMeta) string {
	if room.ID != "" {
		return slugify(strings.TrimPrefix(room.ID, "room-"))
	}
	if room.Name != "" {
		return slugify(room.Name)
	}
	if room.Dir != "" {
		return slugify(filepath.Base(room.Dir))
	}
	return "default"
}

func parseMarkdownNote(raw, filePath, source string) Note {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	note := Note{
		Source:   source,
		FilePath: filePath,
		Status:   StatusActive,
		Scope:    "project",
	}
	body := raw
	if strings.HasPrefix(raw, "---\n") {
		if end := strings.Index(raw[4:], "\n---"); end >= 0 {
			fm := raw[4 : 4+end]
			rest := raw[4+end+4:]
			rest = strings.TrimPrefix(rest, "\n")
			body = strings.TrimSpace(rest)
			parseFrontmatter(fm, &note)
		}
	}
	note.Body = strings.TrimSpace(body)
	if note.ID == "" && filePath != "" {
		base := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
		note.ID = slugify(base)
	}
	if note.Title == "" {
		for _, line := range strings.Split(note.Body, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "#") {
				note.Title = strings.TrimSpace(strings.TrimLeft(t, "#"))
				break
			}
		}
	}
	if note.Title == "" && filePath != "" {
		note.Title = strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	}
	if note.Summary == "" {
		for _, line := range strings.Split(note.Body, "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "```") {
				continue
			}
			note.Summary = clip(t, 120)
			break
		}
	}
	if note.Status == "" {
		note.Status = StatusActive
	}
	return note
}

func parseFrontmatter(fm string, note *Note) {
	lines := strings.Split(fm, "\n")
	activeListKey := ""
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.HasPrefix(trim, "- ") && activeListKey != "" {
			val := unquote(strings.TrimSpace(strings.TrimPrefix(trim, "- ")))
			appendListField(note, activeListKey, val)
			continue
		}
		k, v, ok := strings.Cut(trim, ":")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		activeListKey = ""
		if val == "" && (key == "paths" || key == "globs" || key == "tags") {
			activeListKey = key
			continue
		}
		switch key {
		case "id":
			note.ID = unquote(val)
		case "title":
			note.Title = unquote(val)
		case "summary", "description":
			if note.Summary == "" || key == "summary" {
				note.Summary = unquote(val)
			}
		case "scope":
			note.Scope = unquote(val)
		case "status":
			note.Status = strings.ToLower(unquote(val))
		case "superseded_by":
			note.SupersededBy = unquote(val)
		case "author", "source":
			if key == "author" {
				note.Author = unquote(val)
			}
		case "rev":
			if n, err := strconv.Atoi(unquote(val)); err == nil {
				note.Rev = n
			}
		case "updated", "updated_at":
			s := unquote(val)
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				note.UpdatedAt = t
			} else if t, err := time.Parse("2006-01-02", s); err == nil {
				note.UpdatedAt = t
			}
		case "paths", "globs":
			note.Paths = append(note.Paths, parseInlineList(val)...)
		case "tags":
			note.Tags = append(note.Tags, parseInlineList(val)...)
		}
	}
}

func appendListField(note *Note, key, val string) {
	if val == "" {
		return
	}
	switch key {
	case "paths", "globs":
		note.Paths = append(note.Paths, val)
	case "tags":
		note.Tags = append(note.Tags, val)
	}
}

func parseInlineList(raw string) []string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := unquote(strings.TrimSpace(p)); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

func formatMarkdownNote(n Note) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: %s\n", n.ID)
	fmt.Fprintf(&b, "title: %s\n", quoteYAML(n.Title))
	if n.Summary != "" {
		fmt.Fprintf(&b, "summary: %s\n", quoteYAML(n.Summary))
	}
	if n.Scope == "" {
		n.Scope = "project"
	}
	fmt.Fprintf(&b, "scope: %s\n", n.Scope)
	if len(n.Paths) > 0 {
		fmt.Fprintf(&b, "paths: [%s]\n", strings.Join(n.Paths, ", "))
	}
	if len(n.Tags) > 0 {
		fmt.Fprintf(&b, "tags: [%s]\n", strings.Join(n.Tags, ", "))
	}
	if n.Status == "" {
		n.Status = StatusActive
	}
	fmt.Fprintf(&b, "status: %s\n", n.Status)
	if n.SupersededBy != "" {
		fmt.Fprintf(&b, "superseded_by: %s\n", n.SupersededBy)
	}
	if n.Source != "" {
		fmt.Fprintf(&b, "source: %s\n", n.Source)
	}
	if n.Author != "" {
		fmt.Fprintf(&b, "author: %s\n", n.Author)
	}
	if n.Rev <= 0 {
		n.Rev = 1
	}
	fmt.Fprintf(&b, "rev: %d\n", n.Rev)
	ts := n.UpdatedAt
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	fmt.Fprintf(&b, "updated: %s\n", ts.UTC().Format(time.RFC3339))
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(n.Body))
	b.WriteByte('\n')
	return b.String()
}

func quoteYAML(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if strings.ContainsAny(s, ":#[]{}\"'") {
		return strconv.Quote(s)
	}
	return s
}

func matchPathGlob(pattern, target string) bool {
	p := filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(pattern), "./"))
	t := filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(target), "./"))
	if p == "" || t == "" {
		return false
	}
	if p == t {
		return true
	}
	if strings.HasSuffix(p, "/") && strings.HasPrefix(t, p) {
		return true
	}
	if !strings.ContainsAny(p, "*?[") {
		return strings.HasPrefix(t, p+"/") || filepath.Base(t) == p
	}
	reStr := globToRegex(p)
	re, err := regexp.Compile("^" + reStr + "$")
	if err != nil {
		return false
	}
	return re.MatchString(t)
}

func globToRegex(glob string) string {
	var b strings.Builder
	for i := 0; i < len(glob); i++ {
		switch glob[i] {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				if i+2 < len(glob) && glob[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(glob[i])))
		}
	}
	return b.String()
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mem-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func clip(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	if maxLen <= 1 {
		return string(r[:maxLen])
	}
	return string(r[:maxLen-1]) + "…"
}

func uniqueClean(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range list {
		v := strings.TrimSpace(item)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
