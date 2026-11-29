package resources

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/episki/episki-cli/internal/api"
	"github.com/episki/episki-cli/internal/auth"
	"github.com/episki/episki-cli/internal/config"
	"github.com/supabase-community/postgrest-go"
)

// conn bundles the PostgREST client with the resolved credential so commands
// can read the workspace claim off the JWT.
type conn struct {
	client *postgrest.Client
	cred   auth.Credential
	cfg    config.Config
}

func connect(ctx context.Context, rf *auth.RootFlags) (*conn, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	client, cred, err := api.New(ctx, rf)
	if err != nil {
		return nil, err
	}
	return &conn{client: client, cred: cred, cfg: cfg}, nil
}

// workspaceID returns the workspace claim on the active token, or "".
func (c *conn) workspaceID() string { return auth.WorkspaceID(c.cred.Token) }

// errNoWorkspace explains the empty-claim state instead of letting RLS
// silently return zero rows, which reads as "no data" to a new user.
var errNoWorkspace = errors.New(
	"no workspace selected — run `episki workspaces list`, then `episki workspaces use <id|slug>`")

// requireWorkspace returns the JWT workspace claim, erroring when absent.
// Workspace-scoped RLS guarantees every entity read is empty without it.
func (c *conn) requireWorkspace() (string, error) {
	ws := c.workspaceID()
	if ws == "" {
		if why := auth.WorkspaceWithheld(c.cred.Token); why != "" {
			return "", fmt.Errorf("episki withheld the workspace from this session: %s", why)
		}
		return "", errNoWorkspace
	}
	return ws, nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// isUUID distinguishes ids from refs/slugs in `get <id|ref>` arguments.
func isUUID(s string) bool { return uuidRe.MatchString(s) }

// notFoundErr turns PostgREST's PGRST116 ("Cannot coerce the result to a
// single JSON object") into the thing the user actually did: asked for a row
// that isn't there — or, just as often with workspace-scoped RLS, one that
// exists but is invisible from the active workspace.
func notFoundErr(err error, kind, arg string) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "PGRST116") {
		return fmt.Errorf("no %s found matching %q in the active workspace", kind, arg)
	}
	return err
}

// tokenSkew is how close to expiry freshToken refreshes. Wider than the
// resolver's 60s: a step that follows (an upload, a parse wait) can run for
// minutes.
const tokenSkew = 2 * time.Minute

// freshToken returns an access token that will outlive the next step,
// refreshing an OAuth session that is about to expire and pointing the
// PostgREST client at the new token. A refresh continues the same session,
// so the workspace stays pinned; if it somehow comes back different, the
// step is refused rather than run against another workspace. API-key
// credentials are returned as they are.
func (c *conn) freshToken(ctx context.Context) (string, error) {
	if c.cred.Kind != auth.CredOAuthSession || c.cred.Session == nil || !c.cred.Session.IsExpired(tokenSkew) {
		return c.cred.Token, nil
	}
	ws := c.workspaceID()
	next, err := auth.RefreshSession(ctx, c.cred.Session)
	if err != nil {
		return "", fmt.Errorf("refresh session: %w", err)
	}
	if got := auth.WorkspaceID(next.AccessToken); got != ws {
		return "", fmt.Errorf("the refreshed session is in workspace %q, not %q — run `episki workspaces use` and retry", got, ws)
	}
	c.cred.Session, c.cred.Token = next, next.AccessToken
	c.client.SetAuthToken(next.AccessToken)
	return next.AccessToken, nil
}
