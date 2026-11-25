package app_test

import (
	"context"
	"github.com/bartdeboer/ctgbot/internal/app"
	"github.com/bartdeboer/ctgbot/internal/broker"
	"github.com/bartdeboer/ctgbot/internal/commandengine"
	"github.com/bartdeboer/ctgbot/internal/commandset"
	"github.com/bartdeboer/ctgbot/internal/component"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
	"strings"
	"testing"
)

func TestListingUsesActualBrokerGate(t *testing.T) {
	ctx := context.Background()
	storage := repository.NewMemory()
	svc := app.NewService(storage, fakeResolver{storage: storage})
	chat := saveChat(t, storage, "team")
	thread := &coremodel.Thread{ID: modeluuid.New(), ChatID: chat.ID}
	if e := storage.Threads().Save(ctx, thread); e != nil {
		t.Fatal(e)
	}
	if e := storage.Messages().Append(ctx, &coremodel.ThreadMessage{ID: modeluuid.New(), ChatID: chat.ID, ThreadID: thread.ID, Text: "hello"}); e != nil {
		t.Fatal(e)
	}
	b := broker.New(nil, nil)
	release, e := b.Turns.Acquire(ctx, thread.ID)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	for _, known := range []bool{true, false} {
		var surfaces []component.CommandSurface
		if known {
			surfaces, e = svc.CommandSurfaces(ctx, *chat, b, b)
		} else {
			surfaces, e = svc.CommandSurfaces(ctx, *chat, nil, nil)
		}
		if e != nil {
			t.Fatal(e)
		}
		engine, e := commandset.NewEngineForSource(commandengine.SourceMessage, surfaces...)
		if e != nil {
			t.Fatal(e)
		}
		req := commandengine.Request{Context: commandengine.Context{ThreadID: thread.ID, Actor: coremodel.Actor{ID: "a", Label: "a", Roles: []simplerbac.Role{simplerbac.RoleAgent}}}}
		result, e := engine.Run(ctx, req, []string{"thread", "list"})
		if e != nil {
			t.Fatal(e)
		}
		if known && !strings.Contains(result.Text, "turns: 1 (active: 1, queued: 0)") {
			t.Fatal(result.Text)
		}
		if !known && strings.Contains(result.Text, "turns:") {
			t.Fatal("invented zero")
		}
	}
}
