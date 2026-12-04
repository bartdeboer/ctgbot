package docker

import (
	"fmt"
	"strconv"
	"strings"
)

const signingSocketPath = "/ctgbot/ssh-agent.sock"

// Append defaults without overwriting existing command-scoped Git configuration.
// Reject malformed/duplicate/conflicting entries rather than guessing.
func signingEnv(env []string, publicKey string) ([]string, error) {
	values := map[string]string{}
	count := 0
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		if key == "SSH_AUTH_SOCK" {
			return nil, fmt.Errorf("SSH signing conflicts with existing SSH_AUTH_SOCK")
		}
		if strings.HasPrefix(key, "GIT_CONFIG_") {
			if key != "GIT_CONFIG_COUNT" && !strings.HasPrefix(key, "GIT_CONFIG_KEY_") && !strings.HasPrefix(key, "GIT_CONFIG_VALUE_") {
				return nil, fmt.Errorf("SSH signing conflicts with existing Git config environment")
			}
			if _, ok := values[key]; ok {
				return nil, fmt.Errorf("duplicate Git config environment")
			}
			values[key] = value
		}
	}
	if raw, ok := values["GIT_CONFIG_COUNT"]; ok {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 10000 {
			return nil, fmt.Errorf("invalid GIT_CONFIG_COUNT")
		}
		count = n
	}
	expected := 0
	if _, ok := values["GIT_CONFIG_COUNT"]; ok {
		expected = 1
	}
	if len(values) != expected+2*count {
		return nil, fmt.Errorf("malformed Git config environment")
	}
	for i := 0; i < count; i++ {
		key, ok := values[fmt.Sprintf("GIT_CONFIG_KEY_%d", i)]
		_, hasValue := values[fmt.Sprintf("GIT_CONFIG_VALUE_%d", i)]
		if !ok || !hasValue {
			return nil, fmt.Errorf("incomplete Git config environment")
		}
		switch strings.ToLower(key) {
		case "commit.gpgsign", "gpg.format", "user.signingkey", "gpg.ssh.program":
			return nil, fmt.Errorf("SSH signing conflicts with existing Git signing config")
		}
	}
	out := make([]string, 0, len(env)+8)
	for _, entry := range env {
		if !strings.HasPrefix(entry, "GIT_CONFIG_COUNT=") {
			out = append(out, entry)
		}
	}
	out = append(out, fmt.Sprintf("GIT_CONFIG_COUNT=%d", count+3), "SSH_AUTH_SOCK="+signingSocketPath)
	for i, pair := range [][2]string{{"commit.gpgsign", "true"}, {"gpg.format", "ssh"}, {"user.signingkey", publicKey}} {
		out = append(out, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", count+i, pair[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", count+i, pair[1]))
	}
	return out, nil
}
