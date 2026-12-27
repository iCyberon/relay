package store

import (
	"context"
	"os"
	"time"

	"github.com/fsnotify/fsnotify"
)

func (s *Store) Wait(ctx context.Context, room RoomMeta, opts WaitOptions) ([]Event, int64, error) {
	if _, err := s.EnsureRoom(room); err != nil {
		return nil, 0, err
	}

	after := s.resolveCursor(room, opts.As, opts.After)
	pid := os.Getpid()
	_ = s.setPeerWaiting(room, opts.As, pid, true, 0)

	var deliveredCursor int64
	defer func() {
		_ = s.setPeerWaiting(room, opts.As, pid, false, deliveredCursor)
	}()

	check := func() ([]Event, int64, error) {
		evs, lastSeq, err := s.ReadAfter(room, after)
		if err != nil {
			return nil, lastSeq, err
		}
		var matched []Event
		maxSeq := lastSeq
		for _, ev := range evs {
			if ev.Seq > maxSeq {
				maxSeq = ev.Seq
			}
			if MatchesPeer(ev, opts.As, opts.Types, opts.IncludeSelf) {
				matched = append(matched, ev)
			}
		}
		if len(matched) > 0 {
			return matched, maxSeq, nil
		}
		return nil, maxSeq, nil
	}

	if matched, maxSeq, err := check(); err != nil {
		return nil, maxSeq, err
	} else if len(matched) > 0 {
		deliveredCursor = maxSeq
		return matched, maxSeq, nil
	}

	roomPath := s.RoomPath(room.ID)
	watcher, err := fsnotify.NewWatcher()
	var watchEvents <-chan fsnotify.Event
	var watchErrors <-chan error
	if err == nil {
		defer watcher.Close()
		// watch dir so atomic renames still trigger
		if addErr := watcher.Add(roomPath); addErr == nil {
			watchEvents = watcher.Events
			watchErrors = watcher.Errors
		}
	}

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	hbInterval := s.HeartbeatInterval
	if hbInterval <= 0 {
		hbInterval = 30 * time.Second
	}
	hbTicker := time.NewTicker(hbInterval)
	defer hbTicker.Stop()

	var timeoutCh <-chan time.Time
	if opts.Timeout > 0 {
		timer := time.NewTimer(opts.Timeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}

	var lastKnownSeq int64
	for {
		select {
		case <-ctx.Done():
			return nil, lastKnownSeq, ErrTimeout
		case <-timeoutCh:
			_, lastSeq, _ := s.ReadAfter(room, lastKnownSeq)
			if lastSeq > lastKnownSeq {
				lastKnownSeq = lastSeq
			}
			return nil, lastKnownSeq, ErrTimeout
		case <-hbTicker.C:
			_ = s.heartbeatPeer(room, opts.As, pid)
		case <-watchErrors:
		case <-watchEvents:
			matched, maxSeq, err := check()
			if err != nil {
				return nil, maxSeq, err
			}
			lastKnownSeq = maxSeq
			if len(matched) > 0 {
				deliveredCursor = maxSeq
				return matched, maxSeq, nil
			}
		case <-ticker.C:
			matched, maxSeq, err := check()
			if err != nil {
				return nil, maxSeq, err
			}
			lastKnownSeq = maxSeq
			if len(matched) > 0 {
				deliveredCursor = maxSeq
				return matched, maxSeq, nil
			}
		}
	}
}

func (s *Store) Subscribe(ctx context.Context, room RoomMeta, after int64) (<-chan Event, error) {
	if _, err := s.EnsureRoom(room); err != nil {
		return nil, err
	}
	ch := make(chan Event, 64)
	roomPath := s.RoomPath(room.ID)

	go func() {
		defer close(ch)
		cursor := after

		flush := func() {
			evs, _, err := s.ReadAfter(room, cursor)
			if err != nil {
				return
			}
			for _, ev := range evs {
				if ev.Seq > cursor {
					cursor = ev.Seq
				}
				select {
				case ch <- ev:
				case <-ctx.Done():
					return
				}
			}
		}

		watcher, err := fsnotify.NewWatcher()
		var watchEvents <-chan fsnotify.Event
		if err == nil {
			defer watcher.Close()
			if addErr := watcher.Add(roomPath); addErr == nil {
				watchEvents = watcher.Events
			}
		}

		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()

		flush()
		for {
			select {
			case <-ctx.Done():
				return
			case <-watchEvents:
				flush()
			case <-ticker.C:
				flush()
			}
		}
	}()

	return ch, nil
}
