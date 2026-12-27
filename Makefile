# 在仓库根目录运行 make 查看用法。
BIN_DIR ?= bin
PORT ?= 8090
OUT ?= .collector/make
MODELS ?=
OFFLINE ?= 0
export PORT OUT MODELS OFFLINE

.PHONY: help build frontend admin collector importer graph-builder collect import run

help:
	@printf '%s\n' \
	  'make build    编译全部 Go 命令和管理后台前端' \
	  'make collect  编译采集器并更新 MIoT 目录，默认输出到 .collector/make' \
	  '              MODELS=xiaomi.switch.pro1,xiaomi.switch.pro2 同时采集指定型号详情' \
	  '              MODELS="*" 采集全部详情，首次可能需要数小时' \
	  '              OUT=目录 指定快照位置，OFFLINE=1 使用已有缓存' \
	  'make import   把 OUT 中的快照导入 PostgreSQL 待审核区' \
	  'make run      构建前后端并启动管理页面，默认 PORT=8090，需先启动 PostgreSQL'

build: admin collector importer graph-builder frontend

admin collector importer graph-builder:
	go build -o "$(BIN_DIR)/$@" ./cmd/$@

frontend:
	@if [ ! -x admin/node_modules/.bin/vite ] || [ ! -x admin/node_modules/.bin/tsc ] || \
	    [ admin/package-lock.json -nt admin/node_modules/.package-lock.json ]; then \
		npm --prefix admin ci; \
	fi
	npm --prefix admin run build

collect: collector
	@case "$$OFFLINE" in \
	  0) set -- ;; \
	  1) set -- -offline ;; \
	  *) echo 'OFFLINE 仅支持 0 或 1' >&2; exit 2 ;; \
	esac; \
	"$(BIN_DIR)/collector" -out "$$OUT" -models "$$MODELS" "$$@"

import: importer
	"$(BIN_DIR)/importer" -dir "$$OUT"

run: admin frontend
	"$(BIN_DIR)/admin" -port "$$PORT"
