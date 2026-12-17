## Unreleased

FEATURES:

- Accept `rerank` as a capability type, so `corax_capability_type_default_model` can set the default rerank deployment that switches on reranking of knowledge search in corax-backend.

## 1.10.0 (2026-12-17)

FEATURES:

- Add OAuth client credentials authentication for service accounts supported by corax-backend >= 2.429.0, with environment configuration and automatic token refresh.
- Automatically finalize the changelog and publish matching GitHub release notes through the Manual Release workflow.
