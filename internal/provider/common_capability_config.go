// Copyright Trifork 2025, 2026

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator" // Added
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"math"
	"math/big"

	api "terraform-provider-corax/internal/generated"
)

// --- Reusable Model Structs for Capability Config ---

// CapabilityConfigModel maps to components.schemas.CapabilityConfig.
type CapabilityConfigModel struct {
	Temperature      types.Float64 `tfsdk:"temperature"`       // Nullable
	BlobConfig       types.Object  `tfsdk:"blob_config"`       // Nullable
	DataRetention    types.Object  `tfsdk:"data_retention"`    // Polymorphic: TimedDataRetention or InfiniteDataRetention
	ContentTracing   types.Bool    `tfsdk:"content_tracing"`   // Default true
	CustomParameters types.Dynamic `tfsdk:"custom_parameters"` // Nullable, flexible key-value map
	McpServerIds     types.List    `tfsdk:"mcp_server_ids"`    // Nullable list of MCP server UUIDs
}

// BlobConfigModel maps to components.schemas.BlobConfig.
type BlobConfigModel struct {
	MaxFileSizeMB    types.Int64 `tfsdk:"max_file_size_mb"`   // Default 20
	MaxBlobs         types.Int64 `tfsdk:"max_blobs"`          // Default 10
	AllowedMimeTypes types.List  `tfsdk:"allowed_mime_types"` // Default ["image/png", "image/jpeg"]
}

// DataRetentionModel for the data_retention block.
type DataRetentionModel struct {
	Type  types.String `tfsdk:"type"`  // Will store "timed" or "infinite"
	Hours types.Int64  `tfsdk:"hours"` // Nullable, only used if type is "timed"
}

// TimedDataRetentionModel (Removed)
// InfiniteDataRetentionModel (Removed)

// --- Custom Validator for DataRetention ---

// dataRetentionValidator validates the DataRetentionModel object.
// It ensures that 'hours' is set if 'type' is 'timed',
// and 'hours' is not set if 'type' is 'infinite'.
type dataRetentionValidator struct{}

func (v dataRetentionValidator) Description(ctx context.Context) string {
	return "Validates that 'hours' is configured correctly based on the 'type' of data retention. " +
		"If 'type' is 'timed', 'hours' must be set. If 'type' is 'infinite', 'hours' must not be set."
}

func (v dataRetentionValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

// contentTracingRetentionValidator validates the capability config object as a
// whole. The Corax API forces content_tracing to false whenever data retention
// is timed, so accepting content_tracing = true alongside it would only fail at
// apply time with an inconsistent-result error.
type contentTracingRetentionValidator struct{}

func (v contentTracingRetentionValidator) Description(ctx context.Context) string {
	return "Validates that 'content_tracing' is not enabled together with timed data retention, " +
		"which the API does not allow."
}

func (v contentTracingRetentionValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v contentTracingRetentionValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	attrs := req.ConfigValue.Attributes()

	contentTracing, ok := attrs["content_tracing"].(types.Bool)
	if !ok || contentTracing.IsNull() || contentTracing.IsUnknown() || !contentTracing.ValueBool() {
		return
	}

	retention, ok := attrs["data_retention"].(types.Object)
	if !ok || retention.IsNull() || retention.IsUnknown() {
		return
	}

	retentionType, ok := retention.Attributes()["type"].(types.String)
	if !ok || retentionType.IsNull() || retentionType.IsUnknown() || retentionType.ValueString() != "timed" {
		return
	}

	resp.Diagnostics.AddAttributeError(
		req.Path.AtName("content_tracing"),
		"Invalid content_tracing Configuration",
		"content_tracing cannot be true when data_retention.type is 'timed'. The API forces "+
			"content_tracing to false for timed data retention. Set content_tracing to false, omit it, "+
			"or use data_retention.type = 'infinite'.",
	)
}

func (v dataRetentionValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	// If the object is null or unknown, we cannot validate its attributes.
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var dataRetention DataRetentionModel
	diags := req.ConfigValue.As(ctx, &dataRetention, basetypes.ObjectAsOptions{})
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return // Error converting to model, can't proceed with this validation.
	}

	// The 'type' attribute itself has a stringvalidator.OneOf("timed", "infinite")
	// and is 'Required', so we can assume it's one of these if not null/unknown.
	if dataRetention.Type.IsNull() || dataRetention.Type.IsUnknown() {
		// This case should ideally be caught by the 'type' attribute's own Required validator.
		// If it still reaches here as null/unknown, we can't perform conditional validation.
		return
	}
	retentionType := dataRetention.Type.ValueString()

	hoursIsSet := !dataRetention.Hours.IsNull() && !dataRetention.Hours.IsUnknown()

	switch retentionType {
	case "timed":
		if !hoursIsSet {
			resp.Diagnostics.AddAttributeError(
				req.Path.AtName("hours"), // Path to the 'hours' attribute within the data_retention object
				"Missing 'hours' for timed data retention",
				"The 'hours' attribute must be configured when data retention 'type' is 'timed'.",
			)
		}
	case "infinite":
		if hoursIsSet {
			resp.Diagnostics.AddAttributeError(
				req.Path.AtName("hours"), // Path to the 'hours' attribute
				"Unexpected 'hours' for infinite data retention",
				"The 'hours' attribute must not be configured when data retention 'type' is 'infinite'.",
			)
		}
	}
}

// --- Reusable Attribute Type Definitions ---

func capabilityConfigAttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"temperature":       types.Float64Type,
		"blob_config":       types.ObjectType{AttrTypes: blobConfigAttributeTypes()},
		"data_retention":    types.ObjectType{AttrTypes: dataRetentionAttributeTypes()},
		"content_tracing":   types.BoolType,
		"custom_parameters": types.DynamicType,
		"mcp_server_ids":    types.ListType{ElemType: types.StringType},
	}
}

func blobConfigAttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"max_file_size_mb":   types.Int64Type,
		"max_blobs":          types.Int64Type,
		"allowed_mime_types": types.ListType{ElemType: types.StringType},
	}
}

func dataRetentionAttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":  types.StringType,
		"hours": types.Int64Type,
	}
}

// func timedDataRetentionAttributeTypes() (Removed)
// func infiniteDataRetentionAttributeTypes() (Removed)

// --- Reusable Schema Definition for Config Block ---

func capabilityConfigSchemaAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"temperature": schema.Float64Attribute{
			Optional:            true,
			MarkdownDescription: "Controls randomness in response generation (0.0 to 1.0). Higher values make output more random.",
			// TODO: Add float validator for range 0.0-1.0
		},
		"blob_config": schema.SingleNestedAttribute{
			Optional:            true,
			MarkdownDescription: "Configuration for handling file uploads (blobs) if the capability supports it.",
			Attributes: map[string]schema.Attribute{
				"max_file_size_mb": schema.Int64Attribute{
					Optional:            true,
					Computed:            true, // API might have its own defaults
					MarkdownDescription: "Maximum file size in megabytes for uploaded blobs.",
				},
				"max_blobs": schema.Int64Attribute{
					Optional:            true,
					Computed:            true, // API might have its own defaults
					MarkdownDescription: "Maximum number of blobs that can be uploaded.",
				},
				"allowed_mime_types": schema.ListAttribute{
					ElementType:         types.StringType,
					Optional:            true,
					Computed:            true, // API might have its own defaults
					MarkdownDescription: "List of allowed MIME types for uploaded blobs.",
				},
			},
		},
		"data_retention": schema.SingleNestedAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Defines how long execution input and output data should be kept. Configure with 'type' and optionally 'hours'.",
			Attributes: map[string]schema.Attribute{
				"type": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Type of data retention. Must be 'timed' or 'infinite'.",
					Validators:          []validator.String{stringvalidator.OneOf("timed", "infinite")},
				},
				"hours": schema.Int64Attribute{
					Optional:            true,
					MarkdownDescription: "Duration in hours to retain data. Required if type is 'timed'. Must not be set if type is 'infinite'. Minimum 1.",
					Validators:          []validator.Int64{int64validator.AtLeast(1)},
				},
			},
			Validators: []validator.Object{
				dataRetentionValidator{}, // Use the custom validator
			},
		},
		"content_tracing": schema.BoolAttribute{
			Optional:            true,
			Computed:            true, // API default is true
			MarkdownDescription: "Whether content (prompts, completion data, variables) should be recorded in observability systems. Automatically set to false by the API for timed data retention.",
		},
		"custom_parameters": schema.DynamicAttribute{
			Optional:            true,
			MarkdownDescription: "Custom parameters as a map of key-value pairs. Values can be strings, numbers, or booleans.",
		},
		"mcp_server_ids": schema.ListAttribute{
			ElementType:         types.StringType,
			Optional:            true,
			MarkdownDescription: "List of MCP server IDs (UUIDs) to attach to the capability.",
		},
	}
}

// --- Reusable Mapping Functions ---

func capabilityConfigModelToAPI(ctx context.Context, modelConfig types.Object, diags *diag.Diagnostics) *api.CapabilityConfig {
	if modelConfig.IsNull() || modelConfig.IsUnknown() {
		return nil
	}

	var cfgModel CapabilityConfigModel
	respDiags := modelConfig.As(ctx, &cfgModel, basetypes.ObjectAsOptions{})
	diags.Append(respDiags...)
	if diags.HasError() {
		return nil
	}

	apiConfig := api.NewCapabilityConfig()
	hasChanges := false // Track if any field in config is actually set to avoid sending empty config object

	if !cfgModel.Temperature.IsNull() && !cfgModel.Temperature.IsUnknown() {
		val := float32(cfgModel.Temperature.ValueFloat64())
		apiConfig.Temperature.Set(&val)
		hasChanges = true
	}
	if !cfgModel.ContentTracing.IsNull() && !cfgModel.ContentTracing.IsUnknown() {
		val := cfgModel.ContentTracing.ValueBool()
		apiConfig.ContentTracing = &val
		hasChanges = true
	}

	if !cfgModel.BlobConfig.IsNull() && !cfgModel.BlobConfig.IsUnknown() {
		var blobCfgModel BlobConfigModel
		respDiags := cfgModel.BlobConfig.As(ctx, &blobCfgModel, basetypes.ObjectAsOptions{})
		diags.Append(respDiags...)
		if diags.HasError() {
			return nil
		}

		apiBlobCfg := api.NewBlobConfig()
		blobChanges := false
		if !blobCfgModel.MaxFileSizeMB.IsNull() && !blobCfgModel.MaxFileSizeMB.IsUnknown() {
			val := int32(blobCfgModel.MaxFileSizeMB.ValueInt64())
			apiBlobCfg.MaxFileSizeMb = &val
			blobChanges = true
		}
		if !blobCfgModel.MaxBlobs.IsNull() && !blobCfgModel.MaxBlobs.IsUnknown() {
			val := int32(blobCfgModel.MaxBlobs.ValueInt64())
			apiBlobCfg.MaxBlobs = &val
			blobChanges = true
		}
		if !blobCfgModel.AllowedMimeTypes.IsNull() && !blobCfgModel.AllowedMimeTypes.IsUnknown() {
			var mimeTypes []string
			diags.Append(blobCfgModel.AllowedMimeTypes.ElementsAs(ctx, &mimeTypes, false)...)
			if diags.HasError() {
				return nil
			}
			apiBlobCfg.AllowedMimeTypes = mimeTypes
			blobChanges = true
		}
		if blobChanges {
			apiConfig.BlobConfig.Set(apiBlobCfg)
			hasChanges = true
		}
	}

	if !cfgModel.DataRetention.IsNull() && !cfgModel.DataRetention.IsUnknown() {
		var drModel DataRetentionModel
		respDiags := cfgModel.DataRetention.As(ctx, &drModel, basetypes.ObjectAsOptions{})
		diags.Append(respDiags...)
		if diags.HasError() {
			return nil
		}

		if !drModel.Type.IsNull() && !drModel.Type.IsUnknown() {
			retentionType := drModel.Type.ValueString()

			switch retentionType {
			case "timed":
				hours := int32(1) // default
				if !drModel.Hours.IsNull() && !drModel.Hours.IsUnknown() {
					hours = int32(drModel.Hours.ValueInt64())
				}
				timedDR := api.NewTimedDataRetention(hours)
				apiConfig.DataRetention = &api.DataRetention{
					TimedDataRetention: timedDR,
				}
			case "infinite":
				infiniteDR := api.NewInfiniteDataRetention()
				apiConfig.DataRetention = &api.DataRetention{
					InfiniteDataRetention: infiniteDR,
				}
			}
			hasChanges = true
		}
	}

	if !cfgModel.CustomParameters.IsNull() && !cfgModel.CustomParameters.IsUnknown() {
		customParamsMap := customParametersToAPI(cfgModel.CustomParameters, diags)
		if diags.HasError() {
			return nil
		}
		if customParamsMap != nil {
			apiConfig.CustomParameters = customParamsMap
			hasChanges = true
		}
	}

	if !cfgModel.McpServerIds.IsNull() && !cfgModel.McpServerIds.IsUnknown() {
		var mcpServerIds []string
		diags.Append(cfgModel.McpServerIds.ElementsAs(ctx, &mcpServerIds, false)...)
		if diags.HasError() {
			return nil
		}
		apiConfig.McpServerIds = mcpServerIds
		hasChanges = true
	}

	if !hasChanges {
		return nil
	} // If no actual values were set in config, return nil to omit it from API payload
	return apiConfig
}

func capabilityConfigAPItoModel(ctx context.Context, apiConfig *api.CapabilityConfig, diags *diag.Diagnostics) types.Object {
	if apiConfig == nil {
		return types.ObjectNull(capabilityConfigAttributeTypes())
	}

	attrs := make(map[string]attr.Value)

	if apiConfig.Temperature.IsSet() && apiConfig.Temperature.Get() != nil {
		// Round to avoid floating-point precision issues from float32
		attrs["temperature"] = types.Float64Value(math.Round(float64(*apiConfig.Temperature.Get())*100) / 100)
	} else {
		attrs["temperature"] = types.Float64Null()
	}

	if apiConfig.ContentTracing != nil {
		attrs["content_tracing"] = types.BoolValue(*apiConfig.ContentTracing)
	} else {
		// Default to true as per schema, if API omits it (meaning default)
		attrs["content_tracing"] = types.BoolValue(true)
	}

	if apiConfig.BlobConfig.IsSet() && apiConfig.BlobConfig.Get() != nil {
		blobCfg := apiConfig.BlobConfig.Get()
		blobAttrs := make(map[string]attr.Value)
		if blobCfg.MaxFileSizeMb != nil {
			blobAttrs["max_file_size_mb"] = types.Int64Value(int64(*blobCfg.MaxFileSizeMb))
		} else {
			blobAttrs["max_file_size_mb"] = types.Int64Null()
		}
		if blobCfg.MaxBlobs != nil {
			blobAttrs["max_blobs"] = types.Int64Value(int64(*blobCfg.MaxBlobs))
		} else {
			blobAttrs["max_blobs"] = types.Int64Null()
		}
		if blobCfg.AllowedMimeTypes != nil {
			listVal, listDiags := types.ListValueFrom(ctx, types.StringType, blobCfg.AllowedMimeTypes)
			diags.Append(listDiags...)
			blobAttrs["allowed_mime_types"] = listVal
		} else {
			blobAttrs["allowed_mime_types"] = types.ListNull(types.StringType)
		}
		blobObj, objDiags := types.ObjectValue(blobConfigAttributeTypes(), blobAttrs)
		diags.Append(objDiags...)
		attrs["blob_config"] = blobObj
	} else {
		attrs["blob_config"] = types.ObjectNull(blobConfigAttributeTypes())
	}

	if apiConfig.DataRetention != nil {
		drAttrs := make(map[string]attr.Value)

		if apiConfig.DataRetention.TimedDataRetention != nil {
			drAttrs["type"] = types.StringValue("timed")
			drAttrs["hours"] = types.Int64Value(int64(apiConfig.DataRetention.TimedDataRetention.Hours))
		} else if apiConfig.DataRetention.InfiniteDataRetention != nil {
			drAttrs["type"] = types.StringValue("infinite")
			drAttrs["hours"] = types.Int64Null()
		} else {
			// Unknown data retention type — set null
			drAttrs["type"] = types.StringNull()
			drAttrs["hours"] = types.Int64Null()
		}

		drObj, drObjDiags := types.ObjectValue(dataRetentionAttributeTypes(), drAttrs)
		diags.Append(drObjDiags...)
		attrs["data_retention"] = drObj
	} else {
		attrs["data_retention"] = types.ObjectNull(dataRetentionAttributeTypes())
	}

	attrs["custom_parameters"] = customParametersAPIToTerraform(apiConfig.CustomParameters, diags)

	// The API always returns mcp_server_ids, using [] when no servers are
	// attached. Map that back to null so it matches a config that omitted the
	// attribute, instead of tripping Terraform's "unexpected new value" check.
	if len(apiConfig.McpServerIds) > 0 {
		listVal, listDiags := types.ListValueFrom(ctx, types.StringType, apiConfig.McpServerIds)
		diags.Append(listDiags...)
		attrs["mcp_server_ids"] = listVal
	} else {
		attrs["mcp_server_ids"] = types.ListNull(types.StringType)
	}

	objVal, objDiags := types.ObjectValue(capabilityConfigAttributeTypes(), attrs)
	diags.Append(objDiags...)
	return objVal
}

// --- Helper functions for CustomParameters conversion ---

// customParametersToAPI converts a types.Dynamic value (representing a map)
// to a map[string]interface{} suitable for the API.
func customParametersToAPI(customParams types.Dynamic, diags *diag.Diagnostics) map[string]interface{} {
	if customParams.IsNull() || customParams.IsUnknown() {
		return nil
	}

	underlyingVal := customParams.UnderlyingValue()
	var goMap map[string]interface{}

	switch val := underlyingVal.(type) {
	case types.String:
		if val.IsNull() || val.IsUnknown() {
			return nil
		}
		err := json.Unmarshal([]byte(val.ValueString()), &goMap)
		if err != nil {
			diags.AddError("CustomParameters JSON String Error", fmt.Sprintf("custom_parameters was provided as a string, but it's not valid JSON for a map: %s. Content: %s", err.Error(), val.ValueString()))
			return nil
		}
		return goMap
	case types.Object:
		if val.IsNull() || val.IsUnknown() {
			return nil
		}

		// Extract attributes from the Object and convert each to interface{}
		goMap = make(map[string]interface{})
		attrs := val.Attributes()
		for key, attrVal := range attrs {
			convertedVal, err := convertAttrValueToInterface(attrVal)
			if err != nil {
				diags.AddError("CustomParameters Object Conversion Error",
					fmt.Sprintf("Failed to convert attribute %q: %s", key, err.Error()))
				return nil
			}
			goMap[key] = convertedVal
		}
		return goMap
	case types.Map:
		if val.IsNull() || val.IsUnknown() {
			return nil
		}

		// Extract elements from the Map and convert each to interface{}
		goMap = make(map[string]interface{})
		elements := val.Elements()
		for key, elemVal := range elements {
			convertedVal, err := convertAttrValueToInterface(elemVal)
			if err != nil {
				diags.AddError("CustomParameters Map Conversion Error",
					fmt.Sprintf("Failed to convert element %q: %s", key, err.Error()))
				return nil
			}
			goMap[key] = convertedVal
		}
		return goMap
	default:
		diags.AddError("CustomParameters Type Error",
			fmt.Sprintf("custom_parameters has an unsupported underlying type: %T. "+
				"It should be an HCL map/object or a valid JSON string representing such a structure.", underlyingVal))
		return nil
	}
}

// customParametersAPIToTerraform converts a map[string]interface{} from the API
// to a types.Dynamic value containing a types.Object.
func customParametersAPIToTerraform(apiCustomParams map[string]interface{}, diags *diag.Diagnostics) types.Dynamic {
	if apiCustomParams == nil {
		return types.DynamicNull()
	}

	// Convert the map to a types.Object using our helper function
	objVal, convertDiags := convertInterfaceToAttrValue(apiCustomParams)
	diags.Append(*convertDiags...)
	if diags.HasError() {
		return types.DynamicNull()
	}

	// Wrap the Object in a Dynamic value
	dynVal := types.DynamicValue(objVal)
	return dynVal
}

// convertAttrValueToInterface converts a Terraform attr.Value to a Go interface{} value.
// This handles the common Terraform types (String, Bool, Int64, Float64, List, Map, Object).
func convertAttrValueToInterface(val attr.Value) (interface{}, error) {
	if val == nil {
		return nil, nil
	}

	switch v := val.(type) {
	case types.String:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		return v.ValueString(), nil
	case types.Bool:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		return v.ValueBool(), nil
	case types.Int64:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		return v.ValueInt64(), nil
	case types.Float64:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		return v.ValueFloat64(), nil
	case types.Number:
		// Terraform passes bare HCL number literals in a Dynamic attribute as
		// NumberType. Preserve integers as int64 so they do not serialize as
		// "3e+00", and fall back to float64 otherwise.
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		bf := v.ValueBigFloat()
		if bf == nil {
			return nil, nil
		}
		if i, acc := bf.Int64(); acc == big.Exact {
			return i, nil
		}
		f, _ := bf.Float64()
		return f, nil
	case types.Tuple:
		// Terraform passes bare HCL list literals in a Dynamic attribute as
		// TupleType, since the elements need not share a type.
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		elements := v.Elements()
		result := make([]interface{}, 0, len(elements))
		for _, elem := range elements {
			converted, err := convertAttrValueToInterface(elem)
			if err != nil {
				return nil, err
			}
			result = append(result, converted)
		}
		return result, nil
	case types.Set:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		elements := v.Elements()
		result := make([]interface{}, 0, len(elements))
		for _, elem := range elements {
			converted, err := convertAttrValueToInterface(elem)
			if err != nil {
				return nil, err
			}
			result = append(result, converted)
		}
		return result, nil
	case types.List:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		elements := v.Elements()
		result := make([]interface{}, 0, len(elements))
		for _, elem := range elements {
			converted, err := convertAttrValueToInterface(elem)
			if err != nil {
				return nil, err
			}
			result = append(result, converted)
		}
		return result, nil
	case types.Map:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		elements := v.Elements()
		result := make(map[string]interface{})
		for key, elem := range elements {
			converted, err := convertAttrValueToInterface(elem)
			if err != nil {
				return nil, err
			}
			result[key] = converted
		}
		return result, nil
	case types.Object:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		attrs := v.Attributes()
		result := make(map[string]interface{})
		for key, attrVal := range attrs {
			converted, err := convertAttrValueToInterface(attrVal)
			if err != nil {
				return nil, err
			}
			result[key] = converted
		}
		return result, nil
	default:
		return nil, fmt.Errorf("unsupported attribute type: %T", val)
	}
}

// convertInterfaceToAttrValue converts a Go interface{} value to a Terraform attr.Value.
// This is the inverse of convertAttrValueToInterface.
func convertInterfaceToAttrValue(val interface{}) (attr.Value, *diag.Diagnostics) {
	var diags diag.Diagnostics

	if val == nil {
		return types.StringNull(), &diags
	}

	switch v := val.(type) {
	case string:
		return types.StringValue(v), &diags
	case bool:
		return types.BoolValue(v), &diags
	case int:
		return types.Int64Value(int64(v)), &diags
	case int64:
		return types.Int64Value(v), &diags
	case float64:
		return types.Float64Value(v), &diags
	case []interface{}:
		elements := make([]attr.Value, 0, len(v))
		for _, elem := range v {
			converted, convertDiags := convertInterfaceToAttrValue(elem)
			diags.Append(*convertDiags...)
			if diags.HasError() {
				return nil, &diags
			}
			// Wrap each element in a DynamicValue to ensure consistent type
			elements = append(elements, types.DynamicValue(converted))
		}
		return types.ListValueMust(types.DynamicType, elements), &diags
	case map[string]interface{}:
		attrTypes := make(map[string]attr.Type)
		attrValues := make(map[string]attr.Value)

		for key, elemVal := range v {
			converted, convertDiags := convertInterfaceToAttrValue(elemVal)
			diags.Append(*convertDiags...)
			if diags.HasError() {
				return nil, &diags
			}
			attrTypes[key] = converted.Type(context.Background())
			attrValues[key] = converted
		}

		objVal, objDiags := types.ObjectValue(attrTypes, attrValues)
		diags.Append(objDiags...)
		return objVal, &diags
	default:
		diags.AddError("Unsupported Type Conversion",
			fmt.Sprintf("Cannot convert Go type %T to Terraform attr.Value", val))
		return nil, &diags
	}
}

// --- Plan modifier keeping nested computed config values stable ---

// capabilityConfigPlanModifiers returns the plan modifiers every capability
// resource should put on its `config` attribute.
func capabilityConfigPlanModifiers() []planmodifier.Object {
	return []planmodifier.Object{
		objectplanmodifier.UseStateForUnknown(),
		nestedConfigStateForUnknown{},
	}
}

// nestedConfigStateForUnknown carries the values already in state over to the
// attributes nested inside `config` that the framework marked unknown because
// the configuration leaves them out.
//
// Terraform >= 1.4 already does this when it builds the proposed new state, so
// there is nothing unknown left for this modifier to fill in. Terraform 1.0-1.3
// takes the configured object verbatim instead, which makes every
// optional+computed attribute inside `config` (content_tracing, data_retention,
// blob_config.*) unknown on each plan and shows up as a perpetual diff.
type nestedConfigStateForUnknown struct{}

func (m nestedConfigStateForUnknown) Description(ctx context.Context) string {
	return "Keeps computed attributes nested inside config at their current value when the configuration does not set them."
}

func (m nestedConfigStateForUnknown) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m nestedConfigStateForUnknown) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	// There is no prior value to preserve on create, and nothing to plan on destroy.
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	planValue, diags := preserveUnknownsFromState(ctx, resp.PlanValue, req.StateValue, req.ConfigValue)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.PlanValue = planValue
}

// preserveUnknownsFromState replaces every unknown attribute of plan with the
// corresponding attribute of state, recursing into nested objects. An attribute
// that is unknown in config is left unknown, because its configured value -- not
// state -- decides it.
func preserveUnknownsFromState(ctx context.Context, plan, state, config types.Object) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	if plan.IsNull() || plan.IsUnknown() || state.IsNull() || state.IsUnknown() {
		return plan, diags
	}

	stateAttrs := state.Attributes()
	configAttrs := map[string]attr.Value{}
	if !config.IsNull() && !config.IsUnknown() {
		configAttrs = config.Attributes()
	}

	planAttrs := make(map[string]attr.Value, len(plan.Attributes()))
	for name, planAttr := range plan.Attributes() {
		stateAttr, inState := stateAttrs[name]
		if !inState {
			planAttrs[name] = planAttr
			continue
		}

		if planAttr.IsUnknown() {
			if configAttr, ok := configAttrs[name]; ok && configAttr.IsUnknown() {
				planAttrs[name] = planAttr
				continue
			}
			planAttrs[name] = stateAttr
			continue
		}

		planObject, planIsObject := planAttr.(types.Object)
		stateObject, stateIsObject := stateAttr.(types.Object)
		if !planIsObject || !stateIsObject {
			planAttrs[name] = planAttr
			continue
		}

		configObject, _ := configAttrs[name].(types.Object)
		nested, nestedDiags := preserveUnknownsFromState(ctx, planObject, stateObject, configObject)
		diags.Append(nestedDiags...)
		planAttrs[name] = nested
	}

	if diags.HasError() {
		return plan, diags
	}

	planValue, objDiags := types.ObjectValue(plan.AttributeTypes(ctx), planAttrs)
	diags.Append(objDiags...)
	if diags.HasError() {
		return plan, diags
	}
	return planValue, diags
}
