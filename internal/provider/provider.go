// Copyright Trifork 2025, 2026

package provider

import (
	"context"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"terraform-provider-corax/internal/coraxclient" // TODO: Adjust this path if your module name is different
)

// Ensure CoraxProvider satisfies various provider interfaces.
var _ provider.Provider = &CoraxProvider{}
var _ provider.ProviderWithFunctions = &CoraxProvider{}
var _ provider.ProviderWithEphemeralResources = &CoraxProvider{}

// CoraxProvider defines the provider implementation.
type CoraxProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// CoraxProviderModel describes the provider data model.
type CoraxProviderModel struct {
	APIEndpoint  types.String `tfsdk:"api_endpoint"`
	APIKey       types.String `tfsdk:"api_key"`
	TokenURL     types.String `tfsdk:"token_url"`
	ClientID     types.String `tfsdk:"client_id"`
	ClientSecret types.String `tfsdk:"client_secret"`
	Scopes       types.String `tfsdk:"scopes"`
}

func (p *CoraxProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "corax" // Updated TypeName
	resp.Version = p.version
}

func (p *CoraxProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Terraform provider for Corax API.",
		Attributes: map[string]schema.Attribute{
			"api_endpoint": schema.StringAttribute{
				MarkdownDescription: "The endpoint for the Corax API. Can also be set via CORAX_API_ENDPOINT environment variable.",
				Optional:            true,
			},
			"api_key": schema.StringAttribute{
				MarkdownDescription: "The API Key for the Corax API. Can also be set via CORAX_API_KEY environment variable. Mutually exclusive with service account authentication.",
				Optional:            true,
				Sensitive:           true,
			},
			"token_url": schema.StringAttribute{
				MarkdownDescription: "OAuth token endpoint for service account authentication (Corax backend >= 2.429.0). Can also be set via CORAX_TOKEN_URL. Requires client_id and client_secret.",
				Optional:            true,
			},
			"client_id": schema.StringAttribute{
				MarkdownDescription: "OAuth service account client ID. Can also be set via CORAX_CLIENT_ID.",
				Optional:            true,
			},
			"client_secret": schema.StringAttribute{
				MarkdownDescription: "OAuth service account client secret. Can also be set via CORAX_CLIENT_SECRET.",
				Optional:            true, Sensitive: true,
			},
			"scopes": schema.StringAttribute{
				MarkdownDescription: "Space-separated OAuth scopes. Can also be set via CORAX_SCOPES. For Entra, use the backend API resource identifier followed by /.default.",
				Optional:            true,
			},
		},
	}
}

func (p *CoraxProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data CoraxProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Values that are unknown during planning must not fall back to environment credentials.
	for name, value := range map[string]*types.String{
		"api_endpoint": &data.APIEndpoint, "api_key": &data.APIKey,
		"token_url": &data.TokenURL, "client_id": &data.ClientID,
		"client_secret": &data.ClientSecret, "scopes": &data.Scopes,
	} {
		if value.IsUnknown() {
			resp.Diagnostics.AddError("Unknown Provider Configuration", "The provider attribute "+name+" must be known before configuring the Corax client.")
			continue
		}
		if value.IsNull() || value.ValueString() == "" {
			if env := os.Getenv("CORAX_" + strings.ToUpper(name)); env != "" {
				*value = types.StringValue(env)
			}
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	serviceAccount := data.TokenURL.ValueString() != "" || data.ClientID.ValueString() != "" || data.ClientSecret.ValueString() != "" || data.Scopes.ValueString() != ""

	// Validate required configuration
	if data.APIEndpoint.IsNull() || data.APIEndpoint.ValueString() == "" {
		resp.Diagnostics.AddError(
			"Missing API Endpoint Configuration",
			"The provider cannot be configured without an API endpoint. "+
				"Set the api_endpoint attribute in the provider configuration or use the CORAX_API_ENDPOINT environment variable.",
		)
	}

	if serviceAccount {
		if data.APIKey.ValueString() != "" {
			resp.Diagnostics.AddError("Conflicting Authentication Configuration", "Configure either api_key (CORAX_API_KEY) or service account credentials, not both. Unset the unused authentication environment variables.")
		}
		if strings.TrimSpace(data.TokenURL.ValueString()) == "" || strings.TrimSpace(data.ClientID.ValueString()) == "" || strings.TrimSpace(data.ClientSecret.ValueString()) == "" {
			resp.Diagnostics.AddError("Incomplete Service Account Configuration", "Service account authentication requires token_url, client_id, and client_secret, or CORAX_TOKEN_URL, CORAX_CLIENT_ID, and CORAX_CLIENT_SECRET. Scopes are optional.")
		}
	} else if strings.TrimSpace(data.APIKey.ValueString()) == "" {
		resp.Diagnostics.AddError("Missing Authentication Configuration", "Set api_key (CORAX_API_KEY), or configure a service account with token_url, client_id, and client_secret.")
	}

	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Info(ctx, "Configuring Corax API client")
	tflog.Debug(ctx, "Corax API Endpoint: "+data.APIEndpoint.ValueString())
	// Do not log API key for security reasons, even at debug level.

	var client *coraxclient.Client
	var err error
	if serviceAccount {
		client, err = coraxclient.NewServiceAccountClient(data.APIEndpoint.ValueString(), data.TokenURL.ValueString(), data.ClientID.ValueString(), data.ClientSecret.ValueString(), strings.Fields(data.Scopes.ValueString()))
	} else {
		client, err = coraxclient.NewClient(data.APIEndpoint.ValueString(), data.APIKey.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create Corax API client", err.Error())
		return
	}

	resp.DataSourceData = client
	resp.ResourceData = client
	tflog.Info(ctx, "Corax API client configured successfully")
}

func (p *CoraxProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewAPIKeyResource,
		NewProjectResource,
		NewChatCapabilityResource,             // Added Chat Capability
		NewCompletionCapabilityResource,       // Added Completion Capability
		NewSpeechToTextCapabilityResource,     // Added Speech-to-Text Capability
		NewExtractionCapabilityResource,       // Added Extraction Capability
		NewModelDeploymentResource,            // Added Model Deployment
		NewModelProviderResource,              // Added Model Provider
		NewCapabilityTypeDefaultModelResource, // Added Capability Type Default Model
		NewMCPServerResource,                  // Added MCP Server
		NewModelPoolResource,
		// NewCollectionResource, // Removed as per new scope
		// NewDocumentResource,   // Removed as per new scope
		// NewEmbeddingsModelResource, // Removed as per new scope
	}
}

func (p *CoraxProvider) EphemeralResources(ctx context.Context) []func() ephemeral.EphemeralResource { // Updated receiver to CoraxProvider
	return []func() ephemeral.EphemeralResource{}
}

func (p *CoraxProvider) DataSources(ctx context.Context) []func() datasource.DataSource { // Updated receiver to CoraxProvider
	return []func() datasource.DataSource{}
}

func (p *CoraxProvider) Functions(ctx context.Context) []func() function.Function { // Updated receiver to CoraxProvider
	return []func() function.Function{}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &CoraxProvider{ // Updated to CoraxProvider
			version: version,
		}
	}
}
