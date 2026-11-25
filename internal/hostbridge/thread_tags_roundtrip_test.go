package hostbridge_test

import (
	"context"
	"encoding/gob"
	"github.com/bartdeboer/ctgbot/internal/commandengine"
	"github.com/bartdeboer/ctgbot/internal/commandset"
	messagingcomponent "github.com/bartdeboer/ctgbot/internal/component/messaging"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/hostbridge"
	"github.com/bartdeboer/ctgbot/internal/hostbridge/cmdsurface"
	serverpkg "github.com/bartdeboer/ctgbot/internal/hostbridge/server"
	gobtransport "github.com/bartdeboer/ctgbot/internal/hostbridge/transport/gob"
	"github.com/bartdeboer/ctgbot/internal/messaging"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
	"net"
	"testing"
)

func TestThreadTagsCompleteGobPath(t *testing.T) {
	cmdsurface.RegisterGobTypes(gob.Register)
	ctx := context.Background()
	store := repository.NewMemory()
	row := &coremodel.Thread{ID: modeluuid.New()}
	if e := store.Threads().Save(ctx, row); e != nil {
		t.Fatal(e)
	}
	engine, e := commandset.NewEngineForSource(commandengine.SourceHostbridge, messagingcomponent.New(messaging.New(store), nil))
	if e != nil {
		t.Fatal(e)
	}
	for _, verb := range []string{"add", "remove"} {
		req, e := engine.Parse(ctx, commandengine.Request{Context: commandengine.Context{ThreadID: row.ID, Actor: coremodel.Actor{ID: "agent", Label: "agent", Roles: []simplerbac.Role{simplerbac.RoleAgent}}}}, []string{"thread", "tags", verb, "film"})
		if e != nil {
			t.Fatal(e)
		}
		client, remote := net.Pipe()
		server := serverpkg.NewCommandServer(engine)
		done := make(chan error, 1)
		go func() { done <- (&gobtransport.Server{Handler: server}).ServeConn(ctx, remote) }()
		runner := &gobtransport.CommandRunner{Transport: &gobtransport.DialTransport{Dialer: staticDialer{conn: client}}}
		_, e = runner.RunCommand(ctx, hostbridge.CommandRequest{Request: req})
		client.Close()
		if e != nil {
			t.Fatal(e)
		}
		if e = <-done; e != nil {
			t.Fatal(e)
		}
		loaded, e := store.Threads().GetByID(ctx, row.ID)
		if e != nil {
			t.Fatal(e)
		}
		want := `["film"]`
		if verb == "remove" {
			want = `[]`
		}
		if loaded.TagsJSON != want {
			t.Fatalf("stored %q want%q", loaded.TagsJSON, want)
		}
	}
}
