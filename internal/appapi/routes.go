package appapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Read-mostly app routes that accept a Bearer token (core #1031 for threads
// and recurring, the evidence integrity route since the ledger landed).
// Responses are returned raw so commands can print them as JSON or pick the
// fields they show.

// EvidenceIntegrity verifies one version of an evidence record end to end
// (digests, ledger entry, Merkle proofs, signed checkpoint, timestamp).
// version <= 0 asks for the current version.
func EvidenceIntegrity(ctx context.Context, appURL, token, evidenceID string, version int) (json.RawMessage, error) {
	path := "/api/evidence/" + url.PathEscape(evidenceID) + "/integrity"
	if version > 0 {
		path += fmt.Sprintf("?version=%d", version)
	}
	var out json.RawMessage
	return out, appGetJSON(ctx, appURL, path, token, &out)
}

// ThreadForWorkItem returns the work item's thread, creating it when create
// is true (idempotent on the server). A nil thread with create=false means
// the item has no comments yet.
func ThreadForWorkItem(ctx context.Context, appURL, token, workItemID string, create bool) (json.RawMessage, error) {
	path := "/api/threads/by-work-item/" + url.PathEscape(workItemID)
	var out struct {
		Thread json.RawMessage `json:"thread"`
	}
	var err error
	if create {
		err = appPostJSON(ctx, appURL, path, token, map[string]any{}, &out)
	} else {
		err = appGetJSON(ctx, appURL, path, token, &out)
	}
	if err != nil {
		return nil, err
	}
	if len(out.Thread) == 0 || string(out.Thread) == "null" {
		return nil, nil
	}
	return out.Thread, nil
}

// ThreadMessages returns up to limit of a thread's latest messages, oldest
// first.
func ThreadMessages(ctx context.Context, appURL, token, threadID string, limit int) (json.RawMessage, error) {
	path := "/api/threads/" + url.PathEscape(threadID) + "/messages"
	if limit > 0 {
		path += fmt.Sprintf("?limit=%d", limit)
	}
	var out struct {
		Messages json.RawMessage `json:"messages"`
	}
	if err := appGetJSON(ctx, appURL, path, token, &out); err != nil {
		return nil, err
	}
	return out.Messages, nil
}

// PostThreadMessage appends a markdown chat message as the caller.
func PostThreadMessage(ctx context.Context, appURL, token, threadID, body string) (json.RawMessage, error) {
	var out struct {
		Message json.RawMessage `json:"message"`
	}
	err := appPostJSON(ctx, appURL, "/api/threads/"+url.PathEscape(threadID)+"/messages", token,
		map[string]any{"body": body, "body_format": "markdown"}, &out)
	return out.Message, err
}

// RecurringList returns the workspace's recurring-work schedules and how many
// items each has produced.
func RecurringList(ctx context.Context, appURL, token string) (rows json.RawMessage, counts map[string]int, err error) {
	var out struct {
		Recurring  json.RawMessage `json:"recurring"`
		ItemCounts map[string]int  `json:"item_counts"`
	}
	if err := appGetJSON(ctx, appURL, "/api/recurring", token, &out); err != nil {
		return nil, nil, err
	}
	return out.Recurring, out.ItemCounts, nil
}

// RecurringRun spawns a schedule's work item now, without moving its next
// scheduled run.
func RecurringRun(ctx context.Context, appURL, token, id string) (json.RawMessage, error) {
	var out json.RawMessage
	return out, appPostJSON(ctx, appURL, "/api/recurring/"+url.PathEscape(id)+"/run", token, map[string]any{}, &out)
}

func appGetJSON(ctx context.Context, appURL, path, token string, out any) error {
	endpoint := strings.TrimRight(appURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("call %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		// %v rather than a typed error so this compiles whether appError
		// returns a string or *Error.
		return fmt.Errorf("%s: %v", strings.TrimPrefix(strings.SplitN(path, "?", 2)[0], "/api/"), appError(resp))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
