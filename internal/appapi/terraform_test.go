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

func TestTerraformUploadRoundTrip(t *testing.T) {
	var calls []string
	var prepBody, completeBody map[string]any
	var putCT, putPath, putToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/api/assets/terraform/uploads/prepare":
			if r.Header.Get("Authorization") != "Bearer jwt" {
				t.Errorf("prepare Authorization = %q", r.Header.Get("Authorization"))
			}
			_ = json.Unmarshal(b, &prepBody)
			_, _ = w.Write([]byte(`{"upload_id":"u-1","upload_url":"x","upload_token":"tok","storage_path":"ws/u-1.json","content_type":"application/json"}`))
		case "/storage/v1/object/upload/sign/terraform-state/ws/u-1.json":
			putCT, putPath, putToken = r.Header.Get("Content-Type"), r.URL.Path, r.URL.Query().Get("token")
			_, _ = w.Write([]byte(`{}`))
		case "/api/assets/terraform/uploads/complete":
			_ = json.Unmarshal(b, &completeBody)
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"upload_id":"u-1","status":"queued"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	sum := strings.Repeat("b", 64)
	prep, err := PrepareTerraformUpload(ctx, srv.URL, "jwt", "prod/network", 12, sum)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if prepBody["stack_label"] != "prod/network" || prepBody["checksum"] != sum {
		t.Errorf("prepare body = %v", prepBody)
	}
	if _, ok := prepBody["size_bytes"].(float64); !ok {
		t.Errorf("size_bytes = %T, want a JSON number", prepBody["size_bytes"])
	}
	if err := UploadTerraformState(ctx, srv.URL, "k", prep, strings.NewReader(`{"version":4}`), 13); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if putCT != "application/json" || putToken != "tok" || putPath == "" {
		t.Errorf("PUT content-type=%q token=%q path=%q", putCT, putToken, putPath)
	}
	done, err := CompleteTerraformUpload(ctx, srv.URL, "jwt", prep.UploadID)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if completeBody["upload_id"] != "u-1" || done.Status != "queued" {
		t.Errorf("complete body=%v result=%+v", completeBody, done)
	}
	if len(calls) != 3 {
		t.Errorf("calls = %v, want prepare, PUT, complete", calls)
	}
}
