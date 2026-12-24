// Copyright Trifork 2025, 2026

package coraxclient

// ModelDeployment maps to components.schemas.ModelDeployment.
type ModelDeployment struct {
	// Links map[string]HateoasLink `json:"_links,omitempty"` // Assuming HateoasLink is defined elsewhere or not strictly needed for TF state
	Name           string         `json:"name"`
	Description    *string        `json:"description,omitempty"`
	SupportedTasks []string       `json:"supported_tasks"` // Enum: "chat", "completion", "embedding"
	Configuration  map[string]any `json:"configuration"`
	IsActive       *bool          `json:"is_active,omitempty"` // API default true
	IsPublic       bool           `json:"is_public"`
	ProviderID     string         `json:"provider_id"`
	ID             string         `json:"id"`
	CreatedAt      string         `json:"created_at"`
	UpdatedAt      *string        `json:"updated_at,omitempty"`
	CreatedBy      string         `json:"created_by"`
	UpdatedBy      *string        `json:"updated_by,omitempty"`
	// Deprecated fields from OpenAPI spec are omitted: api_version, model_name, deployment_name
}

// ModelDeploymentCreate maps to components.schemas.ModelDeploymentCreate.
type ModelDeploymentCreate struct {
	IsPublic       *bool          `json:"is_public,omitempty"`
	Name           string         `json:"name"`
	Description    *string        `json:"description,omitempty"`
	SupportedTasks []string       `json:"supported_tasks"`
	Configuration  map[string]any `json:"configuration"`
	IsActive       *bool          `json:"is_active,omitempty"`
	ProviderID     string         `json:"provider_id"`
}

// ModelDeploymentUpdate maps to components.schemas.ModelDeploymentUpdate
// Note: The API spec for ModelDeploymentUpdate requires all fields for PUT.
// The API performs a full replacement, not a partial update.
// The provider's Update method must send all current state values.
type ModelDeploymentUpdate struct {
	IsPublic       *bool          `json:"is_public,omitempty"`
	Name           string         `json:"name"`
	Description    *string        `json:"description,omitempty"` // Optional, can be null
	SupportedTasks []string       `json:"supported_tasks"`
	Configuration  map[string]any `json:"configuration"`
	IsActive       *bool          `json:"is_active,omitempty"` // Optional, defaults to true
	ProviderID     string         `json:"provider_id"`
}
