package codex

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"strings"
)

// legacyRollout is a best-effort display hint for resumed sessions. Inspect
// only the metadata line; never launch maintenance or guess on unknown formats.
func legacyRollout(profile, id string) bool {
	if !rolloutID.MatchString(id) {
		return false
	}
	root, err := os.OpenRoot(profile)
	if err != nil {
		return false
	}
	defer root.Close()
	paths, err := fs.Glob(root.FS(), "sessions/????/??/??/rollout-*-"+id+".jsonl")
	if err != nil || len(paths) != 1 {
		return false
	}
	info, err := root.Lstat(paths[0])
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := root.Open(paths[0])
	if err != nil {
		return false
	}
	defer file.Close()
	line := bufio.NewScanner(file)
	line.Buffer(nil, 1<<20)
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			ID   string          `json:"id"`
			Mode json.RawMessage `json:"history_mode"`
		} `json:"payload"`
	}
	if !line.Scan() || json.Unmarshal(line.Bytes(), &meta) != nil || meta.Type != "session_meta" || meta.Payload.ID != id {
		return false
	}
	// Codex defaults missing history_mode to legacy. Null/unknown is not missing.
	return meta.Payload.Mode == nil || string(meta.Payload.Mode) == `"legacy"`
}

func (h outputHandler) displayText(text string) string {
	if h.legacy && strings.HasPrefix(text, "🤖") {
		return "📜" + text
	}
	return text
}
