package store

import (
	"errors"
	"time"
)

var ErrTimeout = errors.New("wait timed out")

var ErrPeerNotFound = errors.New("peer not found")

const (
	EventTypeMsg        = "msg"
	EventTypePeerJoined = "peer.joined"
	EventTypePeerLeft   = "peer.left"
	EventTypePeerPing   = "peer.ping"
	EventTypePeerPong   = "peer.pong"
	EventTypeStatus     = "status"
)

const (
	KindMsg      = "msg"
	KindQuestion = "question"
	KindAnswer   = "answer"
	KindHandoff  = "handoff"
	KindStatus   = "status"
	KindDone     = "done"
)

const (
	StatusActive  = "active"
	StatusWaiting = "waiting"
	StatusIdle    = "idle"
	StatusPinged  = "pinged"
)

type RoomMeta struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Dir       string    `json:"dir,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Peer struct {
	ID         string    `json:"id"`
	Harness    string    `json:"harness"`
	Model      string    `json:"model,omitempty"`
	Role       string    `json:"role,omitempty"`
	Dir        string    `json:"dir,omitempty"`
	Status     string    `json:"status"`
	WaitPID    int       `json:"wait_pid,omitempty"`
	JoinedAt   time.Time `json:"joined_at"`
	LastSeen   time.Time `json:"last_seen"`
	LastSeq    int64     `json:"last_seq"`
	PingSentAt time.Time `json:"ping_sent_at,omitempty"`
	PingSeq    int64     `json:"ping_seq,omitempty"`
}

type Event struct {
	Seq         int64             `json:"seq"`
	Timestamp   time.Time         `json:"ts"`
	Type        string            `json:"type"`
	From        string            `json:"from"`
	FromHarness string            `json:"from_harness,omitempty"`
	To          string            `json:"to,omitempty"`
	Kind        string            `json:"kind,omitempty"`
	NoReply     bool              `json:"no_reply,omitempty"`
	ReplyTo     int64             `json:"reply_to,omitempty"`
	Attachments []string          `json:"attachments,omitempty"`
	Body        string            `json:"body,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

type RoomSummary struct {
	Meta             RoomMeta    `json:"meta"`
	ActivePeers      int         `json:"active_peers"`
	TotalEvents      int64       `json:"total_events"`
	LastActivity     time.Time   `json:"last_activity"`
	Peers            []Peer      `json:"peers,omitempty"`
	LastEvent        *Event      `json:"last_event,omitempty"`
	NeedsAttention   bool        `json:"needs_attention,omitempty"`
	RecentTimestamps []time.Time `json:"recent_timestamps,omitempty"`
}

type JoinRequest struct {
	Name    string
	Harness string
	Model   string
	Role    string
	Dir     string
	Replace bool
}

type JoinResult struct {
	Peer   Peer   `json:"peer"`
	Room   RoomMeta `json:"room"`
	Peers  []Peer `json:"peers"`
	Cursor int64  `json:"cursor"`
}

type SendRequest struct {
	From        string
	FromHarness string
	To          string
	Kind        string
	NoReply     bool
	ReplyTo     int64
	Attachments []string
	Body        string
	Meta        map[string]string
}

type InboxOptions struct {
	As          string
	After       int64 // < 0 loads persisted cursor
	Peek        bool
	Types       []string
	IncludeSelf bool
}

type WaitOptions struct {
	As          string
	After       int64 // < 0 loads persisted cursor
	Timeout     time.Duration
	Types       []string
	IncludeSelf bool
}
