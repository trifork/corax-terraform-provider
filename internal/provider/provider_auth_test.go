// Copyright Trifork 2025, 2026

package provider

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-corax/internal/coraxclient"
)

func TestProviderAuthentication(t *testing.T) {
	for _, tc := range []struct {
		name      string
		config    map[string]string
		env       map[string]string
		unknown   string
		wantError string
		service   bool
	}{
		{name: "API key config", config: map[string]string{"api_key": "test-key"}},
		{name: "API key environment", env: map[string]string{"CORAX_API_KEY": "test-key"}},
		{name: "config overrides environment", config: map[string]string{"api_key": "test-key"}, env: map[string]string{"CORAX_API_KEY": "wrong-key"}},
		{name: "service account config", config: map[string]string{"token_url": "TOKEN_URL", "client_id": "id", "client_secret": "secret", "scopes": "scope-a scope-b"}, service: true},
		{name: "service account environment", env: map[string]string{"CORAX_TOKEN_URL": "TOKEN_URL", "CORAX_CLIENT_ID": "id", "CORAX_CLIENT_SECRET": "secret", "CORAX_SCOPES": "scope-a scope-b"}, service: true},
		{name: "mixed service config and environment", config: map[string]string{"client_id": "id"}, env: map[string]string{"CORAX_TOKEN_URL": "TOKEN_URL", "CORAX_CLIENT_SECRET": "secret"}, service: true},
		{name: "missing auth", wantError: "Missing Authentication Configuration"},
		{name: "missing secret", config: map[string]string{"token_url": "TOKEN_URL", "client_id": "id"}, wantError: "Incomplete Service Account Configuration"},
		{name: "scope alone", config: map[string]string{"scopes": "scope-a"}, wantError: "Incomplete Service Account Configuration"},
		{name: "conflicting auth", config: map[string]string{"api_key": "test-key", "token_url": "TOKEN_URL", "client_id": "id", "client_secret": "secret"}, wantError: "Conflicting Authentication Configuration"},
		{name: "environment conflict", config: map[string]string{"token_url": "TOKEN_URL", "client_id": "id", "client_secret": "secret"}, env: map[string]string{"CORAX_API_KEY": "test-key"}, wantError: "Conflicting Authentication Configuration"},
		{name: "unknown secret", config: map[string]string{"token_url": "TOKEN_URL", "client_id": "id"}, unknown: "client_secret", env: map[string]string{"CORAX_CLIENT_SECRET": "secret"}, wantError: "Unknown Provider Configuration"},
		{name: "invalid token URL", config: map[string]string{"token_url": "relative", "client_id": "id", "client_secret": "secret"}, wantError: "Failed to create Corax API client"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				id, secret, _ := r.BasicAuth()
				if id != "id" || secret != "secret" {
					t.Error("incorrect OAuth credentials")
				}
				if expected := tc.config["scopes"] + tc.env["CORAX_SCOPES"]; r.Form.Get("scope") != expected {
					t.Errorf("scope = %q, want %q", r.Form.Get("scope"), expected)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"access_token":"service-token","token_type":"Bearer","expires_in":3600}`))
			}))
			defer tokenServer.Close()
			apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.service {
					if r.Header.Get("Authorization") != "Bearer service-token" || r.Header.Get("X-API-Key") != "" {
						t.Error("incorrect service account auth headers")
					}
				} else if r.Header.Get("X-API-Key") != "test-key" || r.Header.Get("Authorization") != "" {
					t.Error("incorrect API key auth headers")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"_embedded":[]}`))
			}))
			defer apiServer.Close()
			for _, name := range []string{"API_ENDPOINT", "API_KEY", "TOKEN_URL", "CLIENT_ID", "CLIENT_SECRET", "SCOPES"} {
				t.Setenv("CORAX_"+name, "")
			}
			for name, value := range tc.env {
				t.Setenv(name, strings.ReplaceAll(value, "TOKEN_URL", tokenServer.URL))
			}
			model := CoraxProviderModel{APIEndpoint: types.StringValue(apiServer.URL), APIKey: types.StringNull(), TokenURL: types.StringNull(), ClientID: types.StringNull(), ClientSecret: types.StringNull(), Scopes: types.StringNull()}
			for name, value := range map[string]*types.String{"api_key": &model.APIKey, "token_url": &model.TokenURL, "client_id": &model.ClientID, "client_secret": &model.ClientSecret, "scopes": &model.Scopes} {
				if v, ok := tc.config[name]; ok {
					*value = types.StringValue(strings.ReplaceAll(v, "TOKEN_URL", tokenServer.URL))
				}
				if name == tc.unknown {
					*value = types.StringUnknown()
				}
			}
			p := &CoraxProvider{}
			schemaResp := &provider.SchemaResponse{}
			p.Schema(ctx, provider.SchemaRequest{}, schemaResp)
			config := tfsdk.Config{Schema: schemaResp.Schema}
			// State.Set provides the same typed object used by a provider configuration.
			state := tfsdk.State{Schema: schemaResp.Schema}
			if diags := state.Set(ctx, &model); diags.HasError() {
				t.Fatal(diags)
			}
			config.Raw = state.Raw
			resp := &provider.ConfigureResponse{}
			p.Configure(ctx, provider.ConfigureRequest{Config: config}, resp)
			if tc.wantError != "" {
				if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Summary(), tc.wantError) {
					t.Fatalf("diagnostics = %v, want %s", resp.Diagnostics, tc.wantError)
				}
				if resp.ResourceData != nil {
					t.Error("client configured despite invalid auth")
				}
				return
			}
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			client, ok := resp.ResourceData.(*coraxclient.Client)
			if !ok || resp.DataSourceData != resp.ResourceData {
				t.Fatal("provider did not configure a shared client")
			}
			if _, err := client.ListCapabilityTypes(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}
