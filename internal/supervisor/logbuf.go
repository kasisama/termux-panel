// Package supervisor runs and watches the panel's child processes.
//
// In Go a process manager is a few hundred lines — a goroutine per child,
// pipes into a ring buffer — which is why the panel supervises services
// itself instead of depending on systemd (unavailable under proot) or an
// external supervisord.
package supervisor

import (
	"sync"
	"time"
)

// LogLine is one captured output line.
type LogLine struct {
	Seq    int64  `json:"seq"`
	TS     int64  `json:"ts"`
	Stream string `json:"stream"` // "out", "err" or "sys"
	Text   string `json:"text"`
}

const (
	// maxLineBytes truncates pathological single lines. Without it a service
	// printing a megabyte-long line would let one buffer dwarf the panel.
	maxLineBytes = 8 * 1024
	truncSuffix  = " …[truncated]"
)

// LogBuffer keeps recent lines in memory and fans new ones out to live
// tailers. Nothing touches disk: flash on these devices is consumer grade and
// a chatty service would burn through its write budget.
//
// Retention is bounded on both axes — line count and total bytes — because a
// count-only cap is not a memory bound when line length is attacker- or
// bug-controlled.
type LogBuffer struct {
	mu       sync.RWMutex
	buf      []LogLine
	head     int // index of the oldest retained line
	count    int
	bytes    int
	maxBytes int
	seq      int64

	subMu sync.Mutex
	subs  map[chan LogLine]struct{}
}

// NewLogBuffer retains at most maxLines lines and maxBytes of text.
func NewLogBuffer(maxLines, maxBytes int) *LogBuffer {
	if maxLines <= 0 {
		maxLines = 1000
	}
	if maxBytes <= 0 {
		maxBytes = 256 * 1024
	}
	return &LogBuffer{
		buf:      make([]LogLine, maxLines),
		maxBytes: maxBytes,
		subs:     make(map[chan LogLine]struct{}),
	}
}

// Append records a line and notifies subscribers.
func (b *LogBuffer) Append(stream, text string) {
	if len(text) > maxLineBytes {
		text = text[:maxLineBytes] + truncSuffix
	}

	b.mu.Lock()
	b.seq++
	line := LogLine{Seq: b.seq, TS: time.Now().UnixMilli(), Stream: stream, Text: text}

	// Make room on both axes before writing.
	for b.count > 0 && (b.count == len(b.buf) || b.bytes+len(text) > b.maxBytes) {
		b.bytes -= len(b.buf[b.head].Text)
		b.buf[b.head] = LogLine{} // drop the string reference for the GC
		b.head = (b.head + 1) % len(b.buf)
		b.count--
	}
	b.buf[(b.head+b.count)%len(b.buf)] = line
	b.count++
	b.bytes += len(text)
	b.mu.Unlock()

	b.subMu.Lock()
	defer b.subMu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- line:
		default: // tailer is behind; drop rather than block the process
		}
	}
}

// Tail returns up to n of the most recent lines, oldest first. n <= 0 returns
// everything retained.
func (b *LogBuffer) Tail(n int) []LogLine {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if n <= 0 || n > b.count {
		n = b.count
	}
	out := make([]LogLine, 0, n)
	for i := b.count - n; i < b.count; i++ {
		out = append(out, b.buf[(b.head+i)%len(b.buf)])
	}
	return out
}

// Subscribe returns a lossy channel of future lines plus a cancel function.
func (b *LogBuffer) Subscribe() (<-chan LogLine, func()) {
	ch := make(chan LogLine, 64)

	b.subMu.Lock()
	b.subs[ch] = struct{}{}
	b.subMu.Unlock()

	return ch, func() {
		b.subMu.Lock()
		defer b.subMu.Unlock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
	}
}
