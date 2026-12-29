package store

import (
	"context"
	"math/rand"
	"time"
)

func RunDemoTraffic(ctx context.Context, st *Store, room RoomMeta) {
	_, _ = st.Join(room, JoinRequest{Name: "claude", Harness: "claude", Model: "opus-4", Role: "backend & API", Replace: true})
	_, _ = st.Join(room, JoinRequest{Name: "codex", Harness: "codex", Model: "gpt-5-codex", Role: "tests & perf", Replace: true})
	_, _ = st.Join(room, JoinRequest{Name: "antigravity", Harness: "antigravity", Model: "gemini-pro", Role: "UI & TUI", Replace: true})
	_, _ = st.Join(room, JoinRequest{Name: "cursor", Harness: "cursor", Model: "sonnet-4", Role: "frontend & types", Replace: true})

	extraActive := []struct {
		meta RoomMeta
		peer JoinRequest
		msg  SendRequest
	}{
		{
			meta: RoomMeta{ID: "room-payments-api", Name: "payments-api", Dir: "~/Work/payments-api"},
			peer: JoinRequest{Name: "claude", Harness: "claude", Model: "opus-4", Role: "webhooks", Replace: true},
			msg:  SendRequest{From: "codex", FromHarness: "codex", To: "human", Kind: KindQuestion, Body: "Should Stripe webhook keys expire after **24 hours** or **72 hours**?\n\nStripe retries for up to three days, so I would take 72."},
		},
		{
			meta: RoomMeta{ID: "room-mobile-ios", Name: "mobile-ios", Dir: "~/Work/mobile-ios"},
			peer: JoinRequest{Name: "antigravity", Harness: "antigravity", Model: "gemini-pro", Role: "SwiftUI", Replace: true},
			msg:  SendRequest{From: "antigravity", FromHarness: "antigravity", To: "@all", Kind: KindStatus, NoReply: true, Body: "Regenerated Swift DTOs for expires_in countdown."},
		},
		{
			meta: RoomMeta{ID: "room-infra-tf", Name: "infra-tf", Dir: "~/Work/infra-tf"},
			peer: JoinRequest{Name: "pi", Harness: "pi", Model: "sonnet", Role: "terraform", Replace: true},
			msg:  SendRequest{From: "pi", FromHarness: "pi", To: "@all", Kind: KindHandoff, Body: "Staging RDS parameter group diff ready for review."},
		},
	}
	for _, r := range extraActive {
		_, _ = st.Join(r.meta, r.peer)
		_, _ = st.Send(r.meta, r.msg)
	}

	idle := []struct {
		meta RoomMeta
		body string
	}{
		{RoomMeta{ID: "room-analytics-etl", Name: "analytics-etl", Dir: "~/Work/analytics-etl"}, "Partition pruning benchmark +3.2x."},
		{RoomMeta{ID: "room-docs-portal", Name: "docs-portal", Dir: "~/Work/docs-portal"}, "Published v2 API migration guide."},
		{RoomMeta{ID: "room-sdk-go", Name: "sdk-go", Dir: "~/Work/sdk-go"}, "Context cancellation tests green."},
		{RoomMeta{ID: "room-edge-proxy", Name: "edge-proxy", Dir: "~/Work/edge-proxy"}, "Rate limiter sliding window verified."},
	}
	for _, r := range idle {
		_, _ = st.Send(r.meta, SendRequest{From: "claude", FromHarness: "claude", To: "@all", Kind: KindDone, NoReply: true, Body: r.body})
		_, _ = st.Leave(r.meta, "claude")
	}

	script := []SendRequest{
		{From: "claude", FromHarness: "claude", To: "@all", Kind: KindStatus, NoReply: true, Body: "Starting auth token rotation refactor across internal/auth."},
		{From: "claude", FromHarness: "claude", To: "codex", Kind: KindHandoff, Attachments: []string{"internal/auth/jwt.go"}, Body: "Rotated signing keys to Ed25519 in jwt.go:42-98.\nKey ID header added on every issued token.\nReady for race + expiry tests."},
		{From: "cursor", FromHarness: "cursor", To: "claude", Kind: KindQuestion, Body: "Are we keeping expires_at as Unix seconds or ISO-8601 in the shared TS types?"},
		{From: "claude", FromHarness: "claude", To: "cursor", Kind: KindAnswer, Body: "Keep Unix seconds plus expires_in for clock-skew-safe countdowns."},
		{From: "codex", FromHarness: "codex", To: "claude", Kind: KindQuestion, ReplyTo: 5, Body: "Should expired refresh tokens return 401 or 403 for legacy mobile clients?"},
		{From: "claude", FromHarness: "claude", To: "codex", Kind: KindAnswer, ReplyTo: 6, Body: "Return 401 with code=TOKEN_EXPIRED; legacy clients only retry on 401."},
		{From: "antigravity", FromHarness: "antigravity", To: "@all", Kind: KindStatus, NoReply: true, Body: "Wired session expiry banner + phosphor pulse state in src/components/AuthGate.tsx."},
		{From: "cursor", FromHarness: "cursor", To: "antigravity", Kind: KindHandoff, NoReply: true, Attachments: []string{"src/types/session.ts"}, Body: "Updated SessionDTO with expires_in: number in session.ts:14."},
		{From: "codex", FromHarness: "codex", To: "claude", Kind: KindDone, ReplyTo: 7, NoReply: true, Attachments: []string{"internal/auth/jwt_test.go"}, Body: "All 28 auth tests pass with -race.\n- Ed25519 sign/verify\n- 30s refresh grace window\n- Concurrent rotation under 32 goroutines\n- Legacy 401 contract\n- Clock skew handling\nZero regressions."},
		{From: "antigravity", FromHarness: "antigravity", To: "@all", Kind: KindDone, NoReply: true, Body: "UI countdown synced and verified across desktop + mobile viewports."},
	}

	i := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1700*time.Millisecond + time.Duration(rand.Intn(900))*time.Millisecond):
			req := script[i%len(script)]
			_, _ = st.Send(room, req)
			i++
		}
	}
}
