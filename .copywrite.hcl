schema_version = 1

project {
  copyright_holder = "Trifork"
  copyright_year = 2025
  header_ignore = [
    ".corax/**",
    # Preserve upstream copyright notices in scaffolded files.
    ".golangci.yml",
    ".goreleaser.yml",
    "META.d/_summary.yaml",
    "docker_compose/docker-compose.yml",
    "examples/provider-install-verification/main.tf",
    "examples/resources/scaffolding_example/resource.tf",
    "main.go",
    "tools/tools.go",
  ]
}
