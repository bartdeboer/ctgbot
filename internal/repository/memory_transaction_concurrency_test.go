package repository

import (
	"context"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"testing"
	"time"
)

func TestMemoryTransactionSerializesOtherWriters(t *testing.T) {
	for _, ordinary := range []bool{false, true} {
		name := "transaction"
		if ordinary {
			name = "ordinary-write"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			store := NewMemory()
			first := modeluuid.New()
			second := modeluuid.New()
			entered := make(chan struct{})
			release := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				done <- store.Transaction(ctx, func(tx Storage) error {
					// Deterministic certificate: the original lock remains held throughout fn.
					if store.mu.TryLock() {
						store.mu.Unlock()
						t.Error("original storage unlocked during transaction")
					}
					if e := tx.Threads().Save(ctx, &coremodel.Thread{ID: first, Label: "first"}); e != nil {
						return e
					}
					close(entered)
					<-release
					return nil
				})
			}()
			<-entered
			attempted := make(chan struct{})
			otherDone := make(chan error, 1)
			go func() {
				close(attempted)
				save := func(s Storage) error { return s.Threads().Save(ctx, &coremodel.Thread{ID: second, Label: "second"}) }
				if ordinary {
					otherDone <- save(store)
				} else {
					otherDone <- store.Transaction(ctx, save)
				}
			}()
			<-attempted
			select {
			case e := <-otherDone:
				t.Errorf("writer finished before transaction released: %v", e)
				otherDone <- e
			case <-time.After(10 * time.Millisecond):
			}
			close(release)
			if e := <-done; e != nil {
				t.Fatal(e)
			}
			if e := <-otherDone; e != nil {
				t.Fatal(e)
			}
			for _, id := range []modeluuid.UUID{first, second} {
				row, e := store.Threads().GetByID(ctx, id)
				if e != nil || row == nil {
					t.Fatalf("lost committed row: %v %v", id, e)
				}
			}
		})
	}
}

func TestMemoryTransactionErrorRollsBackAndUnlocks(t *testing.T) {
	ctx := context.Background()
	store := NewMemory()
	id := modeluuid.New()
	err := store.Transaction(ctx, func(tx Storage) error {
		if e := tx.Threads().Save(ctx, &coremodel.Thread{ID: id}); e != nil {
			return e
		}
		return context.Canceled
	})
	if err != context.Canceled {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		row, e := store.Threads().GetByID(ctx, id)
		if row != nil {
			t.Error("rollback retained row")
		}
		if e == nil {
			e = store.Transaction(ctx, func(tx Storage) error { return tx.Threads().Save(ctx, &coremodel.Thread{ID: id}) })
		}
		done <- e
	}()
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("lock retained on error")
	}
}
