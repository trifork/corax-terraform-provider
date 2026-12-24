// Copyright Trifork 2025, 2026

package api

import (
	"encoding/json"
	"errors"
)

// UnmarshalJSON checks visibility presence because the generated bool otherwise
// treats responses from backends without visibility support as private.
// Keep this extension separate so client regeneration preserves the check.
func (o *ModelDeployment) UnmarshalJSON(data []byte) error {
	type modelDeployment ModelDeployment
	var decoded struct {
		modelDeployment
		IsPublic *bool `json:"is_public"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if decoded.IsPublic == nil {
		return errors.New("model deployment response is missing a boolean is_public; upgrade the Corax backend to a version with deployment visibility support (corax-backend#922)")
	}
	*o = ModelDeployment(decoded.modelDeployment)
	o.IsPublic = *decoded.IsPublic
	return nil
}
