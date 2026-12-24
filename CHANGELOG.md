## Unreleased

BREAKING CHANGES:

- `corax_model_provider` now defaults `is_public` to `true`, so existing public providers stay public when the attribute is omitted. Set `is_public = false` on providers that must stay private.

FEATURES:

- Accept `rerank` as a capability type, so `corax_capability_type_default_model` can set the default rerank deployment that switches on reranking of knowledge search in corax-backend.

BUG FIXES:

- Update the Go setup and lint actions to remove deprecated Node.js dependency warnings, and include both actions in grouped Dependabot updates.

## 1.12.0 (2026-12-18)

DEPENDENCIES:

- Update the Terraform plugin framework, testing, validators, logging, OAuth2, documentation, copyright tooling, and setup-terraform action together. Group future scheduled dependency updates into one Dependabot PR across the Go modules and GitHub Actions.

FEATURES:

- Add `is_public` to `corax_model_deployment` to manage deployment visibility independently of its provider. When omitted, new deployments inherit their provider's visibility and existing deployments keep their stored visibility.

## 1.11.0 (2026-12-18)

FEATURES:

- Add `is_public` to `corax_model_provider` to manage provider visibility. Defaults to private; set `is_public = true` to retain existing public providers when upgrading.

## 1.10.0 (2026-12-17)

FEATURES:

- Add OAuth client credentials authentication for service accounts supported by corax-backend >= 2.429.0, with environment configuration and automatic token refresh.
- Automatically finalize the changelog and publish matching GitHub release notes through the Manual Release workflow.
