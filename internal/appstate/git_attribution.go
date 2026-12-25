package appstate

import (
	"fmt"
	"strings"

	"github.com/bartdeboer/ctgbot/internal/modeluuid"
)

func (g GitConfig) ThreadAttribution() string {
	return g.cfg.string("git.thread-attribution", "off")
}

func (g GitConfig) SetThreadAttribution(value string) error {
	mode := strings.TrimSpace(value)
	switch mode {
	case "off", "author", "committer", "both":
		return g.cfg.persistString("git.thread-attribution", mode)
	default:
		return fmt.Errorf("git.thread-attribution must be off, author, committer or both")
	}
}

// ThreadNameEnv overrides only selected names, never the base identity or signer.
func (i GitIdentity) ThreadNameEnv(mode string, id modeluuid.UUID, label string) []string {
	if mode == "off" || id.IsNull() || !i.Complete() {
		return nil
	}

	// Keep a fixed suffix even if more threads later share it. This is a
	// search hint, not a unique identifier or proof of who made a commit.
	full := id.String()
	name := strings.TrimSpace(i.Name)
	if clean := gitThreadLabel(label); clean != "" {
		name += " - " + clean
	}
	name += " - " + full[len(full)-6:]

	var env []string
	if mode == "author" || mode == "both" {
		env = append(env, "GIT_AUTHOR_NAME="+name)
	}
	if mode == "committer" || mode == "both" {
		env = append(env, "GIT_COMMITTER_NAME="+name)
	}
	return env
}

func gitThreadLabel(label string) string {
	words := strings.FieldsFunc(label, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-')
	})
	ascii := strings.Join(words, " ")
	return strings.Trim(ascii[:min(len(ascii), 48)], " -")
}
