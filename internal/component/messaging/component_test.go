package messagingcomponent

import (
	"bytes"
	"context"
	"encoding/gob"
	"strings"
	"testing"
	"time"

	"github.com/bartdeboer/ctgbot/internal/buildassets"
	"github.com/bartdeboer/ctgbot/internal/commandengine"
	"github.com/bartdeboer/ctgbot/internal/commandset"
	"github.com/bartdeboer/ctgbot/internal/component"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	messagingdomain "github.com/bartdeboer/ctgbot/internal/messaging"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
)

func TestStatusShowsCurrentThread(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, storage)

	result, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"status"})
	if err != nil {
		t.Fatalf("Run(status) error = %v", err)
	}
	chatShortID := shortChatIDForMessagingTest(t, storage, thread.ChatID)
	for _, want := range []string{
		"thread status",
		"ctgbot_version: " + buildassets.Version(),
		"chat_short_id: " + chatShortID,
		"chat_label: Codex #1",
		"thread_label: ctgbot 2",
		"- telegram source external_channel_id=-100 external_thread_id=845",
	} {
		if !strings.Contains(result.Text, want) {
			t.Fatalf("status missing %q:\n%s", want, result.Text)
		}
	}
}

func shortChatIDForMessagingTest(t *testing.T, storage repository.Storage, chatID modeluuid.UUID) string {
	t.Helper()
	ids, err := storage.Chats().ListIDs(context.Background())
	if err != nil {
		t.Fatalf("Chats().ListIDs() error = %v", err)
	}
	shortID, err := repository.NewShortIDResolver(ids).ShortIDFor(chatID, 6)
	if err != nil {
		t.Fatalf("ShortIDFor(%s) error = %v", chatID, err)
	}
	return shortID
}

func TestThreadCurrentStatusAllowsUser(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, storage)

	for _, argv := range [][]string{
		{"status"},
		{"thread", "status"},
		{"thread", "current", "status"},
	} {
		if _, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleUser), argv); err != nil {
			t.Fatalf("Run(%v) error = %v, want user to read current status", argv, err)
		}
	}
}

func TestThreadReferencedStatusDeniesUser(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, storage)

	_, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleUser), []string{"thread", thread.ID.String(), "status"})
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("Run(thread <thread> status) error = %v, want denied", err)
	}
}

func TestThreadLabelSetUpdatesCurrentThread(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, storage)

	result, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "label", "set", "new", "label"})
	if err != nil {
		t.Fatalf("Run(thread label set) error = %v", err)
	}
	if got, want := strings.TrimSpace(result.Text), "thread label set: new label"; got != want {
		t.Fatalf("result = %q, want %q", got, want)
	}
	updated, err := storage.Threads().GetByID(ctx, thread.ID)
	if err != nil {
		t.Fatalf("GetByID(thread) error = %v", err)
	}
	if got, want := updated.Label, "new label"; got != want {
		t.Fatalf("thread label = %q, want %q", got, want)
	}
}

func TestThreadLabelSetDeniesUser(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, storage)

	_, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleUser), []string{"thread", "label", "set", "new", "label"})
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("Run(thread label set) error = %v, want denied", err)
	}
}

func TestThreadConfigCommandsUpdateCurrentThread(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, storage)
	req := testMessagingRequest(thread.ID, simplerbac.RoleAgent)

	for _, argv := range [][]string{
		{"thread", "config", "set", "voice.reply-to-voice-input", "true"},
		{"thread", "config", "set", "voice.name", "F5"},
		{"thread", "config", "set", "voice.language", "nl-NL"},
	} {
		if _, err := engine.Run(ctx, req, argv); err != nil {
			t.Fatalf("Run(%v) error = %v", argv, err)
		}
	}

	result, err := engine.Run(ctx, req, []string{"thread", "config", "list"})
	if err != nil {
		t.Fatalf("Run(thread config list) error = %v", err)
	}
	for _, want := range []string{
		"voice.reply-to-voice-input=true",
		"voice.output=false",
		"voice.language=nl",
		"voice.name=F5",
	} {
		if !strings.Contains(result.Text, want) {
			t.Fatalf("thread config list missing %q:\n%s", want, result.Text)
		}
	}

	updated, err := storage.Threads().GetByID(ctx, thread.ID)
	if err != nil {
		t.Fatalf("GetByID(thread) error = %v", err)
	}
	if !updated.VoiceReplyToVoiceInput || updated.VoiceName != "F5" || updated.VoiceLanguage != "nl" {
		t.Fatalf("thread voice config = %#v, want persisted values", updated)
	}

	unset, err := engine.Run(ctx, req, []string{"thread", "config", "unset", "voice.name"})
	if err != nil {
		t.Fatalf("Run(thread config unset) error = %v", err)
	}
	if got, want := strings.TrimSpace(unset.Text), "voice.name="; got != want {
		t.Fatalf("unset result = %q, want %q", got, want)
	}
	updated, err = storage.Threads().GetByID(ctx, thread.ID)
	if err != nil {
		t.Fatalf("GetByID(thread after unset) error = %v", err)
	}
	if updated.VoiceName != "" {
		t.Fatalf("thread voice name = %q, want unset", updated.VoiceName)
	}
}

func TestThreadConfigCommandsUpdateReferencedThread(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, storage)

	result, err := engine.Run(ctx, testMessagingRequest(modeluuid.Nil, simplerbac.RoleRoot), []string{"thread", thread.ID.String(), "config", "set", "voice.output", "enabled"})
	if err != nil {
		t.Fatalf("Run(thread <thread> config set) error = %v", err)
	}
	if got, want := strings.TrimSpace(result.Text), "voice.output=true"; got != want {
		t.Fatalf("result = %q, want %q", got, want)
	}
}

func TestThreadConfigCommandsDenyUserSet(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, storage)

	_, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleUser), []string{"thread", "config", "set", "voice.output", "true"})
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("Run(thread config set as user) error = %v, want denied", err)
	}
}

func TestThreadPurgeDeletesCurrentThreadMessagesArtifactsAndAgentMappings(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	agent := testRegisterComponent(t, ctx, storage, "llamacppagent", "llamacppagent")
	relay := testRegisterComponent(t, ctx, storage, "telegram", "relay")
	testSaveChatComponent(t, ctx, storage, coremodel.ChatComponent{
		ChatID:      thread.ChatID,
		ComponentID: agent.ID,
		Role:        coremodel.ChatComponentRoleAgent,
		Enabled:     true,
	})
	testSaveChatComponent(t, ctx, storage, coremodel.ChatComponent{
		ChatID:      thread.ChatID,
		ComponentID: relay.ID,
		Role:        coremodel.ChatComponentRoleRelay,
		Enabled:     true,
	})
	if err := storage.ThreadComponentMappings().Save(ctx, &coremodel.ThreadComponentMapping{
		ThreadID:          thread.ID,
		ChatID:            thread.ChatID,
		ComponentID:       agent.ID,
		ComponentThreadID: "toolloop-conversation-id",
	}); err != nil {
		t.Fatalf("Save(agent mapping) error = %v", err)
	}
	if err := storage.ThreadComponentMappings().Save(ctx, &coremodel.ThreadComponentMapping{
		ThreadID:          thread.ID,
		ChatID:            thread.ChatID,
		ComponentID:       relay.ID,
		ComponentThreadID: "telegram-thread-id",
	}); err != nil {
		t.Fatalf("Save(relay mapping) error = %v", err)
	}
	engine := testMessagingEngine(t, storage)
	message := &coremodel.ThreadMessage{
		ChatID:    thread.ChatID,
		ThreadID:  thread.ID,
		Direction: coremodel.MessageDirectionInbound,
		Kind:      coremodel.MessageKindMessage,
		ActorID:   "bart",
		Text:      "hello",
	}
	if err := storage.Messages().Append(ctx, message); err != nil {
		t.Fatalf("Append(message) error = %v", err)
	}
	if err := storage.Artifacts().Append(ctx, &coremodel.Artifact{
		ChatID:      thread.ChatID,
		ThreadID:    thread.ID,
		MessageID:   message.ID,
		Filename:    "hello.txt",
		ContentType: "text/plain",
		Content:     []byte("hello"),
	}); err != nil {
		t.Fatalf("Append(artifact) error = %v", err)
	}

	result, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleUser), []string{"thread", "purge"})
	if err != nil {
		t.Fatalf("Run(thread purge) error = %v", err)
	}
	for _, want := range []string{
		"thread purged",
		"messages_deleted: 1",
		"artifacts_deleted: 1",
		"agent_mappings_deleted: 1",
	} {
		if !strings.Contains(result.Text, want) {
			t.Fatalf("purge result missing %q:\n%s", want, result.Text)
		}
	}
	messages, err := storage.Messages().ListByThreadID(ctx, thread.ID)
	if err != nil {
		t.Fatalf("ListByThreadID() error = %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("messages after purge = %d, want 0", len(messages))
	}
	artifacts, err := storage.Artifacts().ListByMessageID(ctx, message.ID)
	if err != nil {
		t.Fatalf("ListByMessageID() error = %v", err)
	}
	if len(artifacts) != 0 {
		t.Fatalf("artifacts after purge = %d, want 0", len(artifacts))
	}
	if got, err := storage.Threads().GetByID(ctx, thread.ID); err != nil || got == nil {
		t.Fatalf("thread after purge = %v, %v; want local thread retained", got, err)
	}
	assertNoThreadComponentMapping(t, ctx, storage, thread.ID, agent.ID)
	assertThreadComponentMapping(t, ctx, storage, thread.ID, relay.ID, "telegram-thread-id")
}

func TestThreadPurgeReferencedThreadDeniesUser(t *testing.T) {
	ctx := context.Background()
	storage, currentThread := testMessagingStorage(t, ctx)
	otherThread := &coremodel.Thread{ChatID: currentThread.ChatID, Label: "other"}
	if err := storage.Threads().Save(ctx, otherThread); err != nil {
		t.Fatalf("Save(other thread) error = %v", err)
	}
	engine := testMessagingEngine(t, storage)

	_, err := engine.Run(ctx, testMessagingRequest(currentThread.ID, simplerbac.RoleUser), []string{"thread", otherThread.ID.String(), "purge"})
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("Run(thread <thread> purge) error = %v, want denied", err)
	}
}

func TestThreadPurgeIsMessageOnly(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	engine, err := commandset.NewEngineForSource(commandengine.SourceHostbridge, New(messagingdomain.New(storage), nil))
	if err != nil {
		t.Fatalf("NewEngineForSource(hostbridge) error = %v", err)
	}

	_, err = engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "purge"})
	if err == nil {
		t.Fatalf("Run(hostbridge thread purge) error = nil, want no matching command")
	}
}

func TestThreadMessageSendUsesMessageArgument(t *testing.T) {
	ctx := context.Background()
	storage, currentThread := testMessagingStorage(t, ctx)
	targetThread := &coremodel.Thread{ChatID: currentThread.ChatID, Label: "target"}
	if err := storage.Threads().Save(ctx, targetThread); err != nil {
		t.Fatalf("Save(target thread) error = %v", err)
	}
	queuer := &captureResolvedInboundQueuer{}
	engine, err := commandset.NewEngineForSource(commandengine.SourceHostbridge, New(messagingdomain.New(storage), queuer))
	if err != nil {
		t.Fatalf("NewEngineForSource(hostbridge) error = %v", err)
	}

	result, err := engine.Run(ctx, testMessagingRequest(currentThread.ID, simplerbac.RoleAgent), []string{
		"thread", targetThread.ID.String(), "message", "send", "hello", "`world`",
	})
	if err != nil {
		t.Fatalf("Run(thread message send) error = %v", err)
	}
	if got, want := strings.TrimSpace(result.Text), "message queued"; got != want {
		t.Fatalf("result = %q, want %q", got, want)
	}
	if got, want := queuer.last.Payload.Text.Text, "hello `world`"; got != want {
		t.Fatalf("queued text = %q, want %q", got, want)
	}
}

func TestThreadMessageSendUsesRequestStdinWhenMessageArgumentOmitted(t *testing.T) {
	ctx := context.Background()
	storage, currentThread := testMessagingStorage(t, ctx)
	targetThread := &coremodel.Thread{ChatID: currentThread.ChatID, Label: "target"}
	if err := storage.Threads().Save(ctx, targetThread); err != nil {
		t.Fatalf("Save(target thread) error = %v", err)
	}
	queuer := &captureResolvedInboundQueuer{}
	engine, err := commandset.NewEngineForSource(commandengine.SourceHostbridge, New(messagingdomain.New(storage), queuer))
	if err != nil {
		t.Fatalf("NewEngineForSource(hostbridge) error = %v", err)
	}
	req := testMessagingRequest(currentThread.ID, simplerbac.RoleAgent)
	req.Stdin = "hello `world`\nline two\n"

	if _, err := engine.Run(ctx, req, []string{"thread", targetThread.ID.String(), "message", "send"}); err != nil {
		t.Fatalf("Run(thread message send stdin) error = %v", err)
	}
	if got, want := queuer.last.Payload.Text.Text, "hello `world`\nline two"; got != want {
		t.Fatalf("queued text = %q, want %q", got, want)
	}
}

func TestThreadComponentBindInfersProviderThreadIDFromSourceBinding(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	gmail := testRegisterComponent(t, ctx, storage, "gmail", "personal")
	testSaveChatComponent(t, ctx, storage, coremodel.ChatComponent{
		ChatID:            thread.ChatID,
		ComponentID:       gmail.ID,
		Role:              coremodel.ChatComponentRoleSource,
		ExternalChannelID: "bart@example.com",
		Enabled:           true,
	})
	engine := testMessagingEngine(t, storage)

	result, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "component", "bind", "gmail/personal"})
	if err != nil {
		t.Fatalf("Run(thread component bind) error = %v", err)
	}
	for _, want := range []string{
		"thread component bound",
		"thread_id: " + thread.ID.String(),
		"component: gmail/personal",
		"provider_thread_id: bart@example.com",
	} {
		if !strings.Contains(result.Text, want) {
			t.Fatalf("result missing %q:\n%s", want, result.Text)
		}
	}
	assertThreadComponentMapping(t, ctx, storage, thread.ID, gmail.ID, "bart@example.com")
}

func TestThreadComponentBindExplicitProviderThreadID(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	gmail := testRegisterComponent(t, ctx, storage, "gmail", "personal")
	engine := testMessagingEngine(t, storage)

	result, err := engine.Run(ctx, testMessagingRequest(modeluuid.Nil, simplerbac.RoleRoot), []string{"thread", thread.ID.String(), "component", "bind", "gmail/personal", "gmail-thread-123"})
	if err != nil {
		t.Fatalf("Run(thread component bind explicit) error = %v", err)
	}
	if !strings.Contains(result.Text, "provider_thread_id: gmail-thread-123") {
		t.Fatalf("result = %q, want explicit provider thread id", result.Text)
	}
	assertThreadComponentMapping(t, ctx, storage, thread.ID, gmail.ID, "gmail-thread-123")
}

func TestThreadComponentBindErrorsWhenProviderThreadIDMissing(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	testRegisterComponent(t, ctx, storage, "gmail", "personal")
	engine := testMessagingEngine(t, storage)

	_, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "component", "bind", "gmail/personal"})
	if err == nil || !strings.Contains(err.Error(), "cannot infer provider thread id") {
		t.Fatalf("Run(thread component bind missing) error = %v, want inference error", err)
	}
}

func TestThreadComponentBindErrorsWhenProviderThreadIDAmbiguous(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	gmail := testRegisterComponent(t, ctx, storage, "gmail", "personal")
	for _, externalChannelID := range []string{"mailbox-a", "mailbox-b"} {
		testSaveChatComponent(t, ctx, storage, coremodel.ChatComponent{
			ChatID:            thread.ChatID,
			ComponentID:       gmail.ID,
			Role:              coremodel.ChatComponentRoleSource,
			ExternalChannelID: externalChannelID,
			Enabled:           true,
		})
	}
	engine := testMessagingEngine(t, storage)

	_, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "component", "bind", "gmail/personal"})
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("Run(thread component bind ambiguous) error = %v, want ambiguous error", err)
	}
}

func TestThreadComponentBindDedupesDuplicateInferredProviderThreadIDs(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	gmail := testRegisterComponent(t, ctx, storage, "gmail", "personal")
	for i := 0; i < 2; i++ {
		testSaveChatComponent(t, ctx, storage, coremodel.ChatComponent{
			ChatID:            thread.ChatID,
			ComponentID:       gmail.ID,
			Role:              coremodel.ChatComponentRoleSource,
			ExternalChannelID: "bart@example.com",
			Enabled:           true,
		})
	}
	engine := testMessagingEngine(t, storage)

	if _, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "component", "bind", "gmail/personal"}); err != nil {
		t.Fatalf("Run(thread component bind duplicate inferred ids) error = %v", err)
	}
	assertThreadComponentMapping(t, ctx, storage, thread.ID, gmail.ID, "bart@example.com")
}

func TestThreadComponentBindIsIdempotent(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	gmail := testRegisterComponent(t, ctx, storage, "gmail", "personal")
	if err := storage.ThreadComponentMappings().Save(ctx, &coremodel.ThreadComponentMapping{
		ThreadID:          thread.ID,
		ChatID:            thread.ChatID,
		ComponentID:       gmail.ID,
		ComponentThreadID: "bart@example.com",
	}); err != nil {
		t.Fatalf("Save(mapping) error = %v", err)
	}
	engine := testMessagingEngine(t, storage)

	if _, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "component", "bind", "gmail/personal", "bart@example.com"}); err != nil {
		t.Fatalf("Run(thread component bind idempotent) error = %v", err)
	}
	assertThreadComponentMapping(t, ctx, storage, thread.ID, gmail.ID, "bart@example.com")
}

func TestThreadComponentBindErrorsWhenCurrentThreadComponentHasDifferentProviderThreadID(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	gmail := testRegisterComponent(t, ctx, storage, "gmail", "personal")
	if err := storage.ThreadComponentMappings().Save(ctx, &coremodel.ThreadComponentMapping{
		ThreadID:          thread.ID,
		ChatID:            thread.ChatID,
		ComponentID:       gmail.ID,
		ComponentThreadID: "old-provider-thread",
	}); err != nil {
		t.Fatalf("Save(mapping) error = %v", err)
	}
	engine := testMessagingEngine(t, storage)

	_, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "component", "bind", "gmail/personal", "new-provider-thread"})
	if err == nil || !strings.Contains(err.Error(), "already bound on this thread to provider thread") || !strings.Contains(err.Error(), "old-provider-thread") {
		t.Fatalf("Run(thread component bind current conflict) error = %v, want current-thread conflict", err)
	}
	assertThreadComponentMapping(t, ctx, storage, thread.ID, gmail.ID, "old-provider-thread")
}

func TestThreadComponentBindErrorsWhenProviderThreadIDBelongsToAnotherThread(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	gmail := testRegisterComponent(t, ctx, storage, "gmail", "personal")
	otherThread := &coremodel.Thread{ChatID: thread.ChatID, Label: "other"}
	if err := storage.Threads().Save(ctx, otherThread); err != nil {
		t.Fatalf("Save(other thread) error = %v", err)
	}
	if err := storage.ThreadComponentMappings().Save(ctx, &coremodel.ThreadComponentMapping{
		ThreadID:          otherThread.ID,
		ChatID:            thread.ChatID,
		ComponentID:       gmail.ID,
		ComponentThreadID: "bart@example.com",
	}); err != nil {
		t.Fatalf("Save(mapping) error = %v", err)
	}
	engine := testMessagingEngine(t, storage)

	_, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleRoot), []string{"thread", "component", "bind", "gmail/personal", "bart@example.com"})
	if err == nil || !strings.Contains(err.Error(), "already bound") {
		t.Fatalf("Run(thread component bind conflict) error = %v, want already-bound error", err)
	}
	if !strings.Contains(err.Error(), otherThread.ID.String()) || !strings.Contains(err.Error(), "short_id:") {
		t.Fatalf("conflict error = %v, want existing thread id and short id", err)
	}
}

func TestThreadComponentBindDeniesUser(t *testing.T) {
	ctx := context.Background()
	storage, thread := testMessagingStorage(t, ctx)
	testRegisterComponent(t, ctx, storage, "gmail", "personal")
	engine := testMessagingEngine(t, storage)

	for _, role := range []simplerbac.Role{simplerbac.RoleUser, simplerbac.RoleAgent} {
		_, err := engine.Run(ctx, testMessagingRequest(thread.ID, role), []string{"thread", "component", "bind", "gmail/personal", "bart@example.com"})
		if err == nil || !strings.Contains(err.Error(), "denied") {
			t.Fatalf("Run(thread component bind as %s) error = %v, want denied", role, err)
		}
	}
}

func testMessagingStorage(t *testing.T, ctx context.Context) (*repository.MemoryStorage, coremodel.Thread) {
	t.Helper()
	storage := repository.NewMemory()
	chat := &coremodel.Chat{Label: "Codex #1", Enabled: true}
	if err := storage.Chats().Save(ctx, chat); err != nil {
		t.Fatalf("Save(chat) error = %v", err)
	}
	thread := &coremodel.Thread{ChatID: chat.ID, Label: "ctgbot 2"}
	if err := storage.Threads().Save(ctx, thread); err != nil {
		t.Fatalf("Save(thread) error = %v", err)
	}
	telegram := &coremodel.Component{Type: "telegram", Name: "telegram", Enabled: true}
	if err := storage.Components().Save(ctx, telegram); err != nil {
		t.Fatalf("Save(component) error = %v", err)
	}
	binding := &coremodel.ChatComponent{
		ChatID:            chat.ID,
		ComponentID:       telegram.ID,
		Role:              coremodel.ChatComponentRoleSource,
		ExternalChannelID: "-100",
		Enabled:           true,
	}
	if err := storage.ChatComponents().Save(ctx, binding); err != nil {
		t.Fatalf("Save(chat component) error = %v", err)
	}
	mapping := &coremodel.ThreadComponentMapping{
		ThreadID:          thread.ID,
		ChatID:            chat.ID,
		ComponentID:       telegram.ID,
		ComponentThreadID: "845",
	}
	if err := storage.ThreadComponentMappings().Save(ctx, mapping); err != nil {
		t.Fatalf("Save(thread mapping) error = %v", err)
	}
	return storage, *thread
}

func testMessagingEngine(t *testing.T, storage repository.Storage) *commandengine.Engine {
	t.Helper()
	engine, err := commandset.NewEngineForSource(commandengine.SourceMessage, New(messagingdomain.New(storage), nil))
	if err != nil {
		t.Fatalf("NewEngineForSource() error = %v", err)
	}
	return engine
}

func testRegisterComponent(t *testing.T, ctx context.Context, storage repository.Storage, componentType string, name string) *coremodel.Component {
	t.Helper()
	registration := &coremodel.Component{Type: componentType, Name: name, Enabled: true}
	if err := storage.Components().Save(ctx, registration); err != nil {
		t.Fatalf("Save(component %s/%s) error = %v", componentType, name, err)
	}
	return registration
}

func testSaveChatComponent(t *testing.T, ctx context.Context, storage repository.Storage, binding coremodel.ChatComponent) {
	t.Helper()
	if err := storage.ChatComponents().Save(ctx, &binding); err != nil {
		t.Fatalf("Save(chat component) error = %v", err)
	}
}

func assertThreadComponentMapping(t *testing.T, ctx context.Context, storage repository.Storage, threadID modeluuid.UUID, componentID modeluuid.UUID, providerThreadID string) {
	t.Helper()
	mapping, err := storage.ThreadComponentMappings().GetByThreadAndComponent(ctx, threadID, componentID)
	if err != nil {
		t.Fatalf("GetByThreadAndComponent() error = %v", err)
	}
	if mapping == nil {
		t.Fatalf("thread component mapping missing for thread=%s component=%s", threadID, componentID)
	}
	if got := strings.TrimSpace(mapping.ComponentThreadID); got != providerThreadID {
		t.Fatalf("ComponentThreadID = %q, want %q", got, providerThreadID)
	}
}

func assertNoThreadComponentMapping(t *testing.T, ctx context.Context, storage repository.Storage, threadID modeluuid.UUID, componentID modeluuid.UUID) {
	t.Helper()
	mapping, err := storage.ThreadComponentMappings().GetByThreadAndComponent(ctx, threadID, componentID)
	if err != nil {
		t.Fatalf("GetByThreadAndComponent() error = %v", err)
	}
	if mapping != nil {
		t.Fatalf("thread component mapping exists for thread=%s component=%s: %q", threadID, componentID, mapping.ComponentThreadID)
	}
}

func testMessagingRequest(threadID modeluuid.UUID, roles ...simplerbac.Role) commandengine.Request {
	if len(roles) == 0 {
		roles = []simplerbac.Role{simplerbac.RoleRoot}
	}
	return commandengine.Request{Context: commandengine.Context{
		ThreadID: threadID,
		Actor: commandengine.Actor{
			ID:    "bart",
			Label: "Bart",
			Roles: roles,
		},
	}}
}

type captureResolvedInboundQueuer struct {
	last component.ResolvedInbound
}

func (q *captureResolvedInboundQueuer) QueueResolvedInbound(ctx context.Context, inbound component.ResolvedInbound) error {
	_ = ctx
	q.last = inbound
	return nil
}

func TestFormatThreadListUsesReadableBlocks(t *testing.T) {
	currentID := mustParseModelUUID(t, "019e40823fd97d4df5185374324ebbdb")
	otherID := mustParseModelUUID(t, "019d97a4ca3f78608c5c66c7ef2d6d28")
	chatID := mustParseModelUUID(t, "019d6e9f2df65800fd6197bdae08f9f0")

	out := formatThreadList([]messagingdomain.ThreadSummary{
		{
			ID:              otherID,
			ShortID:         "KyD48w",
			ChatID:          chatID,
			ChatShortID:     "t4KGe0",
			ChatLabel:       "Codex #1",
			ThreadLabel:     "ctgbot 2",
			LastMessageAt:   time.Date(2026, 6, 3, 11, 0, 0, 0, time.UTC),
			LastMessageText: "older message",
		},
		{
			ID:              currentID,
			ShortID:         "tbqCVf",
			ChatID:          chatID,
			ChatShortID:     "t4KGe0",
			ChatLabel:       "Codex #1",
			ThreadLabel:     "job search",
			LastMessageAt:   time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC),
			LastMessageText: "line one\nline two with more context",
		},
	}, currentID)

	for _, want := range []string{
		"Recent threads:",
		"- thread: tbqCVf - job search (current)",
		"  chat: t4KGe0 - Codex #1",
		"  last: line one line two with more context",
		"- thread: KyD48w - ctgbot 2",
		"  chat: t4KGe0 - Codex #1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("thread list missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "tbqCVf") > strings.Index(out, "KyD48w") {
		t.Fatalf("newest thread should be listed first:\n%s", out)
	}
}

func mustParseModelUUID(t *testing.T, value string) modeluuid.UUID {
	t.Helper()
	id, err := modeluuid.Parse(value)
	if err != nil {
		t.Fatalf("Parse(%q) error = %v", value, err)
	}
	return id
}

func TestThreadInfoAggregatesEnabledAgentsDBOnly(t *testing.T) {
	ctx := t.Context()
	storage, thread := testMessagingStorage(t, ctx)
	for i, name := range []string{"work", "other", "disabled"} {
		registration := testRegisterComponent(t, ctx, storage, "copilot", name)
		testSaveChatComponent(t, ctx, storage, coremodel.ChatComponent{ChatID: thread.ChatID, ComponentID: registration.ID, Role: coremodel.ChatComponentRoleAgent, Enabled: i != 2})
		mapping := coremodel.ThreadComponentMapping{ThreadID: thread.ID, ChatID: thread.ChatID, ComponentID: registration.ID, ComponentThreadID: name}
		if err := storage.ThreadComponentMappings().Save(ctx, &mapping); err != nil {
			t.Fatal(err)
		}
		input := int64(123)
		session := name
		if i == 1 {
			session = "obsolete"
		}
		row := coremodel.ThreadMessage{ThreadID: thread.ID, ComponentID: registration.ID, IsFinal: true, Usage: coremodel.MessageUsage{ProviderSessionID: session, InputTokens: &input}}
		if err := storage.Messages().Append(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []commandengine.Source{commandengine.SourceMessage, commandengine.SourceHostbridge} {
		engine, err := commandset.NewEngineForSource(source, New(messagingdomain.New(storage), nil))
		if err != nil {
			t.Fatal(err)
		}
		for _, role := range []simplerbac.Role{simplerbac.RoleRoot, simplerbac.RoleAgent, simplerbac.RoleUser} {
			req := testMessagingRequest(thread.ID, role)
			req.Context.Source = source
			got, err := engine.Run(ctx, req, []string{"thread", "info"})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"copilot/work\n", "Input (including cache): 123", "copilot/other\nNo final-response usage"} {
				if !strings.Contains(got.Text, want) {
					t.Fatalf("missing %q: %s", want, got.Text)
				}
			}
			if strings.Contains(got.Text, "disabled") || strings.Contains(got.Text, "telegram") {
				t.Fatal(got.Text)
			}
		}
	}
}

func TestThreadInfoNoAgents(t *testing.T) {
	storage, thread := testMessagingStorage(t, t.Context())
	got, err := testMessagingEngine(t, storage).Run(t.Context(), testMessagingRequest(thread.ID, simplerbac.RoleUser), []string{"thread", "info"})
	if err != nil || got.Text != "No enabled agents for this thread." {
		t.Fatal(got, err)
	}
}

func TestTagsCurrentExplicitAuthorizationAndGob(t *testing.T) {
	ctx := context.Background()
	store, thread := testMessagingStorage(t, ctx)
	engine := testMessagingEngine(t, store)
	for _, role := range []simplerbac.Role{simplerbac.RoleRoot, simplerbac.RoleAgent} {
		for _, args := range [][]string{{"thread", "tags", "add", " Film ", "review"}, {"thread", thread.ID.String(), "tags", "remove", "review"}} {
			if _, err := engine.Run(ctx, testMessagingRequest(thread.ID, role), args); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := engine.Run(ctx, testMessagingRequest(thread.ID, simplerbac.RoleUser), []string{"thread", "tags", "add", "denied"}); err == nil {
		t.Fatal("user accepted")
	}
	var buf bytes.Buffer
	// Register the same typed command family used by the actual transport.
	RegisterGobTypes(func(v any) { gob.Register(v) })
	var command any = tagsCommand{ThreadRef: thread.ID.String(), Tags: []string{"film"}}
	if err := gob.NewEncoder(&buf).Encode(&command); err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err := gob.NewDecoder(&buf).Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	registry := commandengine.NewRegistry()
	if err := New(messagingdomain.New(store), nil).RegisterCommandHandlers(registry); err != nil {
		t.Fatal(err)
	}
	req := testMessagingRequest(thread.ID, simplerbac.RoleAgent)
	req.Command = decoded
	result, err := registry.Execute(ctx, req)
	if err != nil || !strings.Contains(result.Text, "film") {
		t.Fatalf("decoded dispatch: %v %s", err, result.Text)
	}
}

func TestTagsWithoutServiceReturnsError(t *testing.T) {
	for _, c := range []*Component{nil, New(nil, nil)} {
		if _, err := c.handleTags(context.Background(), commandengine.Request{}, tagsCommand{}); err == nil {
			t.Fatal("missing messaging service accepted")
		}
	}
}
