package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const claimsFile = "claims.json"

func normalizeClaimPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	isDir := strings.HasSuffix(p, "/") || strings.HasSuffix(p, string(filepath.Separator))
	cleaned := filepath.ToSlash(filepath.Clean(p))
	cleaned = strings.TrimPrefix(cleaned, "./")
	if cleaned == "." {
		return "."
	}
	if isDir && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return cleaned
}

func pathsOverlap(a, b string) bool {
	na := strings.TrimSuffix(a, "/")
	nb := strings.TrimSuffix(b, "/")
	if na == nb {
		return true
	}
	if strings.HasSuffix(a, "/") && strings.HasPrefix(nb, na+"/") {
		return true
	}
	if strings.HasSuffix(b, "/") && strings.HasPrefix(na, nb+"/") {
		return true
	}
	return false
}

func (s *Store) readClaimsLocked(roomPath string) map[string]Claim {
	var claims map[string]Claim
	if err := readJSON(filepath.Join(roomPath, claimsFile), &claims); err != nil || claims == nil {
		return make(map[string]Claim)
	}
	return claims
}

func (s *Store) writeClaimsLocked(roomPath string, claims map[string]Claim) error {
	return writeJSONAtomic(filepath.Join(roomPath, claimsFile), claims)
}

func sortedClaims(claims map[string]Claim) []Claim {
	out := make([]Claim, 0, len(claims))
	for _, c := range claims {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out
}

func (s *Store) releasePeerClaimsLocked(roomPath, owner string) bool {
	claims := s.readClaimsLocked(roomPath)
	changed := false
	for p, c := range claims {
		if c.Owner == owner {
			delete(claims, p)
			changed = true
		}
	}
	if changed {
		_ = s.writeClaimsLocked(roomPath, claims)
	}
	return changed
}

func (s *Store) Claim(room RoomMeta, req ClaimRequest) (ClaimResult, error) {
	path := normalizeClaimPath(req.Path)
	if path == "" {
		return ClaimResult{}, errors.New("claim path is required")
	}
	owner := sanitizePeerID(req.Owner)
	if owner == "" {
		return ClaimResult{}, errors.New("owner peer id is required")
	}

	var res ClaimResult
	var conflictErr error
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		if _, err := s.ensureMetaLocked(roomPath, room); err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		now := time.Now().UTC()
		if _, err := s.prunePeersLocked(roomPath, peers, &st, now); err != nil {
			return err
		}

		claims := s.readClaimsLocked(roomPath)
		for existingPath, c := range claims {
			if c.Owner == owner {
				continue
			}
			if pathsOverlap(existingPath, path) {
				if !req.Force {
					cp := c
					res.Conflict = &cp
					conflictErr = fmt.Errorf("%w: %s held by %s", ErrClaimConflict, c.Path, c.Owner)
					return nil
				}
				delete(claims, existingPath)
			}
		}

		ownerHarness := ""
		if p, ok := peers[owner]; ok {
			ownerHarness = p.Harness
			p.LastSeen = now
			p.PingSentAt = time.Time{}
			p.PingSeq = 0
			if p.Status == StatusIdle || p.Status == StatusPinged {
				p.Status = StatusActive
			}
			peers[owner] = p
			if err := s.writePeersLocked(roomPath, peers); err != nil {
				return err
			}
		}

		claim := Claim{
			Path:         path,
			Owner:        owner,
			OwnerHarness: ownerHarness,
			Note:         strings.TrimSpace(req.Note),
			ClaimedAt:    now,
		}
		claims[path] = claim
		if err := s.writeClaimsLocked(roomPath, claims); err != nil {
			return err
		}

		body := fmt.Sprintf("%s claimed %s", owner, path)
		if claim.Note != "" {
			body += " — " + claim.Note
		}
		_, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypeClaim,
			From:        owner,
			FromHarness: ownerHarness,
			To:          "@all",
			Body:        body,
			Meta:        map[string]string{"path": path},
		})
		if err != nil {
			return err
		}
		res.Claim = claim
		return nil
	})
	if err != nil {
		return res, err
	}
	return res, conflictErr
}

func (s *Store) Release(room RoomMeta, owner, path string, all bool) ([]Claim, error) {
	owner = sanitizePeerID(owner)
	if owner == "" {
		return nil, errors.New("owner peer id is required")
	}
	normPath := normalizeClaimPath(path)

	var released []Claim
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		if _, err := s.ensureMetaLocked(roomPath, room); err != nil {
			return err
		}
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		claims := s.readClaimsLocked(roomPath)
		now := time.Now().UTC()

		for p, c := range claims {
			if c.Owner != owner {
				continue
			}
			if all || normPath == "" || p == normPath || strings.TrimSuffix(p, "/") == strings.TrimSuffix(normPath, "/") {
				released = append(released, c)
				delete(claims, p)
			}
		}
		if len(released) == 0 {
			return nil
		}
		sort.Slice(released, func(i, j int) bool { return released[i].Path < released[j].Path })
		if err := s.writeClaimsLocked(roomPath, claims); err != nil {
			return err
		}

		harnessName := ""
		if p, ok := peers[owner]; ok {
			harnessName = p.Harness
			p.LastSeen = now
			peers[owner] = p
			_ = s.writePeersLocked(roomPath, peers)
		}
		names := make([]string, 0, len(released))
		for _, c := range released {
			names = append(names, c.Path)
		}
		_, err := s.appendEventLocked(roomPath, &st, Event{
			Timestamp:   now,
			Type:        EventTypeRelease,
			From:        owner,
			FromHarness: harnessName,
			To:          "@all",
			Body:        fmt.Sprintf("%s released %s", owner, strings.Join(names, ", ")),
		})
		return err
	})
	return released, err
}

func (s *Store) Claims(room RoomMeta) ([]Claim, error) {
	var out []Claim
	roomPath := s.RoomPath(room.ID)
	err := withRoomLock(roomPath, func() error {
		st := s.readStateLocked(roomPath)
		peers := s.readPeersLocked(roomPath)
		if changed, err := s.prunePeersLocked(roomPath, peers, &st, time.Now().UTC()); err == nil && changed {
			_ = s.writePeersLocked(roomPath, peers)
		}
		out = sortedClaims(s.readClaimsLocked(roomPath))
		return nil
	})
	return out, err
}
