# HomePilot 各版本 RAG 流程与架构演进对比

> 本文按时间顺序梳理 HomePilot RAG 实验室从 `63e3f58`（V1 原型）到 `7599e8f`（V5 当前版）的 5 个演进阶段，逐版画出完整链路图，并从存储、计算、一致性、耗时与工程权衡五个维度做横向对比。
>
> 如需深入理解单一请求内部的分块、余弦相似度、BM25 公式与 RRF 融合手算过程，请搭配阅读 [HomePilot 检索耗时链路详解](./rag-retrieval-walkthrough.md)（该文档对应本文的 V3 版本 `50fbaee`）。文中所有实测数据均摘自 [ROADMAP.md](../../ROADMAP.md) 本机记录，各版本样本与口径不同，均已单独注明。

## 一、演进总览：五个版本依次解决了什么瓶颈

HomePilot 的 RAG 实验室围绕同一套「已审核采集预览」数据，用 5 个阶段把单次搜索从 **约 6--8 秒的冷启动现算**，演进为 **33--75 ms 的读写分离 + 事务队列自动同步架构**。

```text
V1 原型 (63e3f58)          每次搜索启 Python 子进程 + 加载 BGE + 全量编码文档       ~5–6 s
       │
       ▼  消除「重复编码文档」
V2 向量持久化 (9f491e5)     引入 Qdrant 复用文档向量；迁入 Docker + 耗时链路面板     ~6.5 s (仍每次加载模型)
       │
       ▼  消除「每次加载 BGE」
V3 常驻推理 (50fbaee)      FastAPI 单进程常驻内存，启动耗时与单次请求解耦           41–115 ms (9 步串行)
       │
       ▼  消除「每次查全库、扫索引、现算 BM25」
V4 读写分离 (cc430b5)      拆出独立建索引接口；Qdrant 存稠密+稀疏向量并分组召回      在线只查索引 + 核验命中哈希
       │
       ▼  消除「审核变更后手动重建」
V5 自动同步 (7599e8f)      PG 触发器 + rag_outbox 异步增量同步 + 队列/耗时观测       33–75 ms (读写彻底解耦)
```

| 版本 | 代表提交 | 核心变化 | 本机实测耗时（口径见各节） | 当时遗留的主要瓶颈 |
|---|---|---|---|---|
| **V1** | `63e3f58` | Go 调 Python 子进程，全量编码 + 内存算余弦与 BM25 | 约 5--6 s（2 题观察） | 每次搜索重复加载模型、重复编码全部商品 |
| **V2** | `9f491e5` / `c297d4d` / `9233e74` | Qdrant 持久化复用向量、迁入 Docker、加入 19 项耗时面板 | 6.55--6.79 s（Chrome 两次） | 文档向量已复用，但每次仍起进程加载 BGE（约 2.5 s） |
| **V3** | `50fbaee` | FastAPI 单进程常驻 BGE，Go 报 RSS，9 步串行检索 | 41.49--95.34 ms（3 次）/ 114.90 ms | 每次搜索仍查全库、全量扫向量 ID、现场重算 BM25 |
| **V4** | `cc430b5` | 分离 `/index` 与 `/search`，Qdrant 原生稠密+稀疏分组召回，Go 核验哈希 | 5 题 Top 5 与全量基准完全一致 | 审核或编辑商品后，需人工点击「构建索引」 |
| **V5** | `5c0eed8` / `7599e8f` | PostgreSQL 触发器 + `rag_outbox` 自动增量同步，前端展示状态与耗时 | 33.54--74.82 ms（5 题客户端） | 语料变化时仍重写整代 Qdrant 点；尚未接入 KG/LLM |

---

## 二、各版本完整流程与链路图解

### V1：每次请求冷启动 + 全量现算（`63e3f58`）

最初版本用于快速验证「纯向量 vs 混合检索」的召回效果。没有任何向量库，也没有常驻 Python 服务。

```text
用户输入问题
    │
    ▼
Go 后台：查询 PostgreSQL 全量已审核商品
    │
    ▼
Go 后台：exec 启动一次性 Python 进程（通过 stdin 传入全量商品 + 问题）
    │
    ├─→ 加载 PyTorch / Transformers / BGE 权重（每次冷启动）
    ├─→ 生成全部商品与能力分块文本
    ├─→ 对全部文本 + 问题执行 BGE 编码（全量重算）
    ├─→ 在内存中计算余弦相似度并按商品去重 ──→ Vector 排名
    ├─→ 在内存中现场统计 BM25 并按商品去重
    └─→ RRF 排名融合 ─────────────────────→ Hybrid 排名
    │
    ▼
Python 进程退出，Go 解析 stdout 返回前端
```

- **优点**：实现极简，所有计算基于同一份刚从数据库查出的数据，天然强一致。
- **问题**：即使数据一个字没改，每次点「开始对比」都要重新加载模型并把全部 200 多条文本再编码一遍，耗时约 5--6 秒。

---

### V2：Qdrant 持久化复用向量 + 耗时观测（`9f491e5` → `c297d4d` → `9233e74`）

这一阶段拆成三步演进：先用本地嵌入式 Qdrant 持久化向量（`9f491e5`），再把 Qdrant 独立成 Docker Compose 服务（`c297d4d`），最后加上浏览器端耗时链路抽屉（`9233e74`），把每一毫秒花在哪彻底可视化。

```text
用户输入问题
    │
    ▼
Go 后台：查询 PostgreSQL 全量已审核商品
    │
    ▼
Go 后台：exec 启动一次性 Python 进程
    │
    ├─→ 加载 BGE 模型（约 2.3–2.5 s，仍是最大开销）
    ├─→ 生成分块文本 + 用「模型指纹 + 文本」算确定性 UUID
    ├─→ 连接 Docker Qdrant (homepilot_bge_512)
    │     ├─ scroll 全量已有 ID，计算 missing / obsolete
    │     ├─ 仅编码缺失文本并 upsert，删除失效向量
    │     └─ exact=True 精确查询全部候选的余弦相似度
    ├─→ 按商品去重 ──→ Vector 排名
    ├─→ 内存现场计算 BM25 + RRF 融合 ──→ Hybrid 排名
    └─→ Python 进程退出
```

- **解决的问题**：调价、库存变动等不影响检索文本的操作不再触发重编码；重启服务后 209 个向量可全部复用。
- **耗时面板暴露的真相**：实测 6.55--6.79 秒的总耗时里，向量查询本身只有 7.30 ms，绝大部分时间全耗在「每次请求启动 Python 进程并加载 BGE」上。

---

### V3：FastAPI 单进程常驻推理（`50fbaee`）

把 Python 从「每次请求启停的子进程」改造成 Docker Compose 里的常驻 FastAPI 服务（`127.0.0.1:8000`）。模型加载与预热在容器启动时一次性完成（启动耗时约 2.72 s、BGE 内存增量 192.66 MB、进程总 RSS 505.4 MB），单次请求耗时直接下降近两个数量级。

```text
[容器启动时一次性执行]
加载 PyTorch/Transformers → 计算模型指纹 → 加载 BGE → 预热推理 → 连接 Qdrant → 就绪

[每次检索请求 · 9 步串行链路]
用户输入问题
    │
    ▼
01  PostgreSQL 全量取数                    (26.04 ms)
    │  HTTP POST（携带全量商品 JSON + 问题）
    ▼
02  Python 生成分块文本与 SHA-256 快照       (1.73 ms)
03  Qdrant scroll 检查全部向量 ID          (11.89 ms)
04  增量编码缺失文本并同步                  (0.01 ms)
05  问题 BGE 向量化                        (49.66 ms)
06  Qdrant exact=True 全量余弦查询          (4.52 ms)
07  Python 按商品去重 ──→ Vector 排名       (0.18 ms)
08  Python 内存现场计算 BM25                (1.72 ms)
09  RRF 排名融合 ──────→ Hybrid 排名       (0.05 ms)
```

- **解决的问题**：同等条件下（快照 `424744a7be`，查询 `xiaomi.switch.pro3`），三次串行耗时从 `8753.58 / 7028.05 / 6339.13 ms` 骤降至 `95.34 / 41.55 / 41.49 ms`。
- **遗留问题**：知识准备（01--04）和 BM25 统计（08）仍然绑在每次查询里。商品数量扩大后，每次查询都要查全库、传大 JSON、扫全量 ID、现算全库 IDF，扩展性受限。

---

### V4：读写分离 + Qdrant 原生双路分组索引（`cc430b5`）

把「构建索引」和「在线检索」彻底拆成两个独立接口，同时把 Qdrant 集合从只存稠密向量的 `homepilot_bge_512` 升级为混合索引集合 `homepilot_hybrid_v1`。

```text
【写入链路：手动构建索引】
POST /api/rag/index
    │
    ▼
Go：获取进程槽位 + 查询全量已审核商品 + SQL 内算每件商品证据 SHA-256 (versions)
    │  HTTP POST /index（products + versions）
    ▼
FastAPI HybridIndex.build → publish：
    ├─→ 生成分块文本，计算 snapshot 与 generation 标识（未变化则直接跳过）
    ├─→ 复用已有文本的 dense 向量，仅对新增文本调用 BGE 编码
    ├─→ 预计算全库 BM25 词表 (vocab)、IDF 与每条文本的 bm25 稀疏向量
    ├─→ 按 128 条分批写入新 generation 点（含 dense、bm25、doc 与 version payload）
    ├─→ 原子更新 id=0 manifest 指向新 generation
    └─→ 删除旧 generation 的衍生点

【读取链路：在线检索与核验】
POST /api/rag/compare
    │  HTTP POST /search（仅传 query + topK，不传任何商品数据）
    ▼
FastAPI HybridIndex.search：
    ├─→ 对问题加 BGE 检索指令并向量化
    ├─→ Qdrant query_points_groups(using="dense", group_by="product", limit=50)
    ├─→ 对问题分词并按 active manifest 的 vocab 构造稀疏向量
    ├─→ Qdrant query_points_groups(using="bm25", group_by="product", limit=50)
    └─→ 取两路商品并集做 RRF 融合，返回 Vector 与 Hybrid Top K（附带各商品 version）
    │
    ▼
Go：提取命中商品 ID 列表 → 仅按这几个 ID 查一次 PostgreSQL 实时算 SHA-256
    ├─→ 全部匹配 ──→ 返回 200 结果与分项耗时
    └─→ 任一变化 ──→ 返回 409「命中商品的审核状态或证据已变化，请重新构建索引」
```

- **解决的问题**：在线检索彻底摆脱全量取数、全量扫 ID 和现场算 BM25；商品去重下推到 Qdrant 原生分组查询；通过「先查索引、再核验命中商品哈希」兼顾速度与证据真实性。
- **验证精度**：在快照 `424744a7be` 上用 5 道题验证，双栏 Top 5 与旧版全量余弦 + Python BM25 基准完全一致，稀疏分数最大绝对误差仅为 `1.36e-6`。

---

### V5：事务 Outbox 自动增量同步 + 实验室观测（`5c0eed8` → `7599e8f`，当前最新版）

V4 虽然实现了读写分离，但审核或修改商品后仍需手动点「构建索引」。V5 引入 PostgreSQL 事务内 Outbox 队列与 Go 后台 Worker，并把索引快照、同步队列状态与构建耗时完整展示到实验室页面。

```text
【链路 A：手动全量构建】POST /api/rag/index
Go 持槽位 + PG 咨询锁(72199031) ─→ 查全量商品与哈希 ─→ FastAPI /index ─→ 原子切换 manifest

【链路 B：审核变更自动增量同步】watchRAG（每 3 秒）
catalog.collection_items 发生 INSERT / UPDATE / DELETE
    │  同事务触发器 rag_changed（过滤无实质变化更新）
    ▼
写入 catalog.rag_outbox（同 batch_id 合并排队，revision 自增，重置重试状态）
    │
    ▼
Go Worker（每 3 秒持 PG 咨询锁 72199031）
    ├─→ 拉取最多 100 个到期批次（batch_id + revision）
    ├─→ 仅查这批 batch_id 的最新商品与哈希（撤审或删除按缺席处理）
    ├─→ HTTP POST /sync 交给 FastAPI HybridIndex.sync：
    │     ├─ 比对变更批次 version，无实际变化直接返回 encoded=0
    │     ├─ 从当前索引 scroll 已有稠密向量，保留未变批次文档、替换变更批次文档
    │     ├─ 复用所有未变文本的向量，仅编码新增文本
    │     └─ 重算 BM25 稀疏向量并调用 publish 原子切换 generation
    └─→ 按 (batch_id, revision) 精确更新 outbox：
          ├─ 成功 (200) ──→ 写入 processed_at 与 duration_ms（旧任务不会覆盖新 revision）
          └─ 失败 ────────→ attempts+1，按 3 * 2^attempts（上限 300 秒）退避重试

【链路 C：在线检索与核验】POST /api/rag/compare
完全复用 V4 在线只读链路（仅传 query+topK → Qdrant 双路分组召回 → RRF → Go 核验命中哈希）

【链路 D：状态观测】GET /api/rag/index
Go 汇总 FastAPI 当前 manifest 统计 + 忙碌状态 + PostgreSQL rag_outbox 待处理/重试/最近同步耗时
```

- **解决的问题**：审核通过、修改资料或撤审后，索引在数秒内自动追平；同一批次高频编辑自动合并；即使 Go 进程重启，未处理批次仍安全留在数据库中继续同步；未执行 `002_rag_outbox.sql` 迁移时自动降级为「手动同步」模式，不影响实验室可用性。

---

## 三、核心维度横向对比

### 1. 架构与计算链路对比

| 维度 | V1 (`63e3f58`) | V2 (`9233e74`) | V3 (`50fbaee`) | V4 (`cc430b5`) | V5 (`7599e8f` 最新) |
|---|---|---|---|---|---|
| **Python 运行形态** | 每次请求启停子进程 | 每次请求启停子进程 | Docker FastAPI 常驻单进程 | Docker FastAPI 常驻单进程 | Docker FastAPI 常驻单进程 |
| **读写模式** | 读写一体（每次全算） | 读写一体（每次同步） | 读写一体（9 步串行） | 读写分离（手动建索引） | 读写分离（自动增量 + 手动全量） |
| **在线查询 PG 负载** | 查全量已审核商品 | 查全量已审核商品 | 查全量已审核商品 | 仅按命中 Top K ID 核验哈希 | 仅按命中 Top K ID 核验哈希 |
| **并发与互斥** | 无专门锁 | 进程内单槽 `ragSlot` | Go + FastAPI 单槽 | Go + FastAPI 单槽 | 单槽 + PG 咨询锁防手动/自动冲突 |

### 2. Qdrant 存储与检索算法对比

| 维度 | V2 / V3 (`homepilot_bge_512`) | V4 / V5 (`homepilot_hybrid_v1`) |
|---|---|---|
| **向量类型** | 仅 512 维稠密向量（Cosine） | `dense` 512 维稠密向量 + `bm25` 稀疏向量 |
| **Point Payload** | 无 payload，仅存纯向量 | 存 `product`、`generation`、`position`、`version` 与完整 `doc` |
| **版本管理** | 无世代概念，直接增删散点 | `id=0` 存 manifest（含 `revision`、`generation`、`vocab`、`stats`、`versions`），写完新代再原子切换并删旧代 |
| **BM25 计算时机** | 每次查询在 Python 内存现场统计全库词频与 IDF | 构建/同步时预计算为稀疏向量写入 Qdrant；查询时只对问题分词构造稀疏查询向量 |
| **向量查询方式** | `exact=True` 全量返回所有唯一文本得分 | `query_points_groups(group_by="product", group_size=1, limit=50)` 原生分组召回 |
| **商品去重位置** | Python 内存按 `doc["id"]` 取最高分 | Qdrant 服务端直接按 `product` 分组取组内最高分 |
| **RRF 候选范围** | 以全部向量召回商品为基数 | 取 `dense` Top 50 与 `bm25` Top 50 的并集（单靠关键词命中也可入榜） |

### 3. 数据一致性与变更响应对比

| 场景 | V1--V3（实时全量模式） | V4（手动索引模式） | V5（Outbox 自动同步模式） |
|---|---|---|---|
| **商品调价 / 库存变更** | 价格未入文本，不重编码，但仍走全量查库 | 不影响索引 | 触发器过滤非检索字段或同步时复用向量，无重编码 |
| **新增/修改能力声明** | 下次搜索立即生效 | 需手动点「构建索引」；未重建时检索命中旧版返 `409` | 触发器入队，约 3 秒内自动增量同步，未变文本复用向量 |
| **商品撤审或删除** | 下次搜索立即消失 | 检索命中已撤审商品时 Go 核验拦截返 `409` | 自动按缺席移除；同步追平前若被命中同样由 `409` 拦截 |
| **同步中途失败/重启** | 无队列概念 | 需用户重试构建 | 队列持久化在 PG，指数退避（3--300 s）自动重试，重启续跑 |

### 4. 本机实测数据对比（摘自 `ROADMAP.md`）

> 不同版本测试时的快照、题量和计时口径有差异，下表严格按原始记录标注口径，仅用于观察各阶段的数量级变化。

| 版本 | 实测快照与规模 | 测试方式与样本 | 实测耗时 |
|---|---|---|---|
| **V1** | `fc25268994`（101 商品 / 209 文本） | 浏览器人工查询 2 题 | 约 5--6 s（每次加载模型并全量重算） |
| **V2** | `424744a7be`（101 商品 / 246 文本 / 209 向量全复用） | Chrome 查询 `xiaomi.switch.pro3` 两次 | 6.55 s、6.79 s（其中加载 BGE 2497.44 ms，Qdrant 7.30 ms） |
| **V3** | `424744a7be`（同上，209 向量全复用） | `urllib` 串行查询 `xiaomi.switch.pro3` 3 次 | **95.34 / 41.55 / 41.49 ms**（同题改造前为 8753 / 7028 / 6339 ms）；容器启动 2720.59 ms，RSS 505.4 MB |
| **V3** | `424744a7be`（同上） | 浏览器单次请求完整 9 步链路 | **114.90 ms**（PG 取数 26.04 ms、检查索引 11.89 ms、问题编码 49.66 ms） |
| **V5** | `424744a7be`（同上） | 5 题各 1 次客户端请求至解析；重复构建索引 | 在线检索 **33.54--74.82 ms**；重复构建无新增编码，服务端耗时 **25.88 ms** |

---

## 四、关键工程权衡与当前边界

### 1. 为什么增量同步仍要重写整代 Qdrant 点？

BM25 的两个核心统计量 -- 平均文档长度 `avgdl` 和逆文档频率 `IDF` -- 都依赖**整个语料库的文档总数与词频分布**。只要增删了一条商品能力，其他未改动文档的 BM25 权重理论上都会随之微调。

因此 V5 采用了一种务实的折中方案：

- **昂贵的稠密向量（BGE 推理）完全复用**：从当前索引 `scroll` 出全部已有文本的 `dense` 向量，只对真正新增或改动的文本跑 BGE。
- **廉价的稀疏向量（BM25）整代重算**：在内存中重新统计全库 `vocab` 与 `IDF`，连同复用的 `dense` 向量一起写入新 `generation`，落盘后原子切换 `id=0` manifest。

这样既避开了最耗时的模型重复推理，又保证了任意时刻在线检索读到的都是**同一代、数学口径完全一致的 BM25 与稠密索引**，不会出现「新旧 IDF 混算」或「半截更新被读到」的问题。

### 2. 为什么在线检索还要回查 PostgreSQL？

一旦读写分离，索引就变成**最终一致**（存在数秒同步延迟或同步失败积压的可能）。在智能家居选品场景下，把已经撤审或修改过的设备能力当成有效证据展示给用户，比多花几毫秒回查更危险。

V4/V5 的做法是：**只对最终命中的 Top K 商品 ID 做一次轻量回查**，在 SQL 里重算每件商品证据 JSON 的 SHA-256，与索引里存的 `version` 逐一比对。不匹配就果断返回 `409`，用极小的数据库开销换取了强证据正确性。

### 3. 为什么代码里还保留旧版 `homepilot_bge_512` 的函数？

`rag/vector_index.py` 顶部仍保留着 V2/V3 的 `search()` 函数，`rag/compare.py` 也保留着全量内存版 `bm25()`。它们不再服务线上请求，而是作为**精确数学基准（Oracle）**：每次迭代索引结构或稀疏向量实现时，都可以用同一批商品跑离线对照，确保新版分组召回的 Top K 排名和分数误差可控（当前最大绝对误差 `1.36e-6`）。

### 4. 当前版本的已知边界与下一步

- **大库扩展边界**：当前 100--1000 级商品规模下，语料变更时重写整代 Qdrant 点的耗时很低；未来商品规模增长到数万级以上时，再考虑把 BM25 拆为独立可增量更新的倒排引擎或周期性批处理重算。
- **仍处于 Retrieval 阶段**：目前 5 个版本全部聚焦在「知识入库、索引同步、双路召回与证据核验」，尚未接入第二阶段的 **Neo4j KG-RAG**、第三阶段的 **LightRAG**，以及第四阶段的 **Reranker 精排、LLM 答案生成与批量评测**。

---

## 五、复习速查与代码入口

| 想看哪一部分 | 对应入口 |
|---|---|
| V3 九步耗时链路原理、公式与手算示例 | [rag-retrieval-walkthrough.md](./rag-retrieval-walkthrough.md) |
| Go 在线检索、手动构建、哈希核验与状态汇总 | [cmd/admin/rag.go](../../cmd/admin/rag.go) |
| Go 后台 Outbox 轮询、咨询锁、确认与指数退避 | [cmd/admin/rag_worker.go](../../cmd/admin/rag_worker.go) |
| PostgreSQL 触发器与 `catalog.rag_outbox` 迁移 | [db/migrations/002_rag_outbox.sql](../../db/migrations/002_rag_outbox.sql) |
| 分块规则、中文双字分词、旧版全量 BM25 基准 | [rag/compare.py](../../rag/compare.py) |
| `HybridIndex` 世代发布、向量复用、双路分组召回 | [rag/vector_index.py](../../rag/vector_index.py) |
| FastAPI 常驻生命周期、并发锁与 `/index` `/sync` `/search` | [rag/service.py](../../rag/service.py) |
| 实验室前端索引状态栏、构建按钮与对比展示 | [admin/src/RagLab.tsx](../../admin/src/RagLab.tsx) |
| 各版本阶段目标与原始实测记录 | [ROADMAP.md](../../ROADMAP.md) |
