package docker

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
	runtimepkg "github.com/bartdeboer/ctgbot/internal/runtime"
)

func TestSigningEnvPreservesExistingGitConfig(t *testing.T) {
	env := []string{"GIT_AUTHOR_NAME=Fixture", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=example.keep", "GIT_CONFIG_VALUE_0=preserved"}
	got, err := signingEnv(env, "key::ssh-ed25519 fixture")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"GIT_CONFIG_COUNT": "4", "GIT_CONFIG_KEY_0": "example.keep", "GIT_CONFIG_VALUE_0": "preserved", "SSH_AUTH_SOCK": signingSocketPath} {
		if findEnv(got, key) != want {
			t.Fatalf("%s not preserved: %v", key, got)
		}
	}
	// Ask actual Git to interpret the defaults, without invoking a signer.
	home := t.TempDir()
	for key, want := range map[string]string{"example.keep": "preserved", "commit.gpgsign": "true", "gpg.format": "ssh", "user.signingkey": "key::ssh-ed25519 fixture"} {
		cmd := exec.Command("git", "config", "--get", key)
		cmd.Dir = home
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + filepath.Join(home, "absent")}, got...)
		out, err := cmd.Output()
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("git %s = %q, %v", key, out, err)
		}
	}
	for _, env := range [][]string{
		{"SSH_AUTH_SOCK=/ambient"},
		{"GIT_CONFIG_COUNT=garbage"},
		{"GIT_CONFIG_COUNT=1"},
		{"GIT_CONFIG_KEY_0=orphan"},
		{"GIT_CONFIG_PARAMETERS=anything"},
		{"GIT_CONFIG_COUNT=0", "GIT_CONFIG_COUNT=0"},
		{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=gpg.ssh.program", "GIT_CONFIG_VALUE_0=arbitrary"},
		{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=commit.gpgsign", "GIT_CONFIG_VALUE_0=false"},
	} {
		if _, err := signingEnv(env, "public"); err == nil {
			t.Fatalf("accepted conflicting/malformed env %v", env)
		}
	}
}

func TestSigningOnlyThreadSandbox(t *testing.T) {
	for _, group := range []string{"", "0", "2345"} {
		for _, enabled := range []bool{false, true} {
			for _, thread := range []bool{false, true} {
				root := t.TempDir()
				f := New(root, filepath.Join(root, "components"), fakeSandboxManager{}, nil)
				if enabled {
					f = f.WithGitSigning(&appstate.GitSigning{Group: group, Socket: "/daemon only/agent ; $().sock", PublicKey: "key::ssh-ed25519 fixture"})
				}
				reg := coremodel.Component{Type: "codex", Name: "test"}
				r := f.Bind(reg, f.ComponentProfile(reg), runtimepkg.BindConfig{Env: []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=example.keep", "GIT_CONFIG_VALUE_0=yes"}}).(*Runtime)
				id := modeluuid.Nil
				if thread {
					id = modeluuid.New()
				}
				box, cleanup, err := r.sandbox(context.Background(), filepath.Join(root, "workspace"), id, nil, false)
				if err != nil {
					t.Fatal(err)
				}
				cleanup()
				if box.User != "1000:1000" {
					t.Fatalf("primary identity changed: %q", box.User)
				}
				groups := box.ContainerSpec().SupplementaryGroups
				if enabled && thread && group != "" {
					if len(groups) != 1 || groups[0] != group {
						t.Fatalf("group not forwarded: %v", groups)
					}
				} else if len(groups) != 0 {
					t.Fatalf("unexpected group addition: %v", groups)
				}
				want := enabled && thread
				mounts := 0
				for _, mount := range box.Mounts {
					if mount.Target == signingSocketPath {
						mounts++
						if mount.Source != f.signing.Socket {
							t.Fatalf("socket source modified: %q", mount.Source)
						}
					}
				}
				if (mounts == 1) != want || mounts > 1 {
					t.Fatalf("enabled=%v thread=%v mounts=%d", enabled, thread, mounts)
				}
				if (findEnv(box.Env, "SSH_AUTH_SOCK") == signingSocketPath) != want {
					t.Fatalf("auth/unset signer leakage: %v", box.Env)
				}
				count := "1"
				if want {
					count = "4"
				}
				if findEnv(box.Env, "GIT_CONFIG_COUNT") != count {
					t.Fatalf("existing env lost: %v", box.Env)
				}
			}
		}
	}

}
