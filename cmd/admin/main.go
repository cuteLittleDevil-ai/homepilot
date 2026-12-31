package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type server struct {
	db      *pgxpool.Pool
	sched   *collectorScheduler
	autoRAG bool
}

func adminEndpoints(port int) (listen, originHost, retrieval string) {
	originHost = fmt.Sprintf("127.0.0.1:%d", port)
	if os.Getenv("HOMEPILOT_COMPOSE") == "1" {
		return fmt.Sprintf("0.0.0.0:%d", port), originHost, "http://rag:8000"
	}
	return originHost, originHost, "http://127.0.0.1:8000"
}

func main() {
	port := flag.Int("port", 8090, "HTTP port")
	seed := flag.Bool("seed", false, "initialize the bundled catalog in a fresh Compose deployment")
	flag.Parse()
	listen, addr, retrieval := adminEndpoints(*port)
	ragURL = retrieval
	db, err := catalog.Open(context.Background())
	if err != nil {
		slog.Error("PostgreSQL 连接失败", "errorType", fmt.Sprintf("%T", err))
		os.Exit(1)
	}
	defer db.Close()
	if _, err := os.Stat("admin/dist/index.html"); err != nil {
		slog.Error("管理前端未构建，请执行 npm --prefix admin run build")
		os.Exit(1)
	}
	if *seed {
		if err := bootstrap(db); err != nil {
			slog.Error("初始化失败，请检查数据库、图谱与检索服务", "error", err)
			os.Exit(1)
		}
	}
	gin.SetMode(gin.ReleaseMode)
	sched := newScheduler(mishop.DefaultDir, db)
	if snap, e := readShop(); e == nil {
		if report, e := catalog.SyncShopPrices(context.Background(), db, snap.Items); e != nil {
			slog.Warn("自动关联失败", "error", e)
		} else {
			slog.Info("商城同步", "new", report.NewProducts)
		}
	}
	sched.start(context.Background())
	s := server{db: db, sched: sched}
	if err := db.QueryRow(context.Background(), "select to_regclass('catalog.rag_outbox') is not null").Scan(&s.autoRAG); err != nil || !s.autoRAG {
		slog.Warn("检索自动同步未启动，请检查数据库及 002_rag_outbox.sql")
	}
	h := &http.Server{Addr: listen, Handler: s.routes(addr), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	logRAGStartup()
	go watchLightExports(context.Background())
	if s.autoRAG {
		go s.watchRAG(context.Background())
		go s.watchSpecs(context.Background())
	}
	slog.Info("HomePilot", "url", "http://"+addr)
	if err := h.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("后台服务退出", "error", err)
		os.Exit(1)
	}
}

func (s server) routes(addr string) http.Handler {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		req := c.Request
		origin := req.Header.Get("Origin")
		if req.Host != addr || (origin != "" && origin != "http://"+addr) || (req.Method == "POST" && (c.ContentType() != "application/json" || req.Header.Get("X-HomePilot") != "admin")) {
			c.AbortWithStatus(403)
			return
		}
		c.Header("X-Frame-Options", "DENY")
		c.Header("Cache-Control", "no-store")
		req.Body = http.MaxBytesReader(c.Writer, req.Body, 256<<10)
		timeout := time.Minute
		if req.Method == http.MethodPost && req.URL.Path == "/api/rag/index" {
			timeout = ragBuildTimeout + 15*time.Second
		}
		ctx, cancel := context.WithTimeout(req.Context(), timeout)
		defer cancel()
		c.Request = req.WithContext(ctx)
		c.Next()
	})
	r.GET("/", func(c *gin.Context) { c.File("admin/dist/index.html") })
	r.Static("/assets", "admin/dist/assets")
	r.GET("/api/overview", s.overview)
	r.GET("/api/mi-shop", s.shop)
	r.GET("/api/mi-shop/associations", s.associations)
	r.POST("/api/mi-shop/unlink", s.unlink)
	r.POST("/api/directory/model", s.setModel)
	r.GET("/api/directory", s.directory)
	r.GET("/api/directory/models", s.models)
	r.GET("/api/directory/details/:batch", s.shopDetails)
	r.POST("/api/mi-shop/review", s.admitShop)
	r.POST("/api/mi-shop/sync-prices", s.syncShopPrices)
	r.GET("/api/schedule", s.getSchedule)
	r.POST("/api/schedule", s.saveSchedule)
	r.POST("/api/schedule/run", s.runScheduleNow)
	r.GET("/api/mi-shop/unlinked", s.unlinked)
	r.GET("/api/prices/:batch", s.priceHistory)
	r.GET("/api/community/index", s.communityIndex)
	r.GET("/api/community/suggestions", s.suggestions)
	r.GET("/api/community/match", s.communityMatch)
	r.POST("/api/review", s.review)
	r.GET("/api/preview", s.preview)
	r.POST("/api/preview/correct", s.correctProduct)
	r.POST("/api/publish", s.publish)
	r.POST("/api/releases/recommend", s.recommend)
	evaluations := &evaluationRunner{dir: ".rag/evaluations"}
	r.GET("/api/evaluations", evaluations.history)
	r.Match([]string{"GET", "POST"}, "/api/evaluations/cases", func(c *gin.Context) { evaluations.questions(s, c) })
	r.POST("/api/evaluations", func(c *gin.Context) { evaluations.start(s, c) })
	r.POST("/api/evaluations/:id/cancel", evaluations.stop)
	r.POST("/api/sync", s.sync)
	r.GET("/api/graph", s.graph)
	r.GET("/api/rag/light", lightProgress)
	r.GET("/api/rag/light/incremental", s.lightIncremental)
	r.POST("/api/rag/light/incremental", s.lightIncremental)
	r.GET("/api/rag/light/graph", s.lightGraph)
	r.GET("/api/rag/light/trial", s.lightCandidates)
	r.POST("/api/rag/light/trial", s.lightTrial)
	r.GET("/api/rag/index", s.indexStatus)
	r.POST("/api/rag/index", s.buildRAG)
	r.POST("/api/rag/compare", s.compareRAG)
	r.GET("/api/releases", s.releases)
	r.GET("/api/items", s.items)
	r.GET("/api/detail/:batch", s.detail)
	return r
}

func fail(c *gin.Context, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(404, gin.H{"error": "记录不存在"})
		return
	}
	slog.Error("请求失败", "route", c.FullPath(), "errorType", fmt.Sprintf("%T", err))
	c.JSON(500, gin.H{"error": "操作失败，请检查数据库连接和数据完整性"})
}

func (s server) query(c *gin.Context, sql string, args ...any) {
	var data json.RawMessage
	if err := s.db.QueryRow(c.Request.Context(), sql, args...).Scan(&data); err != nil {
		fail(c, err)
		return
	}
	c.Data(200, "application/json", data)
}

func (s server) overview(c *gin.Context) {
	s.query(c, `WITH devices as (
 select d.batch_id,d.review_status,d.captured_at,split_part(d.item_key,':',4) category,b.payload binding
 from catalog.collection_items d left join catalog.collection_items b
 on b.batch_id=d.batch_id and b.item_key='cn/'||d.item_key and b.item_kind='binding' and b.review_status='approved'
 where d.item_kind='device'
 union all select p.batch_id,p.review_status,p.captured_at,p.payload->'Quote'->>'category',p.payload from catalog.collection_items p where p.item_kind='shop_product' and p.review_status in ('pending','approved') and not exists(select 1 from catalog.collection_items l where l.batch_id=p.batch_id and l.item_kind='shop_link' and l.review_status='approved')
 ), products as (
 select * from devices where binding is not null and review_status in ('approved','pending')
 )
 SELECT json_build_object(
 'products',(select count(*) from products),
 'priced',(select count(*) from products where binding->>'PriceFen' is not null),
 'withProtocols',(select count(*) from products where jsonb_array_length(binding->'Protocols')>0),
 'technical',(select count(*) from devices where binding is null),
 'pending',count(*) filter(where review_status='pending'),
 'approved',count(*) filter(where review_status='approved'),
 'rejected',count(*) filter(where review_status='rejected'),
 'total',count(*),'captured',(select max(captured_at) from devices),
 'classes',(select json_agg(t) from (select category as name,count(*) as n
 from products group by 1 order by 2 desc,1 limit 7)t),
 'current',(select release_id from catalog.catalog_versions where is_current))
 from devices where binding is not null or review_status in ('rejected','revoked')`)
}
