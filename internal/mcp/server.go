package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/icyberon/relay/internal/buildinfo"
	"github.com/icyberon/relay/internal/memory"
	"github.com/icyberon/relay/internal/minamo"
	"github.com/icyberon/relay/internal/store"
)

const (
	defaultProtocolVersion = "2024-11-05"
	serverName             = "relay"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type toolCallResult struct {
	Content []contentItem `json:"content"`
	IsError bool          `json:"isError"`
}

type contentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func Serve(ctx context.Context, st *store.Store, stdin io.Reader, stdout io.Writer) error {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var writeMu sync.Mutex
	writeResp := func(resp rpcResponse) error {
		resp.JSONRPC = "2.0"
		b, err := json.Marshal(resp)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		writeMu.Lock()
		defer writeMu.Unlock()
		_, err = stdout.Write(b)
		return err
	}

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = writeResp(rpcResponse{
				Error: &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}

		isNotification := len(req.ID) == 0 || string(req.ID) == "null"
		if isNotification {
			continue
		}

		resp := handleRequest(ctx, st, req)
		resp.ID = req.ID
		if err := writeResp(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func handleRequest(ctx context.Context, st *store.Store, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		pv := p.ProtocolVersion
		if pv == "" {
			pv = defaultProtocolVersion
		}
		return rpcResponse{
			Result: map[string]any{
				"protocolVersion": pv,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    serverName,
					"version": buildinfo.Version,
				},
			},
		}
	case "ping":
		return rpcResponse{Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{Result: map[string]any{"tools": toolDefinitions()}}
	case "tools/call":
		var p toolCallParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return rpcResponse{Error: &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}}
		}
		return rpcResponse{Result: callTool(ctx, st, p.Name, p.Arguments)}
	default:
		return rpcResponse{Error: &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}}
	}
}

func callTool(ctx context.Context, st *store.Store, name string, rawArgs json.RawMessage) toolCallResult {
	switch name {
	case "relay_join":
		var a struct {
			Room    string `json:"room"`
			Dir     string `json:"dir"`
			Name    string `json:"name"`
			Harness string `json:"harness"`
			Model    string `json:"model"`
			Role     string `json:"role"`
			Replace  bool   `json:"replace"`
			RexBlock string `json:"rex_block"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		rexBlock := strings.TrimSpace(a.RexBlock)
		if rexBlock == "" {
			rexBlock = strings.TrimSpace(os.Getenv("REX_BLOCK"))
		}
		res, err := st.Join(room, store.JoinRequest{
			Name:     a.Name,
			Harness:  a.Harness,
			Model:    a.Model,
			Role:     a.Role,
			Dir:      a.Dir,
			Replace:  a.Replace,
			RexBlock: rexBlock,
		})
		if err != nil {
			return errResult(err)
		}
		out := map[string]any{
			"peer":   res.Peer,
			"room":   res.Room,
			"peers":  res.Peers,
			"cursor": res.Cursor,
		}
		if len(res.Claims) > 0 {
			out["claims"] = res.Claims
		}
		if len(res.Pins) > 0 {
			out["pins"] = res.Pins
		}
		mCfg := st.LoadConfig().Memory
		if !mCfg.Onboarded {
			out["memory_needs_setup"] = true
			out["memory_detected_count"] = len(memory.DetectExisting(room.Dir, ""))
		} else if br := memory.Open(st, room, ""); br.Enabled() {
			mctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			if digest, _, dErr := br.Digest(mctx); dErr == nil && digest != "" {
				out["memory_digest"] = digest
			}
			cancel()
		}
		return jsonResult(out)

	case "relay_leave":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
			As   string `json:"as"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		ev, err := st.Leave(room, a.As)
		if err != nil {
			return errResult(err)
		}
		return jsonResult(ev)

	case "relay_who":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		peers, lastSeq, err := st.Who(room)
		if err != nil {
			return errResult(err)
		}
		return jsonResult(map[string]any{"room": room, "peers": peers, "last_seq": lastSeq})

	case "relay_send":
		var a struct {
			Room        string   `json:"room"`
			Dir         string   `json:"dir"`
			From        string   `json:"from"`
			FromHarness string   `json:"from_harness"`
			To          string   `json:"to"`
			Body        string   `json:"body"`
			Kind        string   `json:"kind"`
			NoReply     bool     `json:"no_reply"`
			ReplyTo     int64    `json:"reply_to"`
			Attachments []string `json:"attachments"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		ev, err := st.Send(room, store.SendRequest{
			From:        a.From,
			FromHarness: a.FromHarness,
			To:          a.To,
			Body:        a.Body,
			Kind:        a.Kind,
			NoReply:     a.NoReply,
			ReplyTo:     a.ReplyTo,
			Attachments: a.Attachments,
		})
		if err != nil {
			return errResult(err)
		}
		minamo.MaybeAutoPublish(st, room, ev)
		return jsonResult(ev)

	case "relay_inbox":
		var a struct {
			Room        string   `json:"room"`
			Dir         string   `json:"dir"`
			As          string   `json:"as"`
			After       *int64   `json:"after"`
			Peek        bool     `json:"peek"`
			Types       []string `json:"types"`
			IncludeSelf bool     `json:"include_self"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		after := int64(-1)
		if a.After != nil {
			after = *a.After
		}
		evs, next, err := st.Inbox(room, store.InboxOptions{
			As:          a.As,
			After:       after,
			Peek:        a.Peek,
			Types:       a.Types,
			IncludeSelf: a.IncludeSelf,
		})
		if err != nil {
			return errResult(err)
		}
		if evs == nil {
			evs = []store.Event{}
		}
		return jsonResult(map[string]any{"room": room.ID, "events": evs, "next_after": next})

	case "relay_wait":
		var a struct {
			Room        string   `json:"room"`
			Dir         string   `json:"dir"`
			As          string   `json:"as"`
			After       *int64   `json:"after"`
			Timeout     string   `json:"timeout"`
			Types       []string `json:"types"`
			IncludeSelf bool     `json:"include_self"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		after := int64(-1)
		if a.After != nil {
			after = *a.After
		}
		timeout := 60 * time.Second
		if strings.TrimSpace(a.Timeout) != "" {
			d, err := time.ParseDuration(a.Timeout)
			if err != nil {
				return errResult(fmt.Errorf("invalid timeout %q: %w", a.Timeout, err))
			}
			timeout = d
		}
		evs, next, err := st.Wait(ctx, room, store.WaitOptions{
			As:          a.As,
			After:       after,
			Timeout:     timeout,
			Types:       a.Types,
			IncludeSelf: a.IncludeSelf,
		})
		if errors.Is(err, store.ErrTimeout) {
			return jsonResult(map[string]any{
				"status":     "timeout",
				"room":       room.ID,
				"events":     []store.Event{},
				"next_after": next,
			})
		}
		if err != nil {
			return errResult(err)
		}
		return jsonResult(map[string]any{
			"status":     "ok",
			"room":       room.ID,
			"events":     evs,
			"next_after": next,
		})

	case "relay_ping":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		ev, err := st.Ping(room, a.From, a.To)
		if err != nil {
			return errResult(err)
		}
		minamo.MaybeAutoPublish(st, room, ev)
		return jsonResult(ev)

	case "relay_pong":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
			As   string `json:"as"`
			Note string `json:"note"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		ev, err := st.Pong(room, a.As, a.Note)
		if err != nil {
			return errResult(err)
		}
		return jsonResult(ev)

	case "relay_claim":
		var a struct {
			Room  string `json:"room"`
			Dir   string `json:"dir"`
			As    string `json:"as"`
			Path  string `json:"path"`
			Note  string `json:"note"`
			Force bool   `json:"force"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		res, err := st.Claim(room, store.ClaimRequest{
			Path:  a.Path,
			Owner: a.As,
			Note:  a.Note,
			Force: a.Force,
		})
		if errors.Is(err, store.ErrClaimConflict) {
			return jsonResult(map[string]any{"status": "conflict", "conflict": res.Conflict, "error": err.Error()})
		}
		if err != nil {
			return errResult(err)
		}
		out := map[string]any{"claim": res.Claim}
		if br := memory.Open(st, room, ""); br.Enabled() {
			mctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			if hints, hErr := br.Recall(mctx, memory.RecallQuery{Path: res.Claim.Path, Limit: 3}); hErr == nil && len(hints) > 0 {
				out["memory_hints"] = hints
			}
			cancel()
		}
		return jsonResult(out)

	case "relay_release":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
			As   string `json:"as"`
			Path string `json:"path"`
			All  bool   `json:"all"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		released, err := st.Release(room, a.As, a.Path, a.All)
		if err != nil {
			return errResult(err)
		}
		return jsonResult(map[string]any{"released": released})

	case "relay_claims":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		claims, err := st.Claims(room)
		if err != nil {
			return errResult(err)
		}
		if claims == nil {
			claims = []store.Claim{}
		}
		return jsonResult(map[string]any{"room": room.ID, "claims": claims})

	case "relay_pin_set":
		var a struct {
			Room  string `json:"room"`
			Dir   string `json:"dir"`
			From  string `json:"from"`
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		pin, err := st.PinSet(room, a.Key, a.Value, a.From)
		if err != nil {
			return errResult(err)
		}
		if cfg := st.LoadConfig(); cfg.Minamo.Enabled || os.Getenv("RELAY_MINAMO") == "1" {
			if evs, _, lErr := st.Log(room, 1); lErr == nil && len(evs) > 0 && evs[0].Type == store.EventTypePin {
				minamo.MaybeAutoPublish(st, room, evs[0])
			}
		}
		return jsonResult(pin)

	case "relay_pin_delete":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
			From string `json:"from"`
			Key  string `json:"key"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		if err := st.PinDelete(room, a.Key, a.From); err != nil {
			return errResult(err)
		}
		return jsonResult(map[string]any{"deleted": a.Key})

	case "relay_pins":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		pins, err := st.Pins(room)
		if err != nil {
			return errResult(err)
		}
		if pins == nil {
			pins = []store.Pin{}
		}
		return jsonResult(map[string]any{"room": room.ID, "pins": pins})

	case "relay_minamo_publish":
		var a struct {
			Room      string `json:"room"`
			Dir       string `json:"dir"`
			Title     string `json:"title"`
			Body      string `json:"body"`
			Kind      string `json:"kind"`
			Seq       int64  `json:"seq"`
			Attention *int   `json:"attention"`
			Question  bool   `json:"question"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		cfg := st.LoadConfig().Minamo
		resolved, err := minamo.ResolveKey(cfg)
		if err != nil {
			return errResult(err)
		}
		if resolved.Key == "" {
			return errResult(errors.New("no Minamo key configured"))
		}
		client := minamo.NewClient(resolved, cfg.StreamID)
		pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if a.Seq > 0 {
			evs, _, err := st.Log(room, 500)
			if err != nil {
				return errResult(err)
			}
			for i := range evs {
				if evs[i].Seq == a.Seq {
					res, err := minamo.PublishRelayEvent(pctx, client, st, room, evs[i])
					if err != nil {
						return errResult(err)
					}
					return jsonResult(res)
				}
			}
			return errResult(fmt.Errorf("event #%d not found", a.Seq))
		}
		if strings.TrimSpace(a.Title) == "" && strings.TrimSpace(a.Body) == "" {
			return errResult(errors.New("title, body, or seq is required"))
		}
		body := a.Body
		if body == "" {
			body = a.Title
		}
		kind := a.Kind
		if kind == "" {
			kind = store.KindStatus
		}
		ev := store.Event{
			Seq:         time.Now().UnixNano(),
			Timestamp:   time.Now().UTC(),
			Type:        store.EventTypeMsg,
			From:        "relay",
			FromHarness: "relay",
			To:          "@all",
			Kind:        kind,
			Body:        body,
		}
		peers, _, _ := st.Who(room)
		claims, _ := st.Claims(room)
		pins, _ := st.Pins(room)
		rs := minamo.LoadRoomState(st, room.ID)
		payload := minamo.BuildRichEvent(room, ev, peers, claims, pins, rs)
		if a.Title != "" {
			payload.Data["title"] = a.Title
		}
		if a.Attention != nil {
			payload.Data["attention"] = *a.Attention
		}
		if a.Question {
			payload.Question = &minamo.Question{Kind: "text", Placeholder: "Reply in Minamo"}
			if a.Attention == nil {
				payload.Data["attention"] = 1
			}
		}
		res, err := client.PublishEvent(pctx, payload)
		if err != nil {
			return errResult(err)
		}
		if res.StreamID != "" {
			rs.StreamID = res.StreamID
		}
		if payload.Question != nil {
			if rs.OpenQuestions == nil {
				rs.OpenQuestions = map[string]int64{}
			}
			rs.OpenQuestions[payload.ID] = 0
		}
		_ = minamo.SaveRoomState(st, room.ID, rs)
		return jsonResult(res)

	case "relay_minamo_board":
		var a struct {
			Room   string `json:"room"`
			Dir    string `json:"dir"`
			Action string `json:"action"`
			Title  string `json:"title"`
			Until  string `json:"until"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		action := strings.ToLower(strings.TrimSpace(a.Action))
		if action == "" || action == "status" {
			return jsonResult(minamo.LoadRoomState(st, room.ID))
		}
		cfg := st.LoadConfig().Minamo
		resolved, err := minamo.ResolveKey(cfg)
		if err != nil {
			return errResult(err)
		}
		if resolved.Key == "" {
			return errResult(errors.New("no Minamo key configured"))
		}
		client := minamo.NewClient(resolved, cfg.StreamID)
		bctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		switch action {
		case "start", "create":
			b, rs, err := minamo.StartRoomBoard(bctx, client, st, room, a.Title, a.Until)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(map[string]any{"board": b, "state": rs})
		case "end", "stop":
			b, rs, err := minamo.EndRoomBoard(bctx, client, st, room)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(map[string]any{"board": b, "state": rs})
		default:
			return errResult(fmt.Errorf("unknown board action %q (want status|start|end)", a.Action))
		}

	case "relay_minamo_page_sync":
		var a struct {
			Room   string `json:"room"`
			Dir    string `json:"dir"`
			Hub    bool   `json:"hub"`
			Notify bool   `json:"notify"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		cfg := st.LoadConfig().Minamo
		resolved, err := minamo.ResolveKey(cfg)
		if err != nil {
			return errResult(err)
		}
		if resolved.Key == "" {
			return errResult(errors.New("no Minamo key configured"))
		}
		client := minamo.NewClient(resolved, cfg.StreamID)
		pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if a.Hub {
			res, err := minamo.SyncHubPage(pctx, client, st, a.Notify)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		res, err := minamo.SyncRoomPage(pctx, client, st, room, a.Notify)
		if err != nil {
			return errResult(err)
		}
		return jsonResult(res)

	case "relay_mem_init":
		var a struct {
			Room            string `json:"room"`
			Dir             string `json:"dir"`
			Mode            string `json:"mode"`
			WriteTarget     string `json:"write_target"`
			FolderPath      string `json:"folder_path"`
			RecallCmd       string `json:"recall_cmd"`
			SaveCmd         string `json:"save_cmd"`
			BridgeHarnesses *bool  `json:"bridge_harnesses"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		cfg := st.LoadConfig()
		cfg.Memory.Onboarded = true
		cfg.Memory.Mode = memory.NormalizeMode(a.Mode)
		cfg.Memory.WriteTarget = memory.NormalizeWriteTarget(a.WriteTarget)
		if a.FolderPath != "" {
			cfg.Memory.FolderPath = strings.TrimSpace(a.FolderPath)
		}
		if a.RecallCmd != "" {
			cfg.Memory.RecallCmd = strings.TrimSpace(a.RecallCmd)
		}
		if a.SaveCmd != "" {
			cfg.Memory.SaveCmd = strings.TrimSpace(a.SaveCmd)
		}
		if a.BridgeHarnesses != nil {
			cfg.Memory.BridgeHarnesses = *a.BridgeHarnesses
		} else {
			cfg.Memory.BridgeHarnesses = true
		}
		if err := st.SaveConfig(cfg); err != nil {
			return errResult(err)
		}
		room, _ := store.ResolveRoom(a.Room, a.Dir)
		br := memory.Open(st, room, "")
		return jsonResult(map[string]any{"config": cfg.Memory, "sources": br.Sources()})

	case "relay_mem_status":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, _ := store.ResolveRoom(a.Room, a.Dir)
		cfg := st.LoadConfig().Memory
		br := memory.Open(st, room, "")
		return jsonResult(map[string]any{
			"onboarded":      cfg.Onboarded,
			"mode":           memory.NormalizeMode(cfg.Mode),
			"write_target":   memory.NormalizeWriteTarget(cfg.WriteTarget),
			"sources":        br.Sources(),
			"detected_local": memory.DetectExisting(room.Dir, ""),
		})

	case "relay_mem_recall":
		var a struct {
			Room              string   `json:"room"`
			Dir               string   `json:"dir"`
			Query             string   `json:"query"`
			Path              string   `json:"path"`
			Tags              []string `json:"tags"`
			IncludeSuperseded bool     `json:"include_superseded"`
			Limit             int      `json:"limit"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, _ := store.ResolveRoom(a.Room, a.Dir)
		br := memory.Open(st, room, "")
		mctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		notes, err := br.Recall(mctx, memory.RecallQuery{
			Query:             a.Query,
			Path:              a.Path,
			Tags:              a.Tags,
			IncludeSuperseded: a.IncludeSuperseded,
			Limit:             a.Limit,
		})
		if err != nil {
			return errResult(err)
		}
		if notes == nil {
			notes = []memory.Note{}
		}
		return jsonResult(map[string]any{"notes": notes})

	case "relay_mem_save":
		var a struct {
			Room        string   `json:"room"`
			Dir         string   `json:"dir"`
			As          string   `json:"as"`
			ID          string   `json:"id"`
			Title       string   `json:"title"`
			Body        string   `json:"body"`
			Summary     string   `json:"summary"`
			Scope       string   `json:"scope"`
			Paths       []string `json:"paths"`
			Tags        []string `json:"tags"`
			ExpectedRev int      `json:"expected_rev"`
			Force       bool     `json:"force"`
			Append      bool     `json:"append"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		br := memory.Open(st, room, "")
		mctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		note, err := br.Save(mctx, memory.SaveRequest{
			ID:          a.ID,
			Title:       a.Title,
			Body:        a.Body,
			Summary:     a.Summary,
			Scope:       a.Scope,
			Paths:       a.Paths,
			Tags:        a.Tags,
			Author:      a.As,
			ExpectedRev: a.ExpectedRev,
			Force:       a.Force,
			Append:      a.Append,
		})
		if err != nil {
			return errResult(err)
		}
		_, _ = st.EmitMemoryEvent(room, a.As, "", "saved", note.ID, note.Title, note.Source)
		return jsonResult(note)

	case "relay_mem_supersede":
		var a struct {
			Room        string   `json:"room"`
			Dir         string   `json:"dir"`
			As          string   `json:"as"`
			OldID       string   `json:"old_id"`
			ID          string   `json:"id"`
			Title       string   `json:"title"`
			Body        string   `json:"body"`
			Summary     string   `json:"summary"`
			Paths       []string `json:"paths"`
			Tags        []string `json:"tags"`
			ExpectedRev int      `json:"expected_rev"`
			Force       bool     `json:"force"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		br := memory.Open(st, room, "")
		mctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		oldN, newN, err := br.Supersede(mctx, a.OldID, memory.SaveRequest{
			ID:          a.ID,
			Title:       a.Title,
			Body:        a.Body,
			Summary:     a.Summary,
			Paths:       a.Paths,
			Tags:        a.Tags,
			Author:      a.As,
			ExpectedRev: a.ExpectedRev,
			Force:       a.Force,
		})
		if err != nil {
			return errResult(err)
		}
		_, _ = st.EmitMemoryEvent(room, a.As, "", "superseded", newN.ID, fmt.Sprintf("%s (replaces %s)", newN.Title, oldN.ID), newN.Source)
		return jsonResult(map[string]any{"old": oldN, "new": newN})

	case "relay_log":
		var a struct {
			Room string `json:"room"`
			Dir  string `json:"dir"`
			Last int    `json:"last"`
		}
		if err := decodeArgs(rawArgs, &a); err != nil {
			return errResult(err)
		}
		room, err := store.ResolveRoom(a.Room, a.Dir)
		if err != nil {
			return errResult(err)
		}
		last := a.Last
		if last <= 0 {
			last = 20
		}
		evs, lastSeq, err := st.Log(room, last)
		if err != nil {
			return errResult(err)
		}
		if evs == nil {
			evs = []store.Event{}
		}
		return jsonResult(map[string]any{"room": room.ID, "events": evs, "last_seq": lastSeq})

	default:
		return errResult(fmt.Errorf("unknown tool %q", name))
	}
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func jsonResult(v any) toolCallResult {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errResult(err)
	}
	return toolCallResult{
		Content: []contentItem{{Type: "text", Text: string(b)}},
		IsError: false,
	}
}

func errResult(err error) toolCallResult {
	return toolCallResult{
		Content: []contentItem{{Type: "text", Text: err.Error()}},
		IsError: true,
	}
}

func toolDefinitions() []toolDefinition {
	roomProps := map[string]any{
		"room": map[string]any{"type": "string", "description": "Explicit room slug for cross-repo coordination"},
		"dir":  map[string]any{"type": "string", "description": "Directory path to resolve the room from (git root)"},
	}
	mergeProps := func(extra map[string]any) map[string]any {
		out := make(map[string]any, len(roomProps)+len(extra))
		for k, v := range roomProps {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	return []toolDefinition{
		{
			Name:        "relay_join",
			Description: "Join a relay coordination room and return the peer ID, active roster, and starting event cursor.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"name":    map[string]any{"type": "string", "description": "Short unique peer name"},
					"harness": map[string]any{"type": "string", "description": "Agent harness (claude, codex, antigravity, etc.)"},
					"model":   map[string]any{"type": "string", "description": "Model identifier"},
					"role":      map[string]any{"type": "string", "description": "Short role description"},
					"replace":   map[string]any{"type": "boolean", "description": "Replace an existing peer with the same name"},
					"rex_block": map[string]any{"type": "string", "description": "Optional Rex pane block ID (defaults to REX_BLOCK env)"},
				}),
			},
		},
		{
			Name:        "relay_leave",
			Description: "Leave a relay coordination room and emit a peer.left event.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"as": map[string]any{"type": "string", "description": "Peer ID leaving the room"},
				}),
				"required": []string{"as"},
			},
		},
		{
			Name:        "relay_who",
			Description: "List active peers in a relay room and the current sequence cursor.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": roomProps,
			},
		},
		{
			Name:        "relay_send",
			Description: "Send a direct message to a peer ID or broadcast to @all.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"from":         map[string]any{"type": "string", "description": "Sender peer ID"},
					"from_harness": map[string]any{"type": "string", "description": "Optional sender harness"},
					"to":           map[string]any{"type": "string", "description": "Target peer ID or @all"},
					"body":         map[string]any{"type": "string", "description": "Concise message text"},
					"kind":         map[string]any{"type": "string", "description": "msg | question | answer | handoff | status | done"},
					"no_reply":     map[string]any{"type": "boolean", "description": "Signal peers not to reply (prevents thank-you loops)"},
					"reply_to":     map[string]any{"type": "integer", "description": "Event sequence number being replied to"},
					"attachments":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "File paths referenced by the message"},
				}),
				"required": []string{"body"},
			},
		},
		{
			Name:        "relay_inbox",
			Description: "Non-blocking check for unread events targeting a peer.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"as":           map[string]any{"type": "string", "description": "Recipient peer ID"},
					"after":        map[string]any{"type": "integer", "description": "Optional cursor override (omit to use persisted cursor)"},
					"peek":         map[string]any{"type": "boolean", "description": "Do not advance the persisted cursor"},
					"types":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"include_self": map[string]any{"type": "boolean"},
				}),
			},
		},
		{
			Name:        "relay_wait",
			Description: "Wait until matching events arrive after cursor, or return status=timeout cleanly.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"as":           map[string]any{"type": "string", "description": "Recipient peer ID"},
					"after":        map[string]any{"type": "integer", "description": "Optional cursor override (omit to use persisted cursor)"},
					"timeout":      map[string]any{"type": "string", "description": "Go duration string (e.g. 60s, 5m)"},
					"types":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"include_self": map[string]any{"type": "boolean"},
				}),
			},
		},
		{
			Name:        "relay_ping",
			Description: "Send a liveness ping to a peer ID or @all.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"from": map[string]any{"type": "string", "description": "Sender peer ID"},
					"to":   map[string]any{"type": "string", "description": "Target peer ID or @all"},
				}),
			},
		},
		{
			Name:        "relay_pong",
			Description: "Respond to a liveness ping and refresh peer presence (restores pruned peers).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"as":   map[string]any{"type": "string", "description": "Peer ID responding alive"},
					"note": map[string]any{"type": "string", "description": "Optional status note"},
				}),
				"required": []string{"as"},
			},
		},
		{
			Name:        "relay_claim",
			Description: "Claim an advisory lock on a file or directory path in the room.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"as":    map[string]any{"type": "string", "description": "Owner peer ID"},
					"path":  map[string]any{"type": "string", "description": "File or directory path (trailing / for dir)"},
					"note":  map[string]any{"type": "string", "description": "Optional reason/task note"},
					"force": map[string]any{"type": "boolean", "description": "Override conflicting claim"},
				}),
				"required": []string{"as", "path"},
			},
		},
		{
			Name:        "relay_release",
			Description: "Release one or all advisory claims owned by a peer.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"as":   map[string]any{"type": "string", "description": "Owner peer ID"},
					"path": map[string]any{"type": "string", "description": "Claim path to release"},
					"all":  map[string]any{"type": "boolean", "description": "Release all claims held by peer"},
				}),
				"required": []string{"as"},
			},
		},
		{
			Name:        "relay_claims",
			Description: "List active advisory file/area claims in the room.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": roomProps,
			},
		},
		{
			Name:        "relay_pin_set",
			Description: "Pin a shared key/value context entry to the room.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"from":  map[string]any{"type": "string", "description": "Author peer ID"},
					"key":   map[string]any{"type": "string", "description": "Short key slug"},
					"value": map[string]any{"type": "string", "description": "Pinned value"},
				}),
				"required": []string{"key", "value"},
			},
		},
		{
			Name:        "relay_pin_delete",
			Description: "Delete a pinned key from the room.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"from": map[string]any{"type": "string", "description": "Author peer ID"},
					"key":  map[string]any{"type": "string", "description": "Pin key to remove"},
				}),
				"required": []string{"key"},
			},
		},
		{
			Name:        "relay_pins",
			Description: "List pinned context entries in the room.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": roomProps,
			},
		},
		{
			Name:        "relay_minamo_publish",
			Description: "Publish a rich Markdown event, question, or existing Relay seq to Minamo.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"title":     map[string]any{"type": "string", "description": "Event title"},
					"body":      map[string]any{"type": "string", "description": "Markdown description"},
					"kind":      map[string]any{"type": "string", "description": "msg|question|answer|handoff|status|done"},
					"seq":       map[string]any{"type": "integer", "description": "Publish an existing Relay event seq"},
					"attention": map[string]any{"type": "integer", "description": "0 or 1"},
					"question":  map[string]any{"type": "boolean", "description": "Attach a text question"},
				}),
			},
		},
		{
			Name:        "relay_minamo_board",
			Description: "Start, inspect, or end a live Minamo board for the Relay room.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"action": map[string]any{"type": "string", "description": "status|start|end"},
					"title":  map[string]any{"type": "string", "description": "Board title"},
					"until":  map[string]any{"type": "string", "description": "Optional RFC 3339 end time"},
				}),
			},
		},
		{
			Name:        "relay_minamo_page_sync",
			Description: "Create or update the Minamo live page for a Relay room or the multi-room hub.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"hub":    map[string]any{"type": "boolean", "description": "Sync the multi-room hub page"},
					"notify": map[string]any{"type": "boolean", "description": "Send one push notification"},
				}),
			},
		},
		{
			Name:        "relay_mem_init",
			Description: "Configure the Relay shared memory bridge (mode, write target, BYO folder, or CLI command adapter).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"mode":             map[string]any{"type": "string", "description": "bridge|relay-md|disabled"},
					"write_target":     map[string]any{"type": "string", "description": "relay-md|folder|command|none"},
					"folder_path":      map[string]any{"type": "string", "description": "BYO Markdown/Obsidian folder"},
					"recall_cmd":       map[string]any{"type": "string", "description": "Custom recall CLI command"},
					"save_cmd":         map[string]any{"type": "string", "description": "Custom save CLI command"},
					"bridge_harnesses": map[string]any{"type": "boolean", "description": "Read-only bridge for AGENTS.md/CLAUDE.md/.cursor/rules/Claude auto-memory"},
				}),
			},
		},
		{
			Name:        "relay_mem_status",
			Description: "Show shared memory bridge configuration, active sources, and detected native harness files.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": roomProps,
			},
		},
		{
			Name:        "relay_mem_recall",
			Description: "Recall shared memory notes across all bridged sources with path-glob and token ranking.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"query":              map[string]any{"type": "string", "description": "Search text"},
					"path":               map[string]any{"type": "string", "description": "File path to match against globs"},
					"tags":               map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"include_superseded": map[string]any{"type": "boolean"},
					"limit":              map[string]any{"type": "integer"},
				}),
			},
		},
		{
			Name:        "relay_mem_save",
			Description: "Save or append a note to the configured memory write target and emit memory.updated into the room.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"as":           map[string]any{"type": "string", "description": "Author peer ID"},
					"id":           map[string]any{"type": "string", "description": "Optional note slug ID"},
					"title":        map[string]any{"type": "string", "description": "Note title"},
					"body":         map[string]any{"type": "string", "description": "Markdown note body"},
					"summary":      map[string]any{"type": "string", "description": "Optional one-line summary"},
					"scope":        map[string]any{"type": "string", "description": "project|global"},
					"paths":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"tags":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"expected_rev": map[string]any{"type": "integer"},
					"force":        map[string]any{"type": "boolean"},
					"append":       map[string]any{"type": "boolean"},
				}),
				"required": []string{"body"},
			},
		},
		{
			Name:        "relay_mem_supersede",
			Description: "Supersede an outdated memory note with a new one and emit memory.updated into the room.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"as":           map[string]any{"type": "string"},
					"old_id":       map[string]any{"type": "string"},
					"id":           map[string]any{"type": "string"},
					"title":        map[string]any{"type": "string"},
					"body":         map[string]any{"type": "string"},
					"summary":      map[string]any{"type": "string"},
					"paths":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"tags":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"expected_rev": map[string]any{"type": "integer"},
					"force":        map[string]any{"type": "boolean"},
				}),
				"required": []string{"old_id", "title", "body"},
			},
		},
		{
			Name:        "relay_log",
			Description: "Read recent events from a relay room transcript.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": mergeProps(map[string]any{
					"last": map[string]any{"type": "integer", "description": "Number of recent events (default 20)"},
				}),
			},
		},
	}
}
