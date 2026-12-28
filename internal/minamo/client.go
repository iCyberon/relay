package minamo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/icyberon/relay/internal/store"
)

const (
	DefaultAPIURL      = "https://api.minamo.live"
	KeychainService    = "Minamo MCP"
	mcpProtocolVersion = "2025-11-25"
	maxResponseBytes   = 2 << 20
)

type ResolvedKey struct {
	Key    string `json:"-"`
	Source string `json:"source"`
	Kind   string `json:"kind,omitempty"`
	APIURL string `json:"api_url"`
}

func ValidateAPIURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultAPIURL, nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("invalid Minamo API URL %q: %w", s, err)
	}
	if u.User != nil {
		return "", errors.New("Minamo API URL must not include credentials")
	}
	if u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid Minamo API URL %q: scheme and host required", s)
	}
	host := strings.ToLower(u.Hostname())
	isLoopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		if !isLoopback {
			return "", fmt.Errorf("Minamo API URL must use HTTPS (except localhost): %q", s)
		}
	default:
		return "", fmt.Errorf("Minamo API URL scheme must be https (or http on localhost): %q", s)
	}
	if p := strings.TrimSuffix(u.Path, "/"); p != "" {
		return "", fmt.Errorf("Minamo API URL must be an origin without path: %q", s)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("Minamo API URL must not include query or fragment: %q", s)
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host, nil
}

func keyKind(k string) string {
	if k == "" {
		return ""
	}
	if strings.HasPrefix(k, "mn_mcp_") {
		return "mcp"
	}
	return "stream"
}

var lookupSavedKey = defaultLookupSavedKey

func defaultLookupSavedKey(apiURL string) (string, string) {
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", KeychainService, "-a", apiURL, "-w").Output()
		if err != nil {
			return "", ""
		}
		k := strings.TrimSpace(string(out))
		if k == "" {
			return "", ""
		}
		return k, "keychain"
	}
	if runtime.GOOS == "windows" {
		return "", ""
	}
	u, err := url.Parse(apiURL)
	if err != nil || u.Host == "" {
		return "", ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", ""
	}
	p := filepath.Join(home, ".config", "minamo", strings.ReplaceAll(u.Host, ":", "_")+".key")
	b, err := os.ReadFile(p)
	if err != nil {
		return "", ""
	}
	k := strings.TrimSpace(string(b))
	if k == "" {
		return "", ""
	}
	return k, "file"
}

func ResolveKey(cfg store.MinamoConfig) (ResolvedKey, error) {
	rawURL := strings.TrimSpace(cfg.APIURL)
	if rawURL == "" {
		rawURL = strings.TrimSpace(os.Getenv("MINAMO_API_URL"))
	}
	apiURL, err := ValidateAPIURL(rawURL)
	if err != nil {
		return ResolvedKey{}, err
	}

	if k := strings.TrimSpace(os.Getenv("MINAMO_KEY")); k != "" {
		return ResolvedKey{Key: k, Source: "env", Kind: keyKind(k), APIURL: apiURL}, nil
	}
	if k := strings.TrimSpace(cfg.Key); k != "" {
		return ResolvedKey{Key: k, Source: "config", Kind: keyKind(k), APIURL: apiURL}, nil
	}
	if os.Getenv("RELAY_MINAMO_NO_KEYCHAIN") != "1" {
		if k, src := lookupSavedKey(apiURL); k != "" {
			return ResolvedKey{Key: k, Source: src, Kind: keyKind(k), APIURL: apiURL}, nil
		}
	}
	return ResolvedKey{Source: "none", APIURL: apiURL}, nil
}

type Client struct {
	APIURL   string
	Key      string
	Kind     string
	StreamID string
	HTTP     *http.Client
	reqSeq   atomic.Int64
}

func NewClient(resolved ResolvedKey, streamID string) *Client {
	return &Client{
		APIURL:   strings.TrimSuffix(resolved.APIURL, "/"),
		Key:      resolved.Key,
		Kind:     resolved.Kind,
		StreamID: strings.TrimSpace(streamID),
		HTTP: &http.Client{
			Timeout: 15 * time.Second,
			// Refuse redirects so bearer keys never leak to another origin.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return errors.New("refusing redirect")
			},
		},
	}
}

func (c *Client) redact(s string) string {
	if c.Key == "" {
		return s
	}
	return strings.ReplaceAll(s, c.Key, "[key]")
}

func (c *Client) requireMCP() error {
	if c.Key == "" {
		return errors.New("no Minamo key configured (set MINAMO_KEY or run minamo-connect)")
	}
	if c.Kind != "mcp" {
		return errors.New("this operation requires an mn_mcp_ key with publishing permission")
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, fullURL string, headers map[string]string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
	if err != nil {
		return 0, errors.New(c.redact(err.Error()))
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("minamo request failed: %s", c.redact(err.Error()))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("read minamo response: %s", c.redact(err.Error()))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(raw)
		if msg != "" {
			return resp.StatusCode, fmt.Errorf("minamo answered %d: %s", resp.StatusCode, c.redact(msg))
		}
		return resp.StatusCode, fmt.Errorf("minamo answered %d", resp.StatusCode)
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode minamo response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

func extractErrorMessage(raw []byte) string {
	var env struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &env); err == nil && strings.TrimSpace(env.Error) != "" {
		return strings.TrimSpace(env.Error)
	}
	s := strings.Join(strings.Fields(string(raw)), " ")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func (c *Client) callTool(ctx context.Context, name string, args map[string]any, out any) error {
	if err := c.requireMCP(); err != nil {
		return err
	}
	if args == nil {
		args = map[string]any{}
	}
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      c.reqSeq.Add(1),
		"method":  "tools/call",
		"params": map[string]any{
			"name":      name,
			"arguments": args,
		},
	}
	var rpc struct {
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Result *struct {
			IsError           bool            `json:"isError"`
			StructuredContent json.RawMessage `json:"structuredContent"`
			Content           []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	_, err := c.doJSON(ctx, http.MethodPost, c.APIURL+"/mcp", map[string]string{
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": mcpProtocolVersion,
	}, payload, &rpc)
	if err != nil {
		return err
	}
	if rpc.Error != nil {
		return fmt.Errorf("minamo mcp %s: %s", name, c.redact(rpc.Error.Message))
	}
	if rpc.Result == nil {
		return fmt.Errorf("minamo mcp %s: empty result", name)
	}
	text := ""
	for _, part := range rpc.Result.Content {
		if part.Type == "text" {
			text = part.Text
			break
		}
	}
	if rpc.Result.IsError {
		if text == "" {
			text = "tool call failed"
		}
		return fmt.Errorf("minamo %s: %s", name, c.redact(text))
	}
	if out == nil {
		return nil
	}
	if len(rpc.Result.StructuredContent) > 0 && string(rpc.Result.StructuredContent) != "null" {
		return json.Unmarshal(rpc.Result.StructuredContent, out)
	}
	if text == "" {
		return nil
	}
	return json.Unmarshal([]byte(text), out)
}

func (c *Client) EnsureAgentStream(ctx context.Context) (string, error) {
	if c.StreamID != "" {
		return c.StreamID, nil
	}
	var res struct {
		ID string `json:"id"`
	}
	if err := c.callTool(ctx, "ensure_agent_stream", map[string]any{}, &res); err != nil {
		return "", err
	}
	if res.ID == "" {
		return "", errors.New("ensure_agent_stream returned empty stream id")
	}
	c.StreamID = res.ID
	return res.ID, nil
}

type QuestionOption struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

type Question struct {
	Kind        string           `json:"kind"`
	Options     []QuestionOption `json:"options,omitempty"`
	Multiple    bool             `json:"multiple,omitempty"`
	Other       bool             `json:"other,omitempty"`
	Placeholder string           `json:"placeholder,omitempty"`
}

type EventPayload struct {
	StreamID string         `json:"streamId,omitempty"`
	ID       string         `json:"id"`
	Data     map[string]any `json:"data"`
	Question *Question      `json:"question,omitempty"`
	Resolves []string       `json:"resolves,omitempty"`
}

type PublishResult struct {
	EventID       string `json:"event_id,omitempty"`
	ExternalID    string `json:"external_id"`
	StreamID      string `json:"stream_id,omitempty"`
	Duplicate     bool   `json:"duplicate,omitempty"`
	ResolvedCount int    `json:"resolved_count,omitempty"`
}

func (c *Client) PublishEvent(ctx context.Context, ev EventPayload) (PublishResult, error) {
	if c.Key == "" {
		return PublishResult{}, errors.New("no Minamo key configured")
	}
	if c.Kind == "mcp" {
		sid := ev.StreamID
		if sid == "" {
			var err error
			sid, err = c.EnsureAgentStream(ctx)
			if err != nil {
				return PublishResult{}, err
			}
		}
		args := map[string]any{
			"streamId": sid,
			"id":       ev.ID,
			"data":     ev.Data,
		}
		if ev.Question != nil {
			args["question"] = ev.Question
		}
		if len(ev.Resolves) > 0 {
			args["resolves"] = ev.Resolves
		}
		var raw struct {
			ID            string `json:"id"`
			EventID       string `json:"eventId"`
			Duplicate     bool   `json:"duplicate"`
			ResolvedCount int    `json:"resolvedCount"`
			Event         *struct {
				ID       string `json:"id"`
				StreamID string `json:"streamId"`
			} `json:"event"`
		}
		if err := c.callTool(ctx, "publish_event", args, &raw); err != nil {
			return PublishResult{}, err
		}
		id := raw.EventID
		if id == "" {
			id = raw.ID
		}
		if id == "" && raw.Event != nil {
			id = raw.Event.ID
		}
		return PublishResult{
			EventID:       id,
			ExternalID:    ev.ID,
			StreamID:      sid,
			Duplicate:     raw.Duplicate,
			ResolvedCount: raw.ResolvedCount,
		}, nil
	}

	if ev.StreamID == "" && c.StreamID != "" {
		ev.StreamID = c.StreamID
	}
	var raw struct {
		Duplicate     bool `json:"duplicate"`
		ResolvedCount int  `json:"resolvedCount"`
		Event         *struct {
			ID       string `json:"id"`
			StreamID string `json:"streamId"`
		} `json:"event"`
	}
	if _, err := c.doJSON(ctx, http.MethodPost, c.APIURL+"/v1/events", nil, ev, &raw); err != nil {
		return PublishResult{}, err
	}
	res := PublishResult{
		ExternalID:    ev.ID,
		StreamID:      ev.StreamID,
		Duplicate:     raw.Duplicate,
		ResolvedCount: raw.ResolvedCount,
	}
	if raw.Event != nil {
		res.EventID = raw.Event.ID
		if raw.Event.StreamID != "" {
			res.StreamID = raw.Event.StreamID
		}
	}
	return res, nil
}

type AnswerChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Answer struct {
	Kind       string         `json:"kind"`
	ActionID   string         `json:"actionId,omitempty"`
	Label      string         `json:"label,omitempty"`
	Choices    []AnswerChoice `json:"choices,omitempty"`
	Text       string         `json:"text,omitempty"`
	AnsweredBy string         `json:"answeredBy"`
	AnsweredAt string         `json:"answeredAt"`
}

type AnswerResponse struct {
	Status     string  `json:"status"`
	EventID    string  `json:"eventId"`
	ExternalID string  `json:"externalId"`
	Answer     *Answer `json:"answer,omitempty"`
}

func (c *Client) GetAnswer(ctx context.Context, streamID, externalID string, waitSeconds int) (AnswerResponse, error) {
	if waitSeconds < 0 {
		waitSeconds = 0
	}
	if waitSeconds > 25 {
		waitSeconds = 25
	}
	if c.Kind == "mcp" {
		sid := streamID
		if sid == "" {
			var err error
			sid, err = c.EnsureAgentStream(ctx)
			if err != nil {
				return AnswerResponse{}, err
			}
		}
		var out AnswerResponse
		err := c.callTool(ctx, "get_answer", map[string]any{
			"streamId":    sid,
			"id":          externalID,
			"waitSeconds": waitSeconds,
		}, &out)
		return out, err
	}

	q := url.Values{}
	if streamID == "" {
		streamID = c.StreamID
	}
	if streamID != "" {
		q.Set("streamId", streamID)
	}
	q.Set("id", externalID)
	q.Set("wait", strconv.Itoa(waitSeconds))
	var out AnswerResponse
	_, err := c.doJSON(ctx, http.MethodGet, c.APIURL+"/v1/events/answer?"+q.Encode(), nil, nil, &out)
	return out, err
}

type Board struct {
	ID       string           `json:"id"`
	Title    string           `json:"title"`
	Key      string           `json:"key,omitempty"`
	Revision int              `json:"revision"`
	State    string           `json:"state"`
	Until    string           `json:"until,omitempty"`
	Tiles    []map[string]any `json:"tiles,omitempty"`
}

type BoardCreateRequest struct {
	StreamID string           `json:"streamId"`
	Title    string           `json:"title"`
	Key      string           `json:"key,omitempty"`
	Until    string           `json:"until,omitempty"`
	Tiles    []map[string]any `json:"tiles"`
}

func (c *Client) CreateBoard(ctx context.Context, req BoardCreateRequest) (Board, error) {
	sid := req.StreamID
	if sid == "" {
		var err error
		sid, err = c.EnsureAgentStream(ctx)
		if err != nil {
			return Board{}, err
		}
	}
	args := map[string]any{
		"streamId": sid,
		"title":    req.Title,
		"tiles":    req.Tiles,
	}
	if req.Key != "" {
		args["key"] = req.Key
	}
	if req.Until != "" {
		args["until"] = req.Until
	}
	var out struct {
		Board Board `json:"board"`
	}
	if err := c.callTool(ctx, "create_board", args, &out); err != nil {
		return Board{}, err
	}
	return out.Board, nil
}

func (c *Client) UpdateBoard(ctx context.Context, boardID string, revision int, title, until *string, tiles []map[string]any) (Board, error) {
	args := map[string]any{
		"boardId":  boardID,
		"revision": revision,
	}
	if title != nil {
		args["title"] = *title
	}
	if until != nil {
		args["until"] = *until
	}
	if tiles != nil {
		args["tiles"] = tiles
	}
	var out struct {
		Board Board `json:"board"`
	}
	if err := c.callTool(ctx, "update_board", args, &out); err != nil {
		return Board{}, err
	}
	return out.Board, nil
}

func (c *Client) EndBoard(ctx context.Context, boardID string) (Board, error) {
	var out struct {
		Board Board `json:"board"`
	}
	if err := c.callTool(ctx, "end_board", map[string]any{"boardId": boardID}, &out); err != nil {
		return Board{}, err
	}
	return out.Board, nil
}

func (c *Client) ListBoards(ctx context.Context, streamID, key string, includeEnded bool) ([]Board, error) {
	args := map[string]any{}
	if streamID != "" {
		args["streamId"] = streamID
	}
	if key != "" {
		args["key"] = key
	}
	if includeEnded {
		args["includeEnded"] = true
	}
	var out struct {
		Boards []Board `json:"boards"`
	}
	if err := c.callTool(ctx, "list_boards", args, &out); err != nil {
		return nil, err
	}
	return out.Boards, nil
}

type PageWarning struct {
	Rule    string `json:"rule"`
	Message string `json:"message"`
	Where   string `json:"where"`
}

type PageSectionInfo struct {
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
	Shared   bool   `json:"shared"`
}

type PageMeta struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	ViewVersion int    `json:"viewVersion"`
}

type PageCreateRequest struct {
	Title    string                     `json:"title"`
	Icon     string                     `json:"icon,omitempty"`
	Color    string                     `json:"color,omitempty"`
	View     PageViewPayload            `json:"view"`
	Sections map[string]PageSectionData `json:"sections"`
}

type PageViewPayload struct {
	HTML   string          `json:"html"`
	Schema json.RawMessage `json:"schema,omitempty"`
}

type PageSectionData struct {
	Doc    map[string]any `json:"doc"`
	Shared *bool          `json:"shared,omitempty"`
}

type PageCreateResponse struct {
	Page     PageMeta          `json:"page"`
	Sections []PageSectionInfo `json:"sections"`
	Warnings []PageWarning     `json:"warnings"`
}

type PageOp struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value,omitempty"`
}

type PageWriteRequest struct {
	Section    string   `json:"section"`
	Ops        []PageOp `json:"ops"`
	IfRevision *int64   `json:"ifRevision,omitempty"`
	Summary    string   `json:"summary"`
	Notify     bool     `json:"notify,omitempty"`
}

type PageWriteResponse struct {
	Changed  bool            `json:"changed"`
	Section  PageSectionInfo `json:"section"`
	Warnings []PageWarning   `json:"warnings"`
}

type PageGetResponse struct {
	Page     PageMeta          `json:"page"`
	Sections []PageSectionInfo `json:"sections"`
}

type PageComment struct {
	ID         string `json:"id"`
	ParentID   string `json:"parentId,omitempty"`
	Anchor     string `json:"anchor,omitempty"`
	AuthorKind string `json:"authorKind"`
	AuthorName string `json:"authorName"`
	Text       string `json:"text"`
	CreatedAt  string `json:"createdAt"`
}

type PageCommentsResponse struct {
	Comments []PageComment `json:"comments"`
	Next     string        `json:"next"`
	More     bool          `json:"more"`
}

func (c *Client) CreatePage(ctx context.Context, req PageCreateRequest) (PageCreateResponse, error) {
	if err := c.requireMCP(); err != nil {
		return PageCreateResponse{}, err
	}
	var out PageCreateResponse
	_, err := c.doJSON(ctx, http.MethodPost, c.APIURL+"/v1/agent/pages", nil, req, &out)
	return out, err
}

func (c *Client) GetPage(ctx context.Context, pageID string) (PageGetResponse, error) {
	if err := c.requireMCP(); err != nil {
		return PageGetResponse{}, err
	}
	var out PageGetResponse
	_, err := c.doJSON(ctx, http.MethodGet, c.APIURL+"/v1/agent/pages/"+url.PathEscape(pageID), nil, nil, &out)
	return out, err
}

func (c *Client) WritePageData(ctx context.Context, pageID string, req PageWriteRequest) (PageWriteResponse, int, error) {
	if err := c.requireMCP(); err != nil {
		return PageWriteResponse{}, 0, err
	}
	var out PageWriteResponse
	code, err := c.doJSON(ctx, http.MethodPost, c.APIURL+"/v1/agent/pages/"+url.PathEscape(pageID)+"/data", nil, req, &out)
	return out, code, err
}

func (c *Client) ListPageComments(ctx context.Context, pageID, after string) (PageCommentsResponse, error) {
	if err := c.requireMCP(); err != nil {
		return PageCommentsResponse{}, err
	}
	u := c.APIURL + "/v1/agent/pages/" + url.PathEscape(pageID) + "/comments"
	if after != "" {
		u += "?after=" + url.QueryEscape(after)
	}
	var out PageCommentsResponse
	_, err := c.doJSON(ctx, http.MethodGet, u, nil, nil, &out)
	return out, err
}

func (c *Client) ReplyPageComment(ctx context.Context, pageID, parentID, text string) (PageComment, error) {
	if err := c.requireMCP(); err != nil {
		return PageComment{}, err
	}
	var out PageComment
	_, err := c.doJSON(ctx, http.MethodPost, c.APIURL+"/v1/agent/pages/"+url.PathEscape(pageID)+"/comments", nil, map[string]any{
		"parentId": parentID,
		"text":     text,
	}, &out)
	return out, err
}
