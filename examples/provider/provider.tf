# Copyright Trifork 2025, 2026

# API key authentication. CORAX_API_ENDPOINT and CORAX_API_KEY can also be used.
provider "corax" {
  api_endpoint = "https://api.corax.app"
  api_key      = var.corax_api_key
}

# Alternatively, use a service account with Corax backend >= 2.429.0.
# Set CORAX_CLIENT_SECRET in the environment. Unset CORAX_API_KEY when using
# service account authentication. This example uses Microsoft Entra ID.
# provider "corax" {
#   api_endpoint = "https://api.corax.app"
#   token_url    = "https://login.microsoftonline.com/<tenant-id>/oauth2/v2.0/token"
#   client_id    = "<service-account-client-id>"
#   scopes       = "api://<backend-api-client-id>/.default"
# }

variable "corax_api_key" {
  type      = string
  sensitive = true
  default   = null
}
