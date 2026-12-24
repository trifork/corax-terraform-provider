// Copyright Trifork 2025, 2026

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"terraform-provider-corax/internal/coraxclient"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &ModelDeploymentResource{}
var _ resource.ResourceWithImportState = &ModelDeploymentResource{}
var _ resource.ResourceWithValidateConfig = &ModelDeploymentResource{}
var _ resource.ResourceWithUpgradeState = &ModelDeploymentResource{}

func NewModelDeploymentResource() resource.Resource {
	return &ModelDeploymentResource{}
}

// ModelDeploymentResource defines the resource implementation.
type ModelDeploymentResource struct {
	client *coraxclient.Client
}

// ModelDeploymentResourceModel describes the resource data model.
type ModelDeploymentResourceModel struct {
	ID             types.String  `tfsdk:"id"`
	Name           types.String  `tfsdk:"name"`
	Description    types.String  `tfsdk:"description"`     // Nullable
	SupportedTasks types.List    `tfsdk:"supported_tasks"` // List of strings
	Configuration  types.Dynamic `tfsdk:"configuration"`   // Object of any JSON-compatible values
	IsActive       types.Bool    `tfsdk:"is_active"`
	IsPublic       types.Bool    `tfsdk:"is_public"`
	ProviderID     types.String  `tfsdk:"provider_id"`
}

func (r *ModelDeploymentResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_model_deployment"
}

func (r *ModelDeploymentResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1: `configuration` changed from map(string) to dynamic.
		Version:             1,
		MarkdownDescription: "Manages a Corax Model Deployment. Model Deployments link a specific model configuration from a Model Provider to be usable for certain tasks.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The unique identifier for the model deployment (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "A user-defined name for the model deployment.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "An optional description for the model deployment.",
			},
			"supported_tasks": schema.ListAttribute{
				ElementType:         types.StringType,
				Required:            true,
				MarkdownDescription: "A list of tasks this model deployment supports (e.g., 'chat', 'completion', 'embedding').",
				// TODO: Add validator for allowed enum values if strictly defined by API, or leave as free strings.
				// OpenAPI spec: items: {$ref: "#/components/schemas/CapabilityType"}
				// CapabilityType enum: ["chat", "completion", "embedding"]
			},
			"configuration": schema.DynamicAttribute{
				Required: true,
				MarkdownDescription: "Configuration specific to the model deployment, e.g. `model_name` and `api_version`. " +
					"Values can be strings, numbers, booleans, lists or objects, e.g. `languages = [\"da-DK\", \"en-US\"]` for Azure Speech. " +
					"Changes are applied in place.",
			},
			"is_active": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Indicates whether the model deployment is active and usable. Defaults to true.",
			},
			"is_public": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether the model deployment is visible to all users. When omitted, inherits the provider's visibility on creation and keeps the stored visibility on updates. A private provider cannot have public deployments.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"provider_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The UUID of the Model Provider this deployment belongs to.",
				// TODO: Add validator for UUID format
			},
		},
	}
}

func (r *ModelDeploymentResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Helper to map TF model to API Create struct.
func modelDeploymentResourceModelToAPICreate(ctx context.Context, plan ModelDeploymentResourceModel, diags *diag.Diagnostics) (*coraxclient.ModelDeploymentCreate, error) {
	apiCreate := &coraxclient.ModelDeploymentCreate{
		Name:       plan.Name.ValueString(),
		ProviderID: plan.ProviderID.ValueString(),
	}

	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		desc := plan.Description.ValueString()
		apiCreate.Description = &desc
	}

	if !plan.IsActive.IsNull() && !plan.IsActive.IsUnknown() {
		isActive := plan.IsActive.ValueBool()
		apiCreate.IsActive = &isActive
	}
	if !plan.IsPublic.IsNull() && !plan.IsPublic.IsUnknown() {
		isPublic := plan.IsPublic.ValueBool()
		apiCreate.IsPublic = &isPublic
	}

	respDiags := plan.SupportedTasks.ElementsAs(ctx, &apiCreate.SupportedTasks, false)
	diags.Append(respDiags...)
	if diags.HasError() {
		return nil, fmt.Errorf("failed to convert supported_tasks")
	}

	configuration, err := configurationToAPI(plan.Configuration)
	if err != nil {
		diags.AddAttributeError(path.Root("configuration"), "Invalid Configuration", err.Error())
		return nil, err
	}
	apiCreate.Configuration = configuration

	return apiCreate, nil
}

// Helper to map TF model to API Update struct.
// The API requires all fields for PUT (full replacement), so we always send the complete state.
func modelDeploymentResourceModelToAPIUpdate(ctx context.Context, plan ModelDeploymentResourceModel, state ModelDeploymentResourceModel, diags *diag.Diagnostics) (*coraxclient.ModelDeploymentUpdate, bool, error) {
	// Check if ProviderID is being changed (not allowed)
	if !plan.ProviderID.Equal(state.ProviderID) {
		diags.AddWarning("ProviderID Change", "ProviderID cannot be updated for a model deployment. This change will be ignored.")
	}

	// Check if any update is needed by comparing plan to state
	updateNeeded := !plan.Name.Equal(state.Name) ||
		!plan.Description.Equal(state.Description) ||
		!plan.IsActive.Equal(state.IsActive) ||
		!plan.IsPublic.Equal(state.IsPublic) ||
		!plan.SupportedTasks.Equal(state.SupportedTasks) ||
		!plan.Configuration.Equal(state.Configuration)

	if !updateNeeded {
		return nil, false, nil
	}

	// Build the full update payload from plan (API requires all fields)
	apiUpdate := &coraxclient.ModelDeploymentUpdate{
		Name:       plan.Name.ValueString(),
		ProviderID: state.ProviderID.ValueString(), // Use state, as ProviderID is not updatable
	}

	// Handle optional description
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		desc := plan.Description.ValueString()
		apiUpdate.Description = &desc
	}

	// Handle optional is_active
	if !plan.IsActive.IsNull() && !plan.IsActive.IsUnknown() {
		isActive := plan.IsActive.ValueBool()
		apiUpdate.IsActive = &isActive
	}
	if !plan.IsPublic.IsNull() && !plan.IsPublic.IsUnknown() {
		isPublic := plan.IsPublic.ValueBool()
		apiUpdate.IsPublic = &isPublic
	}

	// Convert supported_tasks from TF list to string slice
	respDiags := plan.SupportedTasks.ElementsAs(ctx, &apiUpdate.SupportedTasks, false)
	diags.Append(respDiags...)
	if diags.HasError() {
		return nil, false, fmt.Errorf("failed to convert supported_tasks for update")
	}

	configuration, err := configurationToAPI(plan.Configuration)
	if err != nil {
		diags.AddAttributeError(path.Root("configuration"), "Invalid Configuration", err.Error())
		return nil, false, err
	}
	apiUpdate.Configuration = configuration

	return apiUpdate, true, nil
}

// Helper to map API response to TF model.
func mapAPIModelDeploymentToResourceModel(ctx context.Context, apiDeployment *coraxclient.ModelDeployment, model *ModelDeploymentResourceModel, diags *diag.Diagnostics) {
	model.ID = types.StringValue(apiDeployment.ID)
	model.Name = types.StringValue(apiDeployment.Name)
	model.ProviderID = types.StringValue(apiDeployment.ProviderID)
	model.IsPublic = types.BoolValue(apiDeployment.IsPublic)

	if apiDeployment.Description != nil {
		model.Description = types.StringValue(*apiDeployment.Description)
	} else {
		model.Description = types.StringNull()
	}
	if apiDeployment.IsActive != nil {
		model.IsActive = types.BoolValue(*apiDeployment.IsActive)
	} else {
		model.IsActive = types.BoolValue(true) // Default
	}

	supportedTasks, listDiags := types.ListValueFrom(ctx, types.StringType, apiDeployment.SupportedTasks)
	diags.Append(listDiags...)
	model.SupportedTasks = supportedTasks

	// Keep the configured value when it means the same as the API's, so tuple-vs-list and
	// similar type differences don't cause diffs or inconsistent results.
	if !model.Configuration.IsNull() && !model.Configuration.IsUnknown() &&
		sameConfiguration(model.Configuration, apiDeployment.Configuration) {
		return
	}
	configuration, err := configurationFromAPI(apiDeployment.Configuration)
	if err != nil {
		diags.AddError("Configuration Error", fmt.Sprintf("Unable to read configuration: %s", err))
		return
	}
	model.Configuration = configuration
}

// ValidateConfig reports invalid configuration during plan. Values not known until apply are skipped.
func (r *ModelDeploymentResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var configuration types.Dynamic
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("configuration"), &configuration)...)
	if resp.Diagnostics.HasError() || configuration.IsNull() {
		return
	}
	if _, err := configurationToAPI(configuration); err != nil && !errors.Is(err, errConfigurationUnknown) {
		resp.Diagnostics.AddAttributeError(path.Root("configuration"), "Invalid Configuration", err.Error())
	}
}

// modelDeploymentResourceModelV0 is the state shape before `configuration` became dynamic.
type modelDeploymentResourceModelV0 struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	SupportedTasks types.List   `tfsdk:"supported_tasks"`
	Configuration  types.Map    `tfsdk:"configuration"`
	IsActive       types.Bool   `tfsdk:"is_active"`
	ProviderID     types.String `tfsdk:"provider_id"`
}

func (r *ModelDeploymentResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {
			PriorSchema: &schema.Schema{
				Attributes: map[string]schema.Attribute{
					"id":              schema.StringAttribute{Computed: true},
					"name":            schema.StringAttribute{Required: true},
					"description":     schema.StringAttribute{Optional: true},
					"supported_tasks": schema.ListAttribute{ElementType: types.StringType, Required: true},
					"configuration":   schema.MapAttribute{ElementType: types.StringType, Required: true},
					"is_active":       schema.BoolAttribute{Optional: true, Computed: true},
					"provider_id":     schema.StringAttribute{Required: true},
				},
			},
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				var prior modelDeploymentResourceModelV0
				resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
				if resp.Diagnostics.HasError() {
					return
				}
				configuration, diags := upgradeConfigurationFromV0(ctx, prior.Configuration)
				resp.Diagnostics.Append(diags...)
				if resp.Diagnostics.HasError() {
					return
				}
				resp.Diagnostics.Append(resp.State.Set(ctx, ModelDeploymentResourceModel{
					ID:             prior.ID,
					Name:           prior.Name,
					Description:    prior.Description,
					SupportedTasks: prior.SupportedTasks,
					Configuration:  configuration,
					IsActive:       prior.IsActive,
					ProviderID:     prior.ProviderID,
				})...)
			},
		},
	}
}

func (r *ModelDeploymentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ModelDeploymentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiCreatePayload, err := modelDeploymentResourceModelToAPICreate(ctx, plan, &resp.Diagnostics)
	if err != nil {
		// Diagnostics already appended by helper
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Creating Model Deployment: %s", apiCreatePayload.Name))
	createdDeployment, err := r.client.CreateModelDeployment(ctx, *apiCreatePayload)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create model deployment, got error: %s", err))
		return
	}

	plannedConfiguration := plan.Configuration
	mapAPIModelDeploymentToResourceModel(ctx, createdDeployment, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Terraform requires the applied value to match the plan; differences are picked up on the next refresh.
	plan.Configuration = plannedConfiguration

	tflog.Info(ctx, fmt.Sprintf("Model Deployment %s created successfully with ID %s", plan.Name.ValueString(), plan.ID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ModelDeploymentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ModelDeploymentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	deploymentID := state.ID.ValueString()
	tflog.Debug(ctx, fmt.Sprintf("Reading Model Deployment with ID: %s", deploymentID))

	apiDeployment, err := r.client.GetModelDeployment(ctx, deploymentID)
	if err != nil {
		if errors.Is(err, coraxclient.ErrNotFound) {
			tflog.Warn(ctx, fmt.Sprintf("Model Deployment %s not found, removing from state", deploymentID))
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read model deployment %s: %s", deploymentID, err))
		return
	}

	mapAPIModelDeploymentToResourceModel(ctx, apiDeployment, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, fmt.Sprintf("Successfully read Model Deployment %s", deploymentID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ModelDeploymentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ModelDeploymentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	deploymentID := state.ID.ValueString()
	tflog.Debug(ctx, fmt.Sprintf("Updating Model Deployment with ID: %s", deploymentID))

	apiUpdatePayload, updateNeeded, err := modelDeploymentResourceModelToAPIUpdate(ctx, plan, state, &resp.Diagnostics)
	if err != nil {
		// Diagnostics already appended
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if !updateNeeded {
		tflog.Debug(ctx, "No attribute changes detected for Model Deployment update.")
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...) // Ensure state matches plan if no API call
		return
	}

	updatedDeployment, err := r.client.UpdateModelDeployment(ctx, deploymentID, *apiUpdatePayload)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update model deployment %s: %s", deploymentID, err))
		return
	}

	plannedConfiguration := plan.Configuration
	mapAPIModelDeploymentToResourceModel(ctx, updatedDeployment, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Terraform requires the applied value to match the plan; differences are picked up on the next refresh.
	plan.Configuration = plannedConfiguration

	tflog.Info(ctx, fmt.Sprintf("Model Deployment %s updated successfully", deploymentID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ModelDeploymentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ModelDeploymentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	deploymentID := state.ID.ValueString()
	tflog.Debug(ctx, fmt.Sprintf("Deleting Model Deployment with ID: %s", deploymentID))

	err := r.client.DeleteModelDeployment(ctx, deploymentID)
	if err != nil {
		if errors.Is(err, coraxclient.ErrNotFound) {
			tflog.Warn(ctx, fmt.Sprintf("Model Deployment %s not found, already deleted", deploymentID))
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete model deployment %s: %s", deploymentID, err))
		return
	}

	tflog.Info(ctx, fmt.Sprintf("Model Deployment %s deleted successfully", deploymentID))
}

func (r *ModelDeploymentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
