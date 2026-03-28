package handler

import (
	"context"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"runtime"
	"strings"

	"agent-demo/internal/indexer"

	"github.com/gin-gonic/gin"
)

// UploadConfig 文件上传处理器的运行时配置，所有字段均有默认值
// 注意：分块大小（ChunkSize）不在此处定义，须从 config.Config.ChunkSize 传入，
// 以保证与索引器使用同一数据源。
type UploadConfig struct {
	// MaxUploadSize 上传文件大小上限（字节）
	// 默认值：10MB
	MaxUploadSize int64
}

// DefaultUploadConfig 返回带默认值的配置
func DefaultUploadConfig() UploadConfig {
	return UploadConfig{
		MaxUploadSize: 10 * 1024 * 1024,
	}
}

// UploadHandler 文件上传处理器
type UploadHandler struct {
	indexer   *indexer.Indexer
	cfg       UploadConfig
	chunkSize int // 来自 config.Config.ChunkSize，仅用于估算分块数量显示
}

// NewUploadHandler 创建上传处理器。
// chunkSize 必须与索引器使用的 config.Config.ChunkSize 保持一致，由调用方传入。
// cfg 传 nil 时使用默认配置。
func NewUploadHandler(idx *indexer.Indexer, chunkSize int, cfg *UploadConfig) *UploadHandler {
	uploadCfg := DefaultUploadConfig()
	if cfg != nil {
		if cfg.MaxUploadSize > 0 {
			uploadCfg.MaxUploadSize = cfg.MaxUploadSize
		}
	}
	return &UploadHandler{
		indexer:   idx,
		cfg:       uploadCfg,
		chunkSize: chunkSize,
	}
}

// UploadResponse 上传响应
type UploadResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Filename string `json:"filename,omitempty"`
	ChunksCount int `json:"chunks_count,omitempty"`
}

// Upload 处理文件上传
func (h *UploadHandler) Upload(c *gin.Context) {
	// 获取上传的文件
	file, err := c.FormFile("file")
	if err != nil {
		log.Printf("Failed to get file: %v", err)
		c.JSON(400, UploadResponse{
			Success: false,
			Message: "无法获取上传的文件",
		})
		return
	}

	// 检查文件扩展名
	ext := strings.ToLower(filepath.Ext(file.Filename))
	if ext != ".txt" && ext != ".md" {
		c.JSON(400, UploadResponse{
			Success: false,
			Message: "仅支持 .txt 和 .md 文件",
		})
		return
	}

	// 检查文件大小
	if file.Size > h.cfg.MaxUploadSize {
		c.JSON(400, UploadResponse{
			Success: false,
			Message: fmt.Sprintf("文件大小不能超过 %dMB", h.cfg.MaxUploadSize/1024/1024),
		})
		return
	}

	// 打开文件
	src, err := file.Open()
	if err != nil {
		log.Printf("Failed to open file: %v", err)
		c.JSON(500, UploadResponse{
			Success: false,
			Message: "无法打开文件",
		})
		return
	}
	defer src.Close()

	// 读取文件内容
	content, err := io.ReadAll(src)
	if err != nil {
		log.Printf("Failed to read file: %v", err)
		c.JSON(500, UploadResponse{
			Success: false,
			Message: "无法读取文件内容",
		})
		return
	}

	// 检查内容是否为空
	contentStr := string(content)
	contentStr = strings.TrimSpace(contentStr)
	if contentStr == "" {
		c.JSON(400, UploadResponse{
			Success: false,
			Message: "文件内容为空",
		})
		return
	}

	log.Printf("Received file: %s (size: %d bytes)", file.Filename, len(content))

	// 打印当前内存使用
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	log.Printf("Memory before indexing: Alloc=%.2f MB, Sys=%.2f MB",
		float64(m.Alloc)/1024/1024, float64(m.Sys)/1024/1024)

	// 索引文档
	ctx := context.Background()
	err = h.indexer.IndexDocument(ctx, file.Filename, contentStr)
	if err != nil {
		log.Printf("Failed to index document: %v", err)
		c.JSON(500, UploadResponse{
			Success: false,
			Message: fmt.Sprintf("索引失败: %v", err),
		})
		return
	}

	// 打印索引后内存使用
	runtime.ReadMemStats(&m)
	log.Printf("Memory after indexing: Alloc=%.2f MB, Sys=%.2f MB",
		float64(m.Alloc)/1024/1024, float64(m.Sys)/1024/1024)

	// 估算分块数量
	chunksCount := (len(contentStr) + h.chunkSize - 1) / h.chunkSize

	c.JSON(200, UploadResponse{
		Success:     true,
		Message:     "文件上传并索引成功",
		Filename:    file.Filename,
		ChunksCount: chunksCount,
	})
}
