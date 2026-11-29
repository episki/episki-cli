package resources

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/episki/episki-cli/internal/auth"
	"github.com/supabase-community/postgrest-go"
	"github.com/zalando/go-keyring"
)

func fakeJWT(payload string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(payload)) + ".sig"
}

// A token about to expire is refreshed before the next step, the PostgREST
// client follows it, and the workspace has to survive the refresh.
func TestFreshTokenRefreshesAnExpiringSession(t *testing.T) {
	keyring.MockInit()
	fresh := fakeJWT(`{"sub":"u","app_metadata":{"workspace_id":"ws-1"}}`)
	var sawAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/auth/v1/token"):
			_, _ = w.Write([]byte(`{"access_token":"` + fresh + `","refresh_token":"r2","expires_in":3600}`))
		case strings.HasPrefix(r.URL.Path, "/rest/v1/"):
			sawAuth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SUPABASE_URL", srv.URL)
	t.Setenv("SUPABASE_ANON_KEY", "k")

	old := fakeJWT(`{"sub":"u","app_metadata":{"workspace_id":"ws-1"}}`)
	c := &conn{
		client: postgrest.NewClient(srv.URL+"/rest/v1", "", map[string]string{"Authorization": "Bearer " + old}),
		cred: auth.Credential{Kind: auth.CredOAuthSession, Token: old, Session: &auth.Session{
			AccessToken: old, RefreshToken: "r1", AccessExpiresAt: time.Now().Add(30 * time.Second),
		}},
	}
	got, err := c.freshToken(context.Background())
	if err != nil || got != fresh || c.cred.Token != fresh {
		t.Fatalf("freshToken = %q, %v; want the refreshed token", got, err)
	}
	if _, _, err := c.client.From("x").Select("*", "", false).Execute(); err != nil {
		t.Fatal(err)
	}
	if sawAuth != "Bearer "+fresh {
		t.Errorf("PostgREST got %q, want the refreshed token", sawAuth)
	}
}

func TestFreshTokenLeavesLongLivedAndAPIKeyCredentialsAlone(t *testing.T) {
	for _, cred := range []auth.Credential{
		{Kind: auth.CredAPIKeyEnv, Token: "key"},
		{Kind: auth.CredOAuthSession, Token: "key", Session: &auth.Session{AccessToken: "key", AccessExpiresAt: time.Now().Add(time.Hour)}},
	} {
		c := &conn{cred: cred}
		if got, err := c.freshToken(context.Background()); err != nil || got != "key" {
			t.Errorf("%v: freshToken = %q, %v; want the token unchanged", cred.Kind, got, err)
		}
	}
}

// A status request that hangs must not outlast --wait-timeout.
func TestWaitForTerraformUploadHonorsTheTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c := &conn{
		client: postgrest.NewClient(srv.URL, "", nil),
		cred:   auth.Credential{Kind: auth.CredAPIKeyEnv, Token: "key"},
	}
	start := time.Now()
	_, err := waitForTerraformUpload(context.Background(), c, "u-1", 300*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "still being parsed") {
		t.Fatalf("err = %v, want the timeout message", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("returned after %s, want about the 300ms timeout", elapsed)
	}
}
