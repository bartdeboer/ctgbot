package appstate

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/crypto/ssh"
)

// GitSigning contains explicit socket/group access and portable PUBLIC signing defaults.
type GitSigning struct {
	Socket    string
	Group     string
	PublicKey string
}

func (g GitConfig) SSHAgentSocket() string { return g.cfg.string("git.ssh-agent-socket", "") }

func (g GitConfig) SetSSHAgentSocket(path string) error {
	path = strings.TrimSpace(path)
	if err := validateSigningSocket(path); err != nil {
		return err
	}
	return g.cfg.persistString("git.ssh-agent-socket", path)
}

// SSHAgentGroup keeps empty distinct from the explicitly requested group zero.
func (g GitConfig) SSHAgentGroup() string { return g.cfg.string("git.ssh-agent-group", "") }

func (g GitConfig) SetSSHAgentGroup(raw string) error {
	group, err := parseSigningGroup(raw)
	if err != nil {
		return err
	}
	return g.cfg.persistString("git.ssh-agent-group", group)
}

func parseSigningGroup(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("git.ssh-agent-group must be a numeric GID (0..4294967294), or empty")
		}
	}
	gid, err := strconv.ParseUint(raw, 10, 32)
	// Linux reserves the all-ones gid value; zero is a valid explicit group.
	if err != nil || gid == 1<<32-1 {
		return "", fmt.Errorf("git.ssh-agent-group must be a numeric GID (0..4294967294), or empty")
	}
	return strconv.FormatUint(gid, 10), nil
}

func validateSigningSocket(path string) error {
	if path != "" && (!filepath.IsAbs(path) || (strings.Contains(path, ",") || strings.ContainsFunc(path, unicode.IsControl))) {
		return fmt.Errorf("git.ssh-agent-socket must be an absolute path without commas or control characters")
	}
	// No Stat: Docker Desktop's source may exist only in the daemon VM.
	return nil
}

func (c *Config) ResolveGitSigning(ctx context.Context) (*GitSigning, error) {
	socket := c.Git().SSHAgentSocket()
	if socket == "" {
		return nil, nil
	}
	if err := validateSigningSocket(socket); err != nil {
		return nil, err
	}
	group, err := parseSigningGroup(c.Git().SSHAgentGroup())
	if err != nil {
		return nil, err
	}
	// Use argv, not shell; never execute configured signers or credential helpers.
	read := func(key string, boolean bool) (string, error) {
		args := []string{"config", "--global", "--no-includes"}
		if boolean {
			args = append(args, "--bool")
		}
		args = append(args, "--get", key)
		cmd := exec.CommandContext(ctx, "git", args...)
		// Ignore ambient command-scoped config; explicitly read only the global file.
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if strings.HasPrefix(key, "GIT_CONFIG_") && key != "GIT_CONFIG_GLOBAL" {
				continue
			}
			cmd.Env = append(cmd.Env, entry)
		}
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("SSH signing requires valid host-global %s", key)
		}
		return strings.TrimSpace(string(out)), nil
	}
	enabled, err := read("commit.gpgsign", true)
	if err != nil {
		return nil, err
	}
	format, err := read("gpg.format", false)
	if err != nil {
		return nil, err
	}
	if enabled != "true" || format != "ssh" {
		return nil, fmt.Errorf("SSH signing requires host-global commit.gpgsign=true and gpg.format=ssh")
	}
	key, err := read("user.signingkey", false)
	if err != nil {
		return nil, err
	}
	public, err := readSigningPublicKey(key)
	if err != nil {
		return nil, err
	}
	return &GitSigning{Socket: socket, Group: group, PublicKey: public}, nil
}

func readSigningPublicKey(value string) (string, error) {
	raw := strings.TrimPrefix(value, "key::")
	if !strings.HasPrefix(raw, "ssh-ed25519 ") {
		path := value
		if strings.HasPrefix(path, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("cannot resolve signing public key home")
			}
			path = filepath.Join(home, path[2:])
		}
		if !filepath.IsAbs(path) {
			return "", fmt.Errorf("user.signingkey must be an inline Ed25519 public key or absolute key path with a .pub file")
		}
		// NEVER read the configured private path: only explicit/associated .pub.
		if !strings.HasSuffix(path, ".pub") {
			path += ".pub"
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 64*1024 {
			return "", fmt.Errorf("signing public key must be an accessible regular .pub file (not a symlink), at most 64 KiB")
		}
		f, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("cannot open signing public key: provide an accessible .pub file or inline key::ssh-ed25519 public key")
		}
		defer f.Close()
		data, err := readOpenedSigningPublicKey(f, info)
		if err != nil {
			return "", err
		}
		raw = string(data)
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(raw))
	if err != nil || len(options) != 0 || len(strings.TrimSpace(string(rest))) != 0 || key.Type() != ssh.KeyAlgoED25519 {
		return "", fmt.Errorf("user.signingkey must contain one plain Ed25519 public key")
	}
	return "key::" + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
}

// The operator must trust the file's parent directories. This checks the opened
// certificate before reading; it is not race-free filesystem containment.
func readOpenedSigningPublicKey(f *os.File, preflight os.FileInfo) ([]byte, error) {
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(preflight, opened) {
		return nil, fmt.Errorf("signing public key changed during open")
	}
	const maxBytes = 64 * 1024
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return nil, fmt.Errorf("cannot read signing public key within 64 KiB limit")
	}
	return data, nil
}
