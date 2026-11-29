package auth

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// Claims is the subset of the Supabase JWT payload the CLI cares about. The
// workspace claim is stamped by the episki app's switch-workspace endpoint
// and is what `app.current_workspace()` reads for every RLS check — without
// it, all workspace-scoped reads return zero rows.
type Claims struct {
	Email       string `json:"email"`
	Subject     string `json:"sub"`
	AppMetadata struct {
		WorkspaceID string `json:"workspace_id"`
		// Set by core's token hook when it withholds the workspace: the
		// account has two-factor and this session never passed it, or the
		// workspace requires SSO ("sso_required" / "sso_expired").
		MFARequired bool   `json:"mfa_required"`
		SSORequired string `json:"sso_required"`
	} `json:"app_metadata"`
}

// DecodeClaims parses a JWT payload without verifying the signature. That is
// fine here: the values are used only for display and client-side routing —
// authorization always happens server-side against the verified token.
func DecodeClaims(token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("not a JWT (expected 3 segments, got %d)", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode JWT payload: %w", err)
	}
	var c Claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return nil, fmt.Errorf("parse JWT payload: %w", err)
	}
	return &c, nil
}

// WorkspaceID returns the workspace claim on the given token, or "" if the
// token is unparsable or carries no claim.
func WorkspaceID(token string) string {
	c, err := DecodeClaims(token)
	if err != nil {
		return ""
	}
	return c.AppMetadata.WorkspaceID
}

// WorkspaceWithheld explains why core's token hook left the workspace off
// this token, or returns "" when it didn't. Without this, a withheld claim
// reads as "no workspace selected", and switching again cannot fix it.
func WorkspaceWithheld(token string) string {
	c, err := DecodeClaims(token)
	if err != nil {
		return ""
	}
	return WithheldReason(c.AppMetadata.MFARequired, c.AppMetadata.SSORequired)
}

// WithheldReason explains a withheld workspace from its two causes: an
// account with two-factor on a session that didn't pass it, or an SSO
// requirement ("sso_required" / "sso_expired").
func WithheldReason(mfa bool, sso string) string {
	switch {
	case sso == "sso_expired":
		return "this workspace requires single sign-on and your SSO sign-in has expired.\n" +
			"Sign in to episki through your identity provider in the browser, then run `episki auth login` and approve."
	case sso != "":
		return "this workspace requires single sign-on.\n" +
			"Run `episki auth login` and approve in a browser signed in to episki through your identity provider."
	case mfa:
		return "your account uses two-factor authentication, and this session didn't pass it.\n" +
			"Run `episki auth login` and approve in the browser; the approval carries your two-factor sign-in to the CLI.\n" +
			"(Sessions from an emailed code can't hold a workspace for two-factor accounts.)"
	}
	return ""
}
