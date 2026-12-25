package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bartdeboer/ctgbot/internal/component"
	"github.com/bartdeboer/ctgbot/internal/component/agentcommon"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/message"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	runtimepkg "github.com/bartdeboer/ctgbot/internal/runtime"
)

const fixtureHeader = `{"type":"session_meta","payload":{"id":"` + fixtureSession + `"`

func writeRollout(t *testing.T, profile, header string) string {
	t.Helper()
	dir := filepath.Join(profile, "sessions", "2026", "01", "02")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2026-01-02T00-00-00-"+fixtureSession+".jsonl")
	if err := os.WriteFile(path, []byte(header+"\nnot metadata\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLegacyRollout(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile[1]")
	if legacyRollout(profile, fixtureSession) {
		t.Fatal("missing profile marked legacy")
	}
	for _, tc := range []struct {
		header string
		want   bool
	}{
		{fixtureHeader + `}}`, true},
		{fixtureHeader + `,"history_mode":"legacy"}}`, true},
		{fixtureHeader + `,"history_mode":"paginated"}}`, false},
		{fixtureHeader + `,"history_mode":null}}`, false},
		{fixtureHeader + `,"history_mode":"other"}}`, false},
		{strings.Replace(fixtureHeader, fixtureSession, "other", 1) + `}}`, false},
		{strings.Replace(fixtureHeader, "session_meta", "event_msg", 1) + `}}`, false},
		{fixtureHeader, false},
		{fixtureHeader + `,"padding":"` + strings.Repeat("x", 1<<20) + `"}}`, false},
	} {
		writeRollout(t, profile, tc.header)
		if got := legacyRollout(profile, fixtureSession); got != tc.want {
			t.Errorf("header %.120s: legacy = %v", tc.header, got)
		}
	}
	path := writeRollout(t, profile, fixtureHeader+"}}")
	if legacyRollout(profile, "*") || legacyRollout(profile, "../"+fixtureSession) {
		t.Fatal("used invalid session ID")
	}
	if err := os.Link(path, filepath.Join(filepath.Dir(path), "rollout-other-"+fixtureSession+".jsonl")); err != nil {
		t.Fatal(err)
	}
	if legacyRollout(profile, fixtureSession) {
		t.Fatal("ambiguous session marked legacy")
	}
}

type resumedTurn struct {
	stubTurnRuntime
	progress string
}

func (*resumedTurn) ComponentThreadID(modeluuid.UUID) (string, bool, error) {
	return fixtureSession, true, nil
}
func (r *resumedTurn) Send(_ context.Context, payload message.OutboundPayload) error {
	r.progress = payload.Text.Text
	return nil
}

type progressExecutor struct{}

func (progressExecutor) RunTurn(ctx context.Context, _ ExecRuntime, out OutputHandler, req TurnRequest) (TurnResult, error) {
	err := out.Send(ctx, message.OutboundPayload{Text: message.TextMessage{Text: "🤖 working"}})
	return TurnResult{Reply: "🤖 done", ProviderThreadID: req.ProviderThreadID}, err
}

func TestLegacyBadgeOnResumedTurn(t *testing.T) {
	withTempCwd(t, func(root string) {
		t.Setenv("HOME", root)
		profile := filepath.Join(root, "profile")
		c := &Component{
			Core: agentcommon.Core{
				Registration: coremodel.Component{ID: modeluuid.New(), Type: Type, Name: Type},
				Runtime:      &testRuntime{componentProfile: runtimepkg.Profile{Path: profile}},
				Storage:      repository.NewMemory(),
			},
			config: newTestConfig(t, root), runner: progressExecutor{},
		}
		turn := component.Turn{
			Thread:  coremodel.Thread{ID: modeluuid.New(), ChatID: modeluuid.New()},
			Inbound: coremodel.ThreadMessage{ID: modeluuid.New(), Text: "hello"},
		}
		for _, tc := range []struct{ header, prefix string }{
			{fixtureHeader + "}}", "📜🤖"},
			{fixtureHeader + `,"history_mode":"paginated"}}`, "🤖"},
		} {
			writeRollout(t, profile, tc.header)
			rt := &resumedTurn{}
			turn.Runtime = rt
			result, err := c.HandleTurn(context.Background(), turn)
			if err != nil || result == nil || result.Final == nil || result.Final.Text != tc.prefix+" done" || rt.progress != tc.prefix+" working" {
				t.Fatalf("progress=%q result=%+v err=%v", rt.progress, result, err)
			}
		}
	})
	for _, text := range []string{"plain", "📜🤖 marked", "later 🤖"} {
		if got := (outputHandler{legacy: true}).displayText(text); got != text {
			t.Errorf("unexpected prefix in %q", got)
		}
	}
}
