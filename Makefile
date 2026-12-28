# 在仓库根目录运行 make 查看用法。
BIN_DIR ?= bin
PORT ?= 8090
OUT ?= .collector/make
MODELS ?=
OFFLINE ?= 0
SHOP_OUT ?= .collector/mi-shop
SHOP_SNAPSHOT ?= $(SHOP_OUT)/snapshot.json
LIMIT ?= 3
OCR ?= 0
export PORT OUT MODELS OFFLINE SHOP_OUT SHOP_SNAPSHOT KEYWORDS IDS LIMIT

.PHONY: help build frontend admin collector importer graph-builder collect import run mi-shop shop-sync collect-mi backfill-mi sync-shop collect-community

help:
	@printf '%s\n' \
	  'make build    编译全部 Go 命令和管理后台前端' \
	  'make collect  编译采集器并更新 MIoT 目录，默认输出到 .collector/make' \
	  '              MODELS=xiaomi.switch.pro1,xiaomi.switch.pro2 同时采集指定型号详情' \
	  '              MODELS="*" 采集全部详情，首次可能需要数小时' \
	  '              OUT=目录 指定快照位置，OFFLINE=1 使用已有缓存' \
	  'make collect-mi  采集小米商城，KEYWORDS=智能开关 或 IDS=21006，OCR=1 启用 macOS 本地识图' \
	  'make backfill-mi  按现有商城快照补齐详情图 OCR 缓存，保留快照' \
	  'make sync-shop   对比最新商城快照：新商品留待审核，已有商品仅记录价格变化历史' \
	  'make collect-community  更新 XiaomiGateway3 与中文 MIoT 型号库' \
	  'make import   把 OUT 中的快照导入 PostgreSQL 待审核区' \
	  'make run      构建前后端并启动管理页面，默认 PORT=8090，需先启动 PostgreSQL，有本地模型时自动启动 RAG 服务'

build: admin collector importer graph-builder mi-shop shop-sync frontend

admin collector importer graph-builder mi-shop shop-sync:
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
	@test -s .collector/community/miot-names.json || python3 scripts/miot-names.py || echo "中文型号库暂不可用，跳过自动关联"
	@if [ -f .models/bge-small-zh-v1.5/model.safetensors ]; then docker compose up -d --build --wait rag; fi
	"$(BIN_DIR)/admin" -port "$$PORT"

collect-mi: mi-shop shop-sync
ifeq ($(OCR),1)
	swiftc scripts/mi-shop-ocr.swift -o "$(BIN_DIR)/mi-shop-ocr"
else ifneq ($(OCR),0)
	$(error OCR 仅支持 0 或 1)
endif
	"$(BIN_DIR)/mi-shop" -out "$$SHOP_OUT" -keywords "$$KEYWORDS" -ids "$$IDS" -limit "$$LIMIT" $(if $(filter 1,$(OCR)),-ocr)
	@if [ "$$SHOP_OUT" = ".collector/mi-shop" ] && [ -f .secrets/postgres_password ]; then "$(BIN_DIR)/shop-sync" -models-only -dir "$$SHOP_OUT"; fi

backfill-mi: mi-shop
	swiftc scripts/mi-shop-ocr.swift -o "$(BIN_DIR)/mi-shop-ocr"
	"$(BIN_DIR)/mi-shop" -out "$$SHOP_OUT" -ocr -backfill "$$SHOP_SNAPSHOT"

sync-shop: shop-sync
	"$(BIN_DIR)/shop-sync" -dir "$$SHOP_OUT"

collect-community:
	python3 scripts/miot-names.py
	mkdir -p .collector/community
	curl -fsSL https://raw.githubusercontent.com/AlexxIT/XiaomiGateway3/master/DEVICES.md -o .collector/community/xiaomi-gateway3-devices.md
