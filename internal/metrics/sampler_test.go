package metrics

import (
	"testing"
	"unsafe"
)

// TestSampleSizeBudget guards the memory cost of the retained history. A day of
// samples at a three-second cadence is ~29 000 of these, so adding a pointer or
// widening a float32 here costs megabytes of resident memory on a device that
// shares its RAM with Android. If this fails, either shrink the field or raise
// the bound deliberately.
func TestSampleSizeBudget(t *testing.T) {
	const budget = 112
	got := unsafe.Sizeof(Sample{})
	t.Logf("Sample is %d bytes; 24 h at 3 s (28 800 points) costs %.2f MiB",
		got, float64(got)*28800/(1024*1024))
	if got > budget {
		t.Fatalf("Sample grew to %d bytes, budget is %d; a day of history would cost %.1f MiB",
			got, budget, float64(got)*28800/(1024*1024))
	}
}

func TestHistoryReturnsChronologicalOrder(t *testing.T) {
	s := NewSampler(0, 0, "/")
	s.ring = make([]Sample, 3) // small ring so wraparound is exercised

	for i := int64(1); i <= 5; i++ {
		s.store(Sample{TS: i})
	}

	history := s.History()
	if len(history) != 3 {
		t.Fatalf("expected the ring to retain 3 samples, got %d", len(history))
	}
	// The two oldest have been overwritten; what remains must still be ordered.
	for i, want := range []int64{3, 4, 5} {
		if history[i].TS != want {
			t.Errorf("history[%d].TS = %d, want %d", i, history[i].TS, want)
		}
	}
}

func TestHistoryBeforeWraparound(t *testing.T) {
	s := NewSampler(0, 0, "/")
	s.ring = make([]Sample, 10)

	s.store(Sample{TS: 1})
	s.store(Sample{TS: 2})

	history := s.History()
	if len(history) != 2 {
		t.Fatalf("expected 2 samples, got %d", len(history))
	}
	if history[0].TS != 1 || history[1].TS != 2 {
		t.Errorf("got %v, want TS 1 then 2", []int64{history[0].TS, history[1].TS})
	}
}

func TestClampPercentBounds(t *testing.T) {
	cases := []struct {
		in   float64
		want float32
	}{
		{-5, 0},
		{0, 0},
		{42.44, 42.4},
		{150, 100},
	}
	for _, c := range cases {
		if got := clampPercent(c.in); got != c.want {
			t.Errorf("clampPercent(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}
