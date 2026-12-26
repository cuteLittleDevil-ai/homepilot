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
