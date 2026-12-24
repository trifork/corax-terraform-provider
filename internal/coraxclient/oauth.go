// Copyright Trifork 2025, 2026

package coraxclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

// NewServiceAccountClient authenticates with OAuth client credentials. Tokens
// are acquired lazily, cached in memory, and refreshed before expiry.
func NewServiceAccountClient(baseURL, tokenURL, clientID, clientSecret string, scopes []string) (*Client, error) {
	parsed, err := url.Parse(tokenURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.Fragment != "" {
		return nil, fmt.Errorf("token_url must be an absolute HTTP or HTTPS URL without user information or fragment")
	}
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(clientSecret) == "" {
		return nil, fmt.Errorf("client_id and client_secret are required for service account authentication")
	}
	config := clientcredentials.Config{
		ClientID: clientID, ClientSecret: clientSecret, TokenURL: tokenURL, Scopes: scopes,
	}
	// Configure is short-lived; token refresh must also work after it returns.
	// The separate token client bounds token acquisition independently of API calls.
	tokenContext := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{
		Timeout: defaultTimeout, CheckRedirect: sameOriginRedirect,
	})
	transport := &oauth2.Transport{Source: safeTokenSource{config.TokenSource(tokenContext)}}
	return newClient(baseURL, "", &http.Client{
		Timeout: defaultTimeout, Transport: transport, CheckRedirect: sameOriginRedirect,
	})
}

// Both clients send credentials that can survive redirects: form-encoded client
// secrets are replayed on 307/308, and the OAuth transport adds Bearer tokens to
// every request. Restrict redirects before either request can leave its origin.
func sameOriginRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if req.URL.Scheme != via[0].URL.Scheme || !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
		return errors.New("service account authentication does not allow cross-origin redirects")
	}
	return nil
}

// OAuth errors may contain the IdP response body, which can echo credentials.
type safeTokenSource struct{ source oauth2.TokenSource }

func (s safeTokenSource) Token() (*oauth2.Token, error) {
	token, err := s.source.Token()
	if err != nil {
		var retrieveError *oauth2.RetrieveError
		if errors.As(err, &retrieveError) && retrieveError.Response != nil {
			return nil, fmt.Errorf("service account token request failed (HTTP %d)", retrieveError.Response.StatusCode)
		}
		return nil, fmt.Errorf("service account token request failed; check the token URL, credentials, and identity provider connectivity")
	}
	return token, nil
}
