package minamo

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/icyberon/relay/internal/store"
)

const (
	roomStateFile = "minamo.json"
	hubStateFile  = "minamo-hub.json"
)

type RoomState struct {
	StreamID          string           `json:"stream_id,omitempty"`
	BoardID           string           `json:"board_id,omitempty"`
	BoardKey          string           `json:"board_key,omitempty"`
	BoardRevision     int              `json:"board_revision,omitempty"`
	BoardState        string           `json:"board_state,omitempty"`
	PageID            string           `json:"page_id,omitempty"`
	PageVersion       int              `json:"page_version,omitempty"`
	SectionRevs       map[string]int64 `json:"section_revs,omitempty"`
	LastSyncedSeq     int64            `json:"last_synced_seq,omitempty"`
	OpenQuestions     map[string]int64 `json:"open_questions,omitempty"`
	LastCommentCursor string           `json:"last_comment_cursor,omitempty"`
}

type HubState struct {
	PageID            string           `json:"page_id,omitempty"`
	PageVersion       int              `json:"page_version,omitempty"`
	SectionRevs       map[string]int64 `json:"section_revs,omitempty"`
	LastCommentCursor string           `json:"last_comment_cursor,omitempty"`
}

func LoadRoomState(st *store.Store, roomID string) RoomState {
	var rs RoomState
	_ = readJSONFile(filepath.Join(st.RoomPath(roomID), roomStateFile), &rs)
	return rs
}

func SaveRoomState(st *store.Store, roomID string, rs RoomState) error {
	return writeJSONAtomicFile(filepath.Join(st.RoomPath(roomID), roomStateFile), rs)
}

func LoadHubState(st *store.Store) HubState {
	var hs HubState
	_ = readJSONFile(filepath.Join(st.BaseDir, hubStateFile), &hs)
	return hs
}

func SaveHubState(st *store.Store, hs HubState) error {
	return writeJSONAtomicFile(filepath.Join(st.BaseDir, hubStateFile), hs)
}

func readJSONFile(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSONAtomicFile(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(dir, ".minamo-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
