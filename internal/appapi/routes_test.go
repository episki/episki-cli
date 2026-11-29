package appapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEvidenceIntegrityRequest(t *testing.T) {
	var gotURL, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL, gotAuth = r.URL.String(), r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"version":2,"status":"sealed","checks":[]}`))
	}))
	defer srv.Close()
	raw, err := EvidenceIntegrity(context.Background(), srv.URL, "t", "e-1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if gotURL != "/api/evidence/e-1/integrity?version=2" || gotAuth != "Bearer t" {
		t.Errorf("GET %s auth=%q", gotURL, gotAuth)
	}
	if !strings.Contains(string(raw), "sealed") {
		t.Errorf("raw = %s", raw)
	}
	if _, err := EvidenceIntegrity(context.Background(), srv.URL, "t", "e-1", 0); err != nil || gotURL != "/api/evidence/e-1/integrity" {
		t.Errorf("current version: GET %s err=%v, want no version param", gotURL, err)
	}
}

func TestThreadForWorkItem(t *testing.T) {
	var method string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"thread":null}`))
			return
		}
		_, _ = w.Write([]byte(`{"thread":{"id":"th-1"}}`))
	}))
	defer srv.Close()
	got, err := ThreadForWorkItem(context.Background(), srv.URL, "t", "wi-1", false)
	if err != nil || got != nil || method != http.MethodGet {
		t.Errorf("read: thread=%s err=%v method=%s, want nil via GET", got, err, method)
	}
	got, err = ThreadForWorkItem(context.Background(), srv.URL, "t", "wi-1", true)
	if err != nil || !strings.Contains(string(got), "th-1") || method != http.MethodPost {
		t.Errorf("create: thread=%s err=%v method=%s, want th-1 via POST", got, err, method)
	}
}

func TestPostThreadMessageSendsMarkdown(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/threads/th-1/messages" {
			t.Errorf("path = %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		_, _ = w.Write([]byte(`{"message":{"id":"m-1"}}`))
	}))
	defer srv.Close()
	msg, err := PostThreadMessage(context.Background(), srv.URL, "t", "th-1", "**done**")
	if err != nil || !strings.Contains(string(msg), "m-1") {
		t.Fatalf("msg=%s err=%v", msg, err)
	}
	if body["body"] != "**done**" || body["body_format"] != "markdown" {
		t.Errorf("body = %v", body)
	}
	if _, ok := body["channel"]; ok {
		t.Error("sent a channel; core fixes it to chat and refuses anything else")
	}
}

func TestRecurringListAndRun(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/recurring":
			_, _ = w.Write([]byte(`{"recurring":[{"id":"r-1","name":"Access review"}],"item_counts":{"r-1":3}}`))
		case "POST /api/recurring/r-1/run":
			_, _ = w.Write([]byte(`{"work_item":{"id":"wi-9","ref":"T-9"},"next_run_at":null}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	rows, counts, err := RecurringList(context.Background(), srv.URL, "t")
	if err != nil || counts["r-1"] != 3 || !strings.Contains(string(rows), "Access review") {
		t.Errorf("list rows=%s counts=%v err=%v", rows, counts, err)
	}
	out, err := RecurringRun(context.Background(), srv.URL, "t", "r-1")
	if err != nil || !strings.Contains(string(out), "T-9") {
		t.Errorf("run out=%s err=%v", out, err)
	}
}

func TestCompleteEvidenceUploadAsNewVersion(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = map[string]any{}
		_ = json.Unmarshal(b, &body)
		_, _ = w.Write([]byte(`{"ok":true,"artifact_id":"a-1","version":4}`))
	}))
	defer srv.Close()
	got, err := CompleteEvidenceUpload(context.Background(), srv.URL, "t", "e-1", "a-1", "f.pdf", "", "abc",
		VersionOptions{NewVersion: true, Renewal: true, Note: "Q4"})
	if err != nil || got.Version == nil || *got.Version != 4 {
		t.Fatalf("got %+v err=%v, want version 4", got, err)
	}
	if body["as_new_version"] != true || body["renewal"] != true || body["version_note"] != "Q4" {
		t.Errorf("body = %v", body)
	}
	// A plain attach sends none of the version keys.
	_, _ = CompleteEvidenceUpload(context.Background(), srv.URL, "t", "e-1", "a-1", "f.pdf", "", "abc", VersionOptions{})
	for _, k := range []string{"as_new_version", "renewal", "version_note"} {
		if _, ok := body[k]; ok {
			t.Errorf("plain attach sent %s", k)
		}
	}
}
