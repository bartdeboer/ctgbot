package gormstorage

import (
	"context"
	"encoding/json"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/messaging"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestThreadTagsPersistReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tags.db")
	open := func() *GORMStorage {
		db, e := gorm.Open(sqlite.Open(path), &gorm.Config{})
		if e != nil {
			t.Fatal(e)
		}
		s := New(db)
		if e = s.AutoMigrate(ctx); e != nil {
			t.Fatal(e)
		}
		return s
	}
	s := open()
	row := &coremodel.Thread{ID: modeluuid.New(), TagsJSON: `["film","review"]`}
	if e := s.Threads().Save(ctx, row); e != nil {
		t.Fatal(e)
	}
	db, _ := s.db.DB()
	if e := db.Close(); e != nil {
		t.Fatal(e)
	}
	s = open()
	loaded, e := s.Threads().GetByID(ctx, row.ID)
	if e != nil || loaded.TagsJSON != row.TagsJSON {
		t.Fatalf("%v %#v", e, loaded)
	}
}

func TestSQLiteConcurrentTagMutationDoesNotLoseAcknowledgedTags(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "concurrent.db")
	db, e := gorm.Open(sqlite.Open(path+"?_busy_timeout=100"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	store := New(db)
	if e = store.AutoMigrate(ctx); e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	row := &coremodel.Thread{ID: modeluuid.New(), ChatID: modeluuid.New()}
	if e = store.Threads().Save(ctx, row); e != nil {
		t.Fatal(e)
	}
	service := messaging.New(store)
	actor := coremodel.Actor{ID: "a", Label: "a", Roles: []simplerbac.Role{simplerbac.RoleAgent}}
	type outcome struct {
		tag string
		err error
	}
	done := make(chan outcome, 2)
	start := make(chan struct{})
	for _, tag := range []string{"one", "two"} {
		go func(tag string) {
			<-start
			_, err := service.ChangeThreadTags(ctx, actor, row.ID, []string{tag}, false)
			done <- outcome{tag, err}
		}(tag)
	}
	close(start)
	acknowledged := []string{}
	for i := 0; i < 2; i++ {
		v := <-done
		if v.err == nil {
			acknowledged = append(acknowledged, v.tag)
		} else if !strings.Contains(strings.ToLower(v.err.Error()), "locked") {
			t.Fatal(v.err)
		}
	}
	loaded, e := store.Threads().GetByID(ctx, row.ID)
	if e != nil {
		t.Fatal(e)
	}
	var tags []string
	if e = json.Unmarshal([]byte(loaded.TagsJSON), &tags); e != nil {
		t.Fatal(e)
	}
	for _, tag := range acknowledged {
		if !slices.Contains(tags, tag) {
			t.Fatalf("acknowledged tag %s lost: %v", tag, tags)
		}
	}
	if len(acknowledged) == 0 {
		t.Fatal("neither writer committed")
	}
	// SQLITE_BUSY/locked is an explicit error, not a retry or successful union.
}
