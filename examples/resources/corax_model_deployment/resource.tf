# Copyright Trifork 2025, 2026

resource "corax_model_provider" "openai" {
  name          = "Shared OpenAI provider"
  provider_type = "openai"
  is_public     = true
  configuration = {
    api_key = var.openai_api_key
  }
}

variable "openai_api_key" {
  type      = string
  sensitive = true
}

resource "corax_model_deployment" "shared" {
  name            = "Shared chat model"
  provider_id     = corax_model_provider.openai.id
  supported_tasks = ["chat"]
  is_public       = true # Omit to inherit provider visibility on creation.
  configuration = {
    model_name = "gpt-4o"
  }
}
