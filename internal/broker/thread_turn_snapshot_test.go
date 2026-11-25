package broker

import (
	"context"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"testing"
	"time"
)

func TestTurnSnapshotAdmissionsCancellationAndRelease(t *testing.T) {
	g := NewThreadTurnGate()
	id := modeluuid.New()
	other := modeluuid.New()
	release, err := g.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	assert := func(a, q int) {
		t.Helper()
		x, y, k := g.ThreadTurns(id)
		if !k || x != a || y != q {
			t.Fatalf("snapshot %d,%d,%v want%d,%d", x, y, k, a, q)
		}
	}
	assert(1, 0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		r, e := g.Acquire(ctx, id)
		if e == nil {
			r()
		}
		done <- e
	}()
	deadline := time.After(time.Second)
	for {
		_, q, _ := g.ThreadTurns(id)
		if q == 1 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("no waiter")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	assert(1, 1)
	a, q, k := g.ThreadTurns(other)
	if !k || a != 0 || q != 0 {
		t.Fatal("other thread polluted")
	}
	cancel()
	if <-done == nil {
		t.Fatal("canceled waiter acquired")
	}
	assert(1, 0)
	release()
	release()
	assert(0, 0)
	// A pending admission is not a fabricated active callback.
	g.mu.Lock()
	g.gates[id] = &threadTurnSemaphore{sem: make(chan struct{}, 1), refs: 7, waiting: 1}
	g.mu.Unlock()
	assert(0, 1)
	var nilGate *ThreadTurnGate
	if _, _, known := nilGate.ThreadTurns(id); known {
		t.Fatal("nil source reported known")
	}
}
func TestTurnSnapshotConcurrentHandoffs(t *testing.T) {
	g := NewThreadTurnGate()
	id := modeluuid.New()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			r, e := g.Acquire(context.Background(), id)
			if e != nil {
				panic(e)
			}
			r()
		}
	}()
	for {
		a, q, _ := g.ThreadTurns(id)
		if a < 0 || a > 1 || q < 0 {
			t.Fatalf("invalid%d,%d", a, q)
		}
		select {
		case <-done:
			return
		default:
		}
	}
}
