package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/episki/episki-cli/internal/config"
	"github.com/zalando/go-keyring"
)

// fakeOAuthServer plays Supabase's OAuth 2.1 server: discovery, dynamic
// registration, authorize (auto-approved, as if the person clicked Approve
// on episki's consent page) and the form-encoded token endpoint.
type fakeOAuthServer struct {
	*httptest.Server
	mu            sync.Mutex
	registrations int
	regBody       map[string]any
	challenge     string
	redirectURI   string
	tokenForms    []url.Values
}

func newFakeOAuthServer(t *testing.T) *fakeOAuthServer {
	f := &fakeOAuthServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-authorization-server/auth/v1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"authorization_endpoint": f.URL + "/auth/v1/oauth/authorize",
			"token_endpoint":         f.URL + "/auth/v1/oauth/token",
			"registration_endpoint":  f.URL + "/auth/v1/oauth/clients/register",
		})
	})
	mux.HandleFunc("/auth/v1/oauth/clients/register", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.registrations++
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &f.regBody)
		_, _ = w.Write([]byte(`{"client_id":"client-1"}`))
	})
	mux.HandleFunc("/auth/v1/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != "client-1" || q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" {
			t.Errorf("authorize query = %v", q)
		}
		f.mu.Lock()
		f.challenge, f.redirectURI = q.Get("code_challenge"), q.Get("redirect_uri")
		f.mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?code=code-1&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
	})
	mux.HandleFunc("/auth/v1/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			t.Errorf("token Content-Type = %q, want form encoding", ct)
		}
		_ = r.ParseForm()
		f.mu.Lock()
		f.tokenForms = append(f.tokenForms, r.PostForm)
		challenge := f.challenge
		f.mu.Unlock()
		if r.PostForm.Get("grant_type") == "authorization_code" {
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				t.Error("code_verifier does not match the code_challenge")
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  jwt(`{"sub":"user-1","email":"a@example.com","app_metadata":{"workspace_id":"ws-1"}}`),
			"refresh_token": "refresh-" + r.PostForm.Get("grant_type"),
			"expires_in":    3600,
			"token_type":    "bearer",
		})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func TestLoginWithConsentRegistersOnceAndRefreshesThroughOAuth(t *testing.T) {
	keyring.MockInit()
	srv := newFakeOAuthServer(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SUPABASE_URL", srv.URL)
	t.Setenv("SUPABASE_ANON_KEY", "sb_publishable_test")
	prev := openBrowser
	openBrowser = func(u string) error {
		go func() {
			resp, err := http.Get(u)
			if err == nil {
				resp.Body.Close()
			}
		}()
		return nil
	}
	t.Cleanup(func() { openBrowser = prev })

	s, err := LoginWithConsent(t.Context())
	if err != nil {
		t.Fatalf("LoginWithConsent: %v", err)
	}
	if s.Email != "a@example.com" || s.UserID != "user-1" {
		t.Errorf("identity = %q/%q, want it read from the token", s.Email, s.UserID)
	}
	if s.ClientID != "client-1" || !strings.HasSuffix(s.TokenURL, "/auth/v1/oauth/token") {
		t.Errorf("session client = %q %q, want the OAuth client and token endpoint", s.ClientID, s.TokenURL)
	}
	if srv.regBody["token_endpoint_auth_method"] != "none" {
		t.Errorf("registered as %v, want a public client", srv.regBody["token_endpoint_auth_method"])
	}
	if !strings.HasPrefix(srv.redirectURI, "http://127.0.0.1:") || !strings.HasSuffix(srv.redirectURI, "/callback") {
		t.Errorf("redirect_uri = %q, want a loopback /callback", srv.redirectURI)
	}
	stored, err := LoadSession()
	if err != nil || stored == nil || stored.ClientID != "client-1" {
		t.Fatalf("stored session = %+v, %v", stored, err)
	}

	// A refresh goes to the OAuth token endpoint with the client id.
	next, err := RefreshSession(t.Context(), stored)
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	last := srv.tokenForms[len(srv.tokenForms)-1]
	if last.Get("grant_type") != "refresh_token" || last.Get("client_id") != "client-1" {
		t.Errorf("refresh form = %v, want refresh_token with the client id", last)
	}
	if next.ClientID != "client-1" || next.TokenURL != stored.TokenURL {
		t.Error("refreshed session lost its OAuth client")
	}
	if srv.registrations != 1 {
		t.Errorf("registrations = %d, want 1", srv.registrations)
	}
}

func TestLoopbackForReusesTheRegisteredPort(t *testing.T) {
	l, err := netListen()
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cached := config.OAuthClient{ClientID: "c", RedirectURI: "http://" + addr + "/callback", ProjectURL: "https://p"}

	got, reuse, err := loopbackFor(cached, "https://p")
	if err != nil || !reuse || got.Addr().String() != addr {
		t.Fatalf("same project: reuse=%v addr=%v err=%v, want the cached port", reuse, got.Addr(), err)
	}
	// The port is now taken, so a second attempt must fall back to a new one.
	other, reuse2, err := loopbackFor(cached, "https://p")
	if err != nil || reuse2 {
		t.Fatalf("busy port: reuse=%v err=%v, want a fresh port and registration", reuse2, err)
	}
	other.Close()
	got.Close()

	fresh, reuse3, _ := loopbackFor(cached, "https://other-project")
	if reuse3 {
		t.Error("reused a client registered with another project")
	}
	fresh.Close()
}

func netListen() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") }

// A request without this login's state must not end the login: not a stray
// success, and not a forged error either.
func TestCallbackIgnoresRequestsWithoutTheState(t *testing.T) {
	l, err := netListen()
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + l.Addr().String() + "/callback"
	prev := openBrowser
	openBrowser = func(string) error {
		go func() {
			for _, q := range []string{
				"?error=access_denied&state=wrong",
				"?error=access_denied",
				"?code=stolen&state=wrong",
				"?code=good&state=s-1",
			} {
				resp, err := http.Get(base + q)
				if err == nil {
					resp.Body.Close()
				}
			}
		}()
		return nil
	}
	t.Cleanup(func() { openBrowser = prev })

	code, err := awaitCallback(t.Context(), l, "s-1", "http://unused")
	if err != nil || code != "good" {
		t.Fatalf("awaitCallback = %q, %v; want the code from the request carrying the state", code, err)
	}
}
