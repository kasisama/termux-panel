package supervisor

import (
	"strings"
	"testing"
)

// TestLogBufferBytesCap is the regression guard for an unbounded-memory bug: a
// line-count cap alone is not a memory bound, because line length is decided by
// whatever the supervised service prints.
func TestLogBufferBytesCap(t *testing.T) {
	const maxBytes = 4096
	b := NewLogBuffer(1000, maxBytes)

	for i := 0; i < 200; i++ {
		b.Append("out", strings.Repeat("x", 512))
	}

	b.mu.RLock()
	bytes, count := b.bytes, b.count
	b.mu.RUnlock()

	if bytes > maxBytes {
		t.Errorf("retained %d bytes, cap is %d", bytes, maxBytes)
	}
	if count == 0 {
		t.Error("buffer evicted everything; it should keep what fits")
	}
}

func TestLogBufferTruncatesHugeLines(t *testing.T) {
	b := NewLogBuffer(10, 1<<20)
	b.Append("out", strings.Repeat("y", maxLineBytes*3))

	lines := b.Tail(1)
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d", len(lines))
	}
	if len(lines[0].Text) > maxLineBytes+len(truncSuffix) {
		t.Errorf("line kept %d bytes, expected truncation near %d", len(lines[0].Text), maxLineBytes)
	}
	if !strings.HasSuffix(lines[0].Text, truncSuffix) {
		t.Error("truncated line should be marked as such")
	}
}

func TestLogBufferTailOrderAcrossWraparound(t *testing.T) {
	b := NewLogBuffer(3, 1<<20)
	for _, text := range []string{"a", "b", "c", "d", "e"} {
		b.Append("out", text)
	}

	lines := b.Tail(0)
	if len(lines) != 3 {
		t.Fatalf("expected 3 retained lines, got %d", len(lines))
	}
	for i, want := range []string{"c", "d", "e"} {
		if lines[i].Text != want {
			t.Errorf("lines[%d] = %q, want %q", i, lines[i].Text, want)
		}
	}
}

func TestLogBufferTailLimit(t *testing.T) {
	b := NewLogBuffer(10, 1<<20)
	for _, text := range []string{"a", "b", "c"} {
		b.Append("out", text)
	}

	lines := b.Tail(2)
	if len(lines) != 2 || lines[0].Text != "b" || lines[1].Text != "c" {
		t.Errorf("Tail(2) returned %d lines, wanted the newest two", len(lines))
	}
}

func TestBackoffDelayIsCapped(t *testing.T) {
	if d := backoffDelay(1); d.Seconds() != 1 {
		t.Errorf("first retry delay = %v, want 1s", d)
	}
	if d := backoffDelay(50).Minutes(); d != 1 {
		t.Errorf("delay should cap at 1 minute, got %v minutes", d)
	}
}
