package system

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bartdeboer/ctgbot/internal/appstate"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	runtimepkg "github.com/bartdeboer/ctgbot/internal/runtime"
	dockerruntime "github.com/bartdeboer/ctgbot/internal/runtime/docker"
	"github.com/bartdeboer/ctgbot/internal/sandboxengine"
)

// Exercise the actual Docker sandbox specification without starting Docker or a bridge.
func TestGitThreadAttribution(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	ctx := context.Background()
	storage := repository.NewMemory()
	first := &coremodel.Thread{ID: modeluuid.UUID{15: 1}, Label: "Team <A>"}
	second := &coremodel.Thread{ID: modeluuid.UUID{15: 2}, Label: "Team B"}
	save := func(row *coremodel.Thread) {
		t.Helper()
		if err := storage.Threads().Save(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	save(first)
	save(second)
	identity := appstate.GitIdentity{Name: "Zoë", Email: "z@example.invalid"}
	factory := dockerruntime.New(root, filepath.Join(root, "components"), sandboxengine.NewSandboxManager(nil), nil).
		WithEnv(identity.Env()...).
		WithThreadConfigResolver(threadRuntimeConfigResolver{storage: storage, gitIdentity: identity, attribution: "committer"})
	reg := coremodel.Component{Type: "codex", Name: "fixture"}
	runtime := factory.Bind(reg, factory.ComponentProfile(reg), runtimepkg.BindConfig{}).(runtimepkg.ThreadSandboxProvider)
	check := func(id modeluuid.UUID, committer string) {
		t.Helper()
		box, err := runtime.ThreadSandbox(ctx, root, id)
		if err != nil {
			t.Fatal(err)
		}
		env := []string{"HOME=" + root, "GIT_CONFIG_NOSYSTEM=1", "PATH=" + os.Getenv("PATH")}
		for _, value := range box.Env {
			if strings.HasPrefix(value, "GIT_") {
				env = append(env, value)
			}
		}
		if len(env) != 7 {
			t.Fatalf("expected exactly four Git variables: %v", env)
		}
		git := func(args ...string) string {
			cmd := exec.Command("git", args...)
			cmd.Dir, cmd.Env = root, env
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		git("init", "-q")
		git("commit", "-qm", "fixture", "--allow-empty")
		want := "Zoë|z@example.invalid|" + committer + "|z@example.invalid"
		if got := git("log", "-1", "--format=%an|%ae|%cn|%ce"); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	check(first.ID, "Zoë - Team A - 000001")
	check(second.ID, "Zoë - Team B - 000002")
	first.Label = "Renamed"
	save(first)
	check(first.ID, "Zoë - Renamed - 000001")
	check(modeluuid.Nil, "Zoë")
}
