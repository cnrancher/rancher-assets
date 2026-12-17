# Release Team Guide

Quick reference for managing rancher-assets releases.

## TL;DR

- **Scheduled releases** run every Monday and Wednesday at 11:00 UTC, fully automated from upstream charts to rancher/rancher
- **Auto-releases** tag every Rancher minor whose inputs changed on merge to main (prod only when rancher-charts' prod commit moved, dev otherwise)
- **Manual releases** are a CalVer tag pushed by hand, or a `workflow_dispatch` of a scheduled step
- **PR smoke tests** validate builds before merge
- **Git tags** (`v*`) trigger builds automatically
- **CalVer** versions with minute-level timestamp granularity

## Version Format

**CalVer with ISO 8601 Timestamp:**

`v{RANCHER_MINOR}-{YYYYMMDD}T{HHMM}Z[-dev]`

**Examples:**
- `v2.14-20260724T1430Z` - Prod release for Rancher 2.14
- `v2.15-20260724T1431Z-dev` - Dev release for Rancher 2.15

**Key Points:**
- Rancher version is explicit in tag
- Timestamp auto-generates (no version bumping)
- Multiple releases per day supported
- `-dev` suffix indicates dev build (the dev charts branch of the line)
- No suffix indicates prod build (the prod charts branch of the line)
- The charts branch of each line is in `config.yaml`; see [LINES.md](LINES.md)
- partner-charts and rke2-charts track `main` for both

## Workflow Overview

### 1. PR Smoke Test (automatic)

**Trigger:** Pull request touching `dockerfiles/**`, `lock.yaml`, `config.yaml`, `Makefile` or `hack/make/**`

**What it does:**
- Detects which Dockerfiles changed
- Builds each changed Dockerfile for `linux/amd64` and `linux/arm64` (no push)
- Reports pass/fail as PR check

**Purpose:** Catch build failures before merge

### 2. Auto-Release (automatic)

**Trigger:** Merge to `main` with `dockerfiles/**` or `lock.yaml` changes

**What it does:**
- Detects which Rancher minors have changed inputs
- Creates one CalVer tag per changed minor:
  - **prod** when rancher-charts' prod commit moved for that minor in `lock.yaml`
  - **dev** for anything else (partner/rke2 chart moves, base image or script changes)
  - Never both: if prod and dev charts both moved, only prod is tagged; push the dev tag manually if needed
- Pushes the tags → triggers parallel builds

**Example:**
A merge where the prod charts commit of 2.16 moved, and only partner-charts moved for 2.17, creates:
- `v2.16-20260724T1530Z` (prod)
- `v2.17-20260724T1530Z-dev` (dev)

A prod release for any other reason is a manual tag push (see [Manual Releases](#manual-releases)).

### 3. Build and Release (automatic)

**Trigger:** Any `v*` tag

**What it does:**
- Builds the tagged Dockerfile and pushes images to Docker Hub and the Prime staging registry (prod tags also to the Prime registry)
- Publishes a GitHub release (dev tags as prerelease)

### 4. Push to rancher/rancher (automatic)

**Trigger:** GitHub release published (prod and dev)

**What it does:**
- Opens a PR in rancher/rancher bumping `defaultAssetsImage` in `build.yaml`, on every branch mapped to the tag's minor
- rancher/rancher's `auto-approve-rancher-assets.yml` validates the diff, approves it and enables auto-merge

## Manual Releases

`release.yml` builds any `v*` tag, so a manual release is a CalVer tag pushed by hand with `scripts/create-tags-local.sh`:

```bash
# Auto-detect targets from origin/main..HEAD (same rules as auto-release)
./scripts/create-tags-local.sh --push

# Specific Dockerfile (prod or dev is chosen by the file)
./scripts/create-tags-local.sh dockerfiles/Dockerfile.2.15 --push

# Specific commit
./scripts/create-tags-local.sh --commit abc123 dockerfiles/Dockerfile.2.14 --push
```

Omit `--push` to review the tags locally first. The script tags local `HEAD` (or `--commit`), so run it on an up-to-date `main`.

**When to use:**
- Rebuild without Dockerfile changes (needs a new commit, see ["Tag already exists"](#tag-already-exists))
- Prod release that auto-release classified as dev
- Release from an older commit
- Emergency releases

## Release Cadence

Releases are fully automated. Every Monday and Wednesday at 11:00 UTC, new upstream chart commits flow end to end into rancher/rancher with no human intervention:

| Step | Workflow | Trigger |
|------|----------|---------|
| 1. Bump chart references, open PR | `pr-builder-cron.yml` | Cron `0 11 * * 1,3` |
| 2. Approve and merge bump PR | `auto-merge-bump-pr.yml` | PR labeled `status/auto-created` |
| 3. Tag changed minors | `auto-release.yml` | Push to `main` (`dockerfiles/**`, `lock.yaml`) |
| 4. Build and publish images | `release.yml` | `v*` tag |
| 5. Open bump PR in rancher/rancher | `push-to-rancher.yml` | Release published |
| 6. Approve, re-run flaky checks, auto-merge | rancher/rancher `auto-approve-rancher-assets.yml` | Cron `0 0,8,16 * * 1-5` |

### Forcing a run

Any scheduled step can be triggered manually from the Actions tab (`workflow_dispatch`):

- **`pr-builder-cron.yml`** - pick up upstream changes now instead of waiting for the next Monday/Wednesday. Input: `target_branch` (default `main`).
- **`push-to-rancher.yml`** - re-push an existing release to rancher/rancher. Inputs: `git_ref` (tag, SHA or branch), `rancher_minor` (e.g. `2.16`). If the ref has both a prod and a dev tag, the prod one is used.
- **rancher/rancher `auto-approve-rancher-assets.yml`** - approve pending bump PRs and re-run failed checks now.

## Releasing a Rancher minor

How to take the charts of a Rancher minor from `production` in rancher/charts to the pull request in rancher/rancher. The example is the 2.16 release, the first one of the new catalog.

- It is valid for 2.16 and later.
- Most of the chain runs on its own. **Three steps are done manually**: starting the builder, switching the chart branch, and going back to development mode after the release.
- Start it only after the charts were released in rancher/charts, as described in the [rancher/charts wiki](https://github.com/rancher/charts/wiki/2-%E2%80%90-Charts-V2-Release-System). Merging into `production` does not start anything here.

| # | Step | Who | Where |
|---|------|-----|-------|
| 1 | Check that the git mirror serves the new head of the release branch (optional) | you | check |
| 2 | Start the builder that bumps the chart references | **manual trigger** | rancher-assets, `pr-builder-cron.yml` |
| 3 | Bump pull request: checks, approval, merge | automatic | rancher-assets |
| 4 | Tag the changed Rancher minors | automatic | rancher-assets, `auto-release.yml` |
| 5 | Build the images and publish the release | automatic | rancher-assets, `release.yml` |
| 6 | Open the pull request that bumps the image | automatic | rancher/rancher, from `push-to-rancher.yml` |
| 7 | Switch the chart branch to the release branch | **manual, when a line is released** | rancher/rancher |
| 8 | Review and merge | you | rancher/rancher |
| 9 | After the release: back to development mode | **manual, once the release is cut** | rancher/rancher |

### Step 1: the git mirror

rancher-assets reads the charts only through the git mirror (`git.rancher.io`), and the mirror lags behind GitHub. If you start the builder before it shows the new head, the images are built from the old charts.

The check is optional: if you wait at least 5 minutes after the charts release, the mirror reflects it. To be sure, both addresses must give the same commit:

```bash
git ls-remote https://github.com/rancher/charts refs/heads/release-v2.16
git ls-remote https://git.rancher.io/charts refs/heads/release-v2.16
```

### Step 2: start the builder

In the Actions tab, run **PR Builder Cron** with the default `target_branch` (`main`):

![Running PR Builder Cron from the Actions tab](images/pr-builder-cron-run-workflow.png)

Otherwise it runs on its own on Mondays and Wednesdays at 11:00 UTC.

### Steps 3 to 6: what runs by itself

1. The builder opens a pull request that updates `lock.yaml` and the generated Dockerfiles. It merges itself once its checks pass.
2. For every Rancher minor whose inputs changed, `Auto Release` pushes a tag: `v<minor>-<timestamp>` when the prod charts commit of the minor moved (a **prod** image, the one to release), and `v<minor>-<timestamp>-dev` otherwise.
3. Each tag builds and publishes a release.
4. Each published release opens a pull request in rancher/rancher.

Nothing is checked along the way. What matters is the pull request that ends up in rancher/rancher.

### Check the result

- In `lock.yaml`, the `prod` charts commit of the line is the head of the release branch.
- In the pull request in rancher/rancher against the release branch, the title and the files it changes carry the same image tag.
- The chart versions pinned in `build.yaml` are the right ones. This is an early check and a safety: the checks of the pull request in rancher/rancher fail when a pin is wrong, but they take a long time, so looking at the pins first saves the wait. For a chart that was released in this release, the pin must be the version that was released. For every other chart, it must be the latest version available for that line. Each pin must also exist in the production index.

### Step 7: switch the chart branch

Until a line is released, rancher/rancher points to the development copy of the charts (`dev-v2.16` in `build.yaml`). At the release it has to point to `release-v2.16`. The bot does not do it, so it is done by hand once per released line:

1. Check out the branch of the bump pull request of the release line.
2. Change `chartDefaultBranch` in `build.yaml` and `ARG CHART_DEFAULT_BRANCH` in `package/Dockerfile` to the release branch.
3. Regenerate the build constants with `scripts/generate-buildconfig`: it changes `pkg/buildconfig/constants.go`.
4. Commit, signed, and push to the same branch.

The pull request now changes files that the automatic approval does not accept, so **it needs a human review**.

From now on the chart pins of this line are changed by hand: the script that updates them only acts while the branch is `staging` or `dev-v2.16`.

### The image tag in the pull request

The pull request in rancher/rancher can end up with the wrong image. If a **dev** tag is created while the pull request of the **prod** tag is still open, the bot updates that same pull request, and its last commit replaces the release image with the `-dev` one.

Before merging the pull request of a release line, the image in `build.yaml` must be the prod tag, without `-dev`.

If a dev image got in, change the tag by hand in the pull request that is already open and push a commit to its branch. It changes the same four files as the bot: `build.yaml`, `chart/Chart.yaml`, `chart/values.yaml` and `pkg/buildconfig/constants.go`. The last one is regenerated with `scripts/generate-buildconfig`.

This stays a manual step: the same branch needs the prod image at the release and the dev image in development mode, so the bot cannot know which one is wanted.

### Step 9: after the release, back to development mode

Once the release is cut, rancher/rancher goes back to development mode. This is a necessary step, not a mistake to undo: open a pull request against the release branch that changes the same files again, so that `chartDefaultBranch` is `dev-v2.16` and the assets image is the latest `-dev` one. The pins are then updated by the script again.

### When something fails

- **No tag was created:** nothing in `dockerfiles/**` or `lock.yaml` changed. See ["No release targets" in auto-release](#no-release-targets-in-auto-release).
- **The images were built from the old charts:** the mirror was behind. Wait for it, then run the builder again.
- **"Tag already exists":** tags come from the commit timestamp, so a new commit is needed. See ["Tag already exists"](#tag-already-exists).
- **The pull request in rancher/rancher does not merge:** see ["rancher/rancher bump PR not merging"](#rancherrancher-bump-pr-not-merging).

## Common Workflows

### Scheduled Update (no action needed)

```
1. pr-builder-cron runs `make update` (Mon/Wed 11:00 UTC)
   → Opens "Bump chart references" PR if upstream moved
2. Lint, Test & Verify and smoke test pass → PR auto-merged
3. Auto-release tags each changed minor (prod or dev)
   → Builds, GitHub releases, rancher/rancher bump PRs
```

### Engineering Change

```
1. Change internal/generator/tmpl/*.tmpl or config.yaml, run `make generate`
   (Dockerfiles are generated - never edit them by hand)
2. Open PR → smoke test builds affected Dockerfiles
3. Merge → auto-release tags affected minors as dev
4. Need prod? Push a prod tag (see Manual Releases)
```

### Emergency Rebuild (No Dockerfile Changes)

```
1. Merge an empty commit to main (tags come from the commit timestamp)
   git commit --allow-empty -m "Rebuild 2.15"
2. After it merges: git checkout main && git pull
3. ./scripts/create-tags-local.sh dockerfiles/Dockerfile.2.15 --push
   → New v2.15-{timestamp} tag → build, release, rancher/rancher PR
```

### Security Fix (BCI Base Image CVE)

```
1. Update `base-image` in config.yaml, run `make generate`
2. Open PR → smoke test builds all Dockerfiles
3. Merge → auto-release tags all minors as dev
4. Push prod tags for each affected minor:
   ./scripts/create-tags-local.sh dockerfiles/Dockerfile.2.14 dockerfiles/Dockerfile.2.15 --push
```

## Query Versions

### Latest prod for Rancher 2.15
```bash
git tag -l "v2.15-*" --sort=-version:refname | grep -v -- '-dev$' | head -1
```

### Latest dev for Rancher 2.14
```bash
git tag -l "v2.14-*" --sort=-version:refname | grep -- '-dev$' | head -1
```

### All releases for Rancher 2.15
```bash
git tag -l "v2.15-*" --sort=-version:refname
```

### When was a version released?
```bash
git log -1 --format='%ai' v2.15-20260724T1530Z
```

## Decision Matrix

> Minors and commit SHAs below are illustrative examples only.

| Situation | Action |
|-----------|--------|
| Upstream charts moved | Nothing - scheduled run handles it |
| Need upstream changes before next Mon/Wed | Dispatch `pr-builder-cron.yml` |
| Need 2.15 prod without changes | Merge an empty commit, pull `main`, then `./scripts/create-tags-local.sh dockerfiles/Dockerfile.2.15 --push` |
| Need 2.14 dev rebuild | Merge an empty commit, pull `main`, then `./scripts/create-tags-local.sh dockerfiles/Dockerfile.2.14-dev --push` |
| Release 2.14 prod from commit abc123 | `./scripts/create-tags-local.sh --commit abc123 dockerfiles/Dockerfile.2.14 --push` |
| Re-push a release to rancher/rancher | Dispatch `push-to-rancher.yml` |

## Build Type Differences

### Prod
- Uses `Dockerfile.{MINOR}` (no -dev suffix)
- The prod charts branch of the line (see [LINES.md](LINES.md))
- Tag format: `v{MINOR}-{timestamp}` (no -dev)
- Auto-released only when rancher-charts' prod commit moved; otherwise push the tag manually
- For production Rancher releases

### Dev
- Uses `Dockerfile.{MINOR}-dev`
- The dev charts branch of the line (see [LINES.md](LINES.md)); a dev-only line has no prod branch
- Tag format: `v{MINOR}-{timestamp}-dev`
- Published as a GitHub prerelease
- For testing and development

Both build types open a bump PR in rancher/rancher.

## Credentials

No personal access tokens are used. Workflows read credentials from Vault (`rancher-eio/read-vault-secrets`, GitHub OIDC) under `secret/data/github/repo/rancher/rancher-assets/`:

| Vault path | Used by | Purpose |
|------------|---------|---------|
| `github/pr-actions-write-app/credentials` | `pr-builder-cron.yml`, `auto-release.yml`, `release.yml`, `push-to-rancher.yml` | GitHub App token: open PRs, push tags, publish releases (triggers push-to-rancher), open rancher/rancher PRs |
| `dockerhub/rancher/credentials` | `release.yml` | Push images to Docker Hub |
| `rancher-prime-stg-registry/credentials` | `release.yml` | Push images to Prime staging |
| `rancher-prime-registry/credentials` | `release.yml` (prod only) | Push images to Prime |

`auto-merge-bump-pr.yml` uses repository secrets `AUTO_APPROVE_APP_ID` and `AUTO_APPROVE_PRIVATE_KEY` (approves and merges bump PRs).

## Monitoring

### Check Scheduled Bump
- **Where**: Actions → PR Builder Cron
- **When**: Mon/Wed 11:00 UTC, or after dispatch
- **Shows**: Whether upstream moved and the bump PR opened

### Check Auto-Release
- **Where**: Actions → Auto Release
- **When**: After merge to main with `dockerfiles/**` or `lock.yaml` changes
- **Shows**: Release targets (minor + prod/dev), tags created

### Check Builds
- **Where**: Actions → Build and Release
- **When**: After tag creation
- **Shows**: Build status, image push, release publication

### Check rancher/rancher PRs
- **Where**: Actions → Push to rancher/rancher
- **When**: After a GitHub release is published
- **Shows**: Target branch, bump PR link

### Check PR Smoke Tests
- **Where**: PR checks
- **When**: On pull request
- **Shows**: Which Dockerfiles built successfully

### Verify Tags
```bash
git tag -l "v2.*" --sort=-version:refname | head -20
```

### GitHub Releases
- **Where**: Repository → Releases tab
- **Shows**: All published releases with artifacts

## Troubleshooting

### "No release targets" in auto-release
- Auto-release only triggers on `dockerfiles/**` or `lock.yaml` changes
- A change that doesn't alter a rendered Dockerfile (or `copy-script-hash`) releases nothing
- Push a tag manually if a release is still needed (see [Manual Releases](#manual-releases))

### "Tag already exists"
- Tags come from the commit timestamp, so each commit gets one tag per minor and build type
- Retrying on the same commit always fails: merge a new commit (can be empty, `git commit --allow-empty`) or tag a different one with `create-tags-local.sh --commit`

### Build fails
- Check `release.yml` workflow logs
- Verify Dockerfile exists and is valid
- Check `lock.yaml` has required upstream refs
- Ensure base images are accessible

### PR to rancher/rancher not created
- Happens for every release, prod and dev
- Check the Push to rancher/rancher run logs
- The tag's minor must have target branches in `VERSION_BRANCH_MAP` (`.github/workflows/push-to-rancher/common.sh`); a minor can map to several, comma-separated

### rancher/rancher bump PR not merging
- rancher/rancher `auto-approve-rancher-assets.yml` approves it and re-runs failed checks, up to 5 attempts
- After 5 failed attempts it needs a human

### PR smoke test fails
- Check which Dockerfile failed in PR checks
- Review build logs
- Fix the template or `config.yaml`, run `make generate`, push to the PR
- Smoke test re-runs automatically

## Tips

**Multiple releases per day**: Fully supported. CalVer includes hour:minute.

**Both prod and dev at once**: Push both tags: `./scripts/create-tags-local.sh dockerfiles/Dockerfile.2.15 dockerfiles/Dockerfile.2.15-dev --push`

**Selective release**: Pass only the Dockerfiles you want to `create-tags-local.sh`

**Rebuild everything**: Merge an empty commit, pull `main`, then pass every Dockerfile in `dockerfiles/` to `create-tags-local.sh`

**Testing**: Create dev releases first, validate, then create prod releases

## Contact

Questions or issues:
- Open issue in rancher/rancher-assets
- Tag @rancher/release-team
