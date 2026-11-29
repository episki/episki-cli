package appapi

import (
	"context"
	"io"
)

// The Terraform state ingest contract (core EAOS-315), mirrored from core's
// shared/utils/terraformState.ts: prepare -> PUT to a signed URL -> complete.
// The same three steps the web app's "Upload state" dialog makes.

// TerraformStateBucket is the private bucket uploads land in.
const TerraformStateBucket = "terraform-state"

// TerraformStateMaxBytes is the bucket's file_size_limit (50 MiB).
const TerraformStateMaxBytes = 50 * 1024 * 1024

// TerraformPrepareResult is where to put the state file.
type TerraformPrepareResult struct {
	UploadID    string `json:"upload_id"`
	UploadURL   string `json:"upload_url"`
	UploadToken string `json:"upload_token"`
	StoragePath string `json:"storage_path"`
	ContentType string `json:"content_type"`
}

// TerraformCompleteResult is the queued upload.
type TerraformCompleteResult struct {
	UploadID string `json:"upload_id"`
	Status   string `json:"status"`
}

// PrepareTerraformUpload records the upload (awaiting_upload) with its claimed
// size and SHA-256 and returns a signed URL for the bytes.
func PrepareTerraformUpload(ctx context.Context, appURL, token, stackLabel string, size int64, checksum string) (*TerraformPrepareResult, error) {
	body := map[string]any{
		"stack_label": stackLabel,
		"size_bytes":  size,
		"checksum":    checksum,
	}
	var out TerraformPrepareResult
	if err := appPostJSON(ctx, appURL, "/api/assets/terraform/uploads/prepare", token, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UploadTerraformState PUTs the state file to the signed path from prepare.
func UploadTerraformState(ctx context.Context, supabaseURL, apiKey string, p *TerraformPrepareResult, r io.Reader, size int64) error {
	ct := p.ContentType
	if ct == "" {
		ct = "application/json"
	}
	return putSigned(ctx, supabaseURL, apiKey, TerraformStateBucket, p.StoragePath, p.UploadToken, ct, r, size)
}

// CompleteTerraformUpload confirms the bytes landed and queues the parse.
func CompleteTerraformUpload(ctx context.Context, appURL, token, uploadID string) (*TerraformCompleteResult, error) {
	var out TerraformCompleteResult
	if err := appPostJSON(ctx, appURL, "/api/assets/terraform/uploads/complete", token,
		map[string]any{"upload_id": uploadID}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
