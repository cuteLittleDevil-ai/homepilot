# HomePilot

HomePilot 是一个本地智能家居导购系统。它根据预算、型号和设备能力，从已发布的商品目录中推荐最多 3 款商品，并展示入选依据。

## Docker 快速部署

`v0.0.2` 内置 **101 款商品**。首次启动空环境时，系统会导入 V2 目录、同步图谱并构建索引。已有数据时跳过导入。

### 1. 获取部署文件

在 macOS 或 Linux 上使用 Docker Compose v2.24.4 或更高版本。以下命令在同一终端执行，已检出 `v0.0.2` 的用户从仓库根目录开始，跳过前两行。

```sh
git clone --branch v0.0.2 --depth 1 https://github.com/cuteLittleDevil-ai/homepilot.git
cd homepilot
sh scripts/init-db-secrets.sh
mkdir -p deploy-data/collector deploy-data/rag .models/bge-small-zh-v1.5
export HOMEPILOT_UID="$(id -u)" HOMEPILOT_GID="$(id -g)"
export HOMEPILOT_VERSION=0.0.2
export COMPOSE_FILE=compose.yaml:compose.deploy.yaml
```

### 2. 准备模型和 Neo4j 许可

从 [BAAI/bge-small-zh-v1.5](https://huggingface.co/BAAI/bge-small-zh-v1.5/tree/main) 下载模型，将 `model.safetensors`、根目录的 JSON 配置文件和 `vocab.txt` 放入 `.models/bge-small-zh-v1.5/`。镜像离线加载模型。

**本地评估和生产部署二选一。** 在启动前完成对应的许可配置。

<details>
<summary>本地评估（点击展开）</summary>

仅在符合并接受 [Neo4j 评估协议](https://neo4j.com/legal-terms/software-eval-agreement/) 时使用。首次创建评估配置，已有该文件时只需执行最后两行。仅供内部评估，不能用于生产。

```sh
cat > compose.eval.yaml <<'YAML'
services:
  neo4j:
    environment:
      NEO4J_server_memory_heap_initial__size: 256m
      NEO4J_server_memory_heap_max__size: 512m
      NEO4J_server_memory_pagecache_size: 256m
    command:
      - |
        test "$$NEO4J_ACCEPT_LICENSE_AGREEMENT" = eval
        NEO4J_AUTH=$$(cat /run/secrets/neo4j_auth)
        export NEO4J_AUTH
        exec /startup/docker-entrypoint.sh neo4j
YAML
export NEO4J_ACCEPT_LICENSE_AGREEMENT=eval
export COMPOSE_FILE=compose.yaml:compose.deploy.yaml:compose.eval.yaml
```

</details>

<details>
<summary>生产部署（点击展开）</summary>

仅在已取得 Neo4j Enterprise 生产许可并接受[许可条款](https://neo4j.com/docs/operations-manual/current/docker/introduction/)后执行。

```sh
export NEO4J_ACCEPT_LICENSE_AGREEMENT=yes
```

</details>

### 3. 拉取镜像并启动

```sh
docker compose pull admin rag
docker compose up -d --wait
docker compose ps
```

首次建索引需要几分钟。5 个服务都显示 `healthy` 后，打开[发布管理](http://127.0.0.1:8090/#releases)，选择 V2 →「问答推荐」→「自适应 RAG」，试问「150 元以内，哪些开关支持双击？」。

后台仅供本机访问，请确保 `8090` 端口空闲。用 `docker compose logs -f admin` 查看初始化进度。升级、数据保留和故障处理见[部署指南](docs/guides/docker-hub.md)。

## 一个问题怎么得到答案？

> 150 元以内，哪些开关支持双击？

选择「自适应 RAG」后，系统识别出「双击」，先查知识图谱，找出明确声明支持双击的开关，再按 150 元的预算筛选。如果合格商品超过 3 款，就补查本地索引，帮助挑出最相关的 3 款。

## 首轮检索怎么选？

默认的「四路全量」同时查询向量、关键词混合索引、设备能力图谱和文本关系图谱。切换到「自适应 RAG」后，系统按下表从上到下匹配，命中第一条就确定首轮路径。选路不调用大模型。

| 问题特征 | 首轮检索 |
| --- | --- |
| 提到联动、兼容、组合等关系，或识别出多个型号 | 四路一起查 |
| 识别出单个型号 | 直接查正式目录，核对型号和能力 |
| 命中双击、用电量等能力词 | 查设备能力图谱（KG-RAG） |
| 其他自然语言需求 | 查本地索引（Vector + Hybrid） |

**最多补检一次。** 能力图谱查询失败、候选不足或合格商品超过 3 款时，补查本地索引。本地索引首轮查询失败，或目录有合格商品却没推荐结果时，补查文本关系图谱（LightRAG）。

补检后合并候选、去重，重新核对预算、型号、品名和能力，再按相关性排序。型号直查按目录顺序返回。设备具备某项能力，不能单凭这一点判定它能与另一台设备联动。

## 数据从哪里来？

采集小米商城商品和 MIoT 设备规格 → 关联型号并审核 → 发布目录快照 → 同步图谱、构建索引 → 开放问答。每次问答只使用所选版本的数据。

## 怎么看选路效果？

在「问答推荐」展开「调用链路」，查看选路理由、补检过程和商品筛选结果。在「评测中心」用相同版本、题集和参考答案分别运行两种策略，对比耗时、商品命中率和多设备场景的能力覆盖。

## 开发指南

[本地启动与配置](docs/guides/local-development.md) · [商品采集流程](docs/guides/mi-shop-collection-flow.md) · [路由规则源码](cmd/admin/adaptive.go) · [路线图](ROADMAP.md)

HomePilot 源码采用 MIT 许可。开发环境中的 Neo4j Enterprise 仅用于内部评估，使用前请阅读[许可与启动说明](docs/guides/local-development.md#启动开发数据库)。
