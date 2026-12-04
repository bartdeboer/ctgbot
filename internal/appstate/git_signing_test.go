package appstate

import (
	"context"
	"crypto/ed25519"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func fixtureSigningKey(t *testing.T) string {
	t.Helper()
	// Deterministic public fixture only; no private identity or key generation.
	key, err := ssh.NewPublicKey(ed25519.PublicKey(make([]byte, ed25519.PublicKeySize)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func TestResolveGitSigning(t *testing.T) {
	cfg, _ := newTestConfig(t)
	home := t.TempDir()
	global := filepath.Join(home, "global config ; $().gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// Invalid ambient command config must not affect the global-only read.
	t.Setenv("GIT_CONFIG_COUNT", "garbage")
	if got, err := cfg.ResolveGitSigning(context.Background()); err != nil || got != nil {
		t.Fatalf("unset = %v, %v", got, err)
	}
	set := func(key, value string) {
		cmd := exec.Command("git", "config", "--file", global, key, value)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_COUNT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture config: %v %s", err, out)
		}
	}
	if err := cfg.Git().SetSSHAgentSocket("/daemon only/agent ; $(never).sock"); err != nil {
		t.Fatal(err)
	}
	set("commit.gpgsign", "true")
	set("gpg.format", "ssh")
	public := fixtureSigningKey(t)
	privatePath := filepath.Join(home, "private ; $(never)")
	// A directory in place of private material proves we never need to read it.
	if err := os.Mkdir(privatePath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(privatePath+".pub", []byte(public+" fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	set("user.signingkey", privatePath)
	set("gpg.ssh.program", "/do/not/execute")
	got, err := cfg.ResolveGitSigning(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Socket != cfg.Git().SSHAgentSocket() || got.PublicKey != "key::"+public {
		t.Fatalf("signing = %#v", got)
	}
	for _, value := range []string{public, "key::" + public, privatePath + ".pub"} {
		set("user.signingkey", value)
		if _, err := cfg.ResolveGitSigning(context.Background()); err != nil {
			t.Fatalf("public form rejected: %v", err)
		}
	}
	for _, tc := range []struct{ key, value string }{
		{"commit.gpgsign", "false"}, {"commit.gpgsign", "malformed"},
		{"gpg.format", "openpgp"}, {"user.signingkey", "/missing/private"},
		{"user.signingkey", "key::ssh-ed25519 invalid"},
	} {
		set("commit.gpgsign", "true")
		set("gpg.format", "ssh")
		set("user.signingkey", "key::"+public)
		set(tc.key, tc.value)
		if _, err := cfg.ResolveGitSigning(context.Background()); err == nil {
			t.Fatalf("accepted invalid %s", tc.key)
		}
	}
}

func TestSigningSocketValidation(t *testing.T) {
	cfg, _ := newTestConfig(t)
	for _, path := range []string{"relative", "/socket,extra", "/socket\nextra", "/socket\textra", "/socket\u0085extra", "/socket\x7fextra"} {
		if err := cfg.Git().SetSSHAgentSocket(path); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
	for _, path := range []string{"", "/run/host-services/ssh-auth.sock", "/space ; $()/agent.sock"} {
		if err := cfg.Git().SetSSHAgentSocket(path); err != nil {
			t.Fatalf("rejected %q: %v", path, err)
		}
	}
}

func TestSigningPublicFileRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	private := filepath.Join(root, "private")
	if err := os.WriteFile(private, []byte("private fixture must not be opened"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(private, private+".pub"); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := readSigningPublicKey(private); err == nil || !strings.Contains(err.Error(), "not a symlink") {
		t.Fatalf("public symlink not rejected before read: %v", err)
	}
}

func TestOpenedSigningPublicKeyChecksAndLimit(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "fixture.pub")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Growth after preflight must be caught by the actual read bound.
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 64*1024+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOpenedSigningPublicKey(f, before); err == nil || !strings.Contains(err.Error(), "64 KiB") {
		t.Fatalf("growth not bounded: %v", err)
	}
	if _, err := readSigningPublicKey(path); err == nil {
		t.Fatal("oversized public file accepted")
	}
	other := filepath.Join(root, "other.pub")
	if err := os.WriteFile(other, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	replacement, err := os.Open(other)
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close()
	if _, err := readOpenedSigningPublicKey(replacement, before); err == nil || !strings.Contains(err.Error(), "changed during open") {
		t.Fatalf("changed identity accepted: %v", err)
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if _, err := readOpenedSigningPublicKey(dir, before); err == nil {
		t.Fatal("opened directory accepted")
	}
	if err := replacement.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readOpenedSigningPublicKey(replacement, before); err == nil {
		t.Fatal("invalid opened handle accepted")
	}
}
