package messaging

import (
	"context"
	"fmt"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTagsMutationAndListDefaults(t *testing.T) {
	ctx := context.Background()
	db := repository.NewMemory()
	s := New(db)
	agent := coremodel.Actor{ID: "a", Label: "a", Roles: []simplerbac.Role{simplerbac.RoleAgent}}
	root := coremodel.Actor{ID: "r", Label: "r", Roles: []simplerbac.Role{simplerbac.RoleRoot}}
	chat := &coremodel.Chat{ID: modeluuid.New(), Enabled: true, Label: "team"}
	if e := db.Chats().Save(ctx, chat); e != nil {
		t.Fatal(e)
	}
	var ids []modeluuid.UUID
	for i := 0; i < 105; i++ {
		id := modeluuid.New()
		ids = append(ids, id)
		row := &coremodel.Thread{ID: id, ChatID: chat.ID, Label: fmt.Sprint(i)}
		if e := db.Threads().Save(ctx, row); e != nil {
			t.Fatal(e)
		}
		if i == 104 {
			continue
		}
		if e := db.Messages().Append(ctx, &coremodel.ThreadMessage{ID: modeluuid.New(), ThreadID: id, ChatID: chat.ID, Text: "needle", CreatedAt: time.Unix(int64(i), 0)}); e != nil {
			t.Fatal(e)
		}
	}
	tags, e := s.ChangeThreadTags(ctx, agent, ids[0], []string{" Unique-Tag-Only ", "a", "A"}, false)
	if e != nil || !reflect.DeepEqual(tags, []string{"a", "unique-tag-only"}) {
		t.Fatalf("%v %v", tags, e)
	}
	for _, actor := range []coremodel.Actor{agent, root} {
		if _, e = s.ChangeThreadTags(ctx, actor, ids[0], []string{"a"}, false); e != nil {
			t.Fatal(e)
		}
	}
	before, _ := db.Threads().GetByID(ctx, ids[0])
	for _, bad := range [][]string{{}, {"bad tag"}, {"-bad"}, {"bad-"}, {strings.Repeat("a", 33)}} {
		if _, e = s.ChangeThreadTags(ctx, agent, ids[0], bad, false); e == nil {
			t.Fatal("invalid accepted")
		}
	}
	if _, e = s.ChangeThreadTags(ctx, coremodel.Actor{ID: "u", Label: "u", Roles: []simplerbac.Role{simplerbac.RoleUser}}, ids[0], []string{"x"}, false); e == nil {
		t.Fatal("user mutation accepted")
	}
	after, _ := db.Threads().GetByID(ctx, ids[0])
	if before.TagsJSON != after.TagsJSON {
		t.Fatal("invalid mutated")
	}
	all, e := s.ListThreads(ctx, agent, ListThreadsRequest{})
	if e != nil || len(all) != 20 || all[0].ID != ids[103] {
		t.Fatalf("defaults%v %d", e, len(all))
	}
	all, e = s.ListThreads(ctx, agent, ListThreadsRequest{Limit: 999})
	if e != nil || len(all) != 100 {
		t.Fatal("cap changed")
	}
	all, e = s.ListThreads(ctx, agent, ListThreadsRequest{Tag: " A ", Limit: 1, Query: "needle"})
	if e != nil || len(all) != 1 || all[0].ID != ids[0] || all[0].Turns != nil {
		t.Fatal("filter before limit/unknown regression")
	}
	all, _ = s.ListThreads(ctx, agent, ListThreadsRequest{Query: "unique-tag-only"})
	if len(all) != 0 {
		t.Fatal("query silently searches tags")
	}
	s.TurnSnapshot = func(modeluuid.UUID) (int, int, bool) { return 1, 1, true }
	status, e := s.ThreadStatus(ctx, agent, ids[0])
	if e != nil || status.Turns == nil || status.Turns.Queued != 1 {
		t.Fatal("snapshot missing")
	}
	tags, e = s.ChangeThreadTags(ctx, root, ids[0], []string{"a", "missing"}, true)
	if e != nil || !reflect.DeepEqual(tags, []string{"unique-tag-only"}) {
		t.Fatal("remove")
	}
	sixteen := []string{}
	for i := 0; i < 16; i++ {
		sixteen = append(sixteen, fmt.Sprintf("t%d", i))
	}
	if _, e = s.ChangeThreadTags(ctx, agent, ids[1], sixteen, false); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ChangeThreadTags(ctx, agent, ids[1], []string{"extra"}, false); e == nil {
		t.Fatal("stored limit not enforced")
	}
}

func TestListRetainsEnabledNonemptyTieAndQuerySemantics(t *testing.T) {
	ctx := context.Background()
	db := repository.NewMemory()
	s := New(db)
	actor := coremodel.Actor{ID: "a", Label: "a"}
	enabled := &coremodel.Chat{ID: modeluuid.New(), Enabled: true, Label: "chat-field"}
	disabled := &coremodel.Chat{ID: modeluuid.New(), Enabled: false}
	for _, c := range []*coremodel.Chat{enabled, disabled} {
		if e := db.Chats().Save(ctx, c); e != nil {
			t.Fatal(e)
		}
	}
	var ids []modeluuid.UUID
	for i := 0; i < 4; i++ {
		id := modeluuid.New()
		ids = append(ids, id)
		chat := enabled.ID
		if i == 3 {
			chat = disabled.ID
		}
		if e := db.Threads().Save(ctx, &coremodel.Thread{ID: id, ChatID: chat, Label: "thread-field"}); e != nil {
			t.Fatal(e)
		}
		if i == 2 {
			continue
		}
		if e := db.Messages().Append(ctx, &coremodel.ThreadMessage{ID: modeluuid.New(), ChatID: chat, ThreadID: id, Text: "last-message-only", CreatedAt: time.Unix(1, 0)}); e != nil {
			t.Fatal(e)
		}
	}
	rows, e := s.ListThreads(ctx, actor, ListThreadsRequest{})
	if e != nil || len(rows) != 2 || rows[0].ID.String() > rows[1].ID.String() {
		t.Fatalf("tie/visibility regression: %v %#v", e, rows)
	}
	for _, query := range []string{"CHAT-FIELD", "thread-field", "last-message-only"} {
		rows, e = s.ListThreads(ctx, actor, ListThreadsRequest{Query: query, Limit: 1})
		if e != nil || len(rows) != 1 {
			t.Fatalf("query %s: %v %#v", query, e, rows)
		}
	}
}

func TestConcurrentTagUnion(t *testing.T) {
	ctx := context.Background()
	db := repository.NewMemory()
	s := New(db)
	id := modeluuid.New()
	if e := db.Threads().Save(ctx, &coremodel.Thread{ID: id}); e != nil {
		t.Fatal(e)
	}
	actor := coremodel.Actor{ID: "a", Label: "a", Roles: []simplerbac.Role{simplerbac.RoleAgent}}
	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func(i int) {
			_, e := s.ChangeThreadTags(ctx, actor, id, []string{fmt.Sprintf("tag%d", i)}, false)
			done <- e
		}(i)
	}
	for i := 0; i < 8; i++ {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	row, e := db.Threads().GetByID(ctx, id)
	if e != nil || len(threadTags(row.TagsJSON)) != 8 {
		t.Fatal("lost union", e)
	}
}
