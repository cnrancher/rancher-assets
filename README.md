# rancher-assets

Builds the `rancher/rancher-assets` container image, which bundles Helm charts repo's used by `ClusterRepos` for air-gapped Rancher deployments.

## What It Does

This repository packages charts from three upstream sources into versioned container images:
- **rancher/charts** - Core Rancher charts
- **rancher/partner-charts** - Partner and ecosystem charts  
- **rancher/rke2-charts** - RKE2 system charts

On `main-ent`, both 2.16 builds also bundle [cnrancher/pandaria-catalog](https://github.com/cnrancher/pandaria-catalog). The image scanner exports `pandaria-catalog-images.txt` as a supplement to Pandaria's air-gap image list.

Each image is a complete, immutable snapshot of chart repositories at specific upstream commits.

## Why

Previously built inside `rancher/rancher`, which created a circular dependency. This standalone repository:
- Treats all chart repos as external dependencies
- Enables independent chart releases
- Provides clear ownership of the charts image lifecycle

## Usage

Use as an init container to copy charts to a shared volume:

```yaml
initContainers:
  - name: charts-copy
    image: ghcr.io/rancher/rancher-assets:v2.14-<ISO8601>
    volumeMounts:
      - name: charts
        mountPath: /charts
```

The image automatically runs `/usr/local/bin/copy-charts` which copies bundled charts to the mounted volume.

## Versioning

CalVer with Rancher-minor aligned prefixes:

| Version Prefix | Rancher Version | Status |
|----------------|-----------------|--------|
| v2.14-         | 2.14.x          | Active |
| v2.15-         | 2.15.x          | Active |

**Format:** `v{RANCHER_MINOR}-{YYYYMMDD}T{HHMM}Z[-dev]`

**Examples:**
- `v2.14-20260716T1430Z` - Stable release for Rancher 2.14
- `v2.15-20260805T1600Z-dev` - Pre-release for Rancher 2.15

See [VERSION.md](VERSION.md) for complete versioning strategy and release workflows.

## Quick Start

**Generate Dockerfiles from the commits in `lock.yaml`**

On `main-ent`, run `./scripts/update-pandaria-catalog.sh` for prod or `./scripts/update-pandaria-catalog.sh dev` for dev to update only Pandaria, regenerate the Dockerfile and run tests. To [pin a specific commit](docs/LOCK-FILE.md#can-i-pin-a-specific-upstream-commit), edit the lock file and run the following command.

```bash
make generate
```

**Build a specific version:**
```bash
# Dev build (uses Dockerfile.{MINOR}-dev)
make build-image TAG=v2.15-20260805T1600Z-dev RANCHER_MINOR=2.15 DEV=true

# Prod build (uses Dockerfile.{MINOR})
make build-image TAG=v2.14-20260805T1600Z RANCHER_MINOR=2.14
```

**Push to registry:**
```bash
make push-image TAG=v2.14-20260805T1600Z RANCHER_MINOR=2.14
```

See [CONTRIBUTING.md](docs/CONTRIBUTING.md) for development workflow and contribution guidelines.

## Documentation

- [BACKGROUND.md](docs/BACKGROUND.md) - Architecture, design decisions, technical context
- [CONTRIBUTING.md](docs/CONTRIBUTING.md) - Development workflow, build system, testing
- [LINES.md](docs/LINES.md) - Rancher lines, charts branches, dev-only lines and bump PRs
- [AUTOMATION.md](docs/AUTOMATION.md) - What runs on its own from a chart to a rancher/rancher PR
- [VERSION.md](VERSION.md) - Versioning strategy, release workflows, version tracking

## License

Copyright (c) 2026 SUSE LLC

Licensed under the Apache License, Version 2.0. See LICENSE for full text.
