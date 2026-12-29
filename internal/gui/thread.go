//go:build !nogui

package gui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/icyberon/relay/internal/store"
)

const (
	eventWindow = 600
	groupWithin = 6 * time.Minute
	// longBody is where a message folds; the median real one is under 600.
	longBody   = 600
	foldedBody = 420
)

type option struct{ value, label string }

func optionLabel(opts []option, value string) string {
	for _, o := range opts {
		if o.value == value {
			return o.label
		}
	}
	return value
}

func (a *relayApp) rememberHarness(roomID, peer, name string) {
	if peer != "" && name != "" && name != "agent" {
		a.harnessSeen[roomID+"/"+peer] = name
	}
}

func (a *relayApp) learnHarnesses(roomID string, evs []store.Event) {
	if a.harnessScanned[roomID] {
		evs = evs[max(0, len(evs)-20):]
	}
	a.harnessScanned[roomID] = true
	for _, e := range evs {
		name := e.FromHarness
		if e.Type == store.EventTypePeerJoined && (name == "" || name == "agent") {
			name = e.Meta["harness"]
		}
		a.rememberHarness(roomID, e.From, name)
	}
}

func (a *relayApp) harnessIn(roomID, peer, name string) string {
	if peer == "human" {
		return "human"
	}
	if name == "" || name == "agent" {
		if seen := a.harnessSeen[roomID+"/"+peer]; seen != "" {
			return seen
		}
	}
	return name
}

func (a *relayApp) harnessOf(peer, name string) string {
	return a.harnessIn(a.activeRoom.ID, peer, name)
}

type rowKind uint8

const (
	rowMessage rowKind = iota
	rowNotice
	rowDay
)

// threadRow is one row of the thread: a message, a run of small room events
// told in one line, or a day.
type threadRow struct {
	kind    rowKind
	ev      store.Event
	notices []store.Event
	// joined messages carry on from the one above, so they drop its header.
	joined bool
}

func buildThread(evs []store.Event) []threadRow {
	rows := make([]threadRow, 0, len(evs))
	var day string
	for _, e := range evs {
		if d := e.Timestamp.Local().Format("2006-01-02"); d != day {
			if day != "" {
				rows = append(rows, threadRow{kind: rowDay, ev: e})
			}
			day = d
		}
		last := len(rows) - 1
		if e.Type != store.EventTypeMsg {
			if last >= 0 && rows[last].kind == rowNotice {
				rows[last].notices = append(rows[last].notices, e)
			} else {
				rows = append(rows, threadRow{kind: rowNotice, ev: e, notices: []store.Event{e}})
			}
			continue
		}
		row := threadRow{ev: e}
		if last >= 0 && rows[last].kind == rowMessage {
			p := rows[last].ev
			row.joined = p.From == e.From && p.To == e.To && p.Kind == e.Kind && e.ReplyTo == 0 &&
				e.Timestamp.Sub(p.Timestamp) < groupWithin
		}
		rows = append(rows, row)
	}
	return rows
}

func (r threadRow) key() any {
	switch r.kind {
	case rowDay:
		return "day-" + strconv.FormatInt(r.ev.Seq, 10)
	case rowNotice:
		return "notice-" + strconv.FormatInt(r.ev.Seq, 10)
	}
	return r.ev.Seq
}

func agentsOnly(peers []store.Peer) []store.Peer {
	out := make([]store.Peer, 0, len(peers))
	for _, p := range peers {
		if p.ID != "human" {
			out = append(out, p)
		}
	}
	return out
}

func lastWord(r store.RoomSummary) time.Time {
	if r.LastEvent != nil {
		return r.LastEvent.Timestamp
	}
	return r.LastActivity
}

func latestFirst(rooms []store.RoomSummary) {
	slices.SortStableFunc(rooms, func(x, y store.RoomSummary) int { return lastWord(y).Compare(lastWord(x)) })
}

func noticeText(e store.Event) string {
	switch e.Type {
	case store.EventTypePeerJoined:
		return e.From + " joined"
	case store.EventTypePeerLeft:
		return e.From + " left"
	case store.EventTypePeerPing:
		return "Checked on " + firstOf(e.To, e.From)
	case store.EventTypePeerPong:
		return e.From + " is still here"
	}
	text := firstOf(e.Body, e.Type)
	switch e.Type {
	case store.EventTypeClaim:
		text, _, _ = strings.Cut(text, " — ")
	case store.EventTypePin:
		text, _, _ = strings.Cut(text, " = ")
	}
	if e.From != "" && !strings.HasPrefix(text, e.From) {
		text = e.From + " " + text
	}
	return cleanPreview(text, 110)
}

func firstOf(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// noticeSummary tells a run of room events in one line: repeats are counted,
// liveness checks only show when nothing else happened.
func noticeSummary(evs []store.Event) string {
	var parts []string
	seen := make(map[string]int)
	checks := 0
	for _, e := range evs {
		if e.Type == store.EventTypePeerPing || e.Type == store.EventTypePeerPong {
			checks++
			continue
		}
		t := noticeText(e)
		if seen[t] == 0 {
			parts = append(parts, t)
		}
		seen[t]++
	}
	if len(parts) == 0 {
		if checks == 1 {
			return noticeText(evs[0])
		}
		return fmt.Sprintf("%d liveness checks", checks)
	}
	if len(parts) > 3 {
		return fmt.Sprintf("%s, and %d more", strings.Join(parts[:2], ", "), len(parts)-2)
	}
	return strings.Join(parts, ", ")
}

// foldMarkdown cuts a long body at a line end, closing a code block it cuts.
func foldMarkdown(s string) (string, bool) {
	r := []rune(s)
	if len(r) <= longBody {
		return s, false
	}
	cut := string(r[:foldedBody])
	if i := strings.LastIndex(cut, "\n"); i > len(cut)/2 {
		cut = cut[:i]
	} else if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i] + "…"
	}
	if strings.Count(cut, "```")%2 == 1 {
		cut += "\n```"
	}
	return cut, true
}

const seqLink = "relay:"

// resolveSeqLink makes #12 in a message a link to that message.
func resolveSeqLink(in parser.Inline) (string, bool) {
	if in.Kind != parser.Reference {
		return "", false
	}
	n := strings.TrimPrefix(in.Text, "#")
	if _, err := strconv.ParseInt(n, 10, 64); err != nil {
		return "", false
	}
	return seqLink + n, true
}

func (a *relayApp) openLink(url string) {
	if n, ok := strings.CutPrefix(url, seqLink); ok {
		if seq, err := strconv.ParseInt(n, 10, 64); err == nil {
			a.jump(seq)
		}
		return
	}
	a.pendingURL = url
}

// jump scrolls the thread to a message and tints it for a moment.
func (a *relayApp) jump(seq int64) {
	if _, ok := a.findEvent(seq); !ok {
		a.setStatus(fmt.Sprintf("#%d is not in the loaded history", seq), true)
		return
	}
	a.selectedPeer, a.searchQuery, a.kindFilter = "", "", ""
	a.tab = tabRoom
	a.jumpTo = seq
}
