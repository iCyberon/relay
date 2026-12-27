package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const pinsFile = "pins.json"

func sanitizePinKey(k string) string {
	return sanitizeSlug(k)
}

func (s *Store) readPinsLocked(roomPath string) map[string]Pin {
	var pins map[string]Pin
	if err := readJSON(filepath.Join(roomPath, pinsFile), &pins); err != nil || pins == nil {
		return make(map[string]Pin)
	}
	return pins
}

func (s *Store) writePinsLocked(roomPath string, pins map[string]Pin) error {
	return writeJSONAtomic(filepath.Join(roomPath, pinsFile), pins)
}

func sortedPins(pins map[string]Pin) []Pin {
	out := make([]Pin, 0, len(pins))
	for _, p := range pins {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out
}

func (s *Store) PinSet(room RoomMeta, key, value, author string) (Pin, error) {
	k := sanitizePinKey(key)
	if k == "" {
		return Pin{}, errors.New("pin key is required")
	}
	val := strings.TrimSpace(value)
	if val == "" {
		return Pin{}, errors.New("pin value cannot be empty")
	}
	author = sanitizePeerID(author)
	if author == "" {
		author = "human"
	}

	var out Pin
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		if _, err := s.ensureMetaLocked(roomPath, room); err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		pins := s.readPinsLocked(roomPath)
		now := time.Now().UTC()

		pin := Pin{
			Key:       k,
			Value:     val,
			Author:    author,
			UpdatedAt: now,
		}
		pins[k] = pin
		if err := s.writePinsLocked(roomPath, pins); err != nil {
			return err
		}

		hName := ""
		if p, ok := peers[author]; ok {
			hName = p.Harness
			p.LastSeen = now
			peers[author] = p
			_ = s.writePeersLocked(roomPath, peers)
		} else if author == "human" {
			hName = "human"
		}

		_, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypePin,
			From:        author,
			FromHarness: hName,
			To:          "@all",
			Body:        fmt.Sprintf("pinned %s = %s", k, val),
			Meta:        map[string]string{"key": k},
		})
		if err != nil {
			return err
		}
		out = pin
		return nil
	})
	return out, err
}

func (s *Store) PinDelete(room RoomMeta, key, author string) error {
	k := sanitizePinKey(key)
	if k == "" {
		return errors.New("pin key is required")
	}
	author = sanitizePeerID(author)
	if author == "" {
		author = "human"
	}

	roomPath := s.RoomPath(room.ID)
	return withRoomLock(roomPath, func() error {
		if _, err := s.ensureMetaLocked(roomPath, room); err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		pins := s.readPinsLocked(roomPath)
		if _, ok := pins[k]; !ok {
			return fmt.Errorf("pin %q not found", k)
		}
		delete(pins, k)
		if err := s.writePinsLocked(roomPath, pins); err != nil {
			return err
		}
		_, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp: time.Now().UTC(),
			Type:      EventTypePin,
			From:      author,
			To:        "@all",
			Body:      fmt.Sprintf("unpinned %s", k),
			Meta:      map[string]string{"key": k, "action": "delete"},
		})
		return err
	})
}

func (s *Store) Pins(room RoomMeta) ([]Pin, error) {
	var out []Pin
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		out = sortedPins(s.readPinsLocked(roomPath))
		return nil
	})
	return out, err
}
