package messaging

import (
	"time"

	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
)

func ResolveActor(actor coremodel.Actor) coremodel.Actor {
	return actor.Resolved()
}

type ThreadSummary struct {
	Tags            []string       `json:"tags"`
	Turns           *TurnCounts    `json:"turns,omitempty"`
	ID              modeluuid.UUID `json:"id"`
	ShortID         string         `json:"short_id"`
	ChatID          modeluuid.UUID `json:"chat_id"`
	ChatShortID     string         `json:"chat_short_id"`
	ChatLabel       string         `json:"chat_label"`
	ThreadLabel     string         `json:"thread_label"`
	LastMessageAt   time.Time      `json:"last_message_at"`
	LastMessageText string         `json:"last_message_text"`
}

type ThreadStatus struct {
	Tags        []string                `json:"tags"`
	Turns       *TurnCounts             `json:"turns,omitempty"`
	ID          modeluuid.UUID          `json:"id"`
	ShortID     string                  `json:"short_id"`
	Label       string                  `json:"label"`
	ChatID      modeluuid.UUID          `json:"chat_id"`
	ChatShortID string                  `json:"chat_short_id"`
	ChatLabel   string                  `json:"chat_label"`
	ChatEnabled bool                    `json:"chat_enabled"`
	Components  []ThreadStatusComponent `json:"components"`
}

type ThreadStatusComponent struct {
	Ref               string `json:"ref"`
	Role              string `json:"role"`
	ExternalChannelID string `json:"external_channel_id"`
	ExternalThreadID  string `json:"external_thread_id"`
}

type ListThreadsRequest struct {
	Tag   string `json:"tag"`
	Limit int    `json:"limit"`
	Query string `json:"query"`
}

type ListMessagesRequest struct {
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

type MessagePage struct {
	Messages   []coremodel.ThreadMessage `json:"messages"`
	NextCursor string                    `json:"next_cursor,omitempty"`
}

type PurgeThreadResult struct {
	ThreadID             modeluuid.UUID `json:"thread_id"`
	MessagesDeleted      int64          `json:"messages_deleted"`
	ArtifactsDeleted     int64          `json:"artifacts_deleted"`
	AgentMappingsDeleted int64          `json:"agent_mappings_deleted"`
}

type ThreadComponentBindRequest struct {
	ComponentRef     string `json:"component_ref"`
	ProviderThreadID string `json:"provider_thread_id"`
}

type ThreadComponentBindResult struct {
	ThreadID         modeluuid.UUID `json:"thread_id"`
	ComponentRef     string         `json:"component_ref"`
	ProviderThreadID string         `json:"provider_thread_id"`
}

// TurnCounts is a transient in-process gate snapshot, not persisted task state.
type TurnCounts struct {
	Active int `json:"active"`
	Queued int `json:"queued"`
}
