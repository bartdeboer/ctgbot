package codex

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/bartdeboer/ctgbot/internal/commandengine"
	"github.com/bartdeboer/ctgbot/internal/component/agentcommon"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
)

const fixtureSession = "019b7ca1-ad40-783a-9345-6d3afd8fa360"

type migrationRuntime struct {
	testRuntime
	t      *testing.T
	report string
	err    error
}

func (r *migrationRuntime) Exec(ctx context.Context, workspace string, thread modeluuid.UUID, commands commandengine.CommandExecutor, stdout, stderr io.Writer, name string, args ...string) error {
	if _, ok := ctx.Deadline(); !ok || workspace != "" || !thread.IsNull() || commands != nil {
		r.t.Fatal("expected scoped profile-only Exec with a deadline")
	}
	r.execCalls++
	r.execName, r.execArgs = name, args
	io.WriteString(stderr, "PRIVATE diagnostic")
	io.WriteString(stdout, r.report)
	return r.err
}

func TestThreadMigrationCommands(t *testing.T) {
	ctx := context.Background()
	rt := &migrationRuntime{t: t}
	c := &Component{Core: agentcommon.Core{
		Registration: coremodel.Component{ID: modeluuid.New(), Type: Type, Name: "work"},
		Runtime:      rt, Storage: repository.NewMemory(),
	}}
	thread := coremodel.Thread{ID: modeluuid.New(), ChatID: modeluuid.New()}
	engine := newCodexCommandEngine(t, c, commandengine.SourceMessage)
	root := commandengine.Request{Context: commandengine.Context{
		Source: commandengine.SourceMessage, ThreadID: thread.ID, ChatID: thread.ChatID,
		Actor: commandengine.Actor{Roles: []simplerbac.Role{simplerbac.RoleRoot}},
	}}
	status := []string{"codex", "thread", "migration", "status"}
	apply := []string{"codex/work", "thread", "migration", "apply"}
	for _, id := range []string{"", "--apply", fixtureSession} {
		thread.ID = modeluuid.New()
		root.Context.ThreadID = thread.ID
		if err := c.SaveStoredProviderThreadID(ctx, &thread, id); err != nil {
			t.Fatal(err)
		}
		if id != fixtureSession {
			if _, err := engine.Run(ctx, root, apply); err == nil {
				t.Fatal("accepted invalid mapping")
			}
		}
	}
	bridge := newCodexCommandEngine(t, c, commandengine.SourceHostbridge)
	for _, argv := range [][]string{status, apply} {
		for _, role := range []simplerbac.Role{simplerbac.RoleUser, simplerbac.RoleAgent, simplerbac.RoleElevated} {
			base := root
			base.Context.Actor.Roles = []simplerbac.Role{role}
			if _, err := engine.Run(ctx, base, argv); err == nil {
				t.Fatalf("allowed %s to run %v", role, argv)
			}
		}
		if _, err := bridge.Run(ctx, root, argv); err == nil {
			t.Fatal("accepted migration via Hostbridge")
		}
		if _, err := engine.Run(ctx, root, append(argv, "--apply")); err == nil {
			t.Fatal("accepted additional arguments")
		}
		other := root
		other.Context.ThreadID = modeluuid.New()
		if _, err := engine.Run(ctx, other, argv); err == nil {
			t.Fatal("used another thread's mapping")
		}
	}
	if rt.execCalls != 0 {
		t.Fatal("rejected commands reached Codex")
	}

	for _, tc := range []struct {
		argv         []string
		status, want string
	}{
		{status, "eligible", "Legacy"},
		{apply, "skipped_busy", "busy"},
		{apply, "migrated", "Migrated"},
		{status, "already_paginated", "already"},
		{apply, "already_paginated", "already"},
		{status, "skipped_empty", "Empty"},
	} {
		rt.report = `{"outcomes":[{"thread_id":"` + fixtureSession + `","status":"` + tc.status + `","rollout_path":"PRIVATE"}]}`
		before := rt.execCalls
		result, err := engine.Run(ctx, root, tc.argv)
		if err != nil || result.PassthroughPrompt != "" || !strings.Contains(result.Text, tc.want) || strings.Contains(result.Text, "PRIVATE") {
			t.Fatalf("%v: %+v, %v", tc.argv, result, err)
		}
		want := []string{"migrate-rollouts", "--thread", fixtureSession, "--json"}
		if tc.argv[3] == "apply" {
			want = append(want, "--apply")
		}
		if rt.execCalls != before+1 || rt.execName != "codex" || !slices.Equal(rt.execArgs, want) {
			t.Fatalf("unexpected invocation: %s %v", rt.execName, rt.execArgs)
		}
	}
	rt.err = errors.New("PRIVATE unsupported CLI")
	if _, err := engine.Run(ctx, root, apply); err == nil || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatalf("unexpected runtime error: %v", err)
	}
	rt.report = `{"outcomes":[{"thread_id":"` + fixtureSession + `","status":"failed","failure_reason":"missing_sqlite_metadata","message":"PRIVATE"}]}`
	if _, err := engine.Run(ctx, root, apply); err == nil || !strings.Contains(err.Error(), "SQLite") || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatalf("unexpected failure report: %v", err)
	}
}

func TestMigrationRejectsUnconfirmedResults(t *testing.T) {
	const row = `{"thread_id":"` + fixtureSession + `","status":"migrated"}`
	for _, data := range []string{
		"PRIVATE", `{"outcomes":[]}`, `{"outcomes":[` + row + `,` + row + `]}`,
		`{"outcomes":[{"thread_id":"other","status":"migrated"}]}`,
		`{"outcomes":[{"thread_id":"` + fixtureSession + `","status":"failed","message":"PRIVATE"}]}`,
		`{"outcomes":[{"thread_id":"` + fixtureSession + `","status":"eligible"}]}`,
	} {
		if _, err := migrationApply.result(fixtureSession, []byte(data), nil); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatalf("unexpected result for %q: %v", data, err)
		}
	}
	if _, err := migrationStatus.result(fixtureSession, []byte(`{"outcomes":[`+row+`]}`), nil); err == nil {
		t.Fatal("accepted a mutation result on dry run")
	}
}
