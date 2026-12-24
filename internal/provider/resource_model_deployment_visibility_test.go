// Copyright Trifork 2025, 2026

package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"terraform-provider-corax/internal/coraxclient"
)

func TestModelDeploymentVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, visibility string
		providerPublic   bool
		wantPublic       bool
	}{
		{"inherit private", "", false, false},
		{"inherit public", "", true, true},
		{"explicit private", "is_public = false", true, false},
		{"explicit public", "is_public = true", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var stored *coraxclient.ModelDeployment
			providerPublic := tc.providerPublic
			creates := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				switch r.Method {
				case http.MethodPost, http.MethodPut:
					var body coraxclient.ModelDeploymentUpdate
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("Decode deployment request: %v", err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					isPublic := providerPublic
					if r.Method == http.MethodPost {
						creates++
						if (body.IsPublic == nil) != (tc.visibility == "") {
							t.Error("Create must omit is_public only when visibility is unspecified")
						}
					} else {
						isPublic = stored.IsPublic
					}
					if body.IsPublic != nil {
						isPublic = *body.IsPublic
					}
					if isPublic && !providerPublic {
						http.Error(w, "A private provider cannot have public deployments", http.StatusBadRequest)
						return
					}
					stored = &coraxclient.ModelDeployment{
						ID: "00000000-0000-0000-0000-000000000001", Name: body.Name,
						ProviderID: body.ProviderID, Configuration: body.Configuration,
						SupportedTasks: body.SupportedTasks, Description: body.Description,
						IsActive: body.IsActive, IsPublic: isPublic,
						CreatedBy: "terraform-test", CreatedAt: "2026-12-18T00:00:00Z",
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
					t.Errorf("Encode deployment response: %v", err)
				}
			}))
			t.Cleanup(server.Close)
			useFakeAPI(t, server.URL)

			config := func(name, visibility string) string {
				return fmt.Sprintf(`
resource "corax_model_deployment" "test" {
  name = %q
  provider_id = "00000000-0000-0000-0000-000000000002"
  supported_tasks = ["chat"]
  configuration = { model_name = "test-chat-model" }
  %s
}
`, name, visibility)
			}
			const resourceName = "corax_model_deployment.test"
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: config("visibility-test", tc.visibility),
						Check:  resource.TestCheckResourceAttr(resourceName, "is_public", strconv.FormatBool(tc.wantPublic)),
					},
					{
						ResourceName: resourceName, ImportState: true, ImportStateVerify: true,
					},
					{
						// Making the provider public must not publish an existing private
						// deployment when Terraform applies an unrelated rename.
						PreConfig: func() {
							mu.Lock()
							defer mu.Unlock()
							providerPublic = true
						},
						Config: config("renamed-deployment", ""),
						Check:  resource.TestCheckResourceAttr(resourceName, "is_public", strconv.FormatBool(tc.wantPublic)),
					},
					{
						Config: config("renamed-deployment", "is_public = false"),
						Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "false"),
					},
					{
						Config: config("still-private", ""),
						Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "false"),
					},
					{
						Config: config("still-private", "is_public = true"),
						Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "true"),
					},
					{
						PreConfig: func() {
							mu.Lock()
							defer mu.Unlock()
							stored.IsPublic = false
						},
						Config: config("still-private", "is_public = true"),
						Check:  resource.TestCheckResourceAttr(resourceName, "is_public", "true"),
					},
				},
			})
			mu.Lock()
			defer mu.Unlock()
			if creates != 1 {
				t.Errorf("Visibility changes must update in place; got %d creates", creates)
			}
			if stored != nil {
				t.Error("Terraform did not destroy the deployment")
			}
		})
	}
}
