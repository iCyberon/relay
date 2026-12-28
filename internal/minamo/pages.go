package minamo

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/store"
)

//go:embed relay_page.html
var relayPageHTML string

type PageSyncResult struct {
	PageID          string        `json:"page_id"`
	Created         bool          `json:"created"`
	ChangedSections []string      `json:"changed_sections,omitempty"`
	Warnings        []PageWarning `json:"warnings,omitempty"`
}

func RoomPageSchema() json.RawMessage {
	schema := map[string]any{
		"health": map[string]any{
			"section": "status",
			"path":    "/health",
			"note":    "/summary",
		},
		"metrics": map[string]any{
			"kind":       "metric",
			"section":    "status",
			"collection": "/metrics",
			"fields":     map[string]string{"label": "label", "value": "value", "unit": "unit"},
		},
		"peers": map[string]any{
			"kind":       "task",
			"section":    "peers",
			"collection": "/items",
			"fields":     map[string]string{"title": "title", "state": "state", "owner": "owner", "note": "note"},
		},
		"claims": map[string]any{
			"kind":       "task",
			"section":    "claims",
			"collection": "/items",
			"fields":     map[string]string{"title": "title", "state": "state", "owner": "owner", "note": "note"},
		},
		"timeline": map[string]any{
			"kind":       "update",
			"section":    "timeline",
			"collection": "/items",
			"fields":     map[string]string{"title": "title", "at": "at", "by": "by"},
		},
	}
	b, _ := json.Marshal(schema)
	return b
}

func HubPageSchema() json.RawMessage {
	schema := map[string]any{
		"health": map[string]any{
			"section": "status",
			"path":    "/health",
			"note":    "/summary",
		},
		"metrics": map[string]any{
			"kind":       "metric",
			"section":    "status",
			"collection": "/metrics",
			"fields":     map[string]string{"label": "label", "value": "value", "unit": "unit"},
		},
		"rooms": map[string]any{
			"kind":       "task",
			"section":    "rooms",
			"collection": "/items",
			"fields":     map[string]string{"title": "title", "state": "state", "owner": "owner", "note": "note"},
		},
		"timeline": map[string]any{
			"kind":       "update",
			"section":    "timeline",
			"collection": "/items",
			"fields":     map[string]string{"title": "title", "at": "at", "by": "by"},
		},
	}
	b, _ := json.Marshal(schema)
	return b
}

func BuildRoomPageSections(room store.RoomMeta, peers []store.Peer, claims []store.Claim, pins []store.Pin, events []store.Event) map[string]map[string]any {
	health := "on"
	blocked := 0
	for _, p := range peers {
		if p.Status == store.StatusPinged {
			health = "risk"
			blocked++
		}
	}
	for _, ev := range events {
		if ev.Type == store.EventTypeMsg && (ev.To == "human" || ev.Kind == store.KindQuestion) {
			health = "risk"
		}
	}

	name := room.Name
	if name == "" {
		name = room.ID
	}
	summary := fmt.Sprintf("%d active peer(s), %d file claim(s), %d pinned note(s).", len(peers), len(claims), len(pins))
	if blocked > 0 {
		summary = fmt.Sprintf("%d peer(s) awaiting ping response · %s", blocked, summary)
	}

	peerItems := map[string]any{}
	for i, p := range peers {
		state := "now"
		switch p.Status {
		case store.StatusPinged:
			state = "blocked"
		case store.StatusWaiting, store.StatusIdle:
			state = "todo"
		}
		note := p.Role
		if p.Model != "" {
			if note != "" {
				note = p.Model + " · " + note
			} else {
				note = p.Model
			}
		}
		peerItems[safeItemID(p.ID, fmt.Sprintf("p%d", i+1))] = map[string]any{
			"order": i + 1,
			"title": p.ID,
			"state": state,
			"owner": p.Harness,
			"note":  note,
		}
	}

	claimItems := map[string]any{}
	for i, cl := range claims {
		claimItems[safeItemID(cl.Path, fmt.Sprintf("c%d", i+1))] = map[string]any{
			"order": i + 1,
			"title": cl.Path,
			"state": "now",
			"owner": cl.Owner,
			"note":  cl.Note,
		}
	}

	pinItems := map[string]any{}
	for i, pin := range pins {
		pinItems[safeItemID(pin.Key, fmt.Sprintf("pin%d", i+1))] = map[string]any{
			"order":     i + 1,
			"key":       pin.Key,
			"value":     pin.Value,
			"author":    pin.Author,
			"updatedAt": pin.UpdatedAt.UTC().Format(time.RFC3339),
		}
	}

	timelineItems := map[string]any{}
	maxItems := min(20, len(events))
	for i := 0; i < maxItems; i++ {
		ev := events[len(events)-1-i]
		ts := ev.Timestamp
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		timelineItems[fmt.Sprintf("e%d", ev.Seq)] = map[string]any{
			"order":  i + 1,
			"title":  buildEventTitle(room, ev),
			"at":     ts.UTC().Format(time.RFC3339),
			"by":     ev.From,
			"detail": strings.TrimSpace(ev.Body),
		}
	}

	return map[string]map[string]any{
		"status": {
			"kicker":   "Relay room",
			"headline": name,
			"health":   health,
			"summary":  summary,
			"metrics": map[string]any{
				"peers":  map[string]any{"order": 1, "label": "Peers", "value": len(peers), "unit": ""},
				"claims": map[string]any{"order": 2, "label": "Claims", "value": len(claims), "unit": ""},
				"pins":   map[string]any{"order": 3, "label": "Pins", "value": len(pins), "unit": ""},
				"events": map[string]any{"order": 4, "label": "Events", "value": len(events), "unit": ""},
			},
		},
		"peers":    {"items": peerItems},
		"claims":   {"items": claimItems},
		"pins":     {"items": pinItems},
		"timeline": {"items": timelineItems},
	}
}

func BuildHubPageSections(rooms []store.RoomSummary) map[string]map[string]any {
	activeRooms := 0
	totalPeers := 0
	totalEvents := int64(0)
	attnRooms := 0
	roomItems := map[string]any{}
	timelineItems := map[string]any{}

	for i, r := range rooms {
		if r.ActivePeers > 0 {
			activeRooms++
		}
		totalPeers += r.ActivePeers
		totalEvents += r.TotalEvents
		state := "done"
		if r.NeedsAttention {
			state = "blocked"
			attnRooms++
		} else if r.ActivePeers > 0 {
			state = "now"
		}
		note := fmt.Sprintf("%d peers · #%d", r.ActivePeers, r.TotalEvents)
		if r.LastEvent != nil && r.LastEvent.Body != "" {
			note += " · " + clipRunes(strings.ReplaceAll(r.LastEvent.Body, "\n", " "), 64)
		}
		id := safeItemID(r.Meta.ID, fmt.Sprintf("r%d", i+1))
		roomItems[id] = map[string]any{
			"order": i + 1,
			"title": r.Meta.Name,
			"state": state,
			"owner": fmt.Sprintf("%dp", r.ActivePeers),
			"note":  note,
		}
		if i < 20 && r.LastEvent != nil {
			ts := r.LastEvent.Timestamp
			if ts.IsZero() {
				ts = r.LastActivity
			}
			timelineItems[fmt.Sprintf("%s-%d", id, r.LastEvent.Seq)] = map[string]any{
				"order":  i + 1,
				"title":  fmt.Sprintf("[%s] %s", r.Meta.Name, buildEventTitle(r.Meta, *r.LastEvent)),
				"at":     ts.UTC().Format(time.RFC3339),
				"by":     r.LastEvent.From,
				"detail": strings.TrimSpace(r.LastEvent.Body),
			}
		}
	}

	health := "on"
	if attnRooms > 0 {
		health = "risk"
	}
	summary := fmt.Sprintf("%d active room(s) across %d total · %d peer(s) online.", activeRooms, len(rooms), totalPeers)

	return map[string]map[string]any{
		"status": {
			"kicker":   "Relay hub",
			"headline": "Relay Workspace Hub",
			"health":   health,
			"summary":  summary,
			"metrics": map[string]any{
				"active": map[string]any{"order": 1, "label": "Active rooms", "value": activeRooms, "unit": ""},
				"peers":  map[string]any{"order": 2, "label": "Peers", "value": totalPeers, "unit": ""},
				"attn":   map[string]any{"order": 3, "label": "Attention", "value": attnRooms, "unit": ""},
				"events": map[string]any{"order": 4, "label": "Events", "value": totalEvents, "unit": ""},
			},
		},
		"rooms":    {"items": roomItems},
		"timeline": {"items": timelineItems},
	}
}

func SyncRoomPage(ctx context.Context, client *Client, st *store.Store, room store.RoomMeta, notify bool) (PageSyncResult, error) {
	peers, _, err := st.Who(room)
	if err != nil {
		return PageSyncResult{}, err
	}
	claims, _ := st.Claims(room)
	pins, _ := st.Pins(room)
	events, _, _ := st.Log(room, 40)

	rs := LoadRoomState(st, room.ID)
	sections := BuildRoomPageSections(room, peers, claims, pins, events)
	name := room.Name
	if name == "" {
		name = room.ID
	}
	summary := fmt.Sprintf("Relay sync: %s (%d peers, %d claims)", name, len(peers), len(claims))

	pageID, ver, revs, created, changed, warnings, err := syncSections(ctx, client, rs.PageID, rs.PageVersion, rs.SectionRevs, "Relay · "+name, RoomPageSchema(), sections, summary, notify)
	if err != nil {
		return PageSyncResult{}, err
	}
	rs.PageID = pageID
	rs.PageVersion = ver
	rs.SectionRevs = revs
	_ = SaveRoomState(st, room.ID, rs)
	return PageSyncResult{PageID: pageID, Created: created, ChangedSections: changed, Warnings: warnings}, nil
}

func SyncHubPage(ctx context.Context, client *Client, st *store.Store, notify bool) (PageSyncResult, error) {
	rooms, err := st.ListRooms()
	if err != nil {
		return PageSyncResult{}, err
	}
	hs := LoadHubState(st)
	sections := BuildHubPageSections(rooms)
	summary := fmt.Sprintf("Relay hub sync: %d rooms", len(rooms))

	pageID, ver, revs, created, changed, warnings, err := syncSections(ctx, client, hs.PageID, hs.PageVersion, hs.SectionRevs, "Relay Hub", HubPageSchema(), sections, summary, notify)
	if err != nil {
		return PageSyncResult{}, err
	}
	hs.PageID = pageID
	hs.PageVersion = ver
	hs.SectionRevs = revs
	_ = SaveHubState(st, hs)
	return PageSyncResult{PageID: pageID, Created: created, ChangedSections: changed, Warnings: warnings}, nil
}

func syncSections(
	ctx context.Context,
	client *Client,
	pageID string,
	pageVersion int,
	revs map[string]int64,
	title string,
	schema json.RawMessage,
	sections map[string]map[string]any,
	summary string,
	notify bool,
) (string, int, map[string]int64, bool, []string, []PageWarning, error) {
	if revs == nil {
		revs = make(map[string]int64)
	}
	if pageID == "" {
		reqSections := make(map[string]PageSectionData, len(sections))
		for name, doc := range sections {
			reqSections[name] = PageSectionData{Doc: doc}
		}
		res, err := client.CreatePage(ctx, PageCreateRequest{
			Title: title,
			Icon:  "sparkle",
			Color: "#33FF99",
			View: PageViewPayload{
				HTML:   relayPageHTML,
				Schema: schema,
			},
			Sections: reqSections,
		})
		if err != nil {
			return "", 0, revs, false, nil, nil, err
		}
		for _, s := range res.Sections {
			revs[s.Name] = s.Revision
		}
		return res.Page.ID, res.Page.ViewVersion, revs, true, nil, res.Warnings, nil
	}

	var changed []string
	var warnings []PageWarning
	order := sortedKeys(sections)
	for i, name := range order {
		doc := sections[name]
		var ifRev *int64
		if r, ok := revs[name]; ok {
			v := r
			ifRev = &v
		}
		req := PageWriteRequest{
			Section:    name,
			Ops:        []PageOp{{Op: "set", Path: "", Value: doc}},
			IfRevision: ifRev,
			Summary:    clipRunes(summary, 140),
			Notify:     notify && i == 0,
		}
		res, code, err := client.WritePageData(ctx, pageID, req)
		if err != nil && code == 409 {
			if cur, getErr := client.GetPage(ctx, pageID); getErr == nil {
				for _, s := range cur.Sections {
					revs[s.Name] = s.Revision
				}
				if r, ok := revs[name]; ok {
					v := r
					req.IfRevision = &v
				} else {
					req.IfRevision = nil
				}
				res, _, err = client.WritePageData(ctx, pageID, req)
			}
		}
		if err != nil {
			return pageID, pageVersion, revs, false, changed, warnings, fmt.Errorf("sync section %s: %w", name, err)
		}
		revs[res.Section.Name] = res.Section.Revision
		if res.Changed {
			changed = append(changed, name)
		}
		warnings = append(warnings, res.Warnings...)
	}
	return pageID, pageVersion, revs, false, changed, warnings, nil
}

func sortedKeys(m map[string]map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func safeItemID(raw, fallback string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == '/' || r == '.' || r == ' ' || r == ':' {
			b.WriteByte('-')
		}
		if b.Len() >= 48 {
			break
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return fallback
	}
	return s
}
