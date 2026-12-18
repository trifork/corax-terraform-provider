// Copyright Trifork 2025, 2026

package coraxclient

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestServiceAccountAuthentication(t *testing.T) {
	for _, style := range []string{"basic", "post"} {
		t.Run(style, func(t *testing.T) {
			var tokens, calls atomic.Int32
			tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("token method = %s", r.Method)
				}
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("scope") != "api://backend/.default extra" {
					t.Errorf("unexpected token request: %v", r.Form)
				}
				id, secret, basic := r.BasicAuth()
				if style == "post" {
					if basic {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					id, secret = r.Form.Get("client_id"), r.Form.Get("client_secret")
				}
				if id != "test-client" || secret != "test-secret" {
					t.Error("incorrect client credentials")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"access_token":"token-%d","token_type":"Bearer","expires_in":3600}`, tokens.Add(1))
			}))
			defer tokenServer.Close()
			apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != fmt.Sprintf("Bearer token-%d", tokens.Load()) {
					t.Error("incorrect bearer token")
				}
				if r.Header.Get("X-API-Key") != "" {
					t.Error("API key sent with service account authentication")
				}
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"_embedded":[]}`))
			}))
			defer apiServer.Close()
			client, err := NewServiceAccountClient(apiServer.URL, tokenServer.URL, "test-client", "test-secret", []string{"api://backend/.default", "extra"})
			if err != nil {
				t.Fatal(err)
			}
			if tokens.Load() != 0 {
				t.Fatal("tokens must be requested lazily")
			}
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					if _, err := client.ListCapabilityTypes(t.Context()); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			if tokens.Load() != 1 || calls.Load() != 8 {
				t.Fatalf("tokens=%d API calls=%d", tokens.Load(), calls.Load())
			}
			transport, ok := client.httpClient.Transport.(*oauth2.Transport)
			if !ok {
				t.Fatal("expected OAuth transport")
			}
			token, err := transport.Source.Token()
			if err != nil {
				t.Fatal(err)
			}
			token.Expiry = time.Now().Add(-time.Minute)
			// API-key management must also receive Bearer auth even though the generated
			// client only declares APIKeyHeader security for these endpoints.
			if _, err := client.GetAPIKey(t.Context(), "missing"); err != ErrNotFound {
				t.Fatalf("GetAPIKey error = %v", err)
			}
			if tokens.Load() != 2 || calls.Load() != 9 {
				t.Fatalf("refresh: tokens=%d API calls=%d", tokens.Load(), calls.Load())
			}
		})
	}
}

func TestServiceAccountTokenErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"rejected credentials", `{"error":"invalid_client","error_description":"test-secret"}`, http.StatusUnauthorized},
		{"malformed response", `test-secret`, http.StatusOK},
		{"missing token", `{"access_token":"","token_type":"Bearer"}`, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer tokenServer.Close()
			var called atomic.Bool
			apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called.Store(true) }))
			defer apiServer.Close()
			client, err := NewServiceAccountClient(apiServer.URL, tokenServer.URL, "test-client", "test-secret", nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.ListCapabilityTypes(t.Context())
			if err == nil || !strings.Contains(err.Error(), "service account token request failed") {
				t.Fatalf("unexpected error: %v", err)
			}
			if strings.Contains(err.Error(), "test-secret") {
				t.Error("error exposed secret")
			}
			if called.Load() {
				t.Error("API called after token acquisition failure")
			}
		})
	}
}

func TestNewServiceAccountClientValidation(t *testing.T) {
	for _, tc := range []struct{ endpoint, tokenURL, id, secret string }{
		{"https://api.example.com", "", "id", "secret"},
		{"https://api.example.com", "/relative", "id", "secret"},
		{"https://api.example.com", "ftp://idp.example.com/token", "id", "secret"},
		{"https://api.example.com", "https://user:secret@idp.example.com/token", "id", "secret"},
		{"https://api.example.com", "https://idp.example.com/token#fragment", "id", "secret"},
		{"https://api.example.com", "https://idp.example.com/token", "", "secret"},
		{"https://api.example.com", "https://idp.example.com/token", "id", " "},
		{"invalid", "https://idp.example.com/token", "id", "secret"},
	} {
		if _, err := NewServiceAccountClient(tc.endpoint, tc.tokenURL, tc.id, tc.secret, nil); err == nil {
			t.Errorf("accepted invalid service account config: %+v", tc)
		}
	}
}

// A second local server has a different origin even when its hostname matches.
// This also verifies that redirects to another port cannot receive credentials.
func TestServiceAccountCrossOriginRedirects(t *testing.T) {
	for _, endpoint := range []string{"token", "api"} {
		for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
			t.Run(fmt.Sprintf("%s/%d", endpoint, status), func(t *testing.T) {
				var leaked atomic.Bool
				destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					leaked.Store(true)
				}))
				defer destination.Close()
				tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					// Force the form-based flow used by Entra before attempting the redirect.
					if _, _, basic := r.BasicAuth(); basic {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					if err := r.ParseForm(); err != nil {
						t.Error(err)
					}
					if r.Form.Get("client_secret") != "test-secret" {
						t.Error("expected form credentials")
					}
					if endpoint == "token" {
						http.Redirect(w, r, destination.URL+"/token", status)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"access_token":"service-token","token_type":"Bearer","expires_in":3600}`))
				}))
				defer tokenServer.Close()
				apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if endpoint == "token" {
						t.Error("API called after token redirect rejection")
					}
					if r.Header.Get("Authorization") != "Bearer service-token" {
						t.Error("expected Bearer token")
					}
					http.Redirect(w, r, destination.URL+"/api", status)
				}))
				defer apiServer.Close()
				client, err := NewServiceAccountClient(apiServer.URL, tokenServer.URL, "test-client", "test-secret", nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := client.ListCapabilityTypes(t.Context()); err == nil {
					t.Fatal("expected cross-origin redirect rejection")
				}
				if leaked.Load() {
					t.Fatal("redirect destination received a request")
				}
			})
		}
	}
}

func TestServiceAccountSameOriginRedirects(t *testing.T) {
	var tokenCalls, apiCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			http.Redirect(w, r, "/real-token", http.StatusTemporaryRedirect)
		case "/real-token":
			id, secret, ok := r.BasicAuth()
			if !ok || id != "test-client" || secret != "test-secret" {
				t.Error("same-origin redirect lost token credentials")
			}
			tokenCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"service-token","token_type":"Bearer","expires_in":3600}`))
		case "/v1/capability-types":
			http.Redirect(w, r, "/real-api", http.StatusTemporaryRedirect)
		case "/real-api":
			if r.Header.Get("Authorization") != "Bearer service-token" {
				t.Error("same-origin redirect lost Bearer token")
			}
			apiCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"_embedded":[]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := NewServiceAccountClient(server.URL, server.URL+"/token", "test-client", "test-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListCapabilityTypes(t.Context()); err != nil {
		t.Fatal(err)
	}
	if tokenCalls.Load() != 1 || apiCalls.Load() != 1 {
		t.Fatalf("token calls=%d API calls=%d", tokenCalls.Load(), apiCalls.Load())
	}
}

func TestSameOriginRedirectPolicy(t *testing.T) {
	origin, err := http.NewRequest(http.MethodGet, "https://api.example.com/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, url string
		reject    bool
	}{
		{"same origin", "https://api.example.com/next", false},
		{"case insensitive host", "https://API.EXAMPLE.COM/next", false},
		{"other host", "https://other.example.com/next", true},
		{"subdomain", "https://sub.api.example.com/next", true},
		{"other port", "https://api.example.com:8443/next", true},
		{"HTTPS downgrade", "http://api.example.com/next", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodGet, tc.url, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := sameOriginRedirect(request, []*http.Request{origin}); (err != nil) != tc.reject {
				t.Fatalf("redirect error=%v, reject=%v", err, tc.reject)
			}
		})
	}
	via := make([]*http.Request, 10)
	for i := range via {
		via[i] = origin
	}
	if err := sameOriginRedirect(origin, via); err == nil {
		t.Error("redirect limit was not enforced")
	}
}
