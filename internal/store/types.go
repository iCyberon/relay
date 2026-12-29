package store

import (
	"errors"
	"time"
)

var ErrTimeout = errors.New("wait timed out")

var ErrPeerNotFound = errors.New("peer not found")

var ErrClaimConflict = errors.New("path already claimed")

const (
	EventTypeMsg        = "msg"
	EventTypePeerJoined = "peer.joined"
	EventTypePeerLeft   = "peer.left"
	EventTypePeerPing   = "peer.ping"
	EventTypePeerPong   = "peer.pong"
	EventTypeClaim      = "claim"
	EventTypeRelease    = "release"
	EventTypePin           = "pin"
	EventTypeStatus        = "status"
	EventTypeMemoryUpdated = "memory.updated"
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
	RexBlock   string    `json:"rex_block,omitempty"`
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
	LastMessage      *Event      `json:"last_message,omitempty"`
	NeedsAttention   bool        `json:"needs_attention,omitempty"`
	RecentTimestamps []time.Time `json:"recent_timestamps,omitempty"`
	OpenQuestions    []Event     `json:"open_questions,omitempty"`
}

type JoinRequest struct {
	Name    string
	Harness string
	Model   string
	Role    string
	Dir      string
	Replace  bool
	RexBlock string
}

type Claim struct {
	Path         string    `json:"path"`
	Owner        string    `json:"owner"`
	OwnerHarness string    `json:"owner_harness,omitempty"`
	Note         string    `json:"note,omitempty"`
	ClaimedAt    time.Time `json:"claimed_at"`
}

type ClaimRequest struct {
	Path  string
	Owner string
	Note  string
	Force bool
}

type ClaimResult struct {
	Claim    Claim  `json:"claim"`
	Conflict *Claim `json:"conflict,omitempty"`
}

type Pin struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	Author    string    `json:"author,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

type MinamoConfig struct {
	Enabled  bool   `json:"enabled,omitempty"`
	APIURL   string `json:"api_url,omitempty"`
	StreamID string `json:"stream_id,omitempty"`
	Key      string `json:"key,omitempty"`
	Mode     string `json:"mode,omitempty"`
}

type MemoryConfig struct {
	Onboarded       bool   `json:"onboarded"`
	Mode            string `json:"mode,omitempty"`
	WriteTarget     string `json:"write_target,omitempty"`
	FolderPath      string `json:"folder_path,omitempty"`
	RecallCmd       string `json:"recall_cmd,omitempty"`
	SaveCmd         string `json:"save_cmd,omitempty"`
	BridgeHarnesses bool   `json:"bridge_harnesses"`
	MaxDigestLines  int    `json:"max_digest_lines,omitempty"`
	MaxDigestBytes  int    `json:"max_digest_bytes,omitempty"`
}

type GUIConfig struct {
	Mode          string `json:"mode,omitempty"`
	LaunchDefault string `json:"launch_default,omitempty"`
}

func NormalizeGUIMode(mode string) string {
	if mode == "menubar" || mode == "tray" {
		return "menubar"
	}
	return "window"
}

func NormalizeLaunchDefault(v string) string {
	switch v {
	case "tui", "gui":
		return v
	default:
		return "auto"
	}
}

type StoreConfig struct {
	AutoClean       bool         `json:"auto_clean"`
	CleanOlderThan  string       `json:"clean_older_than"`
	LastCleanPrompt time.Time    `json:"last_clean_prompt,omitempty"`
	LastAutoClean   time.Time    `json:"last_auto_clean,omitempty"`
	Minamo          MinamoConfig `json:"minamo,omitempty"`
	Memory          MemoryConfig `json:"memory,omitempty"`
	GUI             GUIConfig    `json:"gui,omitempty"`
}

type CleanOptions struct {
	OlderThan    time.Duration
	IncludeEmpty bool
	DryRun       bool
}

type CleanResult struct {
	Removed []RoomSummary `json:"removed"`
	Kept    int           `json:"kept"`
	DryRun  bool          `json:"dry_run"`
}

type CleanupAdvice struct {
	StaleCount  int    `json:"stale_count"`
	OlderThan   string `json:"older_than"`
	AutoClean   bool   `json:"auto_clean"`
	AutoCleaned int    `json:"auto_cleaned,omitempty"`
	Suggest     bool   `json:"suggest"`
	Message     string `json:"message,omitempty"`
}

type JoinResult struct {
	Peer   Peer     `json:"peer"`
	Room   RoomMeta `json:"room"`
	Peers  []Peer   `json:"peers"`
	Cursor int64    `json:"cursor"`
	Claims []Claim  `json:"claims,omitempty"`
	Pins   []Pin    `json:"pins,omitempty"`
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
