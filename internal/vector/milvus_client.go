package vector

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/milvus-io/milvus-sdk-go/v2/client"
	"github.com/milvus-io/milvus-sdk-go/v2/entity"
)

// MilvusConfig Milvus 客户端的运行时配置，所有字段均有默认值
type MilvusConfig struct {
	// ConnectTimeoutSec 连接健康检查及初始化超时（秒），默认 5
	ConnectTimeoutSec int
	// HNSWm HNSW 索引 M 参数（连接数），默认 16
	HNSWm int
	// HNSWefConstruction HNSW 索引构建时的 ef 参数，默认 32
	HNSWefConstruction int
	// HNSWef 搜索时的 ef 参数，默认 32
	HNSWef int
	// MinScore 搜索结果最低相似度阈值，低于此值的结果将被过滤，默认 0.1
	MinScore float32
	// FlushThreshold 单次插入超过此数量时触发显式 flush，默认 100
	FlushThreshold int
	// FlushTimeoutSec 显式 flush 超时（秒），默认 30
	FlushTimeoutSec int
}

// DefaultMilvusConfig 返回带默认值的配置
func DefaultMilvusConfig() MilvusConfig {
	return MilvusConfig{
		ConnectTimeoutSec:  5,
		HNSWm:              16,
		HNSWefConstruction: 32,
		HNSWef:             32,
		MinScore:           0.1,
		FlushThreshold:     100,
		FlushTimeoutSec:    30,
	}
}

// MilvusClient Milvus 客户端封装
type MilvusClient struct {
	client         client.Client
	collectionName string
	dimension      int // 向量维度
	cfg            MilvusConfig
}

// DocumentChunk 文档块结构
type DocumentChunk struct {
	ID     string
	Text   string
	Source string // 来源文件名
}

// NewMilvusClient 创建 Milvus 客户端，cfg 传 nil 时使用默认配置
func NewMilvusClient(host, port, collectionName string, dimension int, cfg *MilvusConfig) (*MilvusClient, error) {
	milvusCfg := DefaultMilvusConfig()
	if cfg != nil {
		if cfg.ConnectTimeoutSec > 0 {
			milvusCfg.ConnectTimeoutSec = cfg.ConnectTimeoutSec
		}
		if cfg.HNSWm > 0 {
			milvusCfg.HNSWm = cfg.HNSWm
		}
		if cfg.HNSWefConstruction > 0 {
			milvusCfg.HNSWefConstruction = cfg.HNSWefConstruction
		}
		if cfg.HNSWef > 0 {
			milvusCfg.HNSWef = cfg.HNSWef
		}
		if cfg.MinScore > 0 {
			milvusCfg.MinScore = cfg.MinScore
		}
		if cfg.FlushThreshold > 0 {
			milvusCfg.FlushThreshold = cfg.FlushThreshold
		}
		if cfg.FlushTimeoutSec > 0 {
			milvusCfg.FlushTimeoutSec = cfg.FlushTimeoutSec
		}
	}

	// 构建 Milvus 连接地址
	milvusAddr := fmt.Sprintf("%s:%s", host, port)

	// 创建 Milvus 客户端
	clientConfig := client.Config{
		Address: milvusAddr,
	}

	c, err := client.NewClient(context.Background(), clientConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Milvus: %w", err)
	}

	// 检查连接
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(milvusCfg.ConnectTimeoutSec)*time.Second)
	defer cancel()

	state, err := c.CheckHealth(ctx)
	if err != nil || !state.IsHealthy {
		return nil, fmt.Errorf("Milvus health check failed: state=%v, err=%v", state, err)
	}

	log.Printf("✓ Connected to Milvus at %s", milvusAddr)

	mc := &MilvusClient{
		client:         c,
		collectionName: collectionName,
		dimension:      dimension,
		cfg:            milvusCfg,
	}

	// 创建或加载 Collection
	if err := mc.initCollection(ctx); err != nil {
		return nil, fmt.Errorf("failed to initialize collection: %w", err)
	}

	return mc, nil
}

// initCollection 初始化 Collection
func (mc *MilvusClient) initCollection(ctx context.Context) error {
	// 检查 Collection 是否存在
	has, err := mc.client.HasCollection(ctx, mc.collectionName)
	if err != nil {
		return fmt.Errorf("failed to check collection: %w", err)
	}

	if !has {
		// 创建 Collection
		schema := &entity.Schema{
			CollectionName: mc.collectionName,
			Description:    "Document chunks for RAG",
			Fields: []*entity.Field{
				{
					Name:       "id",
					DataType:   entity.FieldTypeVarChar,
					TypeParams: map[string]string{"max_length": "100"},
					PrimaryKey: true,
					AutoID:     false,
				},
				{
					Name:       "text",
					DataType:   entity.FieldTypeVarChar,
					TypeParams: map[string]string{"max_length": "65535"},
				},
				{
					Name:       "source",
					DataType:   entity.FieldTypeVarChar,
					TypeParams: map[string]string{"max_length": "500"},
				},
				{
					Name:     "vector",
					DataType: entity.FieldTypeFloatVector,
					TypeParams: map[string]string{
						"dim": fmt.Sprintf("%d", mc.dimension),
					},
				},
			},
		}

		err := mc.client.CreateCollection(ctx, schema, entity.DefaultShardNumber)
		if err != nil {
			return fmt.Errorf("failed to create collection: %w", err)
		}

		// 创建索引
		idx, err := entity.NewIndexHNSW(entity.COSINE, mc.cfg.HNSWm, mc.cfg.HNSWefConstruction)
		if err != nil {
			return fmt.Errorf("failed to create index params: %w", err)
		}
		err = mc.client.CreateIndex(ctx, mc.collectionName, "vector", idx, false)
		if err != nil {
			return fmt.Errorf("failed to create index: %w", err)
		}

		log.Printf("✓ Created collection '%s' with dimension %d", mc.collectionName, mc.dimension)
	} else {
		// 获取已有 collection 的 schema
		existSchema, err := mc.client.DescribeCollection(ctx, mc.collectionName)
		if err != nil {
			return fmt.Errorf("failed to describe collection: %w", err)
		}
		for _, field := range existSchema.Schema.Fields {
			if field.Name == "vector" {
				dimStr := field.TypeParams["dim"]
				existDim, _ := strconv.Atoi(dimStr)
				if existDim != mc.dimension {
					return fmt.Errorf("dimension mismatch: collection has %d, config wants %d", existDim, mc.dimension)
				}
			}
		}
		log.Printf("✓ Collection '%s' already exists", mc.collectionName)
	}

	// 加载 Collection 到内存
	err = mc.client.LoadCollection(ctx, mc.collectionName, false)
	if err != nil {
		return fmt.Errorf("failed to load collection: %w", err)
	}

	return nil
}

// InsertDocuments 插入文档向量
func (mc *MilvusClient) InsertDocuments(ctx context.Context, chunks []DocumentChunk, vectors [][]float32) error {
	if len(chunks) != len(vectors) {
		return fmt.Errorf("chunks and vectors length mismatch")
	}

	// 计算向量内存
	vectorMemBytes := len(vectors) * len(vectors[0]) * 4
	log.Printf("[Milvus] Inserting %d chunks, vector memory: %.2f MB",
		len(chunks), float64(vectorMemBytes)/1024/1024)

	ids := make([]string, len(chunks))
	texts := make([]string, len(chunks))
	sources := make([]string, len(chunks))

	for i, chunk := range chunks {
		ids[i] = chunk.ID
		texts[i] = chunk.Text
		sources[i] = chunk.Source
	}

	idColumn := entity.NewColumnVarChar("id", ids)
	textColumn := entity.NewColumnVarChar("text", texts)
	sourceColumn := entity.NewColumnVarChar("source", sources)
	vectorColumn := entity.NewColumnFloatVector("vector", mc.dimension, vectors)

	// 插入数据
	_, err := mc.client.Insert(ctx, mc.collectionName, "", idColumn, textColumn, sourceColumn, vectorColumn)
	if err != nil {
		return fmt.Errorf("failed to insert documents: %w", err)
	}

	// 刷新数据以确保可搜索 (异步执行,避免阻塞)
	// 注意: Flush 是一个昂贵的操作,对于小批量数据可以跳过
	// Milvus 会在后台自动进行 flush
	if len(chunks) > mc.cfg.FlushThreshold {
		// 只在批量插入时才显式 flush
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(mc.cfg.FlushTimeoutSec)*time.Second)
			defer cancel()
			if err := mc.client.Flush(ctx, mc.collectionName, false); err != nil {
				log.Printf("Warning: failed to flush collection: %v", err)
			}
		}()
	}

	log.Printf("✓ Inserted %d document chunks", len(chunks))
	return nil
}

// SearchDocuments 搜索相关文档
func (mc *MilvusClient) SearchDocuments(ctx context.Context, queryVector []float32, topK int) ([]DocumentChunk, error) {
	// 检查 Collection 是否为空
	stats, err := mc.client.GetCollectionStatistics(ctx, mc.collectionName)
	if err != nil {
		return nil, fmt.Errorf("failed to get collection stats: %w", err)
	}

	rowCount := stats["row_count"]
	if rowCount == "0" {
		return []DocumentChunk{}, nil
	}

	// 创建搜索参数
	sp, err := entity.NewIndexHNSWSearchParam(mc.cfg.HNSWef)
	if err != nil {
		return nil, fmt.Errorf("failed to create search param: %w", err)
	}

	// 执行向量搜索
	results, err := mc.client.Search(ctx, mc.collectionName, []string{}, "", []string{"id", "text", "source"},
		[]entity.Vector{entity.FloatVector(queryVector)}, "vector", entity.COSINE, topK, sp)
	if err != nil {
		return nil, fmt.Errorf("failed to search documents: %w", err)
	}

	if len(results) == 0 {
		return []DocumentChunk{}, nil
	}

	// 解析结果
	result := results[0]
	idsCol := result.IDs.(*entity.ColumnVarChar)
	textCol := result.Fields.GetColumn("text").(*entity.ColumnVarChar)
	sourceCol := result.Fields.GetColumn("source").(*entity.ColumnVarChar)

	chunks := make([]DocumentChunk, 0, result.ResultCount)
	for i := 0; i < result.ResultCount; i++ {
		score := result.Scores[i]
		if score < mc.cfg.MinScore { // 过滤低相似度结果
			continue
		}

		id, _ := idsCol.GetAsString(i)
		text, _ := textCol.GetAsString(i)
		source, _ := sourceCol.GetAsString(i)

		chunks = append(chunks, DocumentChunk{
			ID:     id,
			Text:   text,
			Source: source,
		})
	}

	return chunks, nil
}

// Close 关闭连接
func (mc *MilvusClient) Close() error {
	if mc.client != nil {
		return mc.client.Close()
	}
	return nil
}
