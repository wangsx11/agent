package agent

import (
	"context"
	"fmt"
	"io"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	agenttools "agent-demo/internal/agent/tools"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// RAGAgentConfig RAGAgent 的运行时配置，所有字段均有默认值
type RAGAgentConfig struct {
	// MaxIterations ReAct 循环最大迭代次数（含最终生成回答那一次）
	// 实际最多调用工具次数 = MaxIterations - 1
	// 默认值：6（最多调用 5 次工具 + 1 次生成回答）
	MaxIterations int
	// MaxHistoryMessages 单个会话保留的最大消息条数，超出时截断最旧的消息
	// 默认值：20
	MaxHistoryMessages int
}

// DefaultRAGAgentConfig 返回带默认值的配置
func DefaultRAGAgentConfig() RAGAgentConfig {
	return RAGAgentConfig{
		MaxIterations:      6,
		MaxHistoryMessages: 20,
	}
}

// RAGAgent RAG 对话 Agent
type RAGAgent struct {
	chatModel  model.ChatModel
	tools      *agenttools.Tools
	cfg        RAGAgentConfig
	convStates map[string]*ConversationState
}

// ConversationState 会话状态
type ConversationState struct {
	Messages  []*schema.Message
	ToolCalls []string
}

// ChatRequest 对话请求
type ChatRequest struct {
	SessionID string `json:"session_id"`
	Message   string `json:"message"`
}

// ChatResponse 对话响应
type ChatResponse struct {
	Answer   string   `json:"answer"`
	ToolUsed []string `json:"tool_used,omitempty"`
	Sources  []string `json:"sources,omitempty"`
}

// NewRAGAgent 创建 RAG Agent，cfg 传 nil 时使用默认配置
func NewRAGAgent(apiKey, baseURL, modelName string, tools *agenttools.Tools, cfg *RAGAgentConfig) (*RAGAgent, error) {
	agentCfg := DefaultRAGAgentConfig()
	if cfg != nil {
		if cfg.MaxIterations > 0 {
			agentCfg.MaxIterations = cfg.MaxIterations
		}
		if cfg.MaxHistoryMessages > 0 {
			agentCfg.MaxHistoryMessages = cfg.MaxHistoryMessages
		}
	}

	modelConfig := &openai.ChatModelConfig{
		APIKey:  apiKey,
		BaseURL: baseURL,
		Model:   modelName,
	}

	chatModel, err := openai.NewChatModel(context.Background(), modelConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create chat model: %w", err)
	}

	err = chatModel.BindTools(tools.GetToolInfos())
	if err != nil {
		return nil, fmt.Errorf("failed to bind tools: %w", err)
	}

	return &RAGAgent{
		chatModel:  chatModel,
		tools:      tools,
		cfg:        agentCfg,
		convStates: make(map[string]*ConversationState),
	}, nil
}

// Chat 处理对话
func (agent *RAGAgent) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = "default"
	}

	state := agent.getOrCreateState(sessionID)

	log.Printf("[Session: %s] User: %s", sessionID, req.Message)

	state.Messages = append(state.Messages, schema.UserMessage(req.Message))

	if len(state.Messages) > agent.cfg.MaxHistoryMessages {
		state.Messages = state.Messages[len(state.Messages)-agent.cfg.MaxHistoryMessages:]
	}

	answer, toolUsed, err := agent.executeReActLoop(ctx, req.Message, state)
	if err != nil {
		return nil, fmt.Errorf("ReAct loop failed: %w", err)
	}

	state.Messages = append(state.Messages, schema.AssistantMessage(answer, nil))

	log.Printf("[Session: %s] Agent: %s", sessionID, answer)

	return &ChatResponse{
		Answer:   answer,
		ToolUsed: toolUsed,
	}, nil
}

// buildSystemPrompt 构建系统提示词，工具选择规则从注册表自动生成
func (agent *RAGAgent) buildSystemPrompt() string {
	// 按 Priority 排序，生成工具规则列表
	tools := agent.tools.RegisteredTools()
	sort.Slice(tools, func(i, j int) bool {
		return tools[i].Meta().Priority < tools[j].Meta().Priority
	})

	var rules strings.Builder
	for i, t := range tools {
		rules.WriteString(fmt.Sprintf("%d. %s\n\n", i+1, t.Meta().Rule))
	}
	catchAll := fmt.Sprintf("%d. 以上均不符合（日常闲聊、逻辑推理、数学计算等）→ 直接回答，不调用工具", len(tools)+1)

	return `你是一个基于知识库的智能问答助手。

【工具选择规则】
按以下顺序判断，匹配到第一条即停止：

` + rules.String() + catchAll + `

【重要约束】
- 单次对话最多调用 ` + fmt.Sprintf("%d", agent.cfg.MaxIterations-1) + ` 次工具，超出后基于已有结果直接作答
- 同一工具相同参数不重复调用
- 工具失败时，告知用户原因并给出替代方案，不要重试相同调用
- 知识库返回空结果时，主动告知用户并询问是否需要网络搜索

【回答格式】
- 回答精简，能一句话说清的不展开段落
- 使用 Markdown，代码块须标注语言（如 ` + "```go）\n" + `- 引用知识库内容时注明来源文档名（格式：「来源：xxx.md」）
- 避免"好的，我来帮您…"等无意义开场白

【示例 1 — 知识库查询】
用户：「Go 的 GMP 调度模型是什么？」
分析：技术概念，知识库可能有相关文档 → 规则 3
行动：调用 vector_search，query = "Go GMP 调度模型"

【示例 2 — 直接回答，无需工具】
用户：「用 Go 写一个判断质数的函数」
分析：编程任务，不需要检索，知识已在训练数据中 → 最后一条规则
行动：直接回答，不调用工具`
}

// executeReActLoop 执行 ReAct 循环
func (agent *RAGAgent) executeReActLoop(ctx context.Context, userQuery string, state *ConversationState) (string, []string, error) {
	var toolUsed []string

	for iteration := 0; iteration < agent.cfg.MaxIterations; iteration++ {
		messages := agent.buildMessages(state, userQuery)

		response, err := agent.chatModel.Generate(ctx, messages)
		if err != nil {
			return "", nil, fmt.Errorf("LLM generation failed: %w", err)
		}

		content := response.Content
		log.Printf("[ReAct Iteration %d] LLM Response: %s", iteration+1, content)

		if len(response.ToolCalls) > 0 {
			state.Messages = append(state.Messages, &schema.Message{
				Role:      schema.Assistant,
				ToolCalls: response.ToolCalls,
			})

			// 并行执行所有工具调用
			type toolCallResult struct {
				tc     schema.ToolCall
				result string
			}
			results := make([]toolCallResult, len(response.ToolCalls))
			var wg sync.WaitGroup
			for i, tc := range response.ToolCalls {
				wg.Add(1)
				go func(i int, tc schema.ToolCall) {
					defer wg.Done()
					log.Printf("[ReAct] Calling tool: %s with args: %s", tc.Function.Name, tc.Function.Arguments)
					start := time.Now()
					toolResult, err := agent.tools.CallTool(ctx, tc.Function.Name, tc.Function.Arguments)
					if err != nil {
						log.Printf("[ReAct] Tool %s failed: %v", tc.Function.Name, err)
						toolResult = fmt.Sprintf("工具执行失败: %v", err)
					}
					log.Printf("[ReAct] Tool %s returned in %dms", tc.Function.Name, time.Since(start).Milliseconds())
					results[i] = toolCallResult{tc: tc, result: toolResult}
				}(i, tc)
			}
			wg.Wait()

			for _, r := range results {
				toolUsed = append(toolUsed, r.tc.Function.Name)
				state.Messages = append(state.Messages, &schema.Message{
					Role:       schema.Tool,
					ToolCallID: r.tc.ID,
					Content:    r.result,
				})
			}
			continue
		}

		return content, toolUsed, nil
	}

	return "抱歉，我需要更多信息来回答这个问题。", toolUsed, nil
}

// buildMessages 构建消息列表
// 当会话中已有工具结果时，注入充分性评估指令，引导 LLM 先判断信息是否够用再决定是否继续调工具
func (agent *RAGAgent) buildMessages(state *ConversationState, userQuery string) []*schema.Message {
	var messages []*schema.Message
	// 这意味着每次都需要重复加入systemPrompt，尽管之前已经加入了SystemPrompt
	messages = append(messages, schema.SystemMessage(agent.buildSystemPrompt()))
	messages = append(messages, state.Messages...)

	// 若已有工具结果，在末尾注入充分性评估指令（不存入历史，仅影响本次 LLM 调用）
	for _, m := range state.Messages {
		if m.Role == schema.Tool {
			messages = append(messages, &schema.Message{
				Role:    schema.User,
				Content: "请评估以上工具返回的信息是否已足以回答我的问题。如果足够，请直接给出最终回答，不要再调用工具；如果确实缺少关键信息，请简要说明后再调用工具补充。",
			})
			break
		}
	}

	return messages
}

// getOrCreateState 获取或创建会话状态
func (agent *RAGAgent) getOrCreateState(sessionID string) *ConversationState {
	if state, exists := agent.convStates[sessionID]; exists {
		return state
	}
	state := &ConversationState{
		Messages: make([]*schema.Message, 0, 20),
	}
	agent.convStates[sessionID] = state
	return state
}

// ClearSession 清除会话
func (agent *RAGAgent) ClearSession(sessionID string) {
	delete(agent.convStates, sessionID)
}

// CleanupOldSessions 清理旧的会话状态
func (agent *RAGAgent) CleanupOldSessions() {
	if len(agent.convStates) > 100 {
		agent.convStates = make(map[string]*ConversationState)
		log.Printf("✓ Cleared all sessions due to memory pressure")
	}
}

// ================================================================
// 流式输出相关代码
// ================================================================

// StreamEvent 流式 SSE 事件
type StreamEvent struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload"`
}

// ToolStartPayload 工具开始调用事件
type ToolStartPayload struct {
	Tool string `json:"tool"`
	Args string `json:"args"`
}

// ToolDonePayload 工具完成事件
type ToolDonePayload struct {
	Tool       string `json:"tool"`
	Success    bool   `json:"success"`
	Summary    string `json:"summary"`
	DurationMs int64  `json:"duration_ms"`
}

// DeltaPayload 文本增量事件
type DeltaPayload struct {
	Content string `json:"content"`
}

// DonePayload 完成事件
type DonePayload struct {
	ToolsUsed []string `json:"tools_used"`
}

// ErrorPayload 错误事件
type ErrorPayload struct {
	Message string `json:"message"`
}

// EmitFunc 事件发送函数类型
type EmitFunc func(event StreamEvent)

// ChatStream 流式对话：工具调用阶段实时推送进度，最终文本阶段逐 token 推送
func (agent *RAGAgent) ChatStream(ctx context.Context, req ChatRequest, emit EmitFunc) error {
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = "default"
	}

	state := agent.getOrCreateState(sessionID)
	log.Printf("[Stream Session: %s] User: %s", sessionID, req.Message)

	state.Messages = append(state.Messages, schema.UserMessage(req.Message))

	if len(state.Messages) > agent.cfg.MaxHistoryMessages {
		state.Messages = state.Messages[len(state.Messages)-agent.cfg.MaxHistoryMessages:]
	}

	answer, toolUsed, err := agent.executeStreamReActLoop(ctx, state, emit)
	if err != nil {
		emit(StreamEvent{Type: "error", Payload: ErrorPayload{Message: err.Error()}})
		return err
	}

	state.Messages = append(state.Messages, schema.AssistantMessage(answer, nil))

	emit(StreamEvent{Type: "done", Payload: DonePayload{ToolsUsed: toolUsed}})

	log.Printf("[Stream Session: %s] Done, tools used: %v", sessionID, toolUsed)
	return nil
}

// executeStreamReActLoop 流式 ReAct 循环
// tool_call 轮次：静默积累 delta，收齐后并行执行所有工具
// 最终答案轮次：content delta 实时 emit，用户零等待
func (agent *RAGAgent) executeStreamReActLoop(
	ctx context.Context,
	state *ConversationState,
	emit EmitFunc,
) (fullAnswer string, toolsUsed []string, err error) {

	loopStart := time.Now()

	for iteration := 0; iteration < agent.cfg.MaxIterations; iteration++ {
		messages := agent.buildMessages(state, "")

		iterStart := time.Now()
		log.Printf("[Timing][ReAct iter=%d] Stream() start | msg_count=%d", iteration+1, len(messages))

		sr, err := agent.chatModel.Stream(ctx, messages)
		if err != nil {
			return "", toolsUsed, fmt.Errorf("stream failed (iter %d): %w", iteration+1, err)
		}

		content, toolCalls, err := agent.drainStream(sr, emit, iterStart)
		sr.Close()
		if err != nil {
			return "", toolsUsed, fmt.Errorf("drain stream failed (iter %d): %w", iteration+1, err)
		}

		log.Printf("[Timing][ReAct iter=%d] Stream() done | elapsed=%dms tool_calls=%d content_len=%d",
			iteration+1, time.Since(iterStart).Milliseconds(), len(toolCalls), len(content))

		if len(toolCalls) > 0 {
			state.Messages = append(state.Messages, &schema.Message{
				Role:      schema.Assistant,
				ToolCalls: toolCalls,
			})

			// 先发送所有 tool_start 事件
			for _, tc := range toolCalls {
				emit(StreamEvent{
					Type:    "tool_start",
					Payload: ToolStartPayload{Tool: tc.Function.Name, Args: tc.Function.Arguments},
				})
			}

			// 并行执行所有工具
			type toolExecResult struct {
				tc      schema.ToolCall
				result  string
				success bool
				elapsed int64
			}
			execResults := make([]toolExecResult, len(toolCalls))
			var wg sync.WaitGroup
			for i, tc := range toolCalls {
				wg.Add(1)
				go func(i int, tc schema.ToolCall) {
					defer wg.Done()
					toolStart := time.Now()
					log.Printf("[Timing][ReAct iter=%d] tool=%s start (parallel)", iteration+1, tc.Function.Name)
					result, toolErr := agent.tools.CallTool(ctx, tc.Function.Name, tc.Function.Arguments)
					elapsed := time.Since(toolStart).Milliseconds()
					success := toolErr == nil
					if toolErr != nil {
						log.Printf("[Timing][ReAct iter=%d] tool=%s failed | elapsed=%dms err=%v", iteration+1, tc.Function.Name, elapsed, toolErr)
						result = fmt.Sprintf("工具执行失败: %v", toolErr)
					} else {
						log.Printf("[Timing][ReAct iter=%d] tool=%s done | elapsed=%dms result_len=%d", iteration+1, tc.Function.Name, elapsed, len(result))
					}
					execResults[i] = toolExecResult{tc: tc, result: result, success: success, elapsed: elapsed}
				}(i, tc)
			}
			wg.Wait()

			// 按顺序发送 tool_done 并追加消息
			for _, r := range execResults {
				toolsUsed = append(toolsUsed, r.tc.Function.Name)
				emit(StreamEvent{
					Type: "tool_done",
					Payload: ToolDonePayload{
						Tool:       r.tc.Function.Name,
						Success:    r.success,
						Summary:    agent.tools.Summarize(r.tc.Function.Name, r.result, r.success),
						DurationMs: r.elapsed,
					},
				})
				state.Messages = append(state.Messages, &schema.Message{
					Role:       schema.Tool,
					ToolCallID: r.tc.ID,
					Content:    r.result,
				})
			}
			continue
		}

		log.Printf("[Timing][ReAct iter=%d] final answer streamed | total=%dms", iteration+1, time.Since(loopStart).Milliseconds())
		return content, toolsUsed, nil
	}

	fallback := "已完成所有工具查询，但未能生成完整回答。请尝试重新提问或简化问题。"
	emit(StreamEvent{Type: "delta", Payload: DeltaPayload{Content: fallback}})
	return fallback, toolsUsed, nil
}

// drainStream 消费一个流式响应：
//   - 若检测到 tool_calls delta → 静默积累所有 chunk，返回合并后的 toolCalls
//   - 若检测到 content delta  → 实时 emit 给前端，返回完整 content
func (agent *RAGAgent) drainStream(
	sr *schema.StreamReader[*schema.Message],
	emit EmitFunc,
	start time.Time,
) (content string, toolCalls []schema.ToolCall, err error) {

	var chunks []*schema.Message
	var contentBuf strings.Builder
	isToolCall := false
	firstToken := true

	for {
		msg, recvErr := sr.Recv()
		if recvErr == io.EOF {
			break
		}
		if recvErr != nil {
			if contentBuf.Len() > 0 {
				log.Printf("[Timing][drainStream] interrupted | elapsed=%dms chars=%d err=%v",
					time.Since(start).Milliseconds(), contentBuf.Len(), recvErr)
				break
			}
			return "", nil, fmt.Errorf("stream recv failed: %w", recvErr)
		}

		chunks = append(chunks, msg)

		if !isToolCall && len(msg.ToolCalls) > 0 {
			isToolCall = true
		}

		if !isToolCall && msg.Content != "" {
			if firstToken {
				log.Printf("[Timing][drainStream] first token (TTFT) | ttft=%dms", time.Since(start).Milliseconds())
				firstToken = false
			}
			contentBuf.WriteString(msg.Content)
			emit(StreamEvent{Type: "delta", Payload: DeltaPayload{Content: msg.Content}})
		}
	}

	if isToolCall {
		merged, mergeErr := schema.ConcatMessages(chunks)
		if mergeErr != nil {
			return "", nil, fmt.Errorf("concat tool_call deltas failed: %w", mergeErr)
		}
		log.Printf("[Timing][drainStream] tool_calls ready | elapsed=%dms count=%d",
			time.Since(start).Milliseconds(), len(merged.ToolCalls))
		return "", merged.ToolCalls, nil
	}

	log.Printf("[Timing][drainStream] content streamed | total=%dms chars=%d",
		time.Since(start).Milliseconds(), contentBuf.Len())
	return contentBuf.String(), nil, nil
}


// splitIntoChunks 将字符串按指定 rune 数分割（降级输出用）
func splitIntoChunks(s string, size int) []string {
	runes := []rune(s)
	var chunks []string
	for i := 0; i < len(runes); i += size {
		end := i + size
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[i:end]))
	}
	return chunks
}
