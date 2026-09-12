package metrics

// store appends to the ring buffer, honouring the downsampling stride chosen
// at construction. The newest sample is always kept as `latest` regardless of
// the stride, so the live view never lags.
func (s *Sampler) store(sample Sample) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.latest = sample
	s.hasData = true
	s.seq++

	if s.storeEvery > 1 && s.seq%s.storeEvery != 0 {
		return
	}
	s.ring[s.next] = sample
	s.next = (s.next + 1) % len(s.ring)
	if s.next == 0 {
		s.filled = true
	}
}

// History returns the retained samples in chronological order.
func (s *Sampler) History() []Sample {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.filled {
		out := make([]Sample, s.next)
		copy(out, s.ring[:s.next])
		return out
	}
	out := make([]Sample, 0, len(s.ring))
	out = append(out, s.ring[s.next:]...)
	out = append(out, s.ring[:s.next]...)
	return out
}

// Latest returns the most recent sample and whether one exists yet.
func (s *Sampler) Latest() (Sample, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.latest, s.hasData
}

// HistoryDownsampled returns at most maxPoints samples spread evenly across the
// retained window, always including the newest one.
//
// A full day of history is ~29 000 points; serialising that as JSON would be a
// multi-megabyte response for a chart a few hundred pixels wide, so the stride
// is applied server-side.
func (s *Sampler) HistoryDownsampled(maxPoints int) []Sample {
	all := s.History()
	if maxPoints <= 0 || len(all) <= maxPoints {
		return all
	}

	stride := float64(len(all)-1) / float64(maxPoints-1)
	out := make([]Sample, 0, maxPoints)
	for i := 0; i < maxPoints-1; i++ {
		out = append(out, all[int(float64(i)*stride)])
	}
	// Pin the newest sample so the chart's right edge is always current.
	return append(out, all[len(all)-1])
}

// Subscribe returns a channel of future samples plus a cancel function. The
// channel is buffered and lossy: a subscriber that stops reading is skipped
// rather than allowed to stall the sampler.
func (s *Sampler) Subscribe() (<-chan Sample, func()) {
	ch := make(chan Sample, 4)

	s.subMu.Lock()
	s.subs[ch] = struct{}{}
	s.subMu.Unlock()

	return ch, func() {
		s.subMu.Lock()
		defer s.subMu.Unlock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch)
		}
	}
}

func (s *Sampler) broadcast(sample Sample) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- sample:
		default: // subscriber is behind; drop this point for it
		}
	}
}
