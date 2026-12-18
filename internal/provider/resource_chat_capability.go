// Copyright Trifork 2025, 2026

package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"terraform-provider-corax/internal/coraxclient"
	api "terraform-provider-corax/internal/generated"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &ChatCapabilityResource{}
var _ resource.ResourceWithImportState = &ChatCapabilityResource{}

func NewChatCapabilityResource() resource.Resource {
	return &ChatCapabilityResource{}
}

// ChatCapabilityResource defines the resource implementation.
type ChatCapabilityResource struct {
	client *coraxclient.Client
}

// ChatCapabilityResourceModel describes the resource data model.
type ChatCapabilityResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	SemanticID   types.String `tfsdk:"semantic_id"` // Optional
	IsPublic     types.Bool   `tfsdk:"is_public"`
	ModelID      types.String `tfsdk:"model_id"`      // Nullable
	ModelPoolID  types.String `tfsdk:"model_pool_id"` // Nullable
	Config       types.Object `tfsdk:"config"`        // Nullable
	ProjectID    types.String `tfsdk:"project_id"`    // Nullable
	SystemPrompt types.String `tfsdk:"system_prompt"`
	// CollectionIDs types.List   `tfsdk:"collection_ids"` // Omitted for now as per decision to skip collection-related features
	Owner     types.String `tfsdk:"owner"`      // Computed
	Type      types.String `tfsdk:"type"`       // Computed, should always be "chat"
	CreatedAt types.String `tfsdk:"created_at"` // Computed
	UpdatedAt types.String `tfsdk:"updated_at"` // Computed
	CreatedBy types.String `tfsdk:"created_by"` // Computed
	UpdatedBy types.String `tfsdk:"updated_by"` // Computed
}

func (r *ChatCapabilityResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_chat_capability"
}

func (r *ChatCapabilityResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Corax Chat Capability. Chat capabilities define configurations for conversational AI models.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The unique identifier for the chat capability (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "A user-defined name for the chat capability.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"semantic_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "A semantic identifier for the chat capability that can be used for referencing.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"is_public": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Indicates whether the capability is publicly accessible. Defaults to false.",
			},
			"model_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The UUID of the model deployment to use for this capability. If not provided, a default model for 'chat' type may be used by the API. Mutually exclusive with model_pool_id.",
				// TODO: Add validator for UUID format
			},
			"model_pool_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The UUID of the model pool to use for this capability. Mutually exclusive with model_id.",
				Validators:          []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("model_id"))},
			},
			"project_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The UUID of the project this capability belongs to. If not provided, it might be associated with a default or no project.",
				// TODO: Add validator for UUID format
			},
			"system_prompt": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The system prompt that guides the behavior of the chat model.",
			},
			// "collection_ids": schema.ListAttribute{ // Omitted for now
			// 	ElementType:         types.StringType,
			// 	Optional:            true,
			// 	MarkdownDescription: "A list of collection UUIDs to be used for retrieval augmentation (RAG) by this chat capability.",
			// },
			"config": schema.SingleNestedAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Configuration settings for the capability's behavior.",
				Attributes:          capabilityConfigSchemaAttributes(), // Use shared schema attributes
				Validators:          []validator.Object{contentTracingRetentionValidator{}},
				PlanModifiers:       []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
			"owner": schema.StringAttribute{Computed: true, MarkdownDescription: "Owner of the capability.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"type":  schema.StringAttribute{Computed: true, MarkdownDescription: "Type of the capability (should be 'chat').", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The date and time the capability was created (RFC3339 format).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The date and time the capability was last updated (RFC3339 format).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The identifier of who created the capability.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_by": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The identifier of who last updated the capability.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *ChatCapabilityResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*coraxclient.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", fmt.Sprintf("Expected *coraxclient.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData))
		return
	}
	r.client = client
}

// Helper functions for mapping (capabilityConfigModelToAPI, capabilityConfigAPItoModel are now in common_capability_config.go)

// mapChatCapabilityRepresentationToModel maps an api.CapabilityRepresentation (from Get/Update) to the TF model.
func mapChatCapabilityRepresentationToModel(apiCap *api.CapabilityRepresentation, model *ChatCapabilityResourceModel, diags *diag.Diagnostics, ctx context.Context) {
	model.ID = types.StringValue(apiCap.Id)
	model.SemanticID = types.StringValue(apiCap.SemanticId)
	model.Name = types.StringValue(apiCap.Name)
	model.IsPublic = types.BoolValue(apiCap.GetIsPublic())
	model.Type = types.StringValue(apiCap.Type)

	if modelId, ok := apiCap.GetModelIdOk(); ok && modelId != nil {
		model.ModelID = types.StringValue(*modelId)
	} else {
		model.ModelID = types.StringNull()
	}
	if modelPoolId, ok := apiCap.GetModelPoolIdOk(); ok && modelPoolId != nil {
		model.ModelPoolID = types.StringValue(*modelPoolId)
	} else {
		model.ModelPoolID = types.StringNull()
	}
	if projectId, ok := apiCap.GetProjectIdOk(); ok && projectId != nil {
		model.ProjectID = types.StringValue(*projectId)
	} else {
		model.ProjectID = types.StringNull()
	}

	// SystemPrompt is in apiCap.Configuration map for CapabilityRepresentation
	if sysPrompt, ok := apiCap.Configuration["system_prompt"].(string); ok {
		model.SystemPrompt = types.StringValue(sysPrompt)
	} else {
		model.SystemPrompt = types.StringUnknown()
		tflog.Warn(ctx, fmt.Sprintf("System prompt not found in API response configuration for capability %s", apiCap.Id))
	}

	// Extract config from NullableCapabilityConfig
	var cfgPtr *api.CapabilityConfig
	if configVal, ok := apiCap.GetConfigOk(); ok {
		cfgPtr = configVal
	}
	model.Config = capabilityConfigAPItoModel(ctx, cfgPtr, diags)

	model.Owner = types.StringValue(apiCap.Owner)
	model.CreatedAt = types.StringValue(apiCap.CreatedAt.Format(time.RFC3339))
	model.UpdatedAt = types.StringValue(apiCap.UpdatedAt.Format(time.RFC3339))
	model.CreatedBy = types.StringValue(apiCap.CreatedBy)
	model.UpdatedBy = types.StringValue(apiCap.UpdatedBy)
}

// mapChatCapabilityCreateResponseToModel maps an api.ChatCapability (from Create) to the TF model.
func mapChatCapabilityCreateResponseToModel(apiCap *api.ChatCapability, model *ChatCapabilityResourceModel, diags *diag.Diagnostics, ctx context.Context) {
	model.ID = types.StringValue(apiCap.Id)
	model.Name = types.StringValue(apiCap.Name)
	model.IsPublic = types.BoolValue(apiCap.GetIsPublic())

	if apiCap.Type != nil {
		model.Type = types.StringValue(*apiCap.Type)
	} else {
		model.Type = types.StringValue("chat")
	}

	if modelId, ok := apiCap.GetModelIdOk(); ok && modelId != nil {
		model.ModelID = types.StringValue(*modelId)
	} else {
		model.ModelID = types.StringNull()
	}
	if modelPoolId, ok := apiCap.GetModelPoolIdOk(); ok && modelPoolId != nil {
		model.ModelPoolID = types.StringValue(*modelPoolId)
	} else {
		model.ModelPoolID = types.StringNull()
	}
	if projectId, ok := apiCap.GetProjectIdOk(); ok && projectId != nil {
		model.ProjectID = types.StringValue(*projectId)
	} else {
		model.ProjectID = types.StringNull()
	}
	if semanticId, ok := apiCap.GetSemanticIdOk(); ok && semanticId != nil {
		model.SemanticID = types.StringValue(*semanticId)
	} else {
		model.SemanticID = types.StringValue("")
	}

	model.SystemPrompt = types.StringValue(apiCap.SystemPrompt)

	// Extract config from NullableCapabilityConfig
	var cfgPtr *api.CapabilityConfig
	if configVal, ok := apiCap.GetConfigOk(); ok {
		cfgPtr = configVal
	}
	model.Config = capabilityConfigAPItoModel(ctx, cfgPtr, diags)

	model.Owner = types.StringValue(apiCap.Owner)
	model.CreatedAt = types.StringValue(apiCap.CreatedAt.Format(time.RFC3339))
	model.UpdatedAt = types.StringValue(apiCap.UpdatedAt.Format(time.RFC3339))
	model.CreatedBy = types.StringValue(apiCap.CreatedBy)
	model.UpdatedBy = types.StringValue(apiCap.UpdatedBy)
}

func (r *ChatCapabilityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ChatCapabilityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Creating Chat Capability: %s", plan.Name.ValueString()))

	apiPayload := api.NewChatCapabilityCreate(plan.Name.ValueString(), "chat", plan.SystemPrompt.ValueString())

	if !plan.IsPublic.IsNull() && !plan.IsPublic.IsUnknown() {
		apiPayload.SetIsPublic(plan.IsPublic.ValueBool())
	}
	if !plan.SemanticID.IsNull() && !plan.SemanticID.IsUnknown() {
		apiPayload.SetSemanticId(plan.SemanticID.ValueString())
	}
	if !plan.ModelID.IsNull() && !plan.ModelID.IsUnknown() {
		apiPayload.SetModelId(plan.ModelID.ValueString())
	}
	if !plan.ModelPoolID.IsNull() && !plan.ModelPoolID.IsUnknown() {
		apiPayload.SetModelPoolId(plan.ModelPoolID.ValueString())
	}
	if !plan.ProjectID.IsNull() && !plan.ProjectID.IsUnknown() {
		apiPayload.SetProjectId(plan.ProjectID.ValueString())
	}

	apiConfig := capabilityConfigModelToAPI(ctx, plan.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if apiConfig != nil {
		apiPayload.SetConfig(*apiConfig)
	}

	createdAPICap, err := r.client.CreateChatCapability(ctx, *apiPayload)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create chat capability, got error: %s", err))
		return
	}

	mapChatCapabilityCreateResponseToModel(createdAPICap, &plan, &resp.Diagnostics, ctx)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Info(ctx, fmt.Sprintf("Chat Capability %s created successfully with ID %s", plan.Name.ValueString(), plan.ID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ChatCapabilityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ChatCapabilityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	capabilityID := state.ID.ValueString()
	tflog.Debug(ctx, fmt.Sprintf("Reading Chat Capability with ID: %s", capabilityID))

	apiCap, err := r.client.GetCapability(ctx, capabilityID)
	if err != nil {
		if errors.Is(err, coraxclient.ErrNotFound) {
			tflog.Warn(ctx, fmt.Sprintf("Chat Capability %s not found, removing from state", capabilityID))
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read chat capability %s: %s", capabilityID, err))
		return
	}

	if apiCap.Type != "chat" {
		resp.Diagnostics.AddError("Resource Type Mismatch", fmt.Sprintf("Expected capability type 'chat' but found '%s' for ID %s. Removing from state.", apiCap.Type, capabilityID))
		resp.State.RemoveResource(ctx)
		return
	}

	//currentConfig := state.Config // Preserve potentially more detailed config from state if API is lossy

	mapChatCapabilityRepresentationToModel(apiCap, &state, &resp.Diagnostics, ctx)
	if resp.Diagnostics.HasError() {
		return
	}

	// If API returns a less detailed config, try to merge or prefer state if certain fields are not returned by GET
	// For now, mapAPICapabilityToChatModel will overwrite. If specific config fields are write-only,
	// they would need to be handled by preserving from `currentConfig`.
	// Example: if apiCap.Config is nil but currentConfig was not, we might want to keep currentConfig.
	// This depends on API behavior for GET /capabilities/{id} regarding the 'config' field.
	// The current mapping helper `capabilityConfigAPItoModel` handles nil apiConfig.

	tflog.Debug(ctx, fmt.Sprintf("Successfully read Chat Capability %s", capabilityID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ChatCapabilityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ChatCapabilityResourceModel
	// var state ChatCapabilityResourceModel // Not strictly needed if we send full payload from plan
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	// resp.Diagnostics.Append(req.State.Get(ctx, &state)...) // State needed for ID
	var state ChatCapabilityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	capabilityID := state.ID.ValueString() // Get ID from state
	tflog.Debug(ctx, fmt.Sprintf("Updating Chat Capability with ID: %s using full plan payload", capabilityID))

	// --- Construct update payload from plan ---
	updatePayload := api.NewChatCapabilityUpdate(plan.Name.ValueString(), "chat")

	// IsPublic
	if !plan.IsPublic.IsNull() && !plan.IsPublic.IsUnknown() {
		updatePayload.SetIsPublic(plan.IsPublic.ValueBool())
	} else {
		updatePayload.SetIsPublic(false) // default
	}

	// SemanticID
	if !plan.SemanticID.IsNull() && !plan.SemanticID.IsUnknown() {
		updatePayload.SetSemanticId(plan.SemanticID.ValueString())
	}

	// Always send both routing fields, null included: removing one from the
	// config (or switching to the other) must clear it on the server.
	updatePayload.ModelId.Set(plan.ModelID.ValueStringPointer())
	updatePayload.ModelPoolId.Set(plan.ModelPoolID.ValueStringPointer())

	// ProjectID
	if !plan.ProjectID.IsNull() && !plan.ProjectID.IsUnknown() {
		updatePayload.SetProjectId(plan.ProjectID.ValueString())
	}

	// SystemPrompt
	updatePayload.SetSystemPrompt(plan.SystemPrompt.ValueString())

	// Config
	apiConfig := capabilityConfigModelToAPI(ctx, plan.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if apiConfig != nil {
		updatePayload.SetConfig(*apiConfig)
	}
	// --- End of payload construction ---

	updatedAPICap, err := r.client.UpdateChatCapability(ctx, capabilityID, *updatePayload)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update chat capability %s: %s", capabilityID, err))
		return
	}

	// Map response back to plan model to refresh computed values
	mapChatCapabilityRepresentationToModel(updatedAPICap, &plan, &resp.Diagnostics, ctx)
	if resp.Diagnostics.HasError() {
		return
	}

	// Preserve immutable computed fields from state to avoid "inconsistent result" errors
	// caused by timestamp precision differences or server-side timing.
	// The next Read operation will refresh these from the API.
	plan.CreatedAt = state.CreatedAt
	plan.CreatedBy = state.CreatedBy
	plan.UpdatedAt = state.UpdatedAt
	plan.UpdatedBy = state.UpdatedBy

	tflog.Info(ctx, fmt.Sprintf("Chat Capability %s updated successfully", capabilityID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ChatCapabilityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ChatCapabilityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	capabilityID := state.ID.ValueString()
	tflog.Debug(ctx, fmt.Sprintf("Deleting Chat Capability with ID: %s", capabilityID))

	err := r.client.DeleteCapability(ctx, capabilityID)
	if err != nil {
		if errors.Is(err, coraxclient.ErrNotFound) {
			tflog.Warn(ctx, fmt.Sprintf("Chat Capability %s not found, already deleted", capabilityID))
			resp.State.RemoveResource(ctx) // Remove from state if not found
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete chat capability %s: %s", capabilityID, err))
		return
	}

	tflog.Info(ctx, fmt.Sprintf("Chat Capability %s deleted successfully", capabilityID))
}

func (r *ChatCapabilityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	// After ID is set, Read will be called. Read needs to verify the type is "chat".
}
