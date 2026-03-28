package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// WebSearchTool 网络搜索工具
type WebSearchTool struct {
	tools *Tools
}

func (ws *WebSearchTool) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: "web_search",
		Desc: "网络搜索工具：从互联网搜索最新信息。使用场景：当用户询问最新的新闻、时事等需要最新信息的问题时。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"query": {
				Type:     schema.String,
				Desc:     "搜索查询词",
				Required: true,
			},
		}),
	}, nil
}

func (ws *WebSearchTool) Invoke(ctx context.Context, params []byte, opts ...tool.Option) (result []byte, err error) {
	var args struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(params, &args); err != nil {
		return nil, fmt.Errorf("failed to unmarshal params: %w", err)
	}

	resultStr, err := ws.tools.WebSearchTool(ctx, args.Query)
	if err != nil {
		return nil, err
	}

	return json.Marshal(resultStr)
}

func (ws *WebSearchTool) Meta() ToolMeta {
	return ToolMeta{
		Priority: 4,
		Rule:     "问题涉及近期事件、最新数据、明确要求搜索互联网，或属于旅游/美食/生活服务等需要实际信息的推荐 → 调用 web_search",
	}
}

func (ws *WebSearchTool) Summarize(result string, success bool) string {
	if !success {
		return "执行失败"
	}
	count := strings.Count(result, "\n[")
	if count > 0 {
		return fmt.Sprintf("找到 %d 条搜索结果", count+1)
	}
	return "搜索完成"
}

// WebSearchTool 网络搜索方法
func (t *Tools) WebSearchTool(ctx context.Context, query string) (string, error) {
	if t.useMock {
		return t.mockWebSearch(query), nil
	}
	if t.searchKey == "" {
		return t.mockWebSearch(query), nil
	}
	return t.serpAPISearch(ctx, query)
}

// serpAPISearch 使用 SerpAPI 进行搜索
func (t *Tools) serpAPISearch(ctx context.Context, query string) (string, error) {
	baseURL := "https://serpapi.com/search"
	params := url.Values{}
	params.Add("engine", "google")
	params.Add("q", query)
	params.Add("api_key", t.searchKey)
	params.Add("hl", "zh-CN")
	params.Add("gl", "cn")

	reqURL := fmt.Sprintf("%s?%s", baseURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	client := &http.Client{Timeout: time.Duration(t.cfg.WebSearchTimeoutSec) * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	var result struct {
		Organic []struct {
			Title   string `json:"title"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
		} `json:"organic_results"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}

	if len(result.Organic) == 0 {
		return "未找到相关搜索结果。", nil
	}

	var results []string
	for i, item := range result.Organic {
		if i >= t.cfg.MaxWebResults {
			break
		}
		results = append(results, fmt.Sprintf("[%d] %s\n链接: %s\n摘要: %s", i+1, item.Title, item.Link, item.Snippet))
	}

	return strings.Join(results, "\n\n"), nil
}

// mockWebSearch 模拟网络搜索（用于测试）
func (t *Tools) mockWebSearch(query string) string {
	return fmt.Sprintf(`[模拟搜索结果 - 查询: %s]

这是一个模拟的网络搜索结果。在实际使用中，你需要配置真实的搜索 API（如 SerpAPI）才能获取真实的网络搜索结果。

要启用真实搜索，请设置以下环境变量：
- SEARCH_API_KEY: 你的 SerpAPI Key（从 https://serpapi.com/ 获取）
- SEARCH_MOCK: 设置为 false

当前配置使用 Mock 模式，返回的只是示例文本。
`, query)
}
