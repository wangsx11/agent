package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"

	"agent-demo/config"
	"agent-demo/internal/agent"
	agenttools "agent-demo/internal/agent/tools"
	"agent-demo/internal/embed"
	"agent-demo/internal/handler"
	"agent-demo/internal/indexer"
	"agent-demo/internal/vector"

	_ "net/http/pprof" // 启用 pprof

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// 捕获 panic 并记录详细信息
func recoverPanic() {
	if r := recover(); r != nil {
		log.Printf("❌ PANIC RECOVERED: %v", r)
		log.Printf("Stack trace:\n%s", debug.Stack())

		// 打印内存信息
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		log.Printf("Memory at panic: Alloc=%.2f MB, Sys=%.2f MB, HeapObjects=%d",
			float64(m.Alloc)/1024/1024,
			float64(m.Sys)/1024/1024,
			m.HeapObjects,
		)
	}
}

func main() {
	// 全局 panic 恢复
	defer recoverPanic()

	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Println("🚀 启动 RAG Agent 服务...")

	// 加载配置（需要在设置内存限制前完成）
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("❌ 配置加载失败: %v", err)
	}
	log.Printf("✓ 配置加载成功")

	// 设置 Go 内存限制 (防止 OOM)
	memoryLimit := cfg.MemoryLimitMB * 1024 * 1024
	debug.SetMemoryLimit(memoryLimit)
	log.Printf("✓ Set Go memory limit: %.2f GB", float64(memoryLimit)/1024/1024/1024)

	// 启动内存监控协程
	go monitorMemory(cfg.MemoryMonitorIntervalSec, cfg.MemoryWarnThresholdMB)

	// 2. 初始化 Milvus 客户端
	log.Println("📦 初始化 Milvus 客户端...")
	// 默认使用 text-embedding-3-small 的维度 1536
	// 如果使用其他模型，可能需要调整
	dimension := 1536
	if cfg.EmbeddingModel == "text-embedding-3-large" {
		dimension = 3072
	} else if cfg.EmbeddingModel == "embedding-2" {
		dimension = 1024
	} else if cfg.EmbeddingModel == "/" {
		dimension = 4096
	} else if cfg.EmbeddingModel == "Qwen/Qwen3-Embedding-0.6B" {
		dimension = 1024
	}

	milvusClient, err := vector.NewMilvusClient(
		cfg.MilvusHost,
		cfg.MilvusPort,
		cfg.MilvusCollection,
		dimension,
		nil, // 使用默认配置，如需自定义可传入 &vector.MilvusConfig{...}
	)
	if err != nil {
		log.Fatalf("❌ Milvus 连接失败: %v", err)
	}
	defer milvusClient.Close()
	log.Printf("✓ Milvus 连接成功")

	// 3. 初始化 Embedding 客户端
	log.Println("🔗 初始化 Embedding 服务...")
	embedder := embed.NewEmbedder(
		cfg.EmbeddingAPIKey,
		cfg.EmbeddingBaseURL,
		cfg.EmbeddingModel,
		nil, // 使用默认配置，如需自定义可传入 &embed.EmbedderConfig{...}
	)

	// 获取实际向量维度
	ctx := context.Background()
	actualDimension, err := embedder.GetDimension(ctx)
	if err != nil {
		log.Printf("⚠ 无法获取向量维度，使用默认值 %d: %v", dimension, err)
	} else {
		log.Printf("✓ Embedding 服务连接成功，向量维度: %d", actualDimension)
	}

	// 4. 初始化索引器
	idx := indexer.NewIndexer(milvusClient, embedder, cfg.ChunkSize, cfg.ChunkOverlap)
	log.Printf("✓ 索引器初始化成功（分块大小: %d, 重叠: %d）", cfg.ChunkSize, cfg.ChunkOverlap)

	// 5. 初始化 Agent 工具
	tools := agenttools.NewTools(idx, cfg.SearchAPIKey, cfg.SearchAPIKey, cfg.SearchMock, cfg.TopK, nil)
	log.Printf("✓ Agent 工具初始化成功（Mock 模式: %v）", cfg.SearchMock)

	// 6. 初始化 RAG Agent
	log.Println("🤖 初始化 RAG Agent...")
	ragAgent, err := agent.NewRAGAgent(
		cfg.LLMAPIKey,
		cfg.LLMBaseURL,
		cfg.LLMModel,
		tools,
		nil, // 使用默认配置，如需自定义可传入 &agent.RAGAgentConfig{...}
	)
	if err != nil {
		log.Fatalf("❌ Agent 初始化失败: %v", err)
	}
	log.Printf("✓ RAG Agent 初始化成功（模型: %s）", cfg.LLMModel)

	// 7. 初始化 Gin 路由器
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(gin.Logger())

	// CORS 配置
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           time.Duration(cfg.CORSMaxAgeHour) * time.Hour,
	}))

	// 8. 注册路由
	setupRoutes(r, idx, ragAgent, cfg)

	// 9. 创建 HTTP 服务器
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%s", cfg.ServerPort),
		Handler:      r,
		ReadTimeout:  time.Duration(cfg.ServerReadTimeoutSec) * time.Second,
		WriteTimeout: time.Duration(cfg.ServerWriteTimeoutSec) * time.Second,
	}

	// 10. 启动服务器
	go func() {
		defer recoverPanic()
		log.Printf("🌐 服务启动成功，访问地址: http://localhost:%s", cfg.ServerPort)
		log.Printf("📄 前端页面: http://localhost:%s/", cfg.ServerPort)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("❌ 服务启动失败: %v", err)
		}
	}()

	// 11. 等待中断信号
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// 启动��期清理协程
	go func() {
		defer recoverPanic()
		ticker := time.NewTicker(time.Duration(cfg.SessionCleanupIntervalMin) * time.Minute)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				// 定期清理会话,防止内存泄漏
				ragAgent.CleanupOldSessions()
			case <-quit:
				return
			}
		}
	}()

	<-quit
	log.Println("🛑 正在关闭服务...")

	// 12. 优雅关闭
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.ServerShutdownTimeoutSec)*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("❌ 服务关闭失败: %v", err)
	}

	log.Println("✅ 服务已关闭")
}

// setupRoutes 设置路由
func setupRoutes(r *gin.Engine, idx *indexer.Indexer, ragAgent *agent.RAGAgent, cfg *config.Config) {
	// 创建处理器
	uploadHandler := handler.NewUploadHandler(idx, cfg.ChunkSize, &handler.UploadConfig{
		MaxUploadSize: cfg.MaxUploadSizeMB * 1024 * 1024,
	})
	chatHandler := handler.NewChatHandler(ragAgent)

	// 静态文件服务
	r.Static("/static", "./web")
	r.StaticFile("/", "./web/index.html")
	r.StaticFile("/style.css", "./web/style.css")
	r.StaticFile("/script.js", "./web/script.js")

	// API 路由
	api := r.Group("/api")
	{
		// 文件上传
		api.POST("/upload", func(c *gin.Context) {
			defer recoverPanic()
			uploadHandler.Upload(c)
		})

		// 对话
		api.POST("/chat", func(c *gin.Context) {
			defer recoverPanic()
			chatHandler.Chat(c)
		})
		api.DELETE("/session", chatHandler.ClearSession)
	}

	// 健康检查
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"status":  "ok",
			"service": "RAG Agent",
		})
	})

	// pprof 性能分析端点
	// 访问 http://localhost:8080/debug/pprof/ 查看所有可用的分析
	// 使用: go tool pprof http://localhost:8080/debug/pprof/heap
	r.Any("/debug/pprof/*name", gin.WrapH(http.DefaultServeMux))

	log.Println("  GET  /debug/pprof/   - pprof 性能分析")

	// 打印路由信息
	log.Println("📋 注册的路由：")
	log.Println("  GET  /             - 前端页面")
	log.Println("  GET  /health       - 健康检查")
	log.Println("  POST /api/upload   - 文件上传")
	log.Println("  POST /api/chat     - 对话接口")
	log.Println("  DELETE /api/session - 清除会话")
}

// monitorMemory 监控内存使用情况
func monitorMemory(intervalSec int, warnThresholdMB int64) {
	ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
	defer ticker.Stop()

	warnThreshold := uint64(warnThresholdMB) * 1024 * 1024

	for range ticker.C {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)

		log.Printf("[Memory] Alloc=%.2f MB, TotalAlloc=%.2f MB, Sys=%.2f MB, NumGC=%d, Goroutines=%d",
			float64(m.Alloc)/1024/1024,
			float64(m.TotalAlloc)/1024/1024,
			float64(m.Sys)/1024/1024,
			m.NumGC,
			runtime.NumGoroutine(),
		)

		// 如果内存使用过高，强制 GC 并打印详细信息
		if m.Alloc > warnThreshold {
			log.Printf("[Memory] ��️  High memory usage detected!")
			log.Printf("[Memory]   HeapAlloc=%.2f MB, HeapSys=%.2f MB, HeapIdle=%.2f MB, HeapInuse=%.2f MB",
				float64(m.HeapAlloc)/1024/1024,
				float64(m.HeapSys)/1024/1024,
				float64(m.HeapIdle)/1024/1024,
				float64(m.HeapInuse)/1024/1024,
			)
			log.Printf("[Memory]   StackSys=%.2f MB, MSpanSys=%.2f MB, MCacheSys=%.2f MB",
				float64(m.StackSys)/1024/1024,
				float64(m.MSpanSys)/1024/1024,
				float64(m.MCacheSys)/1024/1024,
			)
			log.Printf("[Memory]   Forcing GC...")
			runtime.GC()
			runtime.ReadMemStats(&m)
			log.Printf("[Memory] After GC: Alloc=%.2f MB, Sys=%.2f MB",
				float64(m.Alloc)/1024/1024,
				float64(m.Sys)/1024/1024,
			)
		}
	}
}
