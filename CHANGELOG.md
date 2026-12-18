## Unreleased

## 1.11.0 (2026-12-18)

FEATURES:

- Add `is_public` to `corax_model_provider` to manage provider visibility. Defaults to private; set `is_public = true` to retain existing public providers when upgrading.

## 1.10.0 (2026-12-17)

FEATURES:

- Add OAuth client credentials authentication for service accounts supported by corax-backend >= 2.429.0, with environment configuration and automatic token refresh.
- Automatically finalize the changelog and publish matching GitHub release notes through the Manual Release workflow.
