package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/harness"
)

const (
	metaFile   = "meta.json"
	stateFile  = "state.json"
	peersFile  = "peers.json"
	eventsFile = "events.jsonl"
	cursorsDir = "cursors"
)

type roomState struct {
	LastSeq int64 `json:"last_seq"`
}

type cursorState struct {
	Seq       int64     `json:"seq"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Store struct {
	BaseDir           string
	PeerTTL           time.Duration
	PingAfter         time.Duration
	PingGrace         time.Duration
	HeartbeatInterval time.Duration
}

func New(baseDir string) *Store {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = DefaultStoreDir()
	}
	return &Store{
		BaseDir:           baseDir,
		PeerTTL:           DefaultPeerTTL(),
		PingAfter:         DefaultPingAfter(),
		PingGrace:         DefaultPingGrace(),
		HeartbeatInterval: 30 * time.Second,
	}
}

func (s *Store) livenessWindows() (time.Duration, time.Duration) {
	defAfter := DefaultPingAfter()
	defGrace := DefaultPingGrace()
	defTTL := DefaultPeerTTL()
	if s.PeerTTL > 0 && s.PeerTTL != defTTL && s.PingAfter == defAfter && s.PingGrace == defGrace {
		after := s.PeerTTL * 2 / 3
		grace := s.PeerTTL - after
		if after <= 0 {
			after = s.PeerTTL
		}
		if grace <= 0 {
			grace = s.PeerTTL
		}
		return after, grace
	}
	after := s.PingAfter
	if after <= 0 {
		after = defAfter
	}
	grace := s.PingGrace
	if grace <= 0 {
		grace = defGrace
	}
	return after, grace
}

func (s *Store) RoomPath(roomID string) string {
	return filepath.Join(s.BaseDir, "rooms", roomID)
}

func (s *Store) ensureRoomDirs(roomPath string) error {
	return os.MkdirAll(filepath.Join(roomPath, cursorsDir), 0o755)
}

func (s *Store) ensureMetaLocked(roomPath string, room RoomMeta) (RoomMeta, error) {
	if err := s.ensureRoomDirs(roomPath); err != nil {
		return RoomMeta{}, err
	}
	p := filepath.Join(roomPath, metaFile)
	var existing RoomMeta
	if err := readJSON(p, &existing); err == nil && existing.ID != "" {
		if existing.Dir == "" && room.Dir != "" {
			existing.Dir = room.Dir
			_ = writeJSONAtomic(p, existing)
		}
		return existing, nil
	}
	if room.CreatedAt.IsZero() {
		room.CreatedAt = time.Now().UTC()
	}
	if err := writeJSONAtomic(p, room); err != nil {
		return RoomMeta{}, err
	}
	return room, nil
}

func (s *Store) readStateLocked(roomPath string) roomState {
	var st roomState
	_ = readJSON(filepath.Join(roomPath, stateFile), &st)
	return st
}

func (s *Store) writeStateLocked(roomPath string, st roomState) error {
	return writeJSONAtomic(filepath.Join(roomPath, stateFile), st)
}

func (s *Store) readPeersLocked(roomPath string) map[string]Peer {
	var peers map[string]Peer
	if err := readJSON(filepath.Join(roomPath, peersFile), &peers); err != nil || peers == nil {
		return make(map[string]Peer)
	}
	return peers
}

func (s *Store) writePeersLocked(roomPath string, peers map[string]Peer) error {
	return writeJSONAtomic(filepath.Join(roomPath, peersFile), peers)
}

func (s *Store) appendEventLocked(roomPath string, st *roomState, ev Event) (Event, error) {
	st.LastSeq++
	ev.Seq = st.LastSeq
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}

	line, err := json.Marshal(ev)
	if err != nil {
		return Event{}, fmt.Errorf("marshal event: %w", err)
	}
	line = append(line, '\n')

	f, err := os.OpenFile(filepath.Join(roomPath, eventsFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return Event{}, fmt.Errorf("open events log: %w", err)
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return Event{}, fmt.Errorf("write event: %w", err)
	}
	if err := f.Close(); err != nil {
		return Event{}, fmt.Errorf("close events log: %w", err)
	}
	if err := s.writeStateLocked(roomPath, *st); err != nil {
		return Event{}, err
	}
	return ev, nil
}

func (s *Store) cursorPath(roomPath, peerID string) string {
	return filepath.Join(roomPath, cursorsDir, sanitizePeerID(peerID)+".json")
}

func (s *Store) readCursorLocked(roomPath, peerID string) int64 {
	var cs cursorState
	if err := readJSON(s.cursorPath(roomPath, peerID), &cs); err != nil {
		return 0
	}
	return cs.Seq
}

func (s *Store) writeCursorLocked(roomPath, peerID string, seq int64) error {
	if peerID == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(roomPath, cursorsDir), 0o755); err != nil {
		return err
	}
	return writeJSONAtomic(s.cursorPath(roomPath, peerID), cursorState{
		Seq:       seq,
		UpdatedAt: time.Now().UTC(),
	})
}

func (s *Store) prunePeersLocked(roomPath string, peers map[string]Peer, st *roomState, now time.Time) (bool, error) {
	changed := false
	pingAfter, pingGrace := s.livenessWindows()

	var pingIDs []string
	var expiredIDs []string
	for id, p := range peers {
		if p.WaitPID > 0 && isProcessAlive(p.WaitPID) {
			if p.Status != StatusWaiting || !p.PingSentAt.IsZero() || p.PingSeq != 0 || now.Sub(p.LastSeen) >= 15*time.Second {
				p.LastSeen = now
				p.Status = StatusWaiting
				p.PingSentAt = time.Time{}
				p.PingSeq = 0
				peers[id] = p
				changed = true
			}
			continue
		}
		if p.WaitPID > 0 {
			p.WaitPID = 0
			if p.Status == StatusWaiting {
				p.Status = StatusIdle
			}
			peers[id] = p
			changed = true
		}
		if !p.PingSentAt.IsZero() {
			if now.Sub(p.PingSentAt) >= pingGrace {
				expiredIDs = append(expiredIDs, id)
			}
			continue
		}
		if !p.LastSeen.IsZero() && now.Sub(p.LastSeen) >= pingAfter {
			pingIDs = append(pingIDs, id)
		}
	}

	sort.Strings(pingIDs)
	for _, id := range pingIDs {
		p := peers[id]
		ev, err := s.appendEventLocked(roomPath, st, Event{
			Timestamp: now,
			Type:      EventTypePeerPing,
			From:      "relay",
			To:        p.ID,
			Body:      fmt.Sprintf("liveness ping for %s — run 'relay pong --as %s' or any command within %s", p.ID, p.ID, pingGrace.Round(time.Second)),
			Meta:      map[string]string{"reason": "idle_check"},
		})
		if err != nil {
			return changed, err
		}
		p.Status = StatusPinged
		p.PingSentAt = now
		p.PingSeq = ev.Seq
		peers[id] = p
		changed = true
	}

	sort.Strings(expiredIDs)
	for _, id := range expiredIDs {
		p := peers[id]
		delete(peers, id)
		s.releasePeerClaimsLocked(roomPath, p.ID)
		changed = true
		_, err := s.appendEventLocked(roomPath, st, Event{
			Timestamp:   now,
			Type:        EventTypePeerLeft,
			From:        p.ID,
			FromHarness: p.Harness,
			Body:        fmt.Sprintf("%s timed out after no pong (%s)", p.ID, pingGrace.Round(time.Second)),
			Meta:        map[string]string{"reason": "ping_timeout"},
		})
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}

func (s *Store) EnsureRoom(room RoomMeta) (RoomMeta, error) {
	var out RoomMeta
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		var e error
		out, e = s.ensureMetaLocked(roomPath, room)
		return e
	})
	return out, err
}

func (s *Store) Join(room RoomMeta, req JoinRequest) (JoinResult, error) {
	var res JoinResult
	roomPath := s.RoomPath(room.ID)
	hName := harness.Normalize(req.Harness)
	baseName := sanitizePeerID(req.Name)
	if baseName == "" {
		baseName = sanitizePeerID(hName)
	}
	if baseName == "" {
		baseName = "agent"
	}

	err := withRoomLock(roomPath, func() error {
		meta, err := s.ensureMetaLocked(roomPath, room)
		if err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		now := time.Now().UTC()

		if _, err := s.prunePeersLocked(roomPath, peers, &st, now); err != nil {
			return err
		}

		peerID := baseName
		if !req.Replace {
			if _, exists := peers[peerID]; exists {
				for i := 2; ; i++ {
					cand := fmt.Sprintf("%s-%d", baseName, i)
					if _, taken := peers[cand]; !taken {
						peerID = cand
						break
					}
				}
			}
		}

		dir := strings.TrimSpace(req.Dir)
		if dir == "" {
			dir = meta.Dir
		}

		peer := Peer{
			ID:       peerID,
			Harness:  hName,
			Model:    strings.TrimSpace(req.Model),
			Role:     strings.TrimSpace(req.Role),
			Dir:      dir,
			Status:   StatusActive,
			JoinedAt: now,
			LastSeen: now,
			LastSeq:  st.LastSeq,
			RexBlock: strings.TrimSpace(req.RexBlock),
		}

		metaMap := map[string]string{"harness": peer.Harness}
		if peer.Model != "" {
			metaMap["model"] = peer.Model
		}
		if peer.Role != "" {
			metaMap["role"] = peer.Role
		}
		if peer.RexBlock != "" {
			metaMap["rex_block"] = peer.RexBlock
		}

		bodyParts := []string{fmt.Sprintf("%s joined", peer.ID)}
		if peer.Model != "" {
			bodyParts = append(bodyParts, fmt.Sprintf("(%s/%s)", peer.Harness, peer.Model))
		} else {
			bodyParts = append(bodyParts, fmt.Sprintf("(%s)", peer.Harness))
		}
		if peer.Role != "" {
			bodyParts = append(bodyParts, "— "+peer.Role)
		}

		ev, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypePeerJoined,
			From:        peer.ID,
			FromHarness: peer.Harness,
			Body:        strings.Join(bodyParts, " "),
			Meta:        metaMap,
		})
		if err != nil {
			return err
		}

		peer.LastSeq = ev.Seq
		peers[peer.ID] = peer
		if err := s.writePeersLocked(roomPath, peers); err != nil {
			return err
		}
		if err := s.writeCursorLocked(roomPath, peer.ID, ev.Seq); err != nil {
			return err
		}

		res = JoinResult{
			Peer:   peer,
			Room:   meta,
			Peers:  sortedPeers(peers),
			Cursor: ev.Seq,
			Claims: sortedClaims(s.readClaimsLocked(roomPath)),
			Pins:   sortedPins(s.readPinsLocked(roomPath)),
		}
		return nil
	})
	return res, err
}

func (s *Store) Leave(room RoomMeta, peerID string) (Event, error) {
	var out Event
	peerID = sanitizePeerID(peerID)
	if peerID == "" {
		return out, errors.New("peer id is required")
	}
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		if _, err := s.ensureMetaLocked(roomPath, room); err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		now := time.Now().UTC()

		p, ok := peers[peerID]
		harness := ""
		if ok {
			harness = p.Harness
			delete(peers, peerID)
		}
		s.releasePeerClaimsLocked(roomPath, peerID)
		ev, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypePeerLeft,
			From:        peerID,
			FromHarness: harness,
			Body:        fmt.Sprintf("%s left", peerID),
			Meta:        map[string]string{"reason": "leave"},
		})
		if err != nil {
			return err
		}
		out = ev
		return s.writePeersLocked(roomPath, peers)
	})
	return out, err
}

func (s *Store) Send(room RoomMeta, req SendRequest) (Event, error) {
	body := strings.TrimSpace(req.Body)
	if body == "" {
		return Event{}, errors.New("message body cannot be empty")
	}
	from := sanitizePeerID(req.From)
	if from == "" {
		from = "human"
	}
	to := strings.TrimSpace(req.To)
	if to == "" || strings.EqualFold(to, "all") || strings.EqualFold(to, "@all") {
		to = "@all"
	} else {
		to = sanitizePeerID(strings.TrimPrefix(to, "@"))
		if to == "" {
			return Event{}, fmt.Errorf("invalid target %q", req.To)
		}
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		kind = KindMsg
	}

	var out Event
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		meta, err := s.ensureMetaLocked(roomPath, room)
		if err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		now := time.Now().UTC()

		if _, err := s.prunePeersLocked(roomPath, peers, &st, now); err != nil {
			return err
		}

		p, exists := peers[from]
		hName := ""
		if strings.TrimSpace(req.FromHarness) != "" {
			hName = harness.Normalize(req.FromHarness)
		}
		if !exists {
			var model, role, rexBlock string
			if from != "human" {
				var prevHarness string
				prevHarness, model, role, rexBlock = lastJoinInfoLocked(roomPath, from)
				if hName == "" && prevHarness != "" && prevHarness != "agent" {
					hName = prevHarness
				}
			}
			if hName == "" {
				if from == "human" {
					hName = "human"
				} else {
					hName = "agent"
				}
			}
			p = Peer{
				ID:       from,
				Harness:  hName,
				Model:    model,
				Role:     role,
				Dir:      meta.Dir,
				Status:   StatusActive,
				JoinedAt: now,
				LastSeen: now,
				LastSeq:  st.LastSeq,
				RexBlock: rexBlock,
			}
		} else {
			if hName == "" {
				hName = p.Harness
			}
			if (hName == "" || hName == "agent") && from != "human" {
				prevHarness, model, role, rexBlock := lastJoinInfoLocked(roomPath, from)
				if prevHarness != "" && prevHarness != "agent" {
					hName = prevHarness
					p.Harness = prevHarness
				}
				if p.Model == "" && model != "" {
					p.Model = model
				}
				if p.Role == "" && role != "" {
					p.Role = role
				}
				if p.RexBlock == "" && rexBlock != "" {
					p.RexBlock = rexBlock
				}
			}
			p.LastSeen = now
			p.PingSentAt = time.Time{}
			p.PingSeq = 0
			if p.Status == StatusIdle || p.Status == StatusPinged {
				p.Status = StatusActive
			}
		}

		ev, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypeMsg,
			From:        from,
			FromHarness: hName,
			To:          to,
			Kind:        kind,
			NoReply:     req.NoReply,
			ReplyTo:     req.ReplyTo,
			Attachments: req.Attachments,
			Body:        body,
			Meta:        req.Meta,
		})
		if err != nil {
			return err
		}

		p.LastSeq = ev.Seq
		peers[from] = p
		if err := s.writePeersLocked(roomPath, peers); err != nil {
			return err
		}
		out = ev
		return nil
	})
	return out, err
}

func (s *Store) Who(room RoomMeta) ([]Peer, int64, error) {
	var list []Peer
	var lastSeq int64
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		if _, err := os.Stat(roomPath); err != nil {
			return nil
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		changed, err := s.prunePeersLocked(roomPath, peers, &st, time.Now().UTC())
		if err != nil {
			return err
		}
		if changed {
			if err := s.writePeersLocked(roomPath, peers); err != nil {
				return err
			}
		}
		list = sortedPeers(peers)
		lastSeq = st.LastSeq
		return nil
	})
	return list, lastSeq, err
}

func (s *Store) ReadAfter(room RoomMeta, after int64) ([]Event, int64, error) {
	roomPath := s.RoomPath(room.ID)
	var events []Event
	var lastSeq int64

	err := withRoomLock(roomPath, func() error {
		st := s.readStateLocked(roomPath)
		lastSeq = st.LastSeq
		evs, err := readEventsFile(filepath.Join(roomPath, eventsFile), after)
		if err != nil {
			return err
		}
		events = evs
		return nil
	})
	return events, lastSeq, err
}

func (s *Store) Log(room RoomMeta, last int) ([]Event, int64, error) {
	events, lastSeq, err := s.ReadAfter(room, 0)
	if err != nil {
		return nil, 0, err
	}
	if last > 0 && len(events) > last {
		events = events[len(events)-last:]
	}
	return events, lastSeq, nil
}

func (s *Store) Inbox(room RoomMeta, opts InboxOptions) ([]Event, int64, error) {
	as := sanitizePeerID(opts.As)
	roomPath := s.RoomPath(room.ID)
	var matched []Event
	var nextSeq int64

	err := withRoomLock(roomPath, func() error {
		st := s.readStateLocked(roomPath)
		after := opts.After
		if after < 0 {
			after = s.readCursorLocked(roomPath, as)
		}
		evs, err := readEventsFile(filepath.Join(roomPath, eventsFile), after)
		if err != nil {
			return err
		}
		nextSeq = after
		if st.LastSeq > nextSeq {
			nextSeq = st.LastSeq
		}
		for _, ev := range evs {
			if MatchesPeer(ev, as, opts.Types, opts.IncludeSelf) {
				matched = append(matched, ev)
			}
			if ev.Seq > nextSeq {
				nextSeq = ev.Seq
			}
		}

		if !opts.Peek && as != "" {
			if err := s.writeCursorLocked(roomPath, as, nextSeq); err != nil {
				return err
			}
			peers := s.readPeersLocked(roomPath)
			if p, ok := peers[as]; ok {
				p.LastSeen = time.Now().UTC()
				p.LastSeq = nextSeq
				p.PingSentAt = time.Time{}
				p.PingSeq = 0
				if p.Status == StatusIdle || p.Status == StatusPinged {
					p.Status = StatusActive
				}
				peers[as] = p
				if err := s.writePeersLocked(roomPath, peers); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return matched, nextSeq, err
}

const openQuestionAge = 24 * time.Hour

// OpenQuestions returns the questions put to the human in the last day that
// the human has not answered, oldest first.
func OpenQuestions(evs []Event, now time.Time) []Event {
	answered := make(map[int64]bool)
	spokenTo := make(map[string]bool)
	var open []Event
	for i := len(evs) - 1; i >= 0; i-- {
		e := evs[i]
		if now.Sub(e.Timestamp) > openQuestionAge {
			break
		}
		if e.Type != EventTypeMsg {
			continue
		}
		if e.From == "human" {
			if e.ReplyTo != 0 {
				answered[e.ReplyTo] = true
			} else {
				spokenTo[strings.TrimPrefix(e.To, "@")] = true
			}
			continue
		}
		if e.Kind == KindQuestion && strings.TrimPrefix(e.To, "@") == "human" && !answered[e.Seq] && !spokenTo[e.From] {
			open = append(open, e)
		}
	}
	slices.Reverse(open)
	return open
}

func (s *Store) ListRooms() ([]RoomSummary, error) {
	roomsRoot := filepath.Join(s.BaseDir, "rooms")
	entries, err := os.ReadDir(roomsRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var out []RoomSummary
	now := time.Now().UTC()
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		roomPath := filepath.Join(roomsRoot, entry.Name())
		var sum RoomSummary
		_ = withRoomLock(roomPath, func() error {
			var meta RoomMeta
			if err := readJSON(filepath.Join(roomPath, metaFile), &meta); err != nil || meta.ID == "" {
				meta = RoomMeta{ID: entry.Name(), Name: entry.Name()}
			}
			st := s.readStateLocked(roomPath)
			peers := s.readPeersLocked(roomPath)
			if changed, err := s.prunePeersLocked(roomPath, peers, &st, now); err == nil && changed {
				_ = s.writePeersLocked(roomPath, peers)
			}
			lastAct := meta.CreatedAt
			if info, err := os.Stat(filepath.Join(roomPath, eventsFile)); err == nil {
				if info.ModTime().After(lastAct) {
					lastAct = info.ModTime().UTC()
				}
			}
			peerList := sortedPeers(peers)
			needsAttn := false
			for _, p := range peerList {
				if p.Status == StatusPinged {
					needsAttn = true
				}
				if p.LastSeen.After(lastAct) {
					lastAct = p.LastSeen
				}
			}

			var lastEv, lastMsg *Event
			var recentTS []time.Time
			var open []Event
			if evs, err := readEventsFile(filepath.Join(roomPath, eventsFile), 0); err == nil && len(evs) > 0 {
				tail := evs
				if len(tail) > 40 {
					start := len(tail) - 40
					for start > 0 && len(tail)-start < 400 && now.Sub(tail[start-1].Timestamp) < time.Hour {
						start--
					}
					tail = tail[start:]
				}
				evCopy := tail[len(tail)-1]
				lastEv = &evCopy
				if evCopy.Timestamp.After(lastAct) {
					lastAct = evCopy.Timestamp
				}
				if evCopy.Type == EventTypeMsg && evCopy.Kind == KindQuestion {
					needsAttn = true
				}
				recentTS = make([]time.Time, 0, len(tail))
				for _, e := range tail {
					recentTS = append(recentTS, e.Timestamp)
				}
				open = OpenQuestions(evs, now)
				for i := len(evs) - 1; i >= 0; i-- {
					if evs[i].Type == EventTypeMsg {
						msg := evs[i]
						lastMsg = &msg
						break
					}
				}
			}

			sum = RoomSummary{
				Meta:             meta,
				ActivePeers:      len(peerList),
				TotalEvents:      st.LastSeq,
				LastActivity:     lastAct,
				Peers:            peerList,
				LastEvent:        lastEv,
				LastMessage:      lastMsg,
				NeedsAttention:   needsAttn,
				RecentTimestamps: recentTS,
				OpenQuestions:    open,
			}
			return nil
		})
		out = append(out, sum)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].LastActivity.Equal(out[j].LastActivity) {
			return out[i].Meta.ID < out[j].Meta.ID
		}
		return out[i].LastActivity.After(out[j].LastActivity)
	})
	return out, nil
}

func MatchesPeer(ev Event, as string, types []string, includeSelf bool) bool {
	as = sanitizePeerID(as)
	if !includeSelf && as != "" && ev.From == as {
		return false
	}
	if len(types) > 0 && !slices.Contains(types, ev.Type) {
		return false
	}
	switch ev.Type {
	case EventTypeMsg:
		if as != "" && ev.To != as && ev.To != "@all" {
			return false
		}
	case EventTypePeerPing:
		if as != "" && ev.To != as && ev.To != "@all" {
			return false
		}
	case EventTypePeerPong:
		if as != "" && ev.To != as {
			return false
		}
	}
	return true
}

func (s *Store) Ping(room RoomMeta, from, target string) (Event, error) {
	from = sanitizePeerID(from)
	if from == "" {
		from = "human"
	}
	to := strings.TrimSpace(target)
	if to == "" || strings.EqualFold(to, "all") || strings.EqualFold(to, "@all") {
		to = "@all"
	} else {
		to = sanitizePeerID(strings.TrimPrefix(to, "@"))
		if to == "" {
			return Event{}, fmt.Errorf("invalid target %q", target)
		}
	}

	var out Event
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		if _, err := s.ensureMetaLocked(roomPath, room); err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		now := time.Now().UTC()

		fromHarness := ""
		if p, ok := peers[from]; ok {
			fromHarness = p.Harness
			p.LastSeen = now
			p.PingSentAt = time.Time{}
			p.PingSeq = 0
			if p.Status == StatusIdle || p.Status == StatusPinged {
				p.Status = StatusActive
			}
			peers[from] = p
		} else if from == "human" {
			fromHarness = "human"
		}

		ev, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypePeerPing,
			From:        from,
			FromHarness: fromHarness,
			To:          to,
			Body:        fmt.Sprintf("ping %s", to),
			Meta:        map[string]string{"reason": "manual"},
		})
		if err != nil {
			return err
		}

		for id, p := range peers {
			if to != "@all" && id != to {
				continue
			}
			if id == from {
				continue
			}
			if p.WaitPID > 0 && isProcessAlive(p.WaitPID) {
				continue
			}
			p.Status = StatusPinged
			p.PingSentAt = now
			p.PingSeq = ev.Seq
			peers[id] = p
		}
		if err := s.writePeersLocked(roomPath, peers); err != nil {
			return err
		}
		out = ev
		return nil
	})
	return out, err
}

func (s *Store) Pong(room RoomMeta, peerID, note string) (Event, error) {
	peerID = sanitizePeerID(peerID)
	if peerID == "" {
		return Event{}, errors.New("peer id is required")
	}
	note = strings.TrimSpace(note)
	if note == "" {
		note = "alive"
	}

	var out Event
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		meta, err := s.ensureMetaLocked(roomPath, room)
		if err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		now := time.Now().UTC()

		p, ok := peers[peerID]
		if !ok {
			p, err = s.restorePeerLocked(roomPath, meta, &st, peerID, now)
			if err != nil {
				return err
			}
		}

		replyTo := "@all"
		if p.PingSeq > 0 {
			if evs, err := readEventsFile(filepath.Join(roomPath, eventsFile), p.PingSeq-1); err == nil {
				for _, e := range evs {
					if e.Seq == p.PingSeq && e.Type == EventTypePeerPing && e.From != "" && e.From != "relay" {
						replyTo = e.From
						break
					}
				}
			}
		}

		var replySeq int64
		if p.PingSeq > 0 {
			replySeq = p.PingSeq
		}
		p.LastSeen = now
		p.PingSentAt = time.Time{}
		p.PingSeq = 0
		if p.WaitPID > 0 && isProcessAlive(p.WaitPID) {
			p.Status = StatusWaiting
		} else {
			p.Status = StatusActive
		}

		ev, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypePeerPong,
			From:        p.ID,
			FromHarness: p.Harness,
			To:          replyTo,
			ReplyTo:     replySeq,
			Body:        note,
		})
		if err != nil {
			return err
		}
		p.LastSeq = ev.Seq
		peers[p.ID] = p
		if err := s.writePeersLocked(roomPath, peers); err != nil {
			return err
		}
		out = ev
		return nil
	})
	return out, err
}

func lastJoinInfoLocked(roomPath, peerID string) (harnessName, model, role, rexBlock string) {
	evs, err := readEventsFile(filepath.Join(roomPath, eventsFile), 0)
	if err != nil {
		return "", "", "", ""
	}
	for i := len(evs) - 1; i >= 0; i-- {
		e := evs[i]
		if e.Type != EventTypePeerJoined || e.From != peerID {
			continue
		}
		h := e.FromHarness
		if h == "" {
			h = e.Meta["harness"]
		}
		if model == "" && e.Meta["model"] != "" {
			model = e.Meta["model"]
		}
		if role == "" && e.Meta["role"] != "" {
			role = e.Meta["role"]
		}
		if rexBlock == "" && e.Meta["rex_block"] != "" {
			rexBlock = e.Meta["rex_block"]
		}
		if harnessName == "" && h != "" && h != "agent" {
			harnessName = h
		}
		if harnessName != "" && model != "" && role != "" && rexBlock != "" {
			break
		}
	}
	return harnessName, model, role, rexBlock
}

func (s *Store) restorePeerLocked(roomPath string, meta RoomMeta, st *roomState, peerID string, now time.Time) (Peer, error) {
	harnessName, model, role, rexBlock := lastJoinInfoLocked(roomPath, peerID)
	if harnessName == "" {
		harnessName = "agent"
	}

	p := Peer{
		ID:       peerID,
		Harness:  harnessName,
		Model:    model,
		Role:     role,
		Dir:      meta.Dir,
		Status:   StatusActive,
		JoinedAt: now,
		LastSeen: now,
		LastSeq:  st.LastSeq,
		RexBlock: rexBlock,
	}
	metaMap := map[string]string{"harness": p.Harness, "rejoined": "true"}
	if p.Model != "" {
		metaMap["model"] = p.Model
	}
	if p.Role != "" {
		metaMap["role"] = p.Role
	}
	if p.RexBlock != "" {
		metaMap["rex_block"] = p.RexBlock
	}
	ev, err := s.appendEventLocked(roomPath, st, Event{
		Timestamp:   now,
		Type:        EventTypePeerJoined,
		From:        p.ID,
		FromHarness: p.Harness,
		Body:        fmt.Sprintf("%s rejoined (%s)", p.ID, p.Harness),
		Meta:        metaMap,
	})
	if err != nil {
		return Peer{}, err
	}
	p.LastSeq = ev.Seq
	return p, nil
}

func (s *Store) heartbeatPeer(room RoomMeta, peerID string, pid int) error {
	peerID = sanitizePeerID(peerID)
	if peerID == "" {
		return nil
	}
	roomPath := s.RoomPath(room.ID)
	return withRoomLock(roomPath, func() error {
		peers := s.readPeersLocked(roomPath)
		p, ok := peers[peerID]
		if !ok {
			return nil
		}
		if p.WaitPID != 0 && p.WaitPID != pid {
			return nil
		}
		p.LastSeen = time.Now().UTC()
		p.WaitPID = pid
		p.Status = StatusWaiting
		p.PingSentAt = time.Time{}
		p.PingSeq = 0
		peers[peerID] = p
		return s.writePeersLocked(roomPath, peers)
	})
}

func (s *Store) setPeerWaiting(room RoomMeta, peerID string, pid int, waiting bool, newCursor int64) error {
	peerID = sanitizePeerID(peerID)
	if peerID == "" {
		return nil
	}
	roomPath := s.RoomPath(room.ID)
	return withRoomLock(roomPath, func() error {
		meta, err := s.ensureMetaLocked(roomPath, room)
		if err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		p, ok := peers[peerID]
		now := time.Now().UTC()
		if !ok && waiting {
			p, err = s.restorePeerLocked(roomPath, meta, &st, peerID, now)
			if err != nil {
				return err
			}
			ok = true
		}
		if ok {
			if waiting {
				p.Status = StatusWaiting
				p.WaitPID = pid
				p.LastSeen = now
				p.PingSentAt = time.Time{}
				p.PingSeq = 0
			} else {
				if p.WaitPID == pid {
					p.WaitPID = 0
					p.Status = StatusActive
				}
				p.LastSeen = now
				p.PingSentAt = time.Time{}
				p.PingSeq = 0
			}
			if newCursor > p.LastSeq {
				p.LastSeq = newCursor
			}
			peers[peerID] = p
			if err := s.writePeersLocked(roomPath, peers); err != nil {
				return err
			}
		}
		if newCursor > 0 {
			if cur := s.readCursorLocked(roomPath, peerID); newCursor > cur {
				return s.writeCursorLocked(roomPath, peerID, newCursor)
			}
		}
		return nil
	})
}

func (s *Store) resolveCursor(room RoomMeta, peerID string, after int64) int64 {
	if after >= 0 {
		return after
	}
	peerID = sanitizePeerID(peerID)
	if peerID == "" {
		return 0
	}
	var cur int64
	roomPath := s.RoomPath(room.ID)
	_ = withRoomLock(roomPath, func() error {
		cur = s.readCursorLocked(roomPath, peerID)
		return nil
	})
	return cur
}

func readEventsFile(path string, after int64) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var events []Event
	scanner := bufio.NewScanner(f)
	// 4 MiB max event line
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Seq > after {
			events = append(events, ev)
		}
	}
	if err := scanner.Err(); err != nil {
		return events, err
	}
	return events, nil
}

func sortedPeers(peers map[string]Peer) []Peer {
	out := make([]Peer, 0, len(peers))
	for _, p := range peers {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

func readJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

func writeJSONAtomic(path string, val any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(val, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func (s *Store) EmitMemoryEvent(room RoomMeta, from, harnessName, action, noteID, title, target string) (Event, error) {
	from = sanitizePeerID(from)
	if from == "" {
		from = "human"
	}
	if harnessName == "" && from == "human" {
		harnessName = "human"
	}
	var out Event
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		if _, err := s.ensureMetaLocked(roomPath, room); err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		now := time.Now().UTC()
		if p, ok := peers[from]; ok {
			if harnessName == "" {
				harnessName = p.Harness
			}
			p.LastSeen = now
			peers[from] = p
			_ = s.writePeersLocked(roomPath, peers)
		}
		ev, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypeMemoryUpdated,
			From:        from,
			FromHarness: harnessName,
			To:          "@all",
			NoReply:     true,
			Body:        fmt.Sprintf("%s %s (%s): %s", from, action, noteID, title),
			Meta: map[string]string{
				"action":  action,
				"note_id": noteID,
				"target":  target,
			},
		})
		if err != nil {
			return err
		}
		out = ev
		return nil
	})
	return out, err
}
