# Docker Hub 发布与部署

## 一次性配置

在 Docker Hub 的 `cdcddcdc` 下准备 `homepilot` 和 `homepilot-rag` 两个仓库，检查可见性。创建有读写权限的 [Docker Hub 访问令牌](https://docs.docker.com/docker-hub/access-tokens/)，在 GitHub 仓库的 **Settings → Secrets and variables → Actions** 添加仓库密钥 `DOCKERHUB_TOKEN`。不要将令牌写入文件或命令行。

建议限制正式标签的创建和修改权限，仅发布审核过的提交。工作流从标签指向的提交读取，首次发布前要确保该提交包含[发布工作流](../../.github/workflows/dockerhub.yml)。

## 发布规则

只有推送 `v数字.数字.数字` 格式的标签才触发发布。`main` 分支和 `v1.2.3-rc.1` 都会跳过。

以 `v1.2.3` 为例，工作流运行 Go 和检索服务测试，再发布支持 AMD64 和 ARM64 的以下镜像。

| 镜像 | 内容 |
| --- | --- |
| `cdcddcdc/homepilot:1.2.3` | 管理后台、前端、采集与导入工具、图谱初始化工具 |
| `cdcddcdc/homepilot-rag:1.2.3` | 本地 BGE 检索服务，模型单独挂载 |

RAG 首次构建会额外保存一个 `src-<Git 目录哈希>` 标签。后续发布时，如果 `rag/` 内容相同且该标签包含两种架构，工作流会拉取已有镜像运行测试，再给它添加新版本标签。目录变更、找不到镜像或架构不全时重新构建。需要更新基础镜像或依赖时，请在 `rag/` 中更新相应版本。

两个版本镜像推送后，工作流依次更新两个 `latest`。重跑旧标签也会更新 `latest`，部署时请固定版本号。可在 GitHub Actions 查看运行结果，在 Docker Hub 核对两个版本标签的 `linux/amd64` 和 `linux/arm64` 清单。

## 部署到服务器

使用独立的项目目录、对应版本的仓库文件和 Docker Compose v2.24.4 或更新版本。在仓库根目录操作。开发环境继续用[本地开发指南](local-development.md)。

部署使用 Neo4j Enterprise。仅在已有适用的生产许可并接受[许可条款](https://neo4j.com/docs/operations-manual/current/docker/introduction/)后，才可设置 `NEO4J_ACCEPT_LICENSE_AGREEMENT=yes`。开发评估许可不可用于生产。

将 BGE 模型的分词器、配置和 `model.safetensors` 放到 `.models/bge-small-zh-v1.5/`，确保容器用户可读。用同一非 root 用户准备凭据和可写目录。已有凭据时跳过初始化脚本。

```sh
sh scripts/init-db-secrets.sh
mkdir -p deploy-data/collector deploy-data/rag
export HOMEPILOT_UID="$(id -u)" HOMEPILOT_GID="$(id -g)"
export HOMEPILOT_VERSION=1.2.3
export COMPOSE_FILE=compose.yaml:compose.deploy.yaml
docker compose config --images
docker compose pull
docker compose up -d --wait postgres neo4j qdrant rag
```

首次使用时，先确认目标为新建的空库，且 Neo4j 中没有 `homepilot` 库，再单独执行以下初始化。已有数据的环境需先核对版本和备份，不能重复执行。

```sh
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U homepilot -d homepilot < db/migrations/001_catalog.sql
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U homepilot -d homepilot < db/migrations/002_rag_outbox.sql
docker compose run --rm --no-deps admin bin/graph-builder -init
```

执行 `docker compose up -d --wait` 后，访问 [管理后台](http://127.0.0.1:8090/)。后台没有公网登录保护，只绑定服务器回环地址。远程管理可用 `ssh -L 8090:127.0.0.1:8090 user@server` 转发，浏览器仍使用上面的地址。

升级或回退时，确认数据格式兼容，沿用相同目录、Compose 文件和用户变量，调整 `HOMEPILOT_VERSION` 后执行 `docker compose pull admin rag` 和 `docker compose up -d --wait`。切换镜像不会回滚数据。采集和评测文件在 `deploy-data/`，数据库使用独立命名卷。

镜像不含 macOS OCR 和可选的 LightRAG Python 建图环境。需要这些功能时请参阅[本地开发指南](local-development.md)。
