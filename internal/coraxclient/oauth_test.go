// Copyright (c) Trifork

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
