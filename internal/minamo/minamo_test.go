package minamo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icyberon/relay/internal/store"
)

func TestValidateAPIURLAndResolveKey(t *testing.T) {
	if got, err := ValidateAPIURL(""); err != nil || got != DefaultAPIURL {
		t.Fatalf("empty url = %q err=%v", got, err)
	}
	if got, err := ValidateAPIURL("http://127.0.0.1:8080/"); err != nil || got != "http://127.0.0.1:8080" {
		t.Fatalf("loopback url = %q err=%v", got, err)
	}
	if _, err := ValidateAPIURL("http://example.com"); err == nil {
		t.Fatal("expected non-loopback http rejected")
	}
	if _, err := ValidateAPIURL("https://api.minamo.live/v1"); err == nil {
		t.Fatal("expected path rejected")
	}

	orig := lookupSavedKey
	t.Cleanup(func() { lookupSavedKey = orig })
	lookupSavedKey = func(apiURL string) (string, string) {
		return "mn_mcp_KEYCHAIN", "keychain"
	}

	t.Setenv("RELAY_MINAMO_NO_KEYCHAIN", "")
	t.Setenv("MINAMO_KEY", "")
	r, err := ResolveKey(store.MinamoConfig{})
	if err != nil || r.Source != "keychain" || r.Kind != "mcp" {
		t.Fatalf("expected keychain fallback, got %+v err=%v", r, err)
	}

	r, err = ResolveKey(store.MinamoConfig{Key: "mn_live_CFG"})
	if err != nil || r.Source != "config" || r.Kind != "stream" {
		t.Fatalf("expected config override, got %+v err=%v", r, err)
	}

	t.Setenv("MINAMO_KEY", "mn_mcp_ENV")
	r, err = ResolveKey(store.MinamoConfig{Key: "mn_live_CFG"})
	if err != nil || r.Source != "env" || r.Kind != "mcp" {
		t.Fatalf("expected env override, got %+v err=%v", r, err)
	}
}

func TestShouldAutoPublishModes(t *testing.T) {
	msgNormal := store.Event{Type: store.EventTypeMsg, From: "claude", To: "codex", Kind: store.KindMsg, Body: "fyi"}
	msgHandoff := store.Event{Type: store.EventTypeMsg, From: "claude", To: "codex", Kind: store.KindHandoff, Body: "ready"}
	msgHuman := store.Event{Type: store.EventTypeMsg, From: "claude", To: "human", Kind: store.KindMsg, Body: "approve?"}
	pinSet := store.Event{Type: store.EventTypePin, From: "claude", Meta: map[string]string{"key": "api"}}
	pinDel := store.Event{Type: store.EventTypePin, From: "claude", Meta: map[string]string{"key": "api", "action": "delete"}}

	if ShouldAutoPublish(msgNormal, "high-signal") {
		t.Fatal("normal msg should not auto-publish in high-signal")
	}
	if !ShouldAutoPublish(msgHandoff, "high-signal") || !ShouldAutoPublish(msgHuman, "high-signal") || !ShouldAutoPublish(pinSet, "high-signal") {
		t.Fatal("expected handoff, @human, and pin set to auto-publish")
	}
	if ShouldAutoPublish(pinDel, "high-signal") {
		t.Fatal("pin delete should not auto-publish in high-signal")
	}
	if !ShouldAutoPublish(msgNormal, "all") {
		t.Fatal("normal msg should auto-publish in all")
	}
	if ShouldAutoPublish(msgHuman, "manual") {
		t.Fatal("manual mode must never auto-publish")
	}
}

func TestBuildRichEventMarkdownQuestionResolvesAndBoard(t *testing.T) {
	room := store.RoomMeta{ID: "room-auth", Name: "auth"}
	peers := []store.Peer{{ID: "claude", Harness: "claude", Status: store.StatusActive, Role: "backend"}}
	claims := []store.Claim{{Path: "internal/auth/", Owner: "claude", Note: "jwt"}}
	rs := RoomState{BoardKey: "relay-room-auth", BoardState: "live"}
	body := "Updated flow:\n\n```mermaid\nflowchart LR\n  A-->B\n```"
	q := store.Event{
		Seq:         7,
		Timestamp:   time.Now(),
		Type:        store.EventTypeMsg,
		From:        "claude",
		FromHarness: "claude",
		To:          "human",
		Kind:        store.KindQuestion,
		Attachments: []string{"internal/auth/jwt.go"},
		Body:        body,
	}
	p := BuildRichEvent(room, q, peers, claims, nil, rs)
	if p.ID != "relay:room-auth:7" || p.Question == nil || p.Data["attention"] != 1 {
		t.Fatalf("unexpected question payload: %+v", p)
	}
	if p.Data["board"] != "relay-room-auth" {
		t.Fatalf("expected board key attached: %+v", p.Data)
	}
	desc, _ := p.Data["description"].(string)
	if !strings.Contains(desc, "```mermaid") || !strings.Contains(desc, "internal/auth/jwt.go") {
		t.Fatalf("expected mermaid and attachment preserved, got: %s", desc)
	}

	rs.OpenQuestions = map[string]int64{"relay:room-auth:7": 7}
	ans := store.Event{Seq: 8, Type: store.EventTypeMsg, From: "human", To: "claude", Kind: store.KindAnswer, ReplyTo: 7, Body: "go ahead"}
	ap := BuildRichEvent(room, ans, peers, claims, nil, rs)
	if len(ap.Resolves) != 1 || ap.Resolves[0] != "relay:room-auth:7" {
		t.Fatalf("expected resolves=[relay:room-auth:7], got %+v", ap.Resolves)
	}
}

func TestHTTPMCPBoardsPagesAndAnswerBridge(t *testing.T) {
	t.Setenv("RELAY_MINAMO_NO_KEYCHAIN", "1")
	var mu sync.Mutex
	var published []map[string]any
	var pageRevs = map[string]int64{}
	var pageWrites int
	var firstConflictDone bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/redirect":
			http.Redirect(w, r, "http://evil.example/steal", http.StatusFound)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/events":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			published = append(published, body)
			_ = json.NewEncoder(w).Encode(map[string]any{"event": map[string]any{"id": "evt_1", "streamId": "stream_1"}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/events/answer":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":     "answered",
				"eventId":    "evt_1",
				"externalId": r.URL.Query().Get("id"),
				"answer": map[string]any{
					"kind":       "text",
					"text":       "ship it",
					"answeredBy": "Vahagn",
					"answeredAt": time.Now().UTC().Format(time.RFC3339),
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/mcp":
			var rpc struct {
				ID     any `json:"id"`
				Params struct {
					Name      string         `json:"name"`
					Arguments map[string]any `json:"arguments"`
				} `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&rpc)
			var out any
			switch rpc.Params.Name {
			case "ensure_agent_stream":
				out = map[string]any{"id": "stream_agent_1"}
			case "publish_event":
				published = append(published, rpc.Params.Arguments)
				out = map[string]any{"id": "evt_mcp_1", "duplicate": false}
			case "create_board":
				out = map[string]any{"board": map[string]any{"id": "brd_1", "title": rpc.Params.Arguments["title"], "key": rpc.Params.Arguments["key"], "revision": 1, "state": "live"}}
			case "end_board":
				out = map[string]any{"board": map[string]any{"id": "brd_1", "revision": 2, "state": "ended"}}
			}
			b, _ := json.Marshal(out)
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": map[string]any{"structuredContent": json.RawMessage(b)}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/agent/pages":
			var req PageCreateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			var infos []PageSectionInfo
			for name := range req.Sections {
				pageRevs[name] = 1
				infos = append(infos, PageSectionInfo{Name: name, Revision: 1, Shared: true})
			}
			_ = json.NewEncoder(w).Encode(PageCreateResponse{Page: PageMeta{ID: "pg_1", Title: req.Title, ViewVersion: 1}, Sections: infos})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/agent/pages/pg_1":
			var infos []PageSectionInfo
			for name, rev := range pageRevs {
				infos = append(infos, PageSectionInfo{Name: name, Revision: rev, Shared: true})
			}
			_ = json.NewEncoder(w).Encode(PageGetResponse{Page: PageMeta{ID: "pg_1", ViewVersion: 1}, Sections: infos})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/agent/pages/pg_1/data":
			var req PageWriteRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if !firstConflictDone {
				firstConflictDone = true
				pageRevs[req.Section]++
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "stale revision"})
				return
			}
			pageWrites++
			pageRevs[req.Section]++
			_ = json.NewEncoder(w).Encode(PageWriteResponse{Changed: true, Section: PageSectionInfo{Name: req.Section, Revision: pageRevs[req.Section], Shared: true}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := store.New(t.TempDir())
	room := store.RoomMeta{ID: "room-demo", Name: "demo"}
	_, _ = st.Join(room, store.JoinRequest{Name: "claude", Harness: "claude"})
	qEv, _ := st.Send(room, store.SendRequest{From: "claude", FromHarness: "claude", To: "human", Kind: store.KindQuestion, Body: "ship v0.3.1?"})

	streamClient := NewClient(ResolvedKey{Key: "mn_live_secret123", Kind: "stream", Source: "env", APIURL: srv.URL}, "stream_1")
	if _, err := streamClient.doJSON(context.Background(), http.MethodGet, srv.URL+"/redirect", nil, nil, nil); err == nil || strings.Contains(err.Error(), "mn_live_secret123") {
		t.Fatalf("expected redirect refusal with redacted key, got %v", err)
	}
	res, err := PublishRelayEvent(context.Background(), streamClient, st, room, qEv)
	if err != nil || res.EventID != "evt_1" {
		t.Fatalf("http publish failed: %+v err=%v", res, err)
	}
	delivered, err := PollOpenQuestionsOnce(context.Background(), streamClient, st, room, 0)
	if err != nil || len(delivered) != 1 || !strings.Contains(delivered[0].Body, "ship it") {
		t.Fatalf("answer bridge failed: %+v err=%v", delivered, err)
	}

	mcpClient := NewClient(ResolvedKey{Key: "mn_mcp_secret456", Kind: "mcp", Source: "env", APIURL: srv.URL}, "")
	b, rs, err := StartRoomBoard(context.Background(), mcpClient, st, room, "", "")
	if err != nil || b.ID != "brd_1" || rs.BoardState != "live" {
		t.Fatalf("start board failed: %+v %+v err=%v", b, rs, err)
	}
	if _, rs, err = EndRoomBoard(context.Background(), mcpClient, st, room); err != nil || rs.BoardState != "ended" {
		t.Fatalf("end board failed: %+v err=%v", rs, err)
	}

	pRes, err := SyncRoomPage(context.Background(), mcpClient, st, room, false)
	if err != nil || !pRes.Created || pRes.PageID != "pg_1" {
		t.Fatalf("create room page failed: %+v err=%v", pRes, err)
	}
	pRes2, err := SyncRoomPage(context.Background(), mcpClient, st, room, false)
	if err != nil || pRes2.Created || pageWrites == 0 {
		t.Fatalf("update room page with 409 retry failed: %+v writes=%d err=%v", pRes2, pageWrites, err)
	}

	hubRes, err := SyncHubPage(context.Background(), mcpClient, st, false)
	if err != nil || !hubRes.Created {
		t.Fatalf("create hub page failed: %+v err=%v", hubRes, err)
	}

	if strings.Contains(relayPageHTML, "<form") || strings.Contains(relayPageHTML, "<iframe") || strings.Contains(relayPageHTML, "localStorage") || strings.Count(relayPageHTML, "<h1") != 1 {
		t.Fatal("relay_page.html violates Minamo Page Guidelines")
	}
}
