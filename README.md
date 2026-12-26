# HomePilot

本地智能家居导购项目。当前 Docker Compose 仅启动 PostgreSQL 和 Neo4j，不包含应用、业务表或设备数据。

## 启动开发数据库

在装有 Docker Compose v2、POSIX shell 和 OpenSSL 的环境中启动 Docker，进入仓库根目录执行

```sh
sh scripts/init-db-secrets.sh
docker compose up -d --wait
docker compose ps
```

| 服务 | 本机连接 | 数据库 / 用户 |
| --- | --- | --- |
| PostgreSQL 17 | `127.0.0.1:5432` | `homepilot` / `homepilot` |
| Neo4j 5.26 Community | `bolt://127.0.0.1:17687` | `neo4j` / `neo4j` |

打开 [Neo4j Browser](http://127.0.0.1:17474/)，连接时指定上表的 Bolt 地址，避免误连 Desktop 的 7687 端口。两个服务仅绑定本机回环地址。

脚本首次运行在私有目录 `.secrets/` 生成两个独立密码，再次运行保留原文件。PostgreSQL 使用 `postgres_password` 文件内容，Neo4j 使用 `neo4j_auth` 文件中 `neo4j/` 后的部分。请在本机安全查看，勿提交、分享或打印到日志。

执行 `docker compose down` 可停止服务并保留两个独立命名卷。再次启动执行 `docker compose up -d --wait`。保留密码文件并妥善备份，重新生成文件不会重置已有数据库的密码。不要使用 `down -v`，该选项会删除数据卷。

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

运行 `go run ./cmd/importer` 将默认快照导入本地 PostgreSQL。可指定 `-dir .collector/example`。请保留同目录的 raw 文件，导入器会复核来源、哈希、目录和能力声明。每个规格及其原始详情组成一个内容批次，规格和能力分别审核。单条 SQL 原子写入，重复导入保留已有审核结果。此命令不会发布版本或写图。

## 本地管理后台

需要 Go 1.26+、Node.js 22.12+ 和运行中的本地 PostgreSQL。在仓库根目录执行

```sh
npm --prefix admin ci
npm --prefix admin run build
go run ./cmd/admin
```

打开 [工作台](http://127.0.0.1:8090/)。服务仅供个人本机使用，无登录系统，请勿通过代理暴露到公网。前端修改后重新构建。Go 服务从项目私有文件读取数据库密码，不发送给浏览器。

在「设备目录」核对规格与来源，进入「审核中心」录入国行商品映射和审核意见。商品映射作为单独的 binding 条目保存，不覆盖原始资料。能力声明可按页勾选审核，允许先于商品映射审核。遇到不确定信息可保留待审核。当前仅允许处理 pending 条目，审核后不能从界面撤销，提交前请核对所选条目。

「发布管理」对已核实国行映射、全部能力处理完毕且至少一条能力通过的 MIoT 规格生成完整快照。确认预览后填写发布说明。发布会切换 PostgreSQL 当前版本，保留历史。当前只支持此导入器生成的 MIoT 资料，重复规格、重复品牌型号或旧版证据缺失都会阻止发布，不推断协议和兼容关系。

在版本记录点击「同步图谱」，或执行 `go run ./cmd/graph-builder` 同步当前版本，附加 `-version 1` 可指定历史版本。使用本地 Bolt 17687 端口和已有的版本化约束。同步只构建本期 MIoT 数据可证明的 OF_BRAND、DECLARES、CITES 关系，按版本合并并核对数量，失败后可重试，不会自动清空图数据库。

「知识图谱」可搜索规格、切换版本和能力类型，点击节点查看通道、权限与来源。采集预览来自 PostgreSQL，包含待审核资料，排除拒绝及撤销记录。正式视图从 Neo4j 读取所选 ready 版本的声明与证据，默认只选当前版本。没有可用的当前图时明确显示采集预览。图中每个声明按服务实例、成员类型和编号分别显示。

### 本地验证

运行 `go test ./...` 和 `go vet ./...`。跨库只读核对仅在已准备好的隔离测试环境运行，需两个已同步版本，PostgreSQL 和 Neo4j 分别映射到本机 25432 和 27687，认证方式与本地开发库一致。仅为测试命令设置 `HOMEPILOT_ISOLATED=1 go test ./internal/catalog -run TestIsolatedGraphVersions -count=1`。该环境变量也会让命令行工具和后台切到上述隔离端口，不要全局设置。
