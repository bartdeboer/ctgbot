package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/bartdeboer/ctgbot/internal/coremodel"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/repository"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
)

// NormalizeTags accepts at most 16 simple ASCII slugs of at most 32 bytes.
func NormalizeTags(tags []string) ([]string, error) {
	if len(tags) == 0 || len(tags) > 16 {
		return nil, fmt.Errorf("supply 1–16 tags")
	}
	set := map[string]bool{}
	for _, raw := range tags {
		tag := strings.ToLower(strings.TrimSpace(raw))
		if len(tag) == 0 || len(tag) > 32 {
			return nil, fmt.Errorf("tags must contain 1–32 characters")
		}
		for i, c := range tag {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || i > 0 && c == '-') {
				return nil, fmt.Errorf("tags must be lowercase ASCII slug words")
			}
		}
		if strings.HasSuffix(tag, "-") {
			return nil, fmt.Errorf("tags must not end with hyphen")
		}
		set[tag] = true
	}
	out := make([]string, 0, len(set))
	for tag := range set {
		out = append(out, tag)
	}
	sort.Strings(out)
	return out, nil
}
func threadTags(raw string) []string {
	var tags []string
	if raw == "" {
		return []string{}
	}
	if len(raw) > 1024 || json.Unmarshal([]byte(raw), &tags) != nil {
		return []string{}
	}
	normalized, err := NormalizeTags(tags)
	if err != nil {
		return []string{}
	}
	return normalized
}
func (s *Service) turnCounts(id modeluuid.UUID) *TurnCounts {
	if s.TurnSnapshot == nil {
		return nil
	}
	active, queued, known := s.TurnSnapshot(id)
	if !known {
		return nil
	}
	return &TurnCounts{Active: active, Queued: queued}
}

func (s *Service) ChangeThreadTags(ctx context.Context, actor coremodel.Actor, id modeluuid.UUID, tags []string, remove bool) ([]string, error) {
	if err := s.ensureStorage(); err != nil {
		return nil, err
	}
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	actor = ResolveActor(actor)
	if !actor.HasRole(simplerbac.RoleRoot) && !actor.HasRole(simplerbac.RoleAgent) {
		return nil, fmt.Errorf("thread tags denied: missing role")
	}
	normalized, err := NormalizeTags(tags)
	if err != nil {
		return nil, err
	}
	var result []string
	err = s.Storage.Transaction(ctx, func(tx repository.Storage) error {
		thread, err := tx.Threads().GetByID(ctx, id)
		if err != nil {
			return err
		}
		if thread == nil {
			return fmt.Errorf("thread not found")
		}
		set := map[string]bool{}
		for _, tag := range threadTags(thread.TagsJSON) {
			set[tag] = true
		}
		for _, tag := range normalized {
			if remove {
				delete(set, tag)
			} else {
				set[tag] = true
			}
		}
		if len(set) > 16 {
			return fmt.Errorf("thread supports at most 16 tags")
		}
		result = make([]string, 0, len(set))
		for tag := range set {
			result = append(result, tag)
		}
		sort.Strings(result)
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		thread.TagsJSON = string(data)
		return tx.Threads().Save(ctx, thread)
	})
	return result, err
}
