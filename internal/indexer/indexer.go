package indexer

import (
	"context"
	"fmt"
	"log"
	"strings"

	"agent-demo/internal/embed"
	"agent-demo/internal/vector"
)

// Indexer 文档索引器
type Indexer struct {
	milvusClient *vector.MilvusClient
	embedder     *embed.Embedder
	chunkSize    int
	chunkOverlap int
}

// NewIndexer 创建索引器
func NewIndexer(mc *vector.MilvusClient, emb *embed.Embedder, chunkSize, chunkOverlap int) *Indexer {
	return &Indexer{
		milvusClient: mc,
		embedder:     emb,
		chunkSize:    chunkSize,
		chunkOverlap: chunkOverlap,
	}
}

// IndexDocument 索引文档
func (idx *Indexer) IndexDocument(ctx context.Context, filename, content string) error {
	log.Printf("Indexing document: %s (size: %d bytes)", filename, len(content))

	// 1. 文档分块
	chunks := idx.chunkDocument(content)
	log.Printf("✓ Split into %d chunks", len(chunks))

	if len(chunks) == 0 {
		return fmt.Errorf("no chunks generated from document")
	}

	// 2. 向量化并存储（分批处理以避免内存峰值，批量大小与 Embedder 保持一致）
	batchSize := idx.embedder.MaxBatchSize()

	for i := 0; i < len(chunks); i += batchSize {
		end := i + batchSize
		if end > len(chunks) {
			end = len(chunks)
		}

		batch := chunks[i:end]
		log.Printf("Processing batch %d-%d/%d (%d chunks)", i, end-1, len(chunks), len(batch))

		// 准备文档块
		docChunks := make([]vector.DocumentChunk, len(batch))
		texts := make([]string, len(batch))
		totalSize := 0
		for j, chunk := range batch {
			docChunks[j] = vector.DocumentChunk{
				ID:     idx.generateChunkID(filename, i+j),
				Text:   chunk,
				Source: filename,
			}
			texts[j] = chunk
			totalSize += len(chunk)
		}

		log.Printf("Batch %d: total text size: %d bytes", i/batchSize, totalSize)

		// 批量向量化
		vectors, err := idx.embedder.EmbedBatch(ctx, texts)
		if err != nil {
			return fmt.Errorf("failed to embed chunks batch %d-%d: %w", i, end, err)
		}

		// 验证向量数量
		if len(vectors) != len(batch) {
			return fmt.Errorf("expected %d vectors, got %d", len(batch), len(vectors))
		}

		// 计算向量内存占用
		if len(vectors) > 0 && len(vectors[0]) > 0 {
			vectorSize := len(vectors) * len(vectors[0]) * 4 // float32 = 4 bytes
			log.Printf("Batch %d: vector memory: %.2f MB (%d vectors × %d dim × 4 bytes)",
				i/batchSize,
				float64(vectorSize)/1024/1024,
				len(vectors),
				len(vectors[0]),
			)
		}

		// 存储到 Milvus
		err = idx.milvusClient.InsertDocuments(ctx, docChunks, vectors)
		if err != nil {
			return fmt.Errorf("failed to insert documents batch %d-%d: %w", i, end, err)
		}

		log.Printf("✓ Processed batch %d-%d/%d", i, end, len(chunks))

		// 清空向量引用，释放内存
		vectors = nil
	}

	log.Printf("✓ Document indexed successfully: %s", filename)
	return nil
}

// chunkDocument 将文档分块
func (idx *Indexer) chunkDocument(content string) []string {
	// 清理内容
	content = strings.TrimSpace(content)
	if content == "" {
		return []string{}
	}

	runes := []rune(content)
	start := 0
	contentLen := len(runes)

	// 预分配切片容量,减少内存分配次数
	estimatedChunks := (contentLen + idx.chunkSize - 1) / (idx.chunkSize - idx.chunkOverlap)
	chunks := make([]string, 0, estimatedChunks)

	for start < contentLen {
		// 计算当前块的结束位置
		end := start + idx.chunkSize
		if end > contentLen {
			end = contentLen
		}

		// 提取当前块
		chunk := string(runes[start:end])
		chunk = strings.TrimSpace(chunk)
		if chunk != "" {
			chunks = append(chunks, chunk)
		}

		// 移动到下一块（考虑重叠）
		nextStart := end - idx.chunkOverlap
		if nextStart <= start {
			nextStart = start + 1
		}
		start = nextStart
	}

	return chunks
}

// generateChunkID 生成块的唯一 ID
func (idx *Indexer) generateChunkID(filename string, index int) string {
	return fmt.Sprintf("%s_chunk_%d", filename, index)
}

// Search 搜索相关文档
func (idx *Indexer) Search(ctx context.Context, query string, topK int) ([]vector.DocumentChunk, error) {
	// 1. 向量化查询
	vector, err := idx.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to embed query: %w", err)
	}

	// 2. 在 Milvus 中搜索
	chunks, err := idx.milvusClient.SearchDocuments(ctx, vector, topK)
	if err != nil {
		return nil, fmt.Errorf("failed to search documents: %w", err)
	}

	return chunks, nil
}
