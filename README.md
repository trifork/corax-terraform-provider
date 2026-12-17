# Terraform Provider Scaffolding (Terraform Plugin Framework)

_This template repository is built on the [Terraform Plugin Framework](https://github.com/hashicorp/terraform-plugin-framework). The template repository built on the [Terraform Plugin SDK](https://github.com/hashicorp/terraform-plugin-sdk) can be found at [terraform-provider-scaffolding](https://github.com/hashicorp/terraform-provider-scaffolding). See [Which SDK Should I Use?](https://developer.hashicorp.com/terraform/plugin/framework-benefits) in the Terraform documentation for additional information._

This repository is a *template* for a [Terraform](https://www.terraform.io) provider. It is intended as a starting point for creating Terraform providers, containing:

- A resource and a data source (`internal/provider/`),
- Examples (`examples/`) and generated documentation (`docs/`),
- Miscellaneous meta files.

These files contain boilerplate code that you will need to edit to create your own Terraform provider. Tutorials for creating Terraform providers can be found on the [HashiCorp Developer](https://developer.hashicorp.com/terraform/tutorials/providers-plugin-framework) platform. _Terraform Plugin Framework specific guides are titled accordingly._

Please see the [GitHub template repository documentation](https://help.github.com/en/github/creating-cloning-and-archiving-repositories/creating-a-repository-from-a-template) for how to create a new repository from this template on GitHub.

Once you've written your provider, you'll want to [publish it on the Terraform Registry](https://developer.hashicorp.com/terraform/registry/providers/publishing) so that others can use it.

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.0
- [Go](https://golang.org/doc/install) >= 1.23

## Building The Provider

1. Clone the repository
1. Enter the repository directory
1. Build the provider using the Go `install` command:

```shell
go install
```

## Adding Dependencies

This provider uses [Go modules](https://github.com/golang/go/wiki/Modules).
Please see the Go documentation for the most up to date information about using Go modules.

To add a new dependency `github.com/author/dependency` to your Terraform provider:

```shell
go get github.com/author/dependency
go mod tidy
```

Then commit the changes to `go.mod` and `go.sum`.

## Using the provider

The provider supports a Corax API key or, with corax-backend >= 2.429.0,
an OAuth service account using the client credentials flow.

For API key authentication:

```hcl
provider "corax" {
  api_endpoint = "https://api.corax.app"
  # Set CORAX_API_KEY in the environment.
}
```

For service account authentication with Microsoft Entra ID:

```hcl
provider "corax" {
  api_endpoint = "https://api.corax.app"
  token_url    = "https://login.microsoftonline.com/<tenant-id>/oauth2/v2.0/token"
  client_id    = "<service-account-client-id>"
  scopes       = "api://<backend-api-client-id>/.default"
  # Set CORAX_CLIENT_SECRET in the environment.
}
```

All settings support environment variables: `CORAX_API_ENDPOINT`, `CORAX_API_KEY`,
`CORAX_TOKEN_URL`, `CORAX_CLIENT_ID`, `CORAX_CLIENT_SECRET`, and `CORAX_SCOPES`.
Nonempty provider attributes override their corresponding environment variables.
Use one authentication method per provider configuration; unset `CORAX_API_KEY`
when switching to service account authentication. Service accounts require
`token_url`, `client_id`, and `client_secret`; `scopes` is an optional
space-separated string. Other OAuth identity providers can use their own token
endpoint and scopes. Credentials are sent using HTTP Basic authentication, with
automatic fallback to form parameters for identity providers that require it.
Use HTTPS endpoints in deployed environments.
Token and API redirects must keep the original scheme, hostname, and port;
cross-origin redirects, including HTTPS downgrades, are rejected.

Tokens are acquired on the first API call, cached in memory, and refreshed before
expiry. Client secrets are sensitive, and token endpoint response bodies are
omitted from errors to avoid exposing credentials.

The backend must accept the service's issuer and audience and be configured for
application permissions. For Entra, the backend API app registration must issue
the `idtyp: app` access-token claim, and the calling service principal needs the
configured application role (for example `Corax.Service`) with admin consent.
The scope uses the **backend API resource identifier**, which can differ from
the calling application's client ID. The service also needs an active Corax
account and Corax RBAC permissions for the managed resources. Application role
admission alone does not grant Corax permissions. Verify the service identity
with `GET /v1/auth/me` during setup.

## Developing the Provider

If you wish to work on the provider, you'll first need [Go](http://www.golang.org) installed on your machine (see [Requirements](#requirements) above).

To compile the provider, run `go install`. This will build the provider and put the provider binary in the `$GOPATH/bin` directory.

To generate or update documentation, run `make generate`.

In order to run the full suite of Acceptance tests, run `make testacc`.

*Note:* Acceptance tests create real resources, and often cost money to run.

```shell
make testacc
```

## Releasing the Provider

Add user-facing changes to the first `Unreleased` section of `CHANGELOG.md` in
each feature or fix PR. To publish, run the **Manual Release** GitHub Actions
workflow and select a major, minor, or patch bump.

The workflow calculates the next version, replaces the unreleased heading with
the version and UTC release date, and opens a fresh `Unreleased` section. It
commits the changelog and pushes that commit and its annotated release tag
together. If the branch advances or the tag already exists, neither ref is
pushed. A versioned heading such as `1.10.0 (Unreleased)` must agree with the
selected bump, and empty release notes are rejected before creating a tag.

The existing release workflow builds and publishes the tagged commit, using its
changelog section as the GitHub release notes. The workflow token needs write
access to the default branch and tags. If publishing fails after tagging,
rerun the failed release job to retry that same version; running the full
Manual Release workflow again requests another version.

## OpenAPI Generated Client

The API client in `internal/generated/` is auto-generated from the Corax OpenAPI specification.

### Regenerating the Client

1. Install dependencies: `bun install`
2. Regenerate: `bunx openapi-generator-cli generate`

The generator configuration is in `openapitools.json` and uses the OpenAPI spec from `https://api.corax.app/openapi.json`.

### Manual Fixes Required After Regeneration

The OpenAPI generator produces code with some naming conflicts that require manual fixes. These files are listed in `internal/generated/.openapi-generator-ignore` to prevent them from being overwritten on regeneration.

#### Enum Constant Naming Conflicts

The generator creates duplicate constant names across different enum types. The following files have been manually fixed to prefix constants with their type names:

| File | Change |
|------|--------|
| `model_field_type.go` | `TEXT` → `FIELD_TYPE_TEXT`, etc. |
| `model_evaluation_dataset_output_type.go` | `TEXT` → `EVALUATION_DATASET_OUTPUT_TYPE_TEXT`, etc. |
| `model_streaming_transport.go` | `STREAMABLEHTTP` → `STREAMING_TRANSPORT_STREAMABLEHTTP`, etc. |
| `model_mcp_connection_type.go` | `STREAMABLEHTTP` → `MCP_CONNECTION_TYPE_STREAMABLEHTTP`, etc. |

#### Files Referencing Fixed Enum Constants

These files reference the renamed enum constants and must also be preserved:

| File | Change |
|------|--------|
| `model_mcp_server_base.go` | Lines 41, 51: `STREAMABLEHTTP` → `MCP_CONNECTION_TYPE_STREAMABLEHTTP` |
| `model_mcp_server_response.go` | Lines 45, 58: `STREAMABLEHTTP` → `MCP_CONNECTION_TYPE_STREAMABLEHTTP` |

### After Regeneration Checklist

1. Check if any of the ignored files have API changes that need to be manually applied
2. Verify the build passes: `go build ./...`
3. Run tests: `go test ./...`
