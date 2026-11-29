// Package appapi calls the episki web app's Nitro API with the user's access
// token as a Bearer credential.
package appapi

import "context"

// SwitchWorkspace asks the app to stamp workspaceID onto the caller's auth
// user and pin this session to it. The claim only reaches this CLI's JWT on
// the next token refresh, which the caller is responsible for.
//
// A 403 with Code "mfa_required", "sso_required" or "sso_expired" means core
// will not grant a workspace to this session at all; see auth.WorkspaceWithheld.
func SwitchWorkspace(ctx context.Context, appURL, accessToken, workspaceID string) error {
	return appPostJSON(ctx, appURL, "/api/auth/switch-workspace", accessToken,
		map[string]string{"workspace_id": workspaceID}, nil)
}
