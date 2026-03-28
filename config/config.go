package config

import (
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

// Config 存储所有配置项
type Config struct {
	// Server 服务器配置
	ServerPort           string
	ServerReadTimeoutSec int // HTTP 读超时（秒），默认 120
	ServerWriteTimeoutSec int // HTTP 写超时（秒），默认 120

	// Milvus 向量数据库配置
	MilvusHost       string
	MilvusPort       string
	MilvusCollection string // 集合名称，默认 "document_chunks"

	// Embedding API 配置
	EmbeddingAPIKey  string
	EmbeddingBaseURL string
	EmbeddingModel   string

	// LLM API 配置
	LLMAPIKey  string
	LLMBaseURL string
	LLMModel   string

	// 搜索 API 配置（可选）
	SearchAPIKey string
	SearchMock   bool // 是否使用 Mock 搜索

	// 索引配置
	ChunkSize    int  // 文档分块大小（字符数）
	ChunkOverlap int  // 分块重叠大小
	TopK         int  // 检索时返回的相关文档数量

	// Upload 配置
	MaxUploadSizeMB int64 // 上传文件大小限制（MB），默认 10

	// 运行时配置
	MemoryLimitMB             int64 // Go 内存上限（MB），默认 2048
	SessionCleanupIntervalMin int   // 会话清理间隔（分钟），默认 5
	ServerShutdownTimeoutSec  int   // 优雅关闭等待时间（秒），默认 5
	CORSMaxAgeHour            int   // CORS 预检缓存时间（小时），默认 12
	MemoryMonitorIntervalSec  int   // 内存监控打印间隔（秒），默认 30
	MemoryWarnThresholdMB     int64 // 内存告警阈值（MB），超出时触发 GC，默认 500
}

var AppConfig *Config

// LoadConfig 加载配置
func LoadConfig() (*Config, error) {
	// 尝试加载 .env 文件（如果存在）
	_ = godotenv.Load()

	cfg := &Config{
		ServerPort:            getEnv("SERVER_PORT", "8080"),
		ServerReadTimeoutSec:  getIntEnv("SERVER_READ_TIMEOUT_SEC", 120),
		ServerWriteTimeoutSec: getIntEnv("SERVER_WRITE_TIMEOUT_SEC", 120),

		MilvusHost:       getEnv("MILVUS_HOST", "localhost"),
		MilvusPort:       getEnv("MILVUS_PORT", "19530"),
		MilvusCollection: getEnv("MILVUS_COLLECTION", "document_chunks"),

		EmbeddingAPIKey:  getEnv("EMBEDDING_API_KEY", ""),
		EmbeddingBaseURL: getEnv("EMBEDDING_BASE_URL", "https://api.openai.com/v1"),
		EmbeddingModel:   getEnv("EMBEDDING_MODEL", "text-embedding-3-small"),

		LLMAPIKey:  getEnv("LLM_API_KEY", ""),
		LLMBaseURL: getEnv("LLM_BASE_URL", "https://api.openai.com/v1"),
		LLMModel:   getEnv("LLM_MODEL", "gpt-3.5-turbo"),

		SearchAPIKey: getEnv("SEARCH_API_KEY", ""),
		SearchMock:   getBoolEnv("SEARCH_MOCK", true),

		ChunkSize:    getIntEnv("CHUNK_SIZE", 500),
		ChunkOverlap: getIntEnv("CHUNK_OVERLAP", 50),
		TopK:         getIntEnv("TOP_K", 3),

		MaxUploadSizeMB: int64(getIntEnv("MAX_UPLOAD_SIZE_MB", 10)),

		MemoryLimitMB:             int64(getIntEnv("MEMORY_LIMIT_MB", 2048)),
		SessionCleanupIntervalMin: getIntEnv("SESSION_CLEANUP_INTERVAL_MIN", 5),
		ServerShutdownTimeoutSec:  getIntEnv("SERVER_SHUTDOWN_TIMEOUT_SEC", 5),
		CORSMaxAgeHour:            getIntEnv("CORS_MAX_AGE_HOUR", 12),
		MemoryMonitorIntervalSec:  getIntEnv("MEMORY_MONITOR_INTERVAL_SEC", 30),
		MemoryWarnThresholdMB:     int64(getIntEnv("MEMORY_WARN_THRESHOLD_MB", 500)),
	}

	AppConfig = cfg
	return cfg, nil
}

// getEnv 获取环境变量，如果不存在则返回默认值
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// getIntEnv 获取整数环境变量
func getIntEnv(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intVal, err := strconv.Atoi(value); err == nil {
			return intVal
		}
	}
	return defaultValue
}

// getBoolEnv 获取布尔环境变量
func getBoolEnv(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if boolVal, err := strconv.ParseBool(value); err == nil {
			return boolVal
		}
	}
	return defaultValue
}
