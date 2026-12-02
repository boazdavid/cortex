package accounting

import (
	"strconv"
	"testing"
	"time"

	"github.com/rossoctl/cortex/core/pipeline"
)

func TestRecordThreadTimingGetAndSet(t *testing.T) {
	h := New(Options{})
	first := ThreadTiming{T0: time.Unix(100, 0), End: time.Unix(101, 0)}
	second := ThreadTiming{T0: time.Unix(200, 0), End: time.Unix(202, 0)}

	prev, had := h.recordThreadTiming("s1", "main", first)
	if had {
		t.Fatalf("first record: had=true, want false (no previous)")
	}
	if prev != (ThreadTiming{}) {
		t.Fatalf("first record: prev=%+v, want zero", prev)
	}

	prev, had = h.recordThreadTiming("s1", "main", second)
	if !had || prev != first {
		t.Fatalf("second record: (prev=%+v, had=%v), want (%+v, true)", prev, had, first)
	}

	// LastThreadTiming reads the most recently recorded value.
	got, ok := h.LastThreadTiming("s1", "main")
	if !ok || got != second {
		t.Fatalf("LastThreadTiming = (%+v, %v), want (%+v, true)", got, ok, second)
	}

	// A thread the host never saw has none.
	if _, ok := h.LastThreadTiming("s1", "other"); ok {
		t.Fatalf("LastThreadTiming for an unseen thread: ok=true, want false")
	}
}

func TestRecordThreadTimingTrim(t *testing.T) {
	h := New(Options{})
	base := time.Unix(0, 0)
	// Fill one past the cap; the oldest (by End) are dropped down to threadTimingTrimTo.
	for i := 0; i < threadTimingCap+1; i++ {
		h.recordThreadTiming("s", threadID(i), ThreadTiming{End: base.Add(time.Duration(i) * time.Second)})
	}
	h.mu.Lock()
	n := len(h.threadTiming)
	h.mu.Unlock()
	if n != threadTimingTrimTo {
		t.Fatalf("after trim: %d entries, want %d", n, threadTimingTrimTo)
	}
	// The oldest thread (id 0, End at base) was dropped; the newest survives.
	if _, ok := h.LastThreadTiming("s", threadID(0)); ok {
		t.Fatalf("oldest thread survived the trim")
	}
	if _, ok := h.LastThreadTiming("s", threadID(threadTimingCap)); !ok {
		t.Fatalf("newest thread was trimmed")
	}
}

func threadID(i int) string { return "t" + strconv.Itoa(i) }

func TestRecordRequestTimingAndPreviousThreadTiming(t *testing.T) {
	now := time.Unix(1000, 0)
	h := New(Options{Now: func() time.Time { return now }})

	// A request with no session records nothing and parks nothing.
	noSession := &pipeline.Context{}
	h.recordRequestTiming(noSession)
	if _, ok := PreviousThreadTiming(noSession); ok {
		t.Fatalf("no-session request: PreviousThreadTiming ok=true, want false")
	}

	// First request of a thread: recorded, but no previous to park.
	req1 := &pipeline.Context{SessionID: "s1", StartedAt: time.Unix(900, 0)}
	h.recordRequestTiming(req1)
	if _, ok := PreviousThreadTiming(req1); ok {
		t.Fatalf("first request: PreviousThreadTiming ok=true, want false (no previous)")
	}

	// Second request of the same thread sees the first's timing frozen on its pctx.
	now = time.Unix(2000, 0)
	req2 := &pipeline.Context{SessionID: "s1", StartedAt: time.Unix(1900, 0)}
	h.recordRequestTiming(req2)
	prev, ok := PreviousThreadTiming(req2)
	if !ok {
		t.Fatalf("second request: PreviousThreadTiming ok=false, want true")
	}
	want := ThreadTiming{T0: time.Unix(900, 0), End: time.Unix(1000, 0)}
	if prev != want {
		t.Fatalf("second request: previous=%+v, want %+v", prev, want)
	}

	// The latch: a repeated Compute (second recordRequestTiming) must not overwrite the frozen
	// previous with req2's own timing.
	now = time.Unix(3000, 0)
	h.recordRequestTiming(req2)
	if again, _ := PreviousThreadTiming(req2); again != want {
		t.Fatalf("after repeat: previous=%+v, want %+v (latch failed)", again, want)
	}
}
