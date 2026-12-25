package codex

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bartdeboer/ctgbot/internal/appstate"
	"github.com/bartdeboer/ctgbot/internal/containerengine"
	"github.com/bartdeboer/ctgbot/internal/message"
	"github.com/bartdeboer/go-clistate"
)

type fakeExecRuntime struct {
	execContext         context.Context
	workspace           string
	execErr             error
	lastMessage         string
	combinedOutputCalls int
	lastName            string
	lastArgs            []string
	stdoutJSON          string
}

func (r *fakeExecRuntime) Workspace() string { return r.workspace }
func (r *fakeExecRuntime) Exec(ctx context.Context, stdout io.Writer, stderr io.Writer, name string, args ...string) error {
	r.execContext = ctx
	_, _ = ctx, stderr
	r.lastName = name
	r.lastArgs = append([]string(nil), args...)
	if r.stdoutJSON != "" && stdout != nil {
		_, _ = io.WriteString(stdout, r.stdoutJSON)
	}
	return r.execErr
}
func (r *fakeExecRuntime) CombinedOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	_, _, _ = ctx, name, args
	r.combinedOutputCalls++
	return []byte(r.lastMessage), nil
}

func TestBuildExecArgsIncludesModelEffortAndResume(t *testing.T) {
	got := BuildExecArgs(ExecArgs{
		Workspace:        "/workspace",
		OutputPath:       "/tmp/out.txt",
		ProviderThreadID: "thread-1",
		Prompt:           "hello",
		DefaultModel:     "global-model",
		Options: TurnOptions{
			Model:           "thread-model",
			ReasoningEffort: "high",
		},
	})
	want := []string{
		"sh", "-lc", "rm -f " + containerengine.ActivePIDFile + "; echo $$ > " + containerengine.ActivePIDFile + "; exec \"$@\"", "sh",
		"codex", "-a", "never", "-s", "danger-full-access", "exec", "--json", "--skip-git-repo-check",
		"--add-dir", "/workspace", "--output-last-message", "/tmp/out.txt", "-C", "/workspace",
		"-m", "thread-model", "-c", `model_reasoning_effort="high"`, "resume", "thread-1", "--", "hello",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildExecArgs() = %#v, want %#v", got, want)
	}
}

func TestBuildExecArgsSeparatesPromptFromCodexFlags(t *testing.T) {
	got := BuildExecArgs(ExecArgs{
		Workspace:        "/workspace",
		OutputPath:       "/tmp/out.txt",
		ProviderThreadID: "thread-1",
		Prompt:           "- bullet that must remain prompt text",
	})
	wantSuffix := []string{"resume", "thread-1", "--", "- bullet that must remain prompt text"}
	if len(got) < len(wantSuffix) || !reflect.DeepEqual(got[len(got)-len(wantSuffix):], wantSuffix) {
		t.Fatalf("BuildExecArgs() suffix = %#v, want %#v", got, wantSuffix)
	}
}

func TestBuildExecArgsSeparatesNewPromptFromCodexFlags(t *testing.T) {
	got := BuildExecArgs(ExecArgs{
		Workspace:  "/workspace",
		OutputPath: "/tmp/out.txt",
		Prompt:     "- first prompt line",
	})
	wantSuffix := []string{"--", "- first prompt line"}
	if len(got) < len(wantSuffix) || !reflect.DeepEqual(got[len(got)-len(wantSuffix):], wantSuffix) {
		t.Fatalf("BuildExecArgs() suffix = %#v, want %#v", got, wantSuffix)
	}
}

func TestBuildExecArgsAllowsSandboxModeOverride(t *testing.T) {
	got := BuildExecArgs(ExecArgs{
		Workspace:  "/workspace",
		OutputPath: "/tmp/out.txt",
		Prompt:     "hello",
		Options: TurnOptions{
			SandboxMode: "workspace-write",
		},
	})
	wantPrefix := []string{
		"sh", "-lc", "rm -f " + containerengine.ActivePIDFile + "; echo $$ > " + containerengine.ActivePIDFile + "; exec \"$@\"", "sh",
		"codex", "-a", "never", "-s", "workspace-write",
	}
	if len(got) < len(wantPrefix) || !reflect.DeepEqual(got[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("BuildExecArgs() prefix = %#v, want %#v", got, wantPrefix)
	}
}

func TestRunnerRunTurnStreamsAndReturnsLastMessage(t *testing.T) {
	withTempCwd(t, func(root string) {
		store, err := clistate.NewCwd("ctgbot", "config")
		if err != nil {
			t.Fatalf("new store: %v", err)
		}
		cfg, err := appstate.NewConfig(root, store)
		if err != nil {
			t.Fatalf("new config: %v", err)
		}
		runtime := &fakeExecRuntime{
			workspace:   "/workspace",
			lastMessage: "final reply",
			stdoutJSON: strings.Join([]string{
				`{"type":"thread.started","thread_id":"thread-123"}`,
				`{"type":"item.completed","item":{"type":"agent_message","text":"legacy update"}}`,
				`{"type":"item.completed","item":{"type":"agent_message","phase":"commentary","text":"working"}}`,
				`{"type":"item.completed","item":{"type":"agent_message","phase":"partial_answer","text":"partial reply"}}`,
				`{"type":"item.completed","item":{"id":"item_3","type":"agent_message","phase":"final_answer","text":"streamed final"}}`,
				`{"type":"item.completed","item":{"id":"item_4","type":"agent_message","phase":"final_answer","text":"streamed final"}}`,
				`{"type":"turn.completed","usage":{"output_tokens":10}}`,
			}, "\n") + "\n",
		}
		output := &capturingOutput{}
		result, err := NewRunner(cfg, nil).RunTurn(context.Background(), runtime, output, TurnRequest{Prompt: "hello"})
		if err != nil {
			t.Fatalf("RunTurn() error = %v", err)
		}
		if result.Reply != "final reply" || result.ProviderThreadID != "thread-123" {
			t.Fatalf("result = %#v", result)
		}
		if !reflect.DeepEqual(output.messages, []string{"legacy update", "working", "partial reply"}) {
			t.Fatalf("streamed messages = %#v", output.messages)
		}
		if result.Usage.OutputTokens == nil || *result.Usage.OutputTokens != 10 {
			t.Fatalf("missing turn usage: %#v", result.Usage)
		}
		if runtime.combinedOutputCalls != 1 {
			t.Fatalf("combined output calls = %d", runtime.combinedOutputCalls)
		}
	})
}

func TestRunnerRunTurnReturnsCleanCancellationForRuntimeInterrupt(t *testing.T) {
	withTempCwd(t, func(root string) {
		store, err := clistate.NewCwd("ctgbot", "config")
		if err != nil {
			t.Fatalf("new store: %v", err)
		}
		cfg, err := appstate.NewConfig(root, store)
		if err != nil {
			t.Fatalf("new config: %v", err)
		}
		runtime := &fakeExecRuntime{
			workspace:  "/workspace",
			execErr:    context.Canceled,
			stdoutJSON: `{"type":"thread.started","thread_id":"thread-123"}` + "\n",
		}
		result, err := NewRunner(cfg, nil).RunTurn(context.Background(), runtime, nil, TurnRequest{Prompt: "hello"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("RunTurn() error = %v, want context.Canceled", err)
		}
		if result.ProviderThreadID != "thread-123" {
			t.Fatalf("provider thread id = %q", result.ProviderThreadID)
		}
		if runtime.combinedOutputCalls != 0 {
			t.Fatalf("combined output calls = %d, want 0", runtime.combinedOutputCalls)
		}
	})
}

func TestRunnerRunTurnReturnsStructuredCodexError(t *testing.T) {
	withTempCwd(t, func(root string) {
		store, err := clistate.NewCwd("ctgbot", "config")
		if err != nil {
			t.Fatalf("new store: %v", err)
		}
		cfg, err := appstate.NewConfig(root, store)
		if err != nil {
			t.Fatalf("new config: %v", err)
		}
		runtime := &fakeExecRuntime{
			workspace: "/workspace",
			execErr:   errors.New("exit status 1"),
			stdoutJSON: strings.Join([]string{
				`{"type":"turn.started"}`,
				`{"type":"error","message":"Selected model is at capacity. Please try a different model."}`,
				`{"type":"turn.failed","error":{"message":"Selected model is at capacity. Please try a different model."}}`,
			}, "\n") + "\n",
		}
		_, err = NewRunner(cfg, nil).RunTurn(context.Background(), runtime, nil, TurnRequest{Prompt: "hello"})
		want := "codex exec: exit status 1: Selected model is at capacity. Please try a different model."
		if err == nil || err.Error() != want {
			t.Fatalf("RunTurn() error = %v, want %q", err, want)
		}
	})
}

type capturingOutput struct {
	messages []string
}

func (o *capturingOutput) Send(ctx context.Context, payload message.OutboundPayload) error {
	_ = ctx
	o.messages = append(o.messages, payload.Text.Text)
	return nil
}

func TestRunnerTimeoutPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, raw                                             string
		parentDeadline, parentCanceled, wantDeadline, invalid bool
	}{
		{name: "unset"},
		{name: "explicit zero", raw: "0"},
		{name: "explicit hours", raw: "48h", wantDeadline: true},
		{name: "parent deadline", parentDeadline: true, wantDeadline: true},
		{name: "parent cancellation", parentCanceled: true},
		{name: "invalid persisted setting", raw: "garbage", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withTempCwd(t, func(root string) {
				store, err := clistate.NewCwd("ctgbot", "config")
				if err != nil {
					t.Fatal(err)
				}
				cfg := appstate.New(root, store)
				if tc.raw != "" {
					if err := store.PersistString("session.timeout_min", tc.raw); err != nil {
						t.Fatal(err)
					}
				}
				ctx := context.Background()
				if tc.parentDeadline {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, time.Minute)
					defer cancel()
				}
				if tc.parentCanceled {
					var cancel context.CancelFunc
					ctx, cancel = context.WithCancel(ctx)
					cancel()
				}
				runtime := &fakeExecRuntime{workspace: "/workspace", lastMessage: "done"}
				before := time.Now()
				_, err = NewRunner(cfg, nil).RunTurn(ctx, runtime, nil, TurnRequest{Prompt: "hello"})
				if tc.invalid {
					if err == nil || runtime.execContext != nil {
						t.Fatalf("invalid config must fail before exec: %v", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				deadline, ok := runtime.execContext.Deadline()
				if ok != tc.wantDeadline {
					t.Fatalf("deadline present = %v, want %v", ok, tc.wantDeadline)
				}
				if tc.parentDeadline {
					want, _ := ctx.Deadline()
					if !deadline.Equal(want) {
						t.Fatalf("parent deadline changed: %v != %v", deadline, want)
					}
				}
				if tc.raw == "48h" && (deadline.Before(before.Add(48*time.Hour)) || deadline.After(time.Now().Add(48*time.Hour))) {
					t.Fatalf("configured deadline not applied: %v", deadline)
				}
				if tc.parentCanceled && runtime.execContext.Err() != context.Canceled {
					t.Fatal("parent cancellation was lost")
				}
			})
		})
	}
}
