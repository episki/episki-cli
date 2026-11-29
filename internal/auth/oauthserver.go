package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/episki/episki-cli/internal/config"
	"github.com/pkg/browser"
)

// Browser sign-in goes through Supabase's OAuth 2.1 server and episki's own
// consent page, the same way an MCP client connects. That is the one path
// core grants a workspace to for accounts with two-factor authentication and
// in workspaces that require SSO: the consent page checks the BROWSER
// session's assurance (aal2, SSO sign-in) and records it against the
// approval, and core's token hook carries it onto this CLI's tokens
// (core migration 20261123001166_oauth_consent_assurance). A session minted
// directly from an emailed code is aal1 and never qualifies.
//
// The CLI registers itself as a public client (dynamic registration, no
// secret, PKCE) with a loopback redirect, caches the client id in config,
// and reuses it — and its port — on later logins.

const oauthClientName = "episki CLI"

// openBrowser is a seam for tests, which follow the authorize URL themselves.
var openBrowser = browser.OpenURL

// oauthMetadata is the subset of RFC 8414 metadata the CLI uses.
type oauthMetadata struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RegistrationEndpoint  string `json:"registration_endpoint"`
}

func discoverOAuth(ctx context.Context, s config.Supabase) (*oauthMetadata, error) {
	u := strings.TrimRight(s.URL, "/") + "/.well-known/oauth-authorization-server/auth/v1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("apikey", s.AnonKey)
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("discover OAuth server: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("discover OAuth server: %s", readAuthError(resp))
	}
	var m oauthMetadata
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, fmt.Errorf("decode OAuth metadata: %w", err)
	}
	if m.AuthorizationEndpoint == "" || m.TokenEndpoint == "" {
		return nil, errors.New("OAuth server metadata is missing its endpoints — is the OAuth server enabled for this project?")
	}
	return &m, nil
}

func registerOAuthClient(ctx context.Context, s config.Supabase, endpoint, redirectURI string) (string, error) {
	if endpoint == "" {
		return "", errors.New("the OAuth server does not allow client registration")
	}
	body, _ := json.Marshal(map[string]any{
		"client_name":                oauthClientName,
		"client_uri":                 "https://cli.episki.com",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return "", err
	}
	req.Header.Set("apikey", s.AnonKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("register CLI client: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("register CLI client: %s", readAuthError(resp))
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.ClientID == "" {
		return "", errors.New("register CLI client: no client_id in the response")
	}
	return out.ClientID, nil
}

// loopbackFor opens the listener for a login: the cached client's port when
// there is one and it is free, otherwise any port (which needs a new client,
// since the redirect URI is matched exactly).
func loopbackFor(cached config.OAuthClient, projectURL string) (net.Listener, bool, error) {
	if cached.ClientID != "" && cached.ProjectURL == projectURL && cached.RedirectURI != "" {
		if u, err := url.Parse(cached.RedirectURI); err == nil && u.Hostname() == "127.0.0.1" {
			if l, err := net.Listen("tcp", u.Host); err == nil {
				return l, true, nil
			}
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, false, fmt.Errorf("open loopback listener: %w", err)
	}
	return l, false, nil
}

// LoginWithConsent signs in through the browser and episki's consent page,
// stores the session, and returns it.
func LoginWithConsent(ctx context.Context) (*Session, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if cfg.Supabase.URL == "" || cfg.Supabase.AnonKey == "" {
		return nil, errors.New("supabase project is not configured — set [supabase] in ~/.config/episki/config.toml or SUPABASE_URL/SUPABASE_ANON_KEY")
	}
	meta, err := discoverOAuth(ctx, cfg.Supabase)
	if err != nil {
		return nil, err
	}

	listener, reuse, err := loopbackFor(cfg.OAuth, cfg.Supabase.URL)
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	redirectURI := "http://" + listener.Addr().String() + "/callback"
	clientID := cfg.OAuth.ClientID
	if !reuse {
		clientID, err = registerOAuthClient(ctx, cfg.Supabase, meta.RegistrationEndpoint, redirectURI)
		if err != nil {
			return nil, err
		}
		reg := config.OAuthClient{ClientID: clientID, RedirectURI: redirectURI, ProjectURL: cfg.Supabase.URL}
		if err := config.Update(func(c *config.Config) { c.OAuth = reg }); err != nil {
			fmt.Fprintf(stderr(), "warning: could not save the CLI's OAuth client to config: %v\n", err)
		}
	}

	verifier, challenge, err := pkcePair()
	if err != nil {
		return nil, err
	}
	state, err := randomString(32)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	authorizeURL := meta.AuthorizationEndpoint + "?" + q.Encode()

	code, err := awaitCallback(ctx, listener, state, authorizeURL)
	if err != nil {
		return nil, err
	}
	tok, err := oauthTokenRequest(ctx, cfg.Supabase, meta.TokenEndpoint, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {clientID},
		"code_verifier": {verifier},
	})
	if err != nil {
		return nil, err
	}
	session := newSessionFromToken(tok)
	session.ClientID = clientID
	session.TokenURL = meta.TokenEndpoint
	fillIdentityFromToken(session)
	if err := SaveSession(session); err != nil {
		return nil, err
	}
	return session, nil
}

// awaitCallback serves the loopback redirect, opens the browser, and returns
// the authorization code.
func awaitCallback(ctx context.Context, listener net.Listener, state, authorizeURL string) (string, error) {
	type result struct {
		code string
		err  error
	}
	ch := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		// State first, for errors too: only the authorization server's
		// redirect for THIS login knows it. Anything else that reaches the
		// loopback port (another tab, a local process) is refused without
		// ending the pending login.
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			writeBrowserResponse(w, false, "This sign-in link doesn't match the one the CLI is waiting for.")
			return
		}
		var res result
		switch {
		case q.Get("error") != "":
			msg := q.Get("error_description")
			if msg == "" {
				msg = q.Get("error")
			}
			res.err = fmt.Errorf("sign-in was not approved: %s", msg)
		case q.Get("code") == "":
			res.err = errors.New("sign-in returned no authorization code")
		default:
			res.code = q.Get("code")
		}
		if res.err != nil {
			writeBrowserResponse(w, false, res.err.Error())
		} else {
			writeBrowserResponse(w, true, "")
		}
		select {
		case ch <- res:
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(listener) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	fmt.Fprintf(stderr(), "Opening your browser to approve the episki CLI. If it doesn't open, visit:\n  %s\n", authorizeURL)
	if err := openBrowser(authorizeURL); err != nil {
		fmt.Fprintf(stderr(), "(could not open browser automatically: %v)\n", err)
	}
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("waiting for browser approval: %w", ctx.Err())
	case res := <-ch:
		return res.code, res.err
	}
}

// oauthTokenRequest posts a form-encoded grant to the OAuth server's token
// endpoint (RFC 6749), unlike GoTrue's own /token which takes JSON.
func oauthTokenRequest(ctx context.Context, s config.Supabase, endpoint string, form url.Values) (*supabaseTokenResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("apikey", s.AnonKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("token request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("token request failed: %s", readAuthError(resp))
	}
	var tok supabaseTokenResp
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		return nil, fmt.Errorf("decode token response: %w", err)
	}
	if tok.AccessToken == "" {
		return nil, errors.New("token response missing access_token")
	}
	return &tok, nil
}

// fillIdentityFromToken fills email and user id from the access token when
// the token response carried no user object (the OAuth server's doesn't).
func fillIdentityFromToken(s *Session) {
	c, err := DecodeClaims(s.AccessToken)
	if err != nil {
		return
	}
	if s.Email == "" {
		s.Email = c.Email
	}
	if s.UserID == "" {
		s.UserID = c.Subject
	}
}
