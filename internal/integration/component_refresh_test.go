package integration

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bartdeboer/ctgbot/internal/app"
	"github.com/bartdeboer/ctgbot/internal/commandengine"
	"github.com/bartdeboer/ctgbot/internal/commandset"
	"github.com/bartdeboer/ctgbot/internal/component"
	"github.com/bartdeboer/ctgbot/internal/component/agentcommon"
	"github.com/bartdeboer/ctgbot/internal/component/claude"
	"github.com/bartdeboer/ctgbot/internal/component/codex"
	"github.com/bartdeboer/ctgbot/internal/component/copilot"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	runtimepkg "github.com/bartdeboer/ctgbot/internal/runtime"
	"github.com/bartdeboer/ctgbot/internal/runtime/docker"
	"github.com/bartdeboer/ctgbot/internal/sandboxengine"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
)

type refreshResolver struct{ loaded *component.Loaded }

func (r refreshResolver) ResolveComponentRef(_ context.Context, ref string) (*coremodel.Component, error) {
	if ref != r.loaded.Registration.Ref() {
		return nil, fmt.Errorf("unexpected ref: %s", ref)
	}
	return &r.loaded.Registration, nil
}

func (r refreshResolver) ResolveComponent(_ context.Context, id modeluuid.UUID) (*component.Loaded, error) {
	if id != r.loaded.Registration.ID {
		return nil, fmt.Errorf("unexpected registration: %s", id)
	}
	return r.loaded, nil
}

// Exercise both command surfaces through the real Docker runtime, substituting
// only the docker executable. No thread, chat or workspace is provisioned.
func TestComponentContainerRefresh(t *testing.T) {
	root := t.TempDir()
	log := filepath.Join(root, "calls")
	t.Setenv("CALLS", log)
	t.Setenv("PATH", root)
	const script = `#!/bin/sh
echo "$*" >> "$CALLS"
case "$1 $2" in
  "inspect --type") case "$ACTIVITY" in
    missing) echo 'No such container' >&2; exit 1;;
    error) echo 'daemon unavailable' >&2; exit 1;;
    *) echo "$ACTIVITY";;
  esac;;
  "inspect -f") echo running;;
  "rm -f") exit 0;;
  *) exit 2;;
esac
`
	if err := os.WriteFile(filepath.Join(root, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	factory := docker.New(root, root, sandboxengine.NewSandboxManager(nil), nil)
	for _, provider := range []string{"codex", "claude", "copilot"} {
		t.Run(provider, func(t *testing.T) {
			reg := coremodel.Component{ID: modeluuid.New(), Type: provider, Name: "work"}
			ns := "work-" + provider
			target := "ctgbot-" + ns + "-auth"
			if provider == "codex" {
				reg.Name, ns, target = "codex", "", "ctgbot-auth-codex"
			}
			rt := factory.Bind(reg, factory.ComponentProfile(reg), runtimepkg.BindConfig{ContainerNamespace: ns})
			core := agentcommon.Core{Registration: reg, Runtime: rt}
			var agent interface {
				component.Component
				component.CommandSurface
			}
			switch provider {
			case "codex":
				agent = &codex.Component{Core: core}
			case "claude":
				agent = &claude.Component{Core: core}
			case "copilot":
				agent = &copilot.Component{Core: core}
			}
			bound := []commandset.BoundSurface{{ComponentType: provider, ComponentRef: reg.Ref(), Surface: agent}}
			ctx := t.Context()
			chat, err := commandset.NewBoundEngineForSource(commandengine.SourceMessage, bound)
			if err != nil {
				t.Fatal(err)
			}
			bridge, err := commandset.NewBoundEngineForSource(commandengine.SourceHostbridge, bound)
			if err != nil {
				t.Fatal(err)
			}
			req := commandengine.Request{Context: commandengine.Context{ThreadID: modeluuid.New(), Actor: coremodel.Actor{Roles: []simplerbac.Role{simplerbac.RoleRoot}}}}
			args := []string{reg.Ref(), "component", "refresh"}
			if err := os.WriteFile(log, nil, 0600); err != nil {
				t.Fatal(err)
			}
			for _, role := range []simplerbac.Role{simplerbac.RoleAgent, simplerbac.RoleUser, simplerbac.RoleElevated} {
				other := req
				other.Context.Actor.Roles = []simplerbac.Role{role}
				if _, err := chat.Run(ctx, other, args); err == nil {
					t.Fatalf("allowed %s", role)
				}
			}
			if _, err := bridge.Run(ctx, req, args); err == nil {
				t.Fatal("exposed to Hostbridge")
			}
			if _, err := chat.Run(ctx, req, append(args, "all")); err == nil {
				t.Fatal("accepted extra arguments")
			}
			svc := app.NewService(repository.NewMemory(), refreshResolver{&component.Loaded{Registration: reg, Component: agent}})
			surfaces, err := svc.CLICommandSurfaces(ctx)
			if err != nil {
				t.Fatal(err)
			}
			cli, err := commandset.NewEngineForSource(commandengine.SourceCLI, surfaces...)
			if err != nil {
				t.Fatal(err)
			}
			runCLI := func(args ...string) error {
				_, err := cli.Run(ctx, req, append([]string{"component", reg.Ref()}, args...))
				return err
			}
			if err := runCLI("container", "refresh", "all"); err == nil {
				t.Fatal("accepted CLI extra arguments")
			}
			if calls, err := os.ReadFile(log); err != nil || len(calls) != 0 {
				t.Fatalf("denied invocation reached Docker: %s %v", calls, err)
			}
			for _, activity := range []string{`["login"]`, "error", "bad-json", "missing", "null"} {
				t.Setenv("ACTIVITY", activity)
				err := runCLI("container", "refresh")
				if activity == `["login"]` && (err == nil || !strings.Contains(err.Error(), "busy")) {
					t.Fatalf("active login: %v", err)
				}
				if (err == nil) != (activity == "null" || activity == "missing") {
					t.Fatalf("activity=%s: %v", activity, err)
				}
			}
			t.Setenv("ACTIVITY", "[]")
			if result, err := chat.Run(ctx, req, args); err != nil || result.PassthroughPrompt != "" || !strings.Contains(result.Text, "refreshed") {
				t.Fatalf("chat: %+v %v", result, err)
			}
			calls, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(calls), "rm -f "+target+"\n") != 2 {
				t.Fatalf("expected two idle removals, got:\n%s", calls)
			}
			for _, line := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
				if !strings.HasSuffix(line, " "+target) {
					t.Fatalf("wrong target: %s", line)
				}
			}
		})
	}
}
