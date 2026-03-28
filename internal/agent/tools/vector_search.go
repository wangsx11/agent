package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// VectorSearchTool 向量检索工具
type VectorSearchTool struct {
	tools *Tools
}

func (vs *VectorSearchTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "vector_search",
		Desc: "向量检索工具：从知识库中检索相关文档。使用场景：当用户询问与已上传文档相关的问题时。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"query": {
				Type:     schema.String,
				Desc:     "用户的查询问题，用于在知识库中检索相关内容",
				Required: true,
			},
		}),
	}, nil
}

func (vs *VectorSearchTool) Invoke(ctx context.Context, params []byte, opts ...tool.Option) (result []byte, err error) {
	var args struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(params, &args); err != nil {
		return nil, fmt.Errorf("failed to unmarshal params: %w", err)
	}

	resultStr, err := vs.tools.VectorSearchTool(ctx, args.Query)
	if err != nil {
		return nil, err
	}

	return json.Marshal(resultStr)
}

func (vs *VectorSearchTool) Meta() ToolMeta {
	return ToolMeta{
		Priority: 3,
		Rule:     "问题涉及技术概念、知识点，或与已上传的文档/资料明确相关 → 调用 vector_search",
	}
}

func (vs *VectorSearchTool) Summarize(result string, success bool) string {
	if !success {
		return "执行失败"
	}
	if strings.Contains(result, "未在知识库") {
		return "知识库中未找到相关文档"
	}
	count := strings.Count(result, "[文档 ")
	if count > 0 {
		return fmt.Sprintf("找到 %d 条相关文档", count)
	}
	return "检索完成"
}

// VectorSearchTool 向量检索方法
func (t *Tools) VectorSearchTool(ctx context.Context, query string) (string, error) {
	chunks, err := t.indexer.Search(ctx, query, t.topK)
	if err != nil {
		return "", fmt.Errorf("vector search failed: %w", err)
	}

	if len(chunks) == 0 {
		return "未在知识库中找到相关文档。", nil
	}

	var results []string
	for i, chunk := range chunks {
		results = append(results, fmt.Sprintf("[文档 %d] 来源: %s\n内容: %s", i+1, chunk.Source, chunk.Text))
	}

	return strings.Join(results, "\n\n"), nil
}
