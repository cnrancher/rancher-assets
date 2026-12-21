# Pandaria 的 Rancher Assets 维护与发布

适用于 `cnrancher/rancher-assets` 的 `main-ent` 分支。以下以 Pandaria 2.16 为例。

**同一 Rancher 基线下，直接从第 2 步开始。** `make update` 会同时更新其他上游仓库。

## 一、为支持 pandaria-catalog 做了哪些修改

在 `rancher/charts`、`rancher/partner-charts` 和 `rancher/rke2-charts` 之外，按构建类型可选地打包 [cnrancher/pandaria-catalog](https://github.com/cnrancher/pandaria-catalog)。2.16 的 `rancher-branch` 指向 Pandaria 主仓库的 `release/v2.16-ent`，与下表的 Catalog 分支用途不同。

| 构建 | `pandaria-branch` | 对应版本在 `lock.yaml` 中的锁定位置 | 生成文件 |
| --- | --- | --- | --- |
| 2.16 正式版 | `release/v2.16` | `upstream-refs.prod.pandaria` | [Dockerfile.2.16](dockerfiles/Dockerfile.2.16) |
| 2.16 开发版 | `dev/v2.16` | `upstream-refs.dev.pandaria` | [Dockerfile.2.16-dev](dockerfiles/Dockerfile.2.16-dev) |
| 2.17 开发版 | 未启用 | 无 | [Dockerfile.2.17-dev](dockerfiles/Dockerfile.2.17-dev) 保持上游内容 |

| 改动位置 | 行为 |
| --- | --- |
| [config.yaml](config.yaml)、[配置校验](internal/config/config.go) | 增加 `cluster-repos.pandaria` 和可选的 `pandaria-branch`。启用后必须提供仓库 URL 和镜像内路径。 |
| [lock.yaml](lock.yaml)、[锁文件](internal/lockfile/lock.go)、[变更检测](internal/lockfile/diff.go) | prod、dev 分别记录分支、完整 SHA 和抓取时间。相同分支和提交保留原时间，未启用时省略该项。仅 Pandaria 的提交变化也会被 `changed-minors` 识别。 |
| [生成命令](internal/cmd/generate.go) | `make generate` 校验锁文件中的分支和 40 位十六进制 SHA，不访问 Chart 远端。`make update` 在全量更新时一并查询已启用的 Pandaria 分支。 |
| [生成器](internal/generator/generator.go)、[prod 模板](internal/generator/tmpl/prod.tmpl)、[dev 模板](internal/generator/tmpl/dev.tmpl) | 新增独立构建阶段，按锁定 SHA 拉取 Git 数据并复制到最终镜像。写入 `PANDARIA_BRANCH`、`PANDARIA_COMMIT` 和对应的 `io.rancher.pandaria.branch`、`io.rancher.pandaria.commit` 标签。 |
| [镜像扫描](internal/imagelist/scanner.go) | 有相应目录时扫描并导出 `pandaria-catalog-images.txt`，没有时静默跳过。清单用于辅助核对，企业版离线发布仍沿用 Pandaria 主仓库的镜像清单流程。 |

镜像内目录为 `/var/lib/rancher-data/local-catalogs/v2/pandaria-catalog/<sha256>`。最后一段是 ClusterRepo URL `https://github.com/cnrancher/pandaria-catalog` 原文的 SHA-256，计算时不加 `.git`、尾部斜杠或换行。URL 或路径与 Pandaria 主仓库不一致时，离线模式可能找不到仓库。

[copy-charts.sh](package/copy-charts.sh) 已复制整个 `v2` 目录。Pandaria 的 Chart 包随仓库中的 `assets/` 提供，沿用上游复制和缓存脚本。Makefile 和 CLI 入口保持上游实现。相关测试覆盖配置、锁定信息、Dockerfile 生成和镜像清单导出。

## 二、Pandaria 每次发布时的操作流程

### 1. 查询上游 `rancher-assets` 基准 commit（仅首次发布或升级 Rancher 时）

从开源 Rancher 的 `build.yaml` 复制 `defaultAssetsImage`，手动填入 `ASSETS_IMAGE`。

```bash
ASSETS_IMAGE="rancher/rancher-assets:v2.16-20261216T0118Z"
BASE_TAG=${ASSETS_IMAGE##*:}
git fetch upstream tag "$BASE_TAG"
git rev-parse "refs/tags/${BASE_TAG}^{commit}"
```

将查到的 commit 合入企业分支，保留 Pandaria 改动。

### 2. 更新 `pandaria-catalog` 并检查 Dockerfile

本机需安装 Git、Make、Go 和 yq v4。按发布类型执行其中一条命令。

```bash
./scripts/update-pandaria-catalog.sh      # 正式版
./scripts/update-pandaria-catalog.sh dev  # 开发版
```

[脚本](scripts/update-pandaria-catalog.sh) 获取分支最新 SHA，更新 `lock.yaml` 中的 `commit` 和 `fetched-at`，生成并检查 Dockerfile，运行 Go 测试并显示差异。

### 3. 合入 `main-ent` 并核对镜像

首次发布前，在 GitHub Actions Secrets 中配置能向本仓库推送 tag 的 `RD_ONLY_GH_TOKEN`，以及能推送镜像的 `TCR_USERNAME` 和 `TCR_TOKEN`。

1. 将 `lock.yaml` 和对应的 Dockerfile 一起合入 `main-ent`，从 [Pandaria Auto Release](.github/workflows/auto-release-pandaria.yml) 的任务摘要复制新 tag。
2. 新 tag 会独立触发 [Publish Pandaria Rancher Assets](.github/workflows/release-pandaria.yml)。等待发布成功，确认镜像包含 `linux/amd64` 和 `linux/arm64`。

```bash
TAG="<任务摘要中的 tag>"
docker buildx imagetools inspect "registry.rancher.cn/cnrancher/rancher-assets:$TAG"
```

### 4. 在 `cnrancher/pandaria` 的 `release/v2.16-ent` 分支更新镜像

1. 将 `build.yaml` 的 `defaultAssetsImage` 改为 `registry.rancher.cn/cnrancher/rancher-assets:<tag>`，执行 `./scripts/generate-buildconfig`。
2. 确认 `scripts/assets-charts-lib` 从 `cnrancher/rancher-assets` 的同名 tag 读取 `lock.yaml`，离线打包使用第 2 步的 Catalog SHA。
3. 在离线环境中加载 `pandaria-catalog` 并安装目标 Chart。
