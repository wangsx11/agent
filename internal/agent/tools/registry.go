// Package tools 实现 RAG Agent 的工具注册表与所有内置工具。
//
// 新增一个 Tool 只需做两件事：
//  1. 在本目录下新建一个文件，实现 AgentTool 接口（Info / Invoke / Summarize / Meta）。
//  2. 在 NewTools() 的 t.register(...) 列表末尾追加一行。
//
// 其余（路由分发、系统提示规则生成、流式事件摘要）全部自动处理。
package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"agent-demo/internal/indexer"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// ToolMeta 工具在系统提示中的元信息
type ToolMeta struct {
	// Priority 决定规则在系统提示中的排列顺序，数字越小越靠前
	Priority int
	// Rule 该工具的触发规则，一句话描述何时使用，无需提及其他工具
	// 格式约定："<触发条件> → 调用 <tool_name>"
	Rule string
}

// AgentTool 扩展工具接口，在 eino 基础接口(Info)之上增加 Invoke、Summarize、Meta 方法。
type AgentTool interface {
	tool.BaseTool
	Invoke(ctx context.Context, params []byte, opts ...tool.Option) ([]byte, error)
	// Summarize 生成工具结果的简短摘要（用于 tool_done 流式事件）
	Summarize(result string, success bool) string
	// Meta 返回该工具在系统提示中的元信息
	Meta() ToolMeta
}

// ToolsConfig 工具集合的运行时配置，所有字段均有默认值。
// 注意：向量检索条数（TopK）不在此处定义，须从 config.Config.TopK 传入，
// 以保证与应用配置使用同一数据源。
type ToolsConfig struct {
	// MaxWebResults 网页搜索最多返回的结果条数，默认 5
	MaxWebResults int
	// WebSearchTimeoutSec 网页搜索 HTTP 请求超时（秒），默认 10
	WebSearchTimeoutSec int
	// WeatherTimeoutSec 天气 API HTTP 请求超时（秒），默认 10
	WeatherTimeoutSec int
}

// DefaultToolsConfig 返回带默认值的配置
func DefaultToolsConfig() ToolsConfig {
	return ToolsConfig{
		MaxWebResults:       5,
		WebSearchTimeoutSec: 10,
		WeatherTimeoutSec:   10,
	}
}

// Tools 工具集合，持有共享依赖和工具注册表
type Tools struct {
	indexer   *indexer.Indexer
	searchAPI string
	searchKey string
	useMock   bool
	topK      int // 来自 config.Config.TopK，控制向量检索返回条数
	cfg       ToolsConfig

	registered []AgentTool
	registry   map[string]AgentTool
}

// NewTools 创建工具集合。
// topK 必须与应用配置 config.Config.TopK 保持一致，由调用方传入。
// cfg 传 nil 时使用默认配置。
func NewTools(idx *indexer.Indexer, searchAPI, searchKey string, useMock bool, topK int, cfg *ToolsConfig) *Tools {
	toolsCfg := DefaultToolsConfig()
	if cfg != nil {
		if cfg.MaxWebResults > 0 {
			toolsCfg.MaxWebResults = cfg.MaxWebResults
		}
		if cfg.WebSearchTimeoutSec > 0 {
			toolsCfg.WebSearchTimeoutSec = cfg.WebSearchTimeoutSec
		}
		if cfg.WeatherTimeoutSec > 0 {
			toolsCfg.WeatherTimeoutSec = cfg.WeatherTimeoutSec
		}
	}
	t := &Tools{
		indexer:   idx,
		searchAPI: searchAPI,
		searchKey: searchKey,
		useMock:   useMock,
		topK:      topK,
		cfg:       toolsCfg,
		registry:  make(map[string]AgentTool),
	}
	t.register(
		&VectorSearchTool{t},
		&WebSearchTool{t},
		&GetCurrentTimeTool{t},
		&GetWeatherTool{t},
	)
	return t
}

// register 将工具加入注册表，通过 Info() 获取工具名作为 key
func (t *Tools) register(tools ...AgentTool) {
	for _, at := range tools {
		info, err := at.Info(context.Background())
		if err != nil {
			panic(fmt.Sprintf("tool.Info() failed during registration: %v", err))
		}
		t.registered = append(t.registered, at)
		t.registry[info.Name] = at
	}
}

// GetTools 返回所有已注册工具（供 eino 框架使用）
func (t *Tools) GetTools() []tool.BaseTool {
	result := make([]tool.BaseTool, len(t.registered))
	for i, at := range t.registered {
		result[i] = at
	}
	return result
}

// Summarize 委托给对应工具的 Summarize 方法
func (t *Tools) Summarize(toolName, result string, success bool) string {
	if at, ok := t.registry[toolName]; ok {
		return at.Summarize(result, success)
	}
	r := []rune(result)
	if len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return result
}

// CallTool 通过注册表 dispatch 工具调用，无需手动维护 switch
func (t *Tools) CallTool(ctx context.Context, toolName, args string) (string, error) {
	at, ok := t.registry[toolName]
	if !ok {
		return "", fmt.Errorf("unknown tool: %s", toolName)
	}
	resultBytes, err := at.Invoke(ctx, []byte(args))
	if err != nil {
		return "", err
	}
	// Invoke 返回 JSON 编码的字符串，解码还原为原始字符串
	var s string
	if err := json.Unmarshal(resultBytes, &s); err != nil {
		return string(resultBytes), nil
	}
	return s, nil
}

// RegisteredTools 返回所有已注册工具的有序列表（用于构建系统提示规则）
func (t *Tools) RegisteredTools() []AgentTool {
	result := make([]AgentTool, len(t.registered))
	copy(result, t.registered)
	return result
}

// GetToolInfos 从注册表自动派生工具定义（用于 LLM 注册），无需重复维护
func (t *Tools) GetToolInfos() []*schema.ToolInfo {
	infos := make([]*schema.ToolInfo, 0, len(t.registered))
	for _, at := range t.registered {
		info, err := at.Info(context.Background())
		if err == nil {
			infos = append(infos, info)
		}
	}
	return infos
}
