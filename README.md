# HomePilot

本地智能家居导购项目。默认用 Docker Compose 启动 PostgreSQL 17、Qdrant 1.21.0、常驻 BGE 检索服务和 Neo4j Enterprise 2026.11.0，使用 Cypher 25 Graph Types。HomePilot 源码使用 MIT 许可，Neo4j 由 Docker 从官方镜像拉取，许可独立。

## 启动开发数据库

Docker 图服务仅用于内部评估。请先阅读 [Neo4j 评估协议](https://neo4j.com/legal-terms/software-eval-agreement/)。评估期通常从协议生效起算 30 天，具体以适用条款为准。不要用于生产、对外提供服务或在到期后继续使用。重新创建容器不会重置许可期限。

需要 Docker Compose v2、POSIX shell、OpenSSL 和 Go 1.26+。启动全部服务需按下文「RAG 实验室」准备本地模型。同意评估协议后，在仓库根目录执行。已有本地凭据时跳过第一行。

```sh
sh scripts/init-db-secrets.sh
NEO4J_ACCEPT_LICENSE_AGREEMENT=eval docker compose up -d --wait
```

日常启动全部服务只需第二行，启动 Neo4j 时需显式传入 `eval`。仅使用采集预览和审核时可执行 `docker compose up -d --wait postgres`。

| 服务 | 本机连接 | 数据库 / 用户 |
| --- | --- | --- |
| PostgreSQL 17 | `127.0.0.1:5432` | `homepilot` / `homepilot` |
| [检索服务状态](http://127.0.0.1:8000/status) | `127.0.0.1:8000` | FastAPI 单进程 |
| [Qdrant Dashboard](http://127.0.0.1:6333/dashboard) | `127.0.0.1:6333` | 集合 `homepilot_bge_512` |
| [Neo4j Browser](http://127.0.0.1:17474/) | `bolt://127.0.0.1:17687` | `homepilot` / `neo4j` |

初始化脚本仅补齐缺失的 `.secrets/postgres_password` 和 `.secrets/neo4j_auth`。保留凭据和命名卷。用 `docker compose stop` 停止服务，切勿执行 `down -v`，它也会删除 PostgreSQL 数据卷。

首次建立 PostgreSQL 业务表时，在确认目标为空的开发库后执行 `docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U homepilot -d homepilot < db/migrations/001_catalog.sql`。已有业务表无需重复执行。

启用 RAG 自动同步前，在已建业务表的本机开发库执行一次 `docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U homepilot -d homepilot < db/migrations/002_rag_outbox.sql`，然后重启管理后台并手动构建一次基线。迁移会给采集表新增事务内触发器，入队失败会使业务事务一同回滚。

### 初始化 Neo4j 图类型

确认目标实例上没有 `homepilot` 库后，仅首次执行 `sh scripts/init-graph.sh`。脚本通过 Go 驱动创建独立的 `homepilot` 库并应用图类型和索引。已有同名库时拒绝初始化。若中途中断，先检查图类型和索引，再单独处理未完成的步骤。旧版 Docker 的 `neo4j` 库和 Desktop 的图库均不会自动迁移。切换实例后需重新同步所需的已发布版本。

[图类型定义](db/neo4j/001_graph_type.cypher) 使用 Cypher 25，定义 6 类节点的复合主键、属性类型和 6 类有向关系的端点与属性。[索引脚本](db/neo4j/002_indexes.cypher) 增加按版本及技术型号查找的索引。图类型为开放模式，未声明的其他类型仍可写入，跨节点的版本一致性由同步程序维护。

在 Neo4j Browser 中执行 `CYPHER 25 SHOW CURRENT GRAPH TYPE;` 查看定义。手动执行 `ALTER CURRENT GRAPH TYPE SET` 会替换现有约束。后续变更应单独评审并用增量迁移。

### 可选的 Desktop 开发环境

遵守 [Desktop 单用户开发许可](https://neo4j.com/legal-terms/desktop-license/)。在运行初始化脚本、后台和同步工具的终端中执行 `export HOMEPILOT_GRAPH=desktop`，Compose 只需启动 PostgreSQL。切回 Docker 时执行 `unset HOMEPILOT_GRAPH` 并重启后台。

在 [Neo4j Desktop](https://neo4j.com/docs/desktop/current/installation/) 启动本地 Enterprise 2026.02 或更高版本实例（本项目使用 2026.11.0）。确认实例使用本机 Bolt 7687，管理员为 `neo4j`。不要预先创建 `homepilot` 库。仅浏览采集资料、审核和使用 PostgreSQL 预览无需启动 Neo4j。

将本地实例密码单独保存在 Git 忽略的 `.secrets/neo4j_desktop_password`，文件仅包含一行密码，权限设为 600。Desktop 模式不会读取 Docker 的 `neo4j_auth`。以下命令适用于 macOS 的 zsh，不回显密码且拒绝覆盖已有文件。

```zsh
(
  umask 077
  set -C
  read -rs 'graph_password?Neo4j Desktop password: ' || exit 1
  print
  [[ -n "$graph_password" ]] && print -r -- "$graph_password" > .secrets/neo4j_desktop_password
)
```

在 Desktop 新实例上按上节初始化图类型，已有 `homepilot` 库请跳过。

### 隔离测试

在专用临时 Neo4j 实例（本机 Bolt 27687，独立的 homepilot 库，同样的密码和图类型）上可执行以下写入测试。它会留下版本 -25 的测试记录，仅用于可丢弃的实例。

```sh
HOMEPILOT_ISOLATED=1 HOMEPILOT_GRAPH_FIXTURE=1 go test ./internal/catalog -run '^TestGraphTypeIntegration$' -count=1
```

## 采集小米商城商品

当前手动采集、后台定时采集、快照写入、数据库同步、自动关联与 RAG 更新的完整流程见[小米商城采集流程](docs/guides/mi-shop-collection-flow.md)。

在仓库根目录运行，基础采集只需 Go 1.26+ 和 Make。默认用 21 个关键词采集开关、传感器、照明、安防和家电等品类，按商城商品编号去重，达到 100 个规格时收完当前商品页即停止。实际数量随搜索结果变化。自选关键词或商品编号不受这个总量目标限制。每个词只检查商城第一页，最多取前 3 个名称匹配的商品页，再逐页展开颜色、款式等规格。

```sh
make collect-mi
# macOS 可选，需 Swift 编译器和 Vision，额外读取商品详情图片
make collect-mi OCR=1
# 只补齐已有快照的详情图 OCR，保留 snapshot.json 和报价
make backfill-mi
# 自选关键词或指定商城链接中的 product_id，使用单独的输出目录
make collect-mi KEYWORDS=智能开关,中枢网关 LIMIT=5 SHOP_OUT=.collector/shop-search
make collect-mi IDS=21006,15755 SHOP_OUT=.collector/shop-example
```

打开后台[商城采集](http://127.0.0.1:8090/#mi-shop)查看默认目录的最新快照。刷新页面只读取本地文件。成功采集会替换对应目录的 `snapshot.json`，按内容摘要保存的详情响应在同目录 `raw/` 下。不要与 MIoT 采集共用目录。关键词与编号不能同时指定，单关键词上限 20 个商品页。请求间隔至少一秒，不使用登录态；无匹配、限流、解析失败或整批无价时保留旧快照。

采集器使用小米商城公开网页使用的搜索和详情接口，接口结构可能变化。按 goods_id 去重，保留商品页、商城 SKU、系列描述 product_desc、商品图链接、采集时间、来源、内容摘要、售价及市场价（人民币分）。未提供的价格记为空，0 元保留。库存为未指定地址的接口提示，价格未计算额外服务、优惠券和地区补贴，均以实际下单为准。

协议线索来自标题和可选的本机 Vision OCR。开启后按页面顺序读取「商品详情」中的受信任商城 CDN 图片，跳过「价格说明」和「官方微信」。在 `ocr/<详情摘要>.json` 保留图片顺序、原图链接、图片摘要和识别全文。新采集仍会在快照中保留参数、网关要求和产品型号的线索片段。图片可能包含多个型号或条件限制，识别结果需要核实。

`make backfill-mi` 按 `SHOP_OUT` 下的 `snapshot.json` 和 `raw/` 补齐本地 OCR 文件，可用 `SHOP_SNAPSHOT` 指定同一原始资料目录对应的历史快照。此命令只补充缓存，不更新商城快照、审核数据或在线索引。首次运行需联网读取图片，按每秒最多一次请求限速。相同 URL 复用已缓存的识别结果，不重新下载。不同 URL 的相同内容复用图片摘要对应的文本。整页成功后才写入该页结果，失败可重复执行，成功的单张结果保存在 `ocr/cache/`。无字图片保留位置，检索时跳过。定时采集启用 OCR 时限时一小时。

工作台展示商城候选数量、报价与协议线索覆盖情况，可切换查看商城候选和国行商品的品类分布。配置本地数据库后，采集同步会自动入库，正式发布仍需人工操作。

## 采集 MIoT 设备目录

使用 Go 1.26 或更高版本，无需启动数据库或配置模型服务。默认从 [MIoT 目录](https://miot-spec.org/miot-spec-v2/instances?status=all) 提取全部 released 记录，按技术型号和完整规格 URN 区分版本。技术型号不能直接当作国行商品型号。

```sh
# 只更新全量目录
go run ./cmd/collector -out .collector/index

# 更新全量目录，并采集指定型号的所有已发布规格
go run ./cmd/collector -out .collector/example -models xiaomi.switch.pro3,xiaomi.motion.pir1

# 用同一目录的缓存离线重放
go run ./cmd/collector -out .collector/example -offline -models xiaomi.switch.pro3,xiaomi.motion.pir1

# 运行采集器测试
go test ./cmd/collector
```

默认输出目录为 `.collector/miot`。每次成功运行会替换该目录的 `snapshot.json`，其中 `devices` 是全量已发布目录，`details` 仅包含本次选中的型号。请为不同任务使用不同的 `-out`，不要并发写同一目录。指定 `-models '*'` 会逐条请求全部已发布规格，首次运行可能需要数小时。

原始目录和规格保存在 `raw/`。联网时重新获取目录，规格按完整 URN 与上游时间戳复用。单进程每秒最多发起一次请求，网络错误和 5xx 最多尝试 3 次。遇到限流、无效规格或缺失缓存时退出并保留上一份快照，已缓存的有效规格可供下次继续使用。采集时间取自本地原始文件的修改时间，复制缓存时请保留时间戳。

快照标记为 `pending`，包含来源、时间和 SHA-256。每条 `DECLARES` 关系由规格、服务实例、成员类型和成员编号定位，记录属性、事件或动作。它不能证明网关配对或米家自动化可用。采集结果仅供本地核对，不写入 PostgreSQL 或 Neo4j。

## 导入待审核区

运行 `go run ./cmd/importer` 将默认快照导入本地 PostgreSQL。可指定 `-dir .collector/example`。请保留同目录的 raw 文件，导入器会复核来源、哈希、目录和能力声明。每个规格及其原始详情组成一个内容批次，只审核商品映射，底层接口仅作技术资料。单条 SQL 原子写入，重复导入保留已有审核结果。此命令不会发布版本或写图。

## 本地管理后台

需要 Go 1.26+、Node.js 22.12+ 和运行中的本地 PostgreSQL。在仓库根目录执行

```sh
npm --prefix admin ci
npm --prefix admin run build
go run ./cmd/admin
```

打开 [工作台](http://127.0.0.1:8090/)。服务仅供个人本机使用，无登录系统，请勿通过代理暴露到公网。前端修改后重新构建。Go 服务从项目私有文件读取数据库密码，不发送给浏览器。

在[商品目录](http://127.0.0.1:8090/#devices)查看全部商品，点击「已关联」「未关联」「异常」筛选。异常可能与关联状态重叠。每个商城 goods_id 只入库一次，重新采集保留已审核信息。正常价格变化进入历史，异常报价保留待查。新商品可直接检索，正式发布前在商品详情核实资料。

### 自动关联技术型号

在「商品目录」直接关联、更换或解除技术型号。「商城采集」用于设置定时任务和查看采集记录。商品、价格和技术资料都会保留，后续采集不会自动绑回。已有人工绑定优先，解除不会改动已发布版本。

后台启动、采集同步和审核入库会补齐可唯一匹配的型号。默认目录下的 `make collect-mi` 在已配置本地数据库时也会同步型号。关联只识别技术型号，不自动审核商品、接口或发布。品名重复且无法区分时保留未关联。

`make run` 首次缺少中文型号库时尝试下载。`make collect-community` 可更新[中文 MIoT 产品库](https://home.miot-spec.com/)和 [XiaomiGateway3](https://github.com/AlexxIT/XiaomiGateway3/blob/master/DEVICES.md)。中文索引读取小米、米家两个关键词的公开分页结果。已有手填零售型号和社区对照有交集时可进一步限定型号。

需要核实具体规格时，可在「商品目录 → 详情 → 设备能力」查看 OCR 原图、社区原行和中文同名型号。在「技术资料」中仍可人工确认带接口明细的规格。OCR 近似字符只作提示。

启用 RAG 自动同步后，后台启动时和每轮结束 5 分钟后检查关联型号。缺少接口明细时从 MIoT 公开接口补采本地目录中对应的最新待审规格，保留原始来源，失败后下轮重试。关联、换绑、解绑及规格补采会更新本地检索快照。旧 LightRAG 图谱保留，新快照仍需另行确认付费构建。

未关联的 MIoT 规格集中在「技术资料」，按「有接口明细」和「仅目录索引」分组。原始规格不计入待审商品，采集预览仍可查看接口与来源。

也可直接在「技术资料」打开有明细的规格，点击「关联国行商品」，留空已有商品选择框以新建商品。核实品牌、名称、零售型号、来源和资料使用权限。确认通过后，商品会出现在商品目录，原始资料仍保留在详情中。审核结果单独保存为 binding，提交后不能从界面撤销。

审核商品时可补充人民币参考价和多项通信协议。每组信息需提供对应的 HTTPS 来源，留空显示「待核实」。价格按分保存，0 元与未填写分开处理。信息保存在商品映射记录中，可在「已通过」列表和详情查看，不自动写入发布版价格表、协议表或推断设备兼容性。

属性、动作和事件只提供技术提示。打开详情可以查看提示汇总和原始声明，不需要逐项审核。历史审核记录保留，已拒绝或撤销的声明仍被排除。发布时自动核对来源、内容摘要、接口标识和字段。缺少访问权限等未通过校验的声明留在采集区，不阻塞商品发布。接口声明不能证明价格、协议或设备兼容性。

「发布管理」为已审核商品生成完整快照。已审核商城商品的自动关联与人工选型同等生效，无需二次确认。按技术型号选取有明细的最新规格，随商品发布通过校验的声明。没有有效声明时仍可独立发布。已有人工审核绑定沿用指定规格。多款商品共享同一规格时，目录只保存一份声明，图谱分别连接到每款商品。换绑或解除关联只影响后续版本。

确认预览后填写发布说明。发布会切换 PostgreSQL 当前版本，保留历史。当前只支持此导入器生成的 MIoT 资料，重复规格、重复品牌型号或旧版证据缺失都会阻止发布，不推断协议和兼容关系。

预览有冲突时，点击「前往处理」打开对应商品。对于尚未发布且零售型号重复的商城商品，点击「修正发布资料」，核对参数原图，填写正确型号、协议和依据。若商品绑定了错误的 MIoT 规格，需勾选确认解除关联。保存后以独立商品重新检查，原规格的能力声明不再计入该商品。若关联正确，请保留并核对同组其他商品。

在版本记录点击「同步图谱」，或执行 `go run ./cmd/graph-builder` 同步当前版本，附加 `-version 1` 可指定历史版本。默认使用 Docker 的 `homepilot` 库和已有的版本化约束。同步只构建本期 MIoT 数据可证明的 OF_BRAND、DECLARES、CITES 关系，按版本合并并核对数量，失败后可重试，不会自动清空图数据库。

[知识图谱](http://127.0.0.1:8090/#graph) 可切换 KG-RAG、LightRAG 或并排对比。两侧分别选取设备和实体，不按名称自动合并。窄屏下两图上下排列。

LightRAG 读取当前检索快照的全量本地图谱。画布最多展示 3 跳，第 1 跳最多 6 个实体，后两跳每层最多 4 个。搜索中心实体，点击关联节点查看候选关系，再点「展开关系」切换中心，或返回上一级。「查看原文」按实体或关系引用的片段展示文本、商品和来源链接。浏览时核对商品版本，不调用大模型，不写入 Neo4j，不加载试跑图谱。抽取关系需结合原文核实。

KG-RAG 默认展示设备关系。每个型号取列表首份规格（采集预览按规格版本降序），优先以 `xiaomi.switch.pro3` 为中心。按双方共有的服务、成员类型和能力代码组合去重计数，排除设备基础信息。每段共享能力关系算 1 跳，默认展开 2 跳，可切换到 1 或 3 跳。每个型号仅展示一条最短路径，有多个同层前驱时优先选择与该型号共享能力更多的设备。点击节点可高亮整条路径、逐跳查看双方规格或切换中心。共享能力不代表兼容或联动。

切换到「单设备能力」可搜索规格、切换版本和能力类型，点击节点查看通道、权限与来源。采集预览来自 PostgreSQL，包含待审核资料，排除拒绝及撤销记录。正式视图从 Neo4j 读取所选 ready 版本的声明与证据，默认只选当前版本。没有可用的当前图时明确显示采集预览。图中每个声明按服务实例、成员类型和编号分别显示。

### RAG 实验室

默认返回 Top 10，可切换至 Top 3 或 Top 5。并排对比列头和商品详情中的 Hybrid (Vector+BM25+RRF) 表示用 RRF 融合向量检索与 BM25 的排名。

实验室读取 PostgreSQL 采集区，包含自动入库的商品。商品名称、SKU、商城规格 ID 和关联的技术型号可用于检索，自动匹配结果显示来源并标记待核实。自动关联和手动选型会从同型号有明细的最新可用规格读取待审及已通过的 MIoT 声明，排除已拒绝、已撤销的记录。正式审核绑定仍只读取绑定批次的已通过声明。没有发布版本也能运行。查询只读。手动构建索引时会同时写入 Neo4j 预览图，不发布商品。

将本地 bge-small-zh-v1.5 的分词器、配置和 model.safetensors 放在项目根目录下的 `.models/bge-small-zh-v1.5/`，Docker 只读挂载。无需在宿主机安装 Python 推理环境。首次构建会下载镜像和依赖，模型仅从本地加载。

```sh
docker compose up -d --wait postgres
make run
```

检测到模型权重时，`make run` 自动构建并等待 `rag` 和 Qdrant 就绪，再启动 Go 管理后台。没有权重时仍可启动采集和审核页面。单独启动或更新检索服务可运行 `docker compose up -d --build --wait rag`。更换模型文件后执行 `docker compose restart rag` 重新加载。退出 Go 后容器保持运行，可用 `docker compose stop rag` 释放模型内存。

打开 [RAG 实验室](http://127.0.0.1:8090/#rag)，首次打开「索引与图谱管理」并点击「仅构建本地索引」，再选择示例点击「开始对比」。Go 的 `POST /api/rag/index` 从 PostgreSQL 读取审核快照并调用 FastAPI 的 `POST /index`。`POST /api/rag/compare` 只向 `POST /search` 传问题与 Top K，返回前批量核对三栏命中商品的审核资格和证据摘要。证据过期返回 409，请等待自动同步或重新构建。内部服务仅绑定主机回环地址，POST 需要 `X-HomePilot: admin` 请求头。`GET /health` 检查进程就绪，`GET /status` 查看启动数据，`POST /embed` 编码文本。

勾选要显示的检索列。并排对比时，悬停或用键盘聚焦商品，可高亮其他列中的同款。切换「排名矩阵」可按商品查看各路名次，点击数字查看原文与证据。切换视图和选列只改变展示，不重复查询。

#### 可选的 LightRAG 建图

在仓库根目录准备独立的 Python 3.11 环境，并将 DeepSeek 密钥保存在本地已忽略的 `.secrets/deepseek_api_key`。只需首次安装依赖。

```sh
uv venv --python 3.11 .rag/venv
uv pip install --python .rag/venv/bin/python -r rag/requirements-light.txt
PYTHONPATH=rag .rag/venv/bin/python -B -m unittest discover -s rag/light_tests
```

在「索引与图谱管理」中打开默认关闭的「DeepSeek 抽取」，可先点击「选 10 款试跑」。默认预选前 10 款，可按名称或型号替换。确认后仅处理选中的 10 款，逐款展示分片数、抽取和合并请求次数、总请求数与耗时。合并计入触发它的商品，请求数按发起次数统计。试跑结果单独保存在 `.rag/light-trials/<snapshot>/`，同组选品和版本可复用缓存，不更新全量索引，也不参与「开始对比」。

首次建图或需要处理全部商品时，点击「全量构建 LightRAG」并确认费用。本地索引构建成功后，独立进程按本次全量商品快照逐款处理，将名称、型号、规格、商城描述与 OCR 片段交给 `deepseek-flash` 抽取和合并，向量由本地 BGE 生成。候选图保存在 `.rag/light/<snapshot>/`，不写入业务图谱。相同快照重跑复用已完成商品。

审核或换绑后，等本地索引同步完成，点击「增量构建 LightRAG」免费预览。系统选择商品版本匹配最多的完整图谱。解除绑定可能同时移除旧规格文档和新增商城文档。检查清单后开启 DeepSeek 抽取并确认费用。分片数仅估算抽取量，共享实体和关系合并还可能产生额外费用。预览过期时需重新确认。

增量构建只处理 LightRAG，在副本中清除旧文档贡献、插入变更商品并核对证据。成功后保存为新快照，保留旧图谱。每款清理或写入成功后保存本地断点。失败后重新预览并确认付费，同一基线与商品快照会从未完成步骤继续。完整模型响应按请求缓存，连接异常时最多自动重试 2 次，未收到响应的请求仍可能重复计费。断点和缓存保存在 `.rag/light/.resume-*`，成功发布后自动清理。没有可复用图谱时不会自动改为全量构建。KG-RAG 预览图随本地索引自动同步，也可点击「仅构建本地索引」手动补建。

页面通过 `GET /api/rag/light` 读取当前后台进程最近一次任务的进度。关闭页面不停止任务，重启后台会丢失进度显示。自动同步和「开始对比」均不调用 DeepSeek，建图完成后「开始对比」将 KG-RAG 与 LightRAG 并排展示。LightRAG 使用同一快照，以原问题作为高、低层关键词，通过本地 BGE 执行 hybrid 图检索，按证据片段首次出现顺序去重到商品，最多展示 Top K 款。只展示与片段来源一致的候选关系，商品版本不一致时跳过该栏。耗时含独立进程启动、加载图谱和核验。


#### 在 Neo4j Desktop 查看 LightRAG

连接 `bolt://127.0.0.1:17687`，选择独立数据库 `homepilot-light`。首次配置新实例时，确认该库名未占用，在 `system` 中执行以下语句，然后切到新库执行 [LightRAG 唯一约束](db/neo4j/light_constraints.cypher)。管理后台不会自行建库。

```cypher
CREATE DATABASE `homepilot-light` WAIT 60 SECONDS;
```

后台启动时补同步已有完整快照，全量或增量任务成功后立即同步，每分钟检查遗漏并重试失败项。10 款试跑和未完成任务不参与。同步只读本地 GraphML、商品清单、处理状态和分片证据，不调用模型。每份图在一个事务内写入，历史版本保留，相同快照和图内容重复同步不会增加节点。查看后台日志可核对同步状态。

`LightSnapshot` 保存快照、构建时间和计数，`LightEntity` 保存实体名称、类型和描述，`RELATED` 保存关键词、权重和描述。实体和关系的 `sourceIds` 指向原始分片。原图无向，Neo4j 中的存储方向不表示因果或控制关系。以下查询只看最近完成的 LightRAG 图，可能早于当前商品索引。

```cypher
MATCH (s:LightSnapshot)
WITH s ORDER BY s.builtAt DESC LIMIT 1
MATCH (a:LightEntity)-[r:RELATED]->(b:LightEntity)
WHERE r.revision = s.revision
RETURN a, r, b LIMIT 100
```

#### KG-RAG 能力证据

按上文初始化本机 Neo4j 后，点击「仅构建本地索引」，再试「我想双击控制灯光，XMQBKG05LM 支持吗？」。页面展示目标商品在纯向量、BM25 和 Hybrid 中的实际名次。图谱按「双击」查询能力，零售型号不参与图谱筛选，需对照同一商品的声明。

同一批商品以快照派生的负版本号写入 `homepilot`，与正版本发布图隔离。重复构建复用同一版本，历史预览图保留。Outbox 更新 Qdrant 后，在最后一批核对完整商品版本清单，为非空快照构建 KG-RAG 预览图。版本不一致或建图失败时保留任务重试。升级时需重新构建 rag 镜像、重启管理后台，并点击一次「仅构建本地索引」为已有商品建立基线。Neo4j 缺失或不可用时前两栏仍可查询。

KG-RAG 栏与耗时抽屉会显示本次查询路径。型号按带点的 MIoT 技术型号精确匹配，忽略大小写，每次指定一个起始型号。能力条件沿用中文别名及对应英文代码。

| 查询示例 | 图谱行为 |
|---|---|
| `xiaomi.switch.pro3` | 展示该型号的商品和全部可用声明，按能力分组，展开查看各通道证据。 |
| 双击和用电量 | 按命中能力数排序，同分优先 Hybrid 前 K 名的顺序，每项能力展示一条声明。 |
| `xiaomi.switch.pro3` 支持双击吗 | 在指定型号内核验能力。未找到声明时显示未知。 |
| 与 `xiaomi.switch.pro3` 有相同能力的其他设备 | 沿共享能力查找其他型号，排除设备基础信息，按共享能力数排序，展示两端证据。可以附加双击等条件。 |

试试「我已有 xiaomi.switch.pro3，想再买个开关，哪款和它的功能最相似？」。四路排名并排展示，点击 KG-RAG 商品卡片，在「关系图谱」和「原始证据」间切换，核对共享能力和两端规格。

关联扩展以服务、成员类型和能力代码三者相同为准。结果按商品展示，同一型号可能对应多件商品。查询按关键词识别意图，未解析否定和复杂逻辑，不能据此确认兼容性。

启动时，`docker compose logs rag` 和 Go 的 `slog` 输出 BGE 加载与预热前后的常驻内存（RSS）差值、模型参数字节数和启动后 Python 进程总 RSS。单位 MB 为 1,000,000 字节。差值含分词器、运行时分配及预热开销，进程总量还包含 PyTorch 等依赖。均为启动时采样，不代表运行峰值。

商城资料按入库时保存的原始响应摘要和 goods_id 匹配。关联 MIoT 时只读取已审核关联且来源一致的商品。请保留默认商城目录的历史 `raw/` 和 `ocr/` 资料。补充 OCR 文件不会触发数据库的变更队列，切换新版服务后请重新构建索引。构建、增量同步和查询核验共用同一套证据摘要，资料过期时需重建，原始文件缺失、摘要不符或图片顺序异常时拒绝使用。

每个商品生成一条基础文本，每项能力另生成一条带商品标识的文本。系列描述和详情图识别文本按来源单独切片，同一商品的相同文本只保留首处。每段最多 320 字符，长文本相邻段重叠 40 字符。实验室标注资料类型和原图序号。系列资料仅供 Vector 和 Hybrid 检索，不作为单个 SKU 的能力、协议或联动证明，也不新增图谱关系。

部分能力附有中文检索别名，仅供匹配。两路各自按商品保留得分最高的文本，Vector 按 BGE 向量余弦相似度排序，Hybrid 用 RRF 合并向量和 BM25 排名（常数 60）。BM25 使用中文相邻双字和完整英文型号，无命中时不贡献分数。并列时保留向量次序。检索只展示候选与来源，不生成购买建议。

检索容器通过 Compose 内网 `qdrant:6333` 访问 Qdrant。打开 [Dashboard](http://127.0.0.1:6333/dashboard) 查看集合，或通过 [readyz](http://127.0.0.1:6333/readyz) 检查服务。该开发服务没有配置认证，只绑定主机回环地址，请勿对外开放。

Docker 命名卷 `qdrant_data` 保存 `homepilot_hybrid_v1`。每条文本存储商品 ID、证据、版本、Dense 和 BM25 Sparse 向量。相同文本共享编码计算，首次构建可复用旧集合 `homepilot_bge_512` 的向量。构建写完后才切换快照。更换模型或分词器需重建。价格不参与检索。

管理后台每 3 秒从 `catalog.rag_outbox` 取最多 100 个到期批次，只向内部 `POST /sync` 传这些批次的最新审核证据。撤审或删除按缺席处理。相同批次合并排队，旧任务不能确认新版本，失败按 3 至 300 秒退避。未迁移时仍可手动构建。停掉 Go 后队列保留，重启继续。

无证据变化时跳过索引写入。有变化时只编码新文本，但 BM25 的平均长度和词频取决于整个语料，后台需读取当前 Qdrant 快照并重写全部点，切换后回收上一版派生缓存。当前仍适合小规模实验。构建与查询共用单进程锁，忙时返回 429。

两路各取最多 50 个商品，每个商品保留最强证据，候选并集参与融合，单路命中只计该路的分数。候选截断、近似检索及浮点并列可能导致与全量精确基准的排名差异。Vector 耗时包含问题编码和分组查询，Hybrid 展示额外的稀疏查询与融合开销，均不含 PostgreSQL 核验和浏览器耗时。后续阶段见 [路线图](ROADMAP.md)。

实验室「检索索引」通过 `GET /api/rag/index` 显示活动快照、商品数、文本数、独立向量数和同步队列。「刷新状态」只读，查询或构建后也会刷新。重试中属于待处理批次。最近同步显示队列中最近一次成功处理的时间及该批次组的取数与服务调用耗时。手动构建显示 Go 总耗时、取数、索引服务和图谱耗时。

结果栏分别展示向量阶段、Hybrid 新增的 BM25 与 RRF 阶段、图查询阶段。点击顶部「耗时链路」查看完整请求各环节的耗时、占比及最慢环节。抽屉顶部可按完成时间和 Top K 回看记录。「图谱调用过程」展示驱动、事务、快照核对、路径查询、记录读取和结果整理等实际执行步骤，以及能力数、返回商品数、声明数和 Hybrid 前 K 名之外的商品数。图谱子步骤已计入图谱总耗时。耗时由 Go 端测量，包含通信和驱动处理。旧记录只展示当时采集的阶段。总耗时从浏览器发起请求算到响应解析完成，不含页面渲染。展开「服务启动」可查看一次性初始化耗时与内存，启动时间不计入本次检索。旧版记录保留原计时口径。检索服务通信与处理、Go 其他处理和传输解析为各层总时间减去内部计时的差额，不能当作单独测得的网络延迟。分项显示时有四舍五入。

历史按浏览器和站点地址（含端口）保留最近 20 次，记录时间、Top K、模型、快照摘要、向量数量及分段耗时，不保存问题原文和召回内容。失败时仅记录时间、Top K 和总耗时。禁用浏览器存储时只能在本页回看。

本地开发测试使用 Python 3.11。已有虚拟环境时跳过第一行。

```sh
uv venv --python 3.11 .venv
uv pip install -r rag/requirements.txt
.venv/bin/python -B -m unittest discover -s rag
go test ./cmd/admin -run 'TestRAG|TestLocalOnly'
```

### 本地验证

运行 `go test ./...` 和 `go vet ./...`。跨库只读核对仅在已准备好的隔离测试环境运行，需两个已同步版本，PostgreSQL 和 Neo4j 分别映射到本机 25432 和 27687，认证方式与本地开发库一致。仅为测试命令设置 `HOMEPILOT_ISOLATED=1 go test ./internal/catalog -run TestIsolatedGraphVersions -count=1`。该环境变量也会让命令行工具和后台切到上述隔离端口，不要全局设置。
