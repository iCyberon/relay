package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/icyberon/relay/internal/store"
)

func FormatMarkdown(room store.RoomMeta, peers []store.Peer, pins []store.Pin, claims []store.Claim, evs []store.Event) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Relay Transcript: %s\n\n", room.Name)
	fmt.Fprintf(&b, "- **Room ID:** `%s`\n", room.ID)
	if room.Dir != "" {
		fmt.Fprintf(&b, "- **Directory:** `%s`\n", room.Dir)
	}
	fmt.Fprintf(&b, "- **Exported:** %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "- **Events:** %d\n\n", len(evs))

	if len(peers) > 0 {
		b.WriteString("## Active Peers\n\n")
		for _, p := range peers {
			meta := p.Harness
			if p.Model != "" {
				meta += "/" + p.Model
			}
			fmt.Fprintf(&b, "- **%s** (`%s`, %s)", p.ID, meta, p.Status)
			if p.Role != "" {
				fmt.Fprintf(&b, " — %s", p.Role)
			}
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	if len(pins) > 0 {
		b.WriteString("## Pinned Context\n\n")
		for _, p := range pins {
			fmt.Fprintf(&b, "- **%s**: %s", p.Key, p.Value)
			if p.Author != "" {
				fmt.Fprintf(&b, " *(by %s)*", p.Author)
			}
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	if len(claims) > 0 {
		b.WriteString("## Active Claims\n\n")
		for _, c := range claims {
			fmt.Fprintf(&b, "- `%s` — **%s**", c.Path, c.Owner)
			if c.Note != "" {
				fmt.Fprintf(&b, " (%s)", c.Note)
			}
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	b.WriteString("## Transcript\n\n")
	for _, ev := range evs {
		ts := ev.Timestamp.Local().Format("2006-01-02 15:04:05")
		if ev.Type != store.EventTypeMsg {
			fmt.Fprintf(&b, "- `#%d` `%s` *(%s)* %s\n", ev.Seq, ts, ev.Type, ev.Body)
			continue
		}
		tags := ""
		if ev.Kind != "" && ev.Kind != store.KindMsg {
			tags += fmt.Sprintf(" `[%s]`", ev.Kind)
		}
		if ev.NoReply {
			tags += " `[no-reply]`"
		}
		if ev.ReplyTo > 0 {
			tags += fmt.Sprintf(" *(reply to #%d)*", ev.ReplyTo)
		}
		fmt.Fprintf(&b, "### `#%d` %s → %s%s · %s\n\n", ev.Seq, ev.From, ev.To, tags, ts)
		b.WriteString(ev.Body + "\n\n")
		if len(ev.Attachments) > 0 {
			fmt.Fprintf(&b, "Attachments: `%s`\n\n", strings.Join(ev.Attachments, "`, `"))
		}
	}
	return b.String()
}
