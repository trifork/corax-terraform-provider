// Copyright Trifork 2025, 2026

package coraxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestModelDeploymentResponseVisibility(t *testing.T) {
	for _, operation := range []string{"create", "read", "update"} {
		for _, tc := range []struct {
			name       string
			visibility any
			include    bool
			wantError  bool
			wantPublic bool
		}{
			{"legacy response", nil, false, true, false},
			{"null visibility", nil, true, true, false},
			{"private", false, true, false, false},
			{"public", true, true, false, true},
		} {
			t.Run(operation+"/"+tc.name, func(t *testing.T) {
				server, client := setupTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
					body := map[string]any{
						"id": "deployment-1", "name": "chat", "provider_id": "provider-1",
						"supported_tasks": []string{"chat"}, "configuration": map[string]any{"model_name": "chat-model"},
						"created_at": "2026-12-18T00:00:00Z", "created_by": "terraform-test",
					}
					if tc.include {
						body["is_public"] = tc.visibility
					}
					w.Header().Set("Content-Type", "application/json")
					if err := json.NewEncoder(w).Encode(body); err != nil {
						t.Errorf("Encode deployment response: %v", err)
					}
				})
				t.Cleanup(server.Close)
				var deployment *ModelDeployment
				var err error
				isPublic := true
				switch operation {
				case "create":
					deployment, err = client.CreateModelDeployment(context.Background(), ModelDeploymentCreate{
						Name: "chat", ProviderID: "provider-1", SupportedTasks: []string{"chat"}, IsPublic: &isPublic,
					})
				case "read":
					deployment, err = client.GetModelDeployment(context.Background(), "deployment-1")
				case "update":
					deployment, err = client.UpdateModelDeployment(context.Background(), "deployment-1", ModelDeploymentUpdate{
						Name: "chat", ProviderID: "provider-1", SupportedTasks: []string{"chat"}, IsPublic: &isPublic,
					})
				}
				if tc.wantError {
					if err == nil || !strings.Contains(err.Error(), "upgrade the Corax backend") {
						t.Fatalf("Expected an actionable backend upgrade error, got %v", err)
					}
					if deployment != nil {
						t.Fatal("An unsupported backend response must not be returned as a private deployment")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if deployment.ID != "deployment-1" || deployment.Name != "chat" || deployment.IsPublic != tc.wantPublic {
					t.Fatalf("Unexpected deployment: %+v", deployment)
				}
			})
		}
	}
}
