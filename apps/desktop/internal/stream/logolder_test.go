package stream

import (
	"testing"
	"time"
)

func TestSplitTS(t *testing.T) {
	cases := []struct{ raw, ts, text string }{
		{"2026-12-14T23:10:46.123456789Z GET /health 200", "2026-12-14T23:10:46.123456789Z", "GET /health 200"},
		{"2026-12-14T23:10:46Z ", "2026-12-14T23:10:46Z", ""},
		{"2026-12-14T23:10:46.1Z", "2026-12-14T23:10:46.1Z", ""},
		{"plain line without timestamp", "", "plain line without timestamp"},
		{"127.0.0.1 - GET", "", "127.0.0.1 - GET"},
		{"", "", ""},
	}
	for _, c := range cases {
		ts, text := splitTS(c.raw)
		if ts != c.ts || text != c.text {
			t.Errorf("splitTS(%q) = %q, %q; want %q, %q", c.raw, ts, text, c.ts, c.text)
		}
	}
}

func TestPickOlder(t *testing.T) {
	line := func(ts, text string) LogLine { return LogLine{TS: ts, Text: text} }
	all := []LogLine{
		line("2026-12-14T23:00:00.5Z", "a"),
		line("2026-12-14T23:00:01Z", "b"),
		line("2026-12-14T23:00:01.25Z", "c"), // fractional digits vary: compared as times, not strings
		line("2026-12-14T23:00:02Z", "d"),    // the oldest line the UI already has
		line("2026-12-14T23:00:03Z", "e"),    // arrived meanwhile
	}
	before, _ := time.Parse(time.RFC3339Nano, "2026-12-14T23:00:02Z")

	got := pickOlder(all, before, 10)
	if len(got) != 3 || got[0].Text != "a" || got[2].Text != "c" {
		t.Fatalf("pickOlder = %+v, want a b c", got)
	}
	got = pickOlder(all, before, 2) // keeps the closest ones
	if len(got) != 2 || got[0].Text != "b" || got[1].Text != "c" {
		t.Fatalf("pickOlder count 2 = %+v, want b c", got)
	}
}

func TestNewLineTruncates(t *testing.T) {
	big := make([]byte, maxLine+10)
	for i := range big {
		big[i] = 'x'
	}
	l := newLine(LogTarget{Pod: "p", Container: "c"}, "2026-12-14T23:00:00Z "+string(big))
	if l.TS != "2026-12-14T23:00:00Z" || len(l.Text) > maxLine+20 || l.Pod != "p" {
		t.Fatalf("newLine: ts=%q len=%d", l.TS, len(l.Text))
	}
}
