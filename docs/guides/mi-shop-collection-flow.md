# 小米商城采集流程

> 本文记录当前实现。商城采集只产生本地采集快照与 PostgreSQL 采集记录。正式发布仍由独立审核发布流程负责。

## 主流程

![小米商城采集流程图](mi-shop-collection-flow.svg)

## 触发入口

手动采集使用 `make collect-mi`。默认读取 Makefile 中的 `KEYWORDS`、`IDS`、`LIMIT` 和 `SHOP_OUT`。`KEYWORDS` 与 `IDS` 不能同时使用。自定义 `SHOP_OUT` 用于隔离采集，不会由 Makefile 自动运行 `shop-sync`。

管理后台的「商城采集」保存每日执行时间、每品类上限、关键词和 OCR 选项。默认不开启定时任务。启用后，后台在本机时区到点启动 `bin/mi-shop`，一次只运行一个任务。OCR 任务最长运行一小时，未启用 OCR 时限时十分钟。运行状态和最近 30 次记录分别保存在默认采集目录的 `runs.json` 与 `schedule.json`。

## 快照与采集资料

采集器按 `goods_id` 去重，默认关键词模式最多采到约 100 个商品规格，并在当前商品页全部款式采完后停止。每个关键词最多检查商城第一页，再挑最多 3 个名称匹配的商品页。结果包含商品名称、SKU、详情描述、图片链接、价格、来源和采集时间。

成功批次先保存原始详情响应到 `raw/`，再将完整快照写入同目录临时文件并重命名为 `snapshot.json`。无匹配、请求限流、解析失败、上下文取消或整批没有价格时，采集失败并保留旧快照。

开启 `OCR=1` 或后台 OCR 后，按商品详情图片顺序运行 macOS Vision。OCR 资料记录图片位置、原图 URL、图片摘要和全文。OCR 失败会使该采集任务失败，避免把部分识别结果混入完整快照。OCR 是检索与人工核对线索，不直接确认型号、协议或兼容性。

## 数据库同步与自动关联

后台定时采集成功后，管理后台从默认 `snapshot.json` 调用 `SyncCollection`。命令行 `make collect-mi` 仅在使用默认目录且存在 `.secrets/postgres_password` 时接着运行 `shop-sync`。也可单独运行 `make sync-shop`。数据库连接失败或同步出错会记录任务失败，快照文件仍保留供排查或重试。

首次出现的商城商品按 `goods_id` 自动写入 `shop_product`，状态为 `pending`。这表示已采集、可在商品目录查看，不代表资料已经审核或发布。后续采集不会覆盖既有商品审核内容。

同步报价时按采集时间处理新观测。普通价格变化加入价格历史，剧烈涨跌或报价突然缺失会留下待核实异常。自动型号关联结合商品名、SKU、OCR 线索、中文产品库及本地 MIoT 型号，只有唯一且符合品类等条件时才关联。既有人工关联优先。解除后会记录撤销，重复采集不会自动恢复该关联。

## RAG 与发布边界

采集表变更通过 PostgreSQL Outbox 通知索引 Worker。RAG 检索可以使用自动入库商品的名称、SKU、商城编号、描述、OCR 和关联来源，并标明自动匹配及待核实状态。自动关联与手动选型可带入同型号的待审及已通过声明，排除已拒绝或撤销的记录。后台自动补采缺少的规格明细，规格变更会将关联商品重新加入同步队列。正式审核绑定仍只使用对应批次的已通过声明。

正式发布仍需单独核验商品资料与设备能力。采集成功、自动型号匹配、RAG 命中都不会自动生成或切换正式发布版本。

## 代码入口

| 环节 | 入口 |
| --- | --- |
| 手动命令与默认同步条件 | `Makefile` 的 `collect-mi`、`sync-shop` |
| 商城搜索、详情解析、快照写入 | `cmd/mi-shop/main.go` |
| 图片 OCR 和历史快照补齐 | `cmd/mi-shop/ocr.go` |
| 后台定时配置、触发、进度与任务记录 | `cmd/admin/schedule.go` |
| 商品入库、报价同步和异常判定 | `internal/catalog/intake.go`、`internal/catalog/price_sync.go` |
| MIoT 自动关联与解除保护 | `internal/catalog/auto_model.go`、`internal/catalog/association.go` |
| PostgreSQL 采集区同步命令 | `cmd/shop-sync/main.go` |
| 商品目录界面 | `admin/src/Catalog.tsx` |
| RAG 数据集及索引同步 | `cmd/admin/rag.go`、`cmd/admin/rag_details.go` |
