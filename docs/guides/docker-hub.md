# Docker 部署与初始化

使用 `0.0.2` 镜像和配套的 Compose 文件，首次部署到空数据卷时会自动完成以下步骤。

PostgreSQL 建表 → 导入 V2 → 初始化 Neo4j 并同步图谱 → 构建正式版和采集预览索引 → 启动后台。

示例目录包含 101 款商品、54 条型号关联、2,517 条能力声明和 104 条价格记录。价格仅反映采集时的情况。镜像还包含 54 份用于校验商品来源的商城详情，不含审核备注、个人评测、凭据、模型权重或预建索引。

**版本兼容性**  Docker Hub 的 `0.0.1` 不支持 `-seed`，请勿与新版部署配置混用。若使用该版本，请按 [v0.0.1 部署指南](https://github.com/cuteLittleDevil-ai/homepilot/blob/v0.0.1/docs/guides/docker-hub.md) 手动初始化，将示例版本号替换为 `0.0.1`。

## 准备环境

使用独立的项目目录、Docker Compose v2.24.4 或更新版本。以下命令在仓库根目录的同一终端运行。开发环境继续使用[本地开发指南](local-development.md)，默认不会自动导入示例数据。

首次部署可下载对应版本的仓库文件。保留 `db/migrations/` 目录，空卷建表需要其中的 SQL 文件。

```sh
git clone --branch v0.0.2 --depth 1 https://github.com/cuteLittleDevil-ai/homepilot.git
cd homepilot
```

部署使用 Neo4j Enterprise。仅在已有适用的生产许可并接受[许可条款](https://neo4j.com/docs/operations-manual/current/docker/introduction/)后，才可设置 `NEO4J_ACCEPT_LICENSE_AGREEMENT=yes`。开发评估许可不可用于生产。

将 BGE 模型的分词器、配置和 `model.safetensors` 放到 `.models/bge-small-zh-v1.5/`，确保容器用户可读。用同一非 root 用户准备凭据和可写目录。已有凭据时跳过初始化脚本。

```sh
sh scripts/init-db-secrets.sh
mkdir -p deploy-data/collector deploy-data/rag
export HOMEPILOT_UID="$(id -u)" HOMEPILOT_GID="$(id -g)"
export COMPOSE_FILE=compose.yaml:compose.deploy.yaml
# 仅在已取得生产许可并接受条款后执行下一行
export NEO4J_ACCEPT_LICENSE_AGREEMENT=yes
```

## 获取镜像

直接拉取 Docker Hub 镜像，无需配置 GitHub Secrets。

```sh
export HOMEPILOT_VERSION=0.0.2
docker compose pull
```

## 首次启动

```sh
docker compose up -d --wait
docker compose ps
```

首次建索引需要一些时间，可用 `docker compose logs -f admin` 查看进度。服务就绪后，进入[发布管理](http://127.0.0.1:8090/#releases)，选择 V2 的「问答推荐」，试问「哪些开关支持双击？」。无需手动导入 SQL 或采集商品。

后台没有公网登录保护，只绑定服务器回环地址。远程管理可用 `ssh -L 8090:127.0.0.1:8090 user@server` 转发，浏览器仍使用上面的地址。

## 已有数据与失败恢复

PostgreSQL 只在新建数据卷时执行建表脚本。后台发现已有目录版本、采集记录或同步队列时跳过导入。若内置目录已导入而图谱同步或索引构建中断，修复服务后重启后台即可继续。

首次部署请使用一组配套的空卷，避免混用不同安装的数据库和索引。若 PostgreSQL 为空而 Neo4j 已存在 `homepilot` 库，自动初始化会停止，避免覆盖原有图类型。检查实际挂载的卷和服务日志，先备份再处理，切勿直接清库。

## 采集自己的商品

1. 在「商城采集」点击「手动更新一次」。服务器需要能访问小米商城。采集结束后，到「商品目录」查看新商品，核实资料并完成审核。
2. 在「发布管理」预览并发布首个目录版本。商品入库后还需发布，问答只读取正式版本。
3. 在版本记录点击「同步图谱」。图谱就绪后，进入「RAG 实验室」选择该版本，打开「索引与图谱管理」，点击「仅构建本地索引」。
4. 回到「发布管理」，确认 KG-RAG 和 Vector / Hybrid 均已就绪。打开「问答推荐」，用已发布商品的型号试问。

**可选的设备能力数据。** 如果要按双击、人体移动等能力筛选，先采集并导入对应的 MIoT 规格，再核实商品与技术型号的关联。以下示例只采集两个型号的详情，请按实际商品调整。若之前已发布，需重新发布并同步新版本。

```sh
docker compose exec admin bin/collector -out .collector/miot -models xiaomi.switch.pro3,xiaomi.motion.pir1
docker compose exec admin bin/importer -dir .collector/miot
```

## 升级与数据保留

重新拉取镜像不会清空已有数据。沿用同一 Compose 项目、命名卷和 `deploy-data/` 目录即可保留数据。部署项目 `homepilot-deploy` 与开发项目 `homepilot` 默认使用不同的卷。请勿执行 `docker compose down -v`，该命令会删除数据库卷。

升级或回退时，确认数据格式兼容，沿用相同目录、Compose 文件和用户变量，调整 `HOMEPILOT_VERSION` 后执行 `docker compose pull admin rag` 和 `docker compose up -d --wait`。切换镜像不会回滚数据。采集和评测文件在 `deploy-data/`，数据库使用独立命名卷。

镜像不含 macOS OCR 和可选的 LightRAG Python 建图环境。需要这些功能时请参阅[本地开发指南](local-development.md)。

## 维护者发布镜像

在 Docker Hub 的 `cdcddcdc` 下准备 `homepilot` 和 `homepilot-rag` 两个仓库，检查可见性。创建有读写权限的 [Docker Hub 访问令牌](https://docs.docker.com/docker-hub/access-tokens/)，在 GitHub 仓库的 **Settings → Secrets and variables → Actions** 添加仓库密钥 `DOCKERHUB_TOKEN`。不要将令牌写入文件或命令行。

建议限制正式标签的创建和修改权限，仅发布审核过的提交。工作流从标签指向的提交读取，首次发布前要确保该提交包含[发布工作流](../../.github/workflows/dockerhub.yml)。

### 发布规则

只有推送 `v数字.数字.数字` 格式的标签才触发发布。`main` 分支和 `v0.0.1-rc.1` 都会跳过。

以 `v0.0.1` 为例，工作流运行 Go 和检索服务测试，再发布支持 AMD64 和 ARM64 的以下镜像。

| 镜像 | 内容 |
| --- | --- |
| `cdcddcdc/homepilot:0.0.1` | 管理后台、前端、采集与导入工具、图谱初始化工具 |
| `cdcddcdc/homepilot-rag:0.0.1` | 本地 BGE 检索服务，模型单独挂载 |

RAG 首次构建会额外保存一个 `src-<Git 目录哈希>` 标签。后续发布时，如果 `rag/` 内容相同且该标签包含两种架构，工作流会拉取已有镜像运行测试，再给它添加新版本标签。目录变更、找不到镜像或架构不全时重新构建。需要更新基础镜像或依赖时，请在 `rag/` 中更新相应版本。

两个版本镜像推送后，工作流依次更新两个 `latest`。重跑旧标签也会更新 `latest`，部署时请固定版本号。可在 GitHub Actions 查看运行结果，在 Docker Hub 核对两个版本标签的 `linux/amd64` 和 `linux/arm64` 清单。
