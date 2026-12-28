package minamo

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/store"
)

func NormalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "all":
		return "all"
	case "manual", "off", "none":
		return "manual"
	default:
		return "high-signal"
	}
}

func ShouldAutoPublish(ev store.Event, mode string) bool {
	switch NormalizeMode(mode) {
	case "manual":
		return false
	case "all":
		return ev.Type == store.EventTypeMsg || ev.Type == store.EventTypePin
	default:
		switch ev.Type {
		case store.EventTypeMsg:
			return ev.To == "human" ||
				ev.Kind == store.KindQuestion ||
				ev.Kind == store.KindHandoff ||
				ev.Kind == store.KindDone
		case store.EventTypePeerPing:
			return true
		case store.EventTypePin:
			return ev.Meta["action"] != "delete"
		default:
			return false
		}
	}
}

func EventID(roomID string, seq int64) string {
	return fmt.Sprintf("relay:%s:%d", roomID, seq)
}

type BoardStep struct {
	Label  string `json:"label"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

func BuildBoardSteps(peers []store.Peer, claims []store.Claim, latest store.Event) []BoardStep {
	var steps []BoardStep
	for _, p := range peers {
		if len(steps) >= 40 {
			break
		}
		state := "now"
		switch p.Status {
		case store.StatusPinged:
			state = "fail"
		case store.StatusWaiting, store.StatusIdle:
			state = "todo"
		}
		label := p.ID
		if p.Harness != "" {
			label = fmt.Sprintf("%s (%s)", p.ID, p.Harness)
		}
		detail := p.Role
		if detail == "" {
			detail = p.Status
		}
		steps = append(steps, BoardStep{
			Label:  clipRunes(label, 60),
			State:  state,
			Detail: clipRunes(detail, 80),
		})
	}
	if len(steps) == 0 {
		state := "done"
		detail := ""
		if latest.Body != "" {
			detail = strings.ReplaceAll(latest.Body, "\n", " ")
		}
		if latest.Kind == store.KindQuestion || latest.To == "human" {
			state = "fail"
		}
		steps = append(steps, BoardStep{
			Label:  "Room idle",
			State:  state,
			Detail: clipRunes(detail, 80),
		})
	}
	for _, cl := range claims {
		if len(steps) >= 40 {
			break
		}
		detail := "claimed by " + cl.Owner
		if cl.Note != "" {
			detail += " · " + cl.Note
		}
		steps = append(steps, BoardStep{
			Label:  clipRunes("Lock: "+cl.Path, 60),
			State:  "now",
			Detail: clipRunes(detail, 80),
		})
	}
	return steps
}

func BuildRichEvent(room store.RoomMeta, ev store.Event, peers []store.Peer, claims []store.Claim, pins []store.Pin, rs RoomState) EventPayload {
	ts := ev.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	agent := ev.From
	if ev.FromHarness != "" && ev.FromHarness != ev.From {
		agent = fmt.Sprintf("%s [%s]", ev.From, ev.FromHarness)
	}

	status := "active"
	attention := 0
	if ev.Type == store.EventTypePeerPing || ev.To == "human" || ev.Kind == store.KindQuestion {
		status = "blocked"
		attention = 1
	} else if ev.Kind == store.KindDone {
		status = "done"
	} else if ev.Kind == store.KindHandoff {
		status = "handoff"
	} else if ev.Type == store.EventTypePin {
		status = "active"
	}

	title := buildEventTitle(room, ev)
	desc := buildEventDescription(ev, pins)

	data := map[string]any{
		"timestamp":   ts.UTC().Format(time.RFC3339),
		"title":       title,
		"description": desc,
		"status":      status,
		"project":     room.Name,
		"taskId":      room.ID,
		"agent":       agent,
		"attention":   attention,
		"relaySeq":    ev.Seq,
	}
	if ev.Kind != "" {
		data["relayKind"] = ev.Kind
	}
	if ev.FromHarness != "" {
		data["relayHarness"] = ev.FromHarness
	}
	if rs.BoardKey != "" && rs.BoardState == "live" {
		data["board"] = rs.BoardKey
		data["steps"] = BuildBoardSteps(peers, claims, ev)
	}

	payload := EventPayload{
		StreamID: rs.StreamID,
		ID:       EventID(room.ID, ev.Seq),
		Data:     data,
	}

	if ev.Type == store.EventTypeMsg && (ev.To == "human" || ev.Kind == store.KindQuestion) {
		payload.Question = &Question{
			Kind:        "text",
			Placeholder: clipRunes("Reply to "+ev.From+" in Relay", 80),
		}
	}

	if ev.Type == store.EventTypeMsg && (ev.From == "human" || ev.Kind == store.KindAnswer) && len(rs.OpenQuestions) > 0 {
		var resolves []string
		if ev.ReplyTo > 0 {
			for extID, seq := range rs.OpenQuestions {
				if seq == ev.ReplyTo {
					resolves = append(resolves, extID)
				}
			}
		} else if ev.From == "human" {
			for extID := range rs.OpenQuestions {
				resolves = append(resolves, extID)
			}
		}
		sort.Strings(resolves)
		payload.Resolves = resolves
	}

	return payload
}

func buildEventTitle(room store.RoomMeta, ev store.Event) string {
	label := room.Name
	if label == "" {
		label = room.ID
	}
	switch ev.Type {
	case store.EventTypePeerPing:
		return clipRunes(fmt.Sprintf("[%s] Liveness ping for %s", label, ev.To), 120)
	case store.EventTypePin:
		return clipRunes(fmt.Sprintf("[%s] Pinned %s", label, ev.Meta["key"]), 120)
	default:
		first := strings.TrimSpace(strings.SplitN(ev.Body, "\n", 2)[0])
		if first != "" && !strings.HasPrefix(first, "```") {
			prefix := ev.From
			if ev.Kind != "" && ev.Kind != store.KindMsg {
				prefix += " (" + ev.Kind + ")"
			}
			return clipRunes(fmt.Sprintf("%s: %s", prefix, first), 120)
		}
		return clipRunes(fmt.Sprintf("[%s] %s → %s", label, ev.From, ev.To), 120)
	}
}

func buildEventDescription(ev store.Event, pins []store.Pin) string {
	var b strings.Builder
	who := ev.From
	if ev.FromHarness != "" && ev.FromHarness != ev.From {
		who = fmt.Sprintf("**%s** (`%s`)", ev.From, ev.FromHarness)
	} else {
		who = fmt.Sprintf("**%s**", ev.From)
	}
	if ev.To != "" {
		fmt.Fprintf(&b, "%s → `%s`", who, ev.To)
	} else {
		b.WriteString(who)
	}
	if ev.Kind != "" && ev.Kind != store.KindMsg {
		fmt.Fprintf(&b, " · **%s**", ev.Kind)
	}
	if ev.ReplyTo > 0 {
		fmt.Fprintf(&b, " · reply to `#%d`", ev.ReplyTo)
	}
	if ev.Seq > 0 {
		fmt.Fprintf(&b, " · `#%d`", ev.Seq)
	}
	b.WriteString("\n\n")
	b.WriteString(strings.TrimSpace(ev.Body))

	if len(ev.Attachments) > 0 {
		b.WriteString("\n\n**Files:** ")
		parts := make([]string, len(ev.Attachments))
		for i, a := range ev.Attachments {
			parts[i] = "`" + a + "`"
		}
		b.WriteString(strings.Join(parts, ", "))
	}
	if ev.Type == store.EventTypePin && len(pins) > 0 {
		b.WriteString("\n\n**Active pins:** ")
		parts := make([]string, 0, min(5, len(pins)))
		for i, p := range pins {
			if i >= 5 {
				break
			}
			parts = append(parts, fmt.Sprintf("`%s=%s`", p.Key, clipRunes(p.Value, 32)))
		}
		b.WriteString(strings.Join(parts, ", "))
	}
	return b.String()
}

func PublishRelayEvent(ctx context.Context, client *Client, st *store.Store, room store.RoomMeta, ev store.Event) (PublishResult, error) {
	peers, _, _ := st.Who(room)
	claims, _ := st.Claims(room)
	pins, _ := st.Pins(room)
	rs := LoadRoomState(st, room.ID)
	if rs.StreamID == "" {
		rs.StreamID = client.StreamID
	}
	payload := BuildRichEvent(room, ev, peers, claims, pins, rs)
	res, err := client.PublishEvent(ctx, payload)
	if err != nil {
		return PublishResult{}, err
	}
	if res.StreamID != "" {
		rs.StreamID = res.StreamID
	}
	if ev.Seq > rs.LastSyncedSeq {
		rs.LastSyncedSeq = ev.Seq
	}
	if payload.Question != nil {
		if rs.OpenQuestions == nil {
			rs.OpenQuestions = make(map[string]int64)
		}
		rs.OpenQuestions[payload.ID] = ev.Seq
	}
	if len(payload.Resolves) > 0 && rs.OpenQuestions != nil {
		for _, id := range payload.Resolves {
			delete(rs.OpenQuestions, id)
		}
	}
	_ = SaveRoomState(st, room.ID, rs)
	return res, nil
}

func MaybeAutoPublish(st *store.Store, room store.RoomMeta, ev store.Event) {
	cfg := st.LoadConfig()
	if !cfg.Minamo.Enabled && os.Getenv("RELAY_MINAMO") != "1" {
		return
	}
	if !ShouldAutoPublish(ev, cfg.Minamo.Mode) {
		return
	}
	resolved, err := ResolveKey(cfg.Minamo)
	if err != nil || resolved.Key == "" {
		return
	}
	client := NewClient(resolved, cfg.Minamo.StreamID)
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	if _, err := PublishRelayEvent(ctx, client, st, room, ev); err != nil && os.Getenv("RELAY_MINAMO_DEBUG") == "1" {
		fmt.Fprintf(os.Stderr, "relay minamo: %v\n", err)
	}
}

func PollOpenQuestionsOnce(ctx context.Context, client *Client, st *store.Store, room store.RoomMeta, waitSeconds int) ([]store.Event, error) {
	rs := LoadRoomState(st, room.ID)
	if len(rs.OpenQuestions) == 0 {
		return nil, nil
	}
	if rs.StreamID == "" {
		rs.StreamID = client.StreamID
	}

	var delivered []store.Event
	changed := false
	ids := make([]string, 0, len(rs.OpenQuestions))
	for id := range rs.OpenQuestions {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, extID := range ids {
		origSeq := rs.OpenQuestions[extID]
		ans, err := client.GetAnswer(ctx, rs.StreamID, extID, waitSeconds)
		if err != nil {
			continue
		}
		switch ans.Status {
		case "closed":
			delete(rs.OpenQuestions, extID)
			changed = true
		case "answered":
			body := formatAnswerBody(ans.Answer)
			if body == "" {
				body = "Answered in Minamo"
			}
			ev, sendErr := st.Send(room, store.SendRequest{
				From:        "human",
				FromHarness: "human",
				To:          "@all",
				Kind:        store.KindAnswer,
				ReplyTo:     origSeq,
				Body:        body,
				Meta:        map[string]string{"source": "minamo", "minamo_event_id": ans.EventID},
			})
			if sendErr == nil {
				delivered = append(delivered, ev)
				delete(rs.OpenQuestions, extID)
				changed = true
			}
		}
	}
	if changed {
		_ = SaveRoomState(st, room.ID, rs)
	}
	return delivered, nil
}

func formatAnswerBody(a *Answer) string {
	if a == nil {
		return ""
	}
	var parts []string
	if a.Kind == "action" && a.Label != "" {
		parts = append(parts, a.Label)
	}
	if len(a.Choices) > 0 {
		labels := make([]string, len(a.Choices))
		for i, c := range a.Choices {
			labels[i] = c.Label
		}
		parts = append(parts, strings.Join(labels, ", "))
	}
	if t := strings.TrimSpace(a.Text); t != "" {
		parts = append(parts, t)
	}
	body := strings.Join(parts, " — ")
	if by := strings.TrimSpace(a.AnsweredBy); by != "" && body != "" {
		body += fmt.Sprintf(" (via Minamo, %s)", by)
	}
	return body
}

func clipRunes(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	if maxLen <= 1 {
		return string(r[:maxLen])
	}
	return string(r[:maxLen-1]) + "…"
}
