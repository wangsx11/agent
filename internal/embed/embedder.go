package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

// EmbedderConfig Embedder 的运行时配置，所有字段均有默认值
type EmbedderConfig struct {
	// HTTPTimeout HTTP 请求超时时间，默认 60s
	HTTPTimeout time.Duration
	// MaxIdleConns 连接池最大空闲连接数，默认 10
	MaxIdleConns int
	// MaxIdleConnsPerHost 每个主机的最大空闲连接数，默认 10
	MaxIdleConnsPerHost int
	// MaxConnsPerHost 每个主机的最大连接数，默认 20
	MaxConnsPerHost int
	// IdleConnTimeout 空闲连接超时时间，默认 90s
	IdleConnTimeout time.Duration
	// MaxBatchSize 单次 EmbedBatch 最大文本数，默认 20
	MaxBatchSize int
	// MaxResponseSize 响应体大小上限（字节），默认 10MB
	MaxResponseSize int64
	// LargeVectorWarnMB 向量内存告警阈值（MB），超出时打印警告，默认 100
	LargeVectorWarnMB float64
}

// DefaultEmbedderConfig 返回带默认值的配置
func DefaultEmbedderConfig() EmbedderConfig {
	return EmbedderConfig{
		HTTPTimeout:         60 * time.Second,
		MaxIdleConns:        10,
		MaxIdleConnsPerHost: 10,
		MaxConnsPerHost:     20,
		IdleConnTimeout:     90 * time.Second,
		MaxBatchSize:        20,
		MaxResponseSize:     10 * 1024 * 1024,
		LargeVectorWarnMB:   100,
	}
}

// Embedder 向量化客户端
type Embedder struct {
	apiKey     string
	baseURL    string
	model      string
	cfg        EmbedderConfig
	httpClient *http.Client
}

// EmbeddingRequest OpenAI 兼容的 Embedding 请求
type EmbeddingRequest struct {
	Input []string `json:"input"`
	Model string   `json:"model"`
}

// EmbeddingResponse OpenAI 兼容的 Embedding 响应
type EmbeddingResponse struct {
	Object string `json:"object"`
	Data   []struct {
		Object    string    `json:"object"`
		Embedding []float32 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
	Model string `json:"model"`
	Usage struct {
		PromptTokens int `json:"prompt_tokens"`
		TotalTokens  int `json:"total_tokens"`
	} `json:"usage"`
}

// NewEmbedder 创建 Embedding 客户端，cfg 传 nil 时使用默认配置
func NewEmbedder(apiKey, baseURL, model string, cfg *EmbedderConfig) *Embedder {
	embedCfg := DefaultEmbedderConfig()
	if cfg != nil {
		if cfg.HTTPTimeout > 0 {
			embedCfg.HTTPTimeout = cfg.HTTPTimeout
		}
		if cfg.MaxIdleConns > 0 {
			embedCfg.MaxIdleConns = cfg.MaxIdleConns
		}
		if cfg.MaxIdleConnsPerHost > 0 {
			embedCfg.MaxIdleConnsPerHost = cfg.MaxIdleConnsPerHost
		}
		if cfg.MaxConnsPerHost > 0 {
			embedCfg.MaxConnsPerHost = cfg.MaxConnsPerHost
		}
		if cfg.IdleConnTimeout > 0 {
			embedCfg.IdleConnTimeout = cfg.IdleConnTimeout
		}
		if cfg.MaxBatchSize > 0 {
			embedCfg.MaxBatchSize = cfg.MaxBatchSize
		}
		if cfg.MaxResponseSize > 0 {
			embedCfg.MaxResponseSize = cfg.MaxResponseSize
		}
		if cfg.LargeVectorWarnMB > 0 {
			embedCfg.LargeVectorWarnMB = cfg.LargeVectorWarnMB
		}
	}
	return &Embedder{
		apiKey:  apiKey,
		baseURL: baseURL,
		model:   model,
		cfg:     embedCfg,
		httpClient: &http.Client{
			Timeout: embedCfg.HTTPTimeout,
			Transport: &http.Transport{
				MaxIdleConns:        embedCfg.MaxIdleConns,
				MaxIdleConnsPerHost: embedCfg.MaxIdleConnsPerHost,
				MaxConnsPerHost:     embedCfg.MaxConnsPerHost,
				IdleConnTimeout:     embedCfg.IdleConnTimeout,
			},
		},
	}
}

// Embed 对单个文本进行向量化
func (e *Embedder) Embed(ctx context.Context, text string) ([]float32, error) {
	vectors, err := e.EmbedBatch(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	return vectors[0], nil
}

// EmbedBatch 批量向量化
func (e *Embedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, fmt.Errorf("no texts to embed")
	}

	// 限制批量大小，防止请求过大
	if len(texts) > e.cfg.MaxBatchSize {
		return nil, fmt.Errorf("batch size %d exceeds maximum %d", len(texts), e.cfg.MaxBatchSize)
	}

	// 构建请求体
	reqBody := EmbeddingRequest{
		Input: texts,
		Model: e.model,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	log.Printf("[Embedding] Sending request: %d texts, JSON size: %d bytes", len(texts), len(jsonData))

	// 创建 HTTP 请求
	url := fmt.Sprintf("%s/embeddings", e.baseURL)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// 设置请求头
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", e.apiKey))

	// 发送请求
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	limitedReader := io.LimitReader(resp.Body, e.cfg.MaxResponseSize)
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	// 检查是否超过大小限制
	if int64(len(body)) >= e.cfg.MaxResponseSize {
		return nil, fmt.Errorf("response body too large (exceeds %d bytes)", e.cfg.MaxResponseSize)
	}

	log.Printf("[Embedding] Received response: %d bytes", len(body))

	// 检查 HTTP 状态码
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API request failed with status %d: %s", resp.StatusCode, string(body))
	}

	// 解析响应
	var embedResp EmbeddingResponse
	if err := json.Unmarshal(body, &embedResp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	// 验证响应数据
	if len(embedResp.Data) != len(texts) {
		return nil, fmt.Errorf("expected %d embeddings, got %d", len(texts), len(embedResp.Data))
	}

	// 提取向量
	vectors := make([][]float32, len(texts))
	totalVectorSize := 0
	for _, item := range embedResp.Data {
		if item.Index >= 0 && item.Index < len(texts) {
			vectors[item.Index] = item.Embedding
			totalVectorSize += len(item.Embedding)
		}
	}

	vectorMemoryMB := float64(totalVectorSize*4) / 1024 / 1024
	log.Printf("[Embedding] Generated %d vectors, dimension: %d, total memory: %.2f MB",
		len(vectors), len(vectors[0]), vectorMemoryMB)

	// 警告：如果向量内存过大
	if vectorMemoryMB > e.cfg.LargeVectorWarnMB {
		log.Printf("⚠️  WARNING: Large vector size detected! %.2f MB for %d vectors", vectorMemoryMB, len(vectors))
	}

	return vectors, nil
}

// MaxBatchSize 返回单次批量向量化的最大文本数
func (e *Embedder) MaxBatchSize() int {
	return e.cfg.MaxBatchSize
}

// GetDimension 返回向量维度
func (e *Embedder) GetDimension(ctx context.Context) (int, error) {
	// 通过向量化一个测试文本来获取维度
	vector, err := e.Embed(ctx, "test")
	if err != nil {
		return 0, err
	}
	return len(vector), nil
}
