// Copyright Trifork 2025, 2026

package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"terraform-provider-corax/internal/coraxclient"
)

// TestModelProviderVisibility runs Terraform against an HTTP API so defaults,
// request serialization, refresh, import, and in-place updates are exercised.
func TestModelProviderVisibility(t *testing.T) {
	var mu sync.Mutex
	var stored *coraxclient.ModelProvider
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost, http.MethodPut:
			var body coraxclient.ModelProviderUpdate
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("Decode provider request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if body.IsPublic == nil {
				t.Error("Terraform must send is_public, including explicit false")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.Method == http.MethodPost {
				creates++
			}
			stored = &coraxclient.ModelProvider{
				ID: "00000000-0000-0000-0000-000000000001", Name: body.Name,
				ProviderType: body.ProviderType, Configuration: body.Configuration,
				IsPublic: *body.IsPublic, CreatedBy: "terraform-test", CreatedAt: "2026-12-18T00:00:00Z",
			}
		case http.MethodGet:
			if stored == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
		case http.MethodDelete:
			stored = nil
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			t.Errorf("Unexpected method: %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := json.NewEncoder(w).Encode(stored); err != nil {
			t.Errorf("Encode provider response: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	useFakeAPI(t, server.URL)

	config := func(name, visibility string) string {
		return fmt.Sprintf(`
resource "corax_model_provider" "test" {
  name = %q
  provider_type = "openai"
  configuration = { api_key = "test-api-key" }
  %s
}
`, name, visibility)
	}
	const resourceName = "corax_model_provider.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("visibility-test", ""),
				Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "true"),
			},
			{
				Config: config("visibility-test", "is_public = false"),
				Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "false"),
			},
			{
				Config: config("renamed-provider", "is_public = false"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "renamed-provider"),
					resource.TestCheckResourceAttr(resourceName, "is_public", "false"),
				),
			},
			{
				ResourceName: resourceName, ImportState: true, ImportStateVerify: true,
			},
			{
				Config: config("renamed-provider", "is_public = true"),
				Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "true"),
			},
			{
				Config: config("renamed-provider", "is_public = false"),
				Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "false"),
			},
			{
				Config: config("renamed-provider", ""),
				Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "true"),
			},
			{
				// Simulate an external change: refresh must pick it up, and apply
				// must restore the configured public visibility.
				PreConfig: func() {
					mu.Lock()
					defer mu.Unlock()
					stored.IsPublic = false
				},
				Config: config("renamed-provider", "is_public = true"),
				Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "true"),
			},
			{
				Config:  config("renamed-provider", "is_public = true"),
				Destroy: true,
			},
			{
				Config: config("created-private", "is_public = false"),
				Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "false"),
			},
		},
	})
	mu.Lock()
	defer mu.Unlock()
	if creates != 2 {
		t.Errorf("Visibility changes must update in place; got %d creates", creates)
	}
	if stored != nil {
		t.Error("Terraform did not destroy the provider")
	}
}
