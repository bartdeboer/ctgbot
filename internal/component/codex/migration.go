package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/bartdeboer/ctgbot/internal/commandengine"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	"github.com/bartdeboer/ctgbot/internal/simplerbac"
	"github.com/bartdeboer/go-clir"
)

var rolloutID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

type migrationCommand string

const (
	migrationStatus migrationCommand = "thread migration status"
	migrationApply  migrationCommand = "thread migration apply"
)

func (cmd migrationCommand) definition(help string) commandengine.Definition {
	return commandengine.Definition{
		Pattern: string(cmd),
		Help:    help,
		Sources: []commandengine.Source{commandengine.SourceMessage},
		Policy:  simplerbac.Any(simplerbac.RoleRoot),
		Build: func(req *clir.Request) (any, error) {
			if len(req.Extra) != 0 {
				return nil, fmt.Errorf("%s takes no arguments", cmd)
			}
			return cmd, nil
		},
	}
}

func (c *Component) migrateThread(ctx context.Context, req commandengine.Request, cmd migrationCommand) (commandengine.Result, error) {
	if c == nil || c.Runtime == nil || req.Context.ThreadID.IsNull() {
		return commandengine.Result{}, fmt.Errorf("missing Codex runtime or current thread")
	}
	id, err := c.StoredProviderThreadID(ctx, req.Context.ThreadID)
	if err != nil {
		return commandengine.Result{}, err
	}
	if !rolloutID.MatchString(id) {
		return commandengine.Result{}, fmt.Errorf("no valid Codex session mapped to this thread")
	}

	// Never run unscoped. Use the profile-only runtime like AuthStatus, not
	// the active turn's container. Codex owns the writer lock and publication.
	args := []string{"migrate-rollouts", "--thread", id, "--json"}
	if cmd == migrationApply {
		args = append(args, "--apply")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var report bytes.Buffer
	err = c.Runtime.Exec(ctx, "", modeluuid.Nil, nil, &report, io.Discard, "codex", args...)
	return cmd.result(id, report.Bytes(), err)
}

func (cmd migrationCommand) result(id string, data []byte, execErr error) (commandengine.Result, error) {
	// Do not relay native diagnostics, paths or arbitrary rollout content.
	var report struct {
		Outcomes []struct {
			ThreadID      string `json:"thread_id"`
			Status        string `json:"status"`
			FailureReason string `json:"failure_reason"`
		} `json:"outcomes"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return commandengine.Result{}, fmt.Errorf("no valid Codex migration report; check CLI support and migration status before retrying")
	}
	if len(report.Outcomes) != 1 || report.Outcomes[0].ThreadID != id {
		return commandengine.Result{}, fmt.Errorf("Codex did not report exactly one matching session")
	}
	outcome := report.Outcomes[0]
	// Codex also prints an outcome when it exits nonzero. Only use that
	// to explain a failure, never to infer success.
	if outcome.Status == "failed" && outcome.FailureReason == "missing_sqlite_metadata" {
		return commandengine.Result{}, fmt.Errorf("Codex migration failed: this session is missing its SQLite metadata")
	}
	if execErr != nil || outcome.Status == "failed" {
		return commandengine.Result{}, fmt.Errorf("Codex migration failed; check migration status before retrying")
	}
	switch outcome.Status {
	case "eligible":
		if cmd == migrationStatus {
			return commandengine.Result{Text: "Legacy Codex session. Eligible for migration; status does not check for an active writer."}, nil
		}
	case "migrated":
		if cmd == migrationApply {
			return commandengine.Result{Text: "Migrated this Codex session to paginated history."}, nil
		}
	case "already_paginated":
		return commandengine.Result{Text: "This Codex session already uses paginated history."}, nil
	case "skipped_busy":
		return commandengine.Result{Text: "Codex session busy. Migration skipped; retry after the turn finishes."}, nil
	case "skipped_empty":
		return commandengine.Result{Text: "Empty Codex session. Migration skipped."}, nil
	}
	return commandengine.Result{}, fmt.Errorf("Codex migration unconfirmed; check migration status before retrying")
}
