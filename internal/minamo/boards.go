package minamo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/store"
)

func BoardKeyForRoom(room store.RoomMeta) string {
	var b strings.Builder
	b.WriteString("relay-")
	src := room.ID
	if src == "" {
		src = room.Name
	}
	for _, r := range src {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == ':' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
		if b.Len() >= 80 {
			break
		}
	}
	return b.String()
}

func RoomBoardTiles(key string) []map[string]any {
	return []map[string]any{
		{
			"id":    "steps",
			"kind":  "steps",
			"width": "half",
		},
		{
			"id":    "updates",
			"kind":  "insight",
			"width": "half",
			"insight": map[string]any{
				"id":   "updates",
				"name": "Updates",
				"view": "metric",
				"query": map[string]any{
					"window": map[string]any{"all": true},
					"where":  []any{"eq", map[string]any{"f": "board"}, key},
					"measures": []any{
						map[string]any{"name": "value", "op": "count"},
					},
				},
			},
			"catalog": []map[string]any{
				{"path": "board", "type": "text", "label": "Board"},
			},
		},
		{
			"id":    "questions",
			"kind":  "questions",
			"width": "full",
		},
		{
			"id":    "latest",
			"kind":  "latest",
			"width": "full",
		},
	}
}

func StartRoomBoard(ctx context.Context, client *Client, st *store.Store, room store.RoomMeta, title, until string) (Board, RoomState, error) {
	rs := LoadRoomState(st, room.ID)
	sid := rs.StreamID
	if sid == "" {
		sid = client.StreamID
	}
	if sid == "" {
		var err error
		sid, err = client.EnsureAgentStream(ctx)
		if err != nil {
			return Board{}, rs, err
		}
	}
	key := BoardKeyForRoom(room)
	t := strings.TrimSpace(title)
	if t == "" {
		name := room.Name
		if name == "" {
			name = room.ID
		}
		t = clipRunes("Relay · "+name, 80)
	}

	b, err := client.CreateBoard(ctx, BoardCreateRequest{
		StreamID: sid,
		Title:    t,
		Key:      key,
		Until:    strings.TrimSpace(until),
		Tiles:    RoomBoardTiles(key),
	})
	if err != nil {
		return Board{}, rs, err
	}

	rs.StreamID = sid
	rs.BoardID = b.ID
	rs.BoardKey = b.Key
	if rs.BoardKey == "" {
		rs.BoardKey = key
	}
	rs.BoardRevision = b.Revision
	rs.BoardState = b.State
	if rs.BoardState == "" {
		rs.BoardState = "live"
	}
	if err := SaveRoomState(st, room.ID, rs); err != nil {
		return b, rs, err
	}

	peers, _, _ := st.Who(room)
	claims, _ := st.Claims(room)
	seed := EventPayload{
		StreamID: sid,
		ID:       fmt.Sprintf("relay:%s:board:%d", room.ID, time.Now().Unix()),
		Data: map[string]any{
			"timestamp":   time.Now().UTC().Format(time.RFC3339),
			"title":       fmt.Sprintf("Started Relay board: %s", room.Name),
			"description": fmt.Sprintf("Tracking room **%s** (`%s`) with %d active peer(s) and %d claim(s).", room.Name, room.ID, len(peers), len(claims)),
			"status":      "active",
			"project":     room.Name,
			"taskId":      room.ID,
			"agent":       "relay",
			"attention":   0,
			"board":       rs.BoardKey,
			"steps":       BuildBoardSteps(peers, claims, store.Event{}),
		},
	}
	_, _ = client.PublishEvent(ctx, seed)
	return b, rs, nil
}

func EndRoomBoard(ctx context.Context, client *Client, st *store.Store, room store.RoomMeta) (Board, RoomState, error) {
	rs := LoadRoomState(st, room.ID)
	if rs.BoardID == "" {
		return Board{}, rs, errors.New("no active Minamo board recorded for this room")
	}
	b, err := client.EndBoard(ctx, rs.BoardID)
	if err != nil {
		return Board{}, rs, err
	}
	rs.BoardState = b.State
	if rs.BoardState == "" {
		rs.BoardState = "ended"
	}
	if b.Revision > 0 {
		rs.BoardRevision = b.Revision
	}
	_ = SaveRoomState(st, room.ID, rs)
	return b, rs, nil
}
