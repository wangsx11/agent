# RAG Agent 优化方向

> 范围：仅涉及 Agent 核心流程、工具系统、向量检索、前端交互反馈，不包含用户认证与历史数据持久化。

---

## 一、流式输出（优先级：高）

### 1.1 当前问题

用户发送消息后，前端 **阻塞等待** 直到整个 ReAct 循环全部结束才拿到结果。当 Agent 需要多次调用工具时，等待时间可能超过 10 秒，交互体验很差。

```
现在：用户问 → [等 10s 什么都没有] → 突然整段文字出现
期望：用户问 → Agent 思考中... → 调用工具... → 文字逐字流出
```

### 1.2 后端改造（SSE）

**`internal/handler/chat.go`** — 将 JSON 响应改为 Server-Sent Events：

```go
// 事件类型定义（新增）
type StreamEvent struct {
    Type    string `json:"type"`    // "thinking" | "tool_call" | "tool_result" | "delta" | "done" | "error"
    Content string `json:"content"` // 事件内容
    Tool    string `json:"tool,omitempty"`
}

// Chat Handler 改为 SSE
func (h *ChatHandler) Chat(c *gin.Context) {
    // ... 参数解析同前 ...

    c.Header("Content-Type", "text/event-stream")
    c.Header("Cache-Control", "no-cache")
    c.Header("Connection", "keep-alive")
    c.Header("X-Accel-Buffering", "no")

    c.Stream(func(w io.Writer) bool {
        err := h.agent.ChatStream(ctx, req, func(evt StreamEvent) {
            data, _ := json.Marshal(evt)
            fmt.Fprintf(w, "data: %s\n\n", data)
        })
        if err != nil {
            // 发送错误事件
        }
        return false
    })
}
```

**`internal/agent/rag_agent.go`** — 新增 `ChatStream` 方法，在 ReAct 每个关键节点回调事件：

```go
func (agent *RAGAgent) ChatStream(ctx context.Context, req ChatRequest,
    emit func(StreamEvent)) error {

    // 1. 工具调用时通知前端
    emit(StreamEvent{Type: "tool_call", Tool: toolName, Content: toolArgs})

    // 2. 工具结果时通知前端
    emit(StreamEvent{Type: "tool_result", Tool: toolName, Content: result})

    // 3. 最终答案使用 LLM 流式接口，逐 token 推送
    stream, _ := agent.chatModel.Stream(ctx, messages)
    for chunk := range stream {
        emit(StreamEvent{Type: "delta", Content: chunk.Content})
    }

    emit(StreamEvent{Type: "done"})
}
```

### 1.3 前端改造（`web/script.js`）

```javascript
async function sendMessage() {
    const response = await fetch(`${API_BASE}/chat`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ session_id: state.sessionId, message: msg })
    });

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let msgId = createAssistantMessagePlaceholder(); // 创建空消息气泡

    while (true) {
        const { done, value } = await reader.read();
        if (done) break;

        const lines = decoder.decode(value).split('\n');
        for (const line of lines) {
            if (!line.startsWith('data: ')) continue;
            const evt = JSON.parse(line.slice(6));

            if (evt.type === 'tool_call')    showToolCallBadge(msgId, evt.tool);
            if (evt.type === 'tool_result')  markToolDone(msgId, evt.tool);
            if (evt.type === 'delta')        appendTextChunk(msgId, evt.content);
            if (evt.type === 'done')         finalizeMessage(msgId);
        }
    }
}
```

---

## 二、前端过程反馈（优先级：高）

### 2.1 当前问题

- 用户看不到 Agent 正在执行哪个工具，也看不到工具返回了什么
- 思考中只有三个跳动的点，无任何语义信息
- 工具调用结果（`tool_used`）在最终消息底部以小 badge 展示，但在过程中不可见

### 2.2 目标效果（参考 Claude 官网）

```
┌──────────────────────────────────────────────────────┐
│ 🤔 正在分析问题...                                    │
│                                                       │
│ ⚡ 调用工具：知识库检索                               │
│    查询："Go GMP 调度模型"                            │
│    ✅ 找到 3 条相关文档                               │
│                                                       │
│ ⚡ 调用工具：网络搜索                                 │
│    查询："Go 1.22 GMP 调度最新变化"                   │
│    ✅ 返回 5 条搜索结果                               │
│                                                       │
│ 📝 正在生成回答...                                    │
│                                                       │
│ GMP 调度模型是 Go 运行时的核心组件...（流式输出）     │
└──────────────────────────────────────────────────────┘
```

### 2.3 实现要点

**新增 `ProcessPanel` 组件**（`web/script.js`）：

- 每次 `tool_call` 事件 → 插入一行"正在调用 X 工具"
- 每次 `tool_result` 事件 → 该行追加"✅ 完成 / ❌ 失败"
- 工具执行细节默认折叠，点击可展开查看原始返回值
- 全部工具完成后，无缝过渡到流式文字输出

### 2.4 工具调用耗时展示

在每个工具 badge 旁展示执行耗时（ms），帮助用户了解性能瓶颈。

---

## 三、Prompt 工程优化（优先级：高）

### 3.1 当前问题

`buildSystemPrompt()` 存在以下不足：

| 问题 | 具体表现 |
|------|----------|
| 工具描述冗余 | 系统 Prompt 里列了描述，工具定义里又列了一遍，LLM 收到重复信息 |
| 没有 few-shot 示例 | LLM 对何时调用哪个工具判断不稳定 |
| 强制 ReAct 格式 | 要求 LLM 输出"思考/行动/观察"文字，但实际靠 tool_calls 机制，格式要求多余且易混淆 |
| 工具选择规则模糊 | "只有确定可以找到时才用 vector_search" — LLM 无法量化"确定" |

### 3.2 改进后的 Prompt 结构

```
你是一个基于知识库的智能问答助手。

【工具选择规则】
- 用户询问与已上传文档相关的内容 → 优先用 vector_search
- 问题涉及最新时事、实时数据 → 用 web_search
- 问题明确询问时间 → 用 get_current_time
- 问题明确询问天气 → 用 get_weather
- 以上都不符合 → 直接回答，不调用工具

【重要约束】
- 单次对话最多调用 5 次工具，防止无限循环
- 工具调用失败时，告知用户并给出替代方案，不要重复调用
- 知识库检索无结果时，主动询问用户是否需要网络搜索
- 最终回答使用 Markdown 格式，代码示例务必加语言标注

【回答质量要求】
- 基于工具返回内容作答，不编造数据
- 引用知识库内容时注明来源文档名
- 回答简洁有条理，避免无意义的开场白
```

### 3.3 Few-shot 示例（可选加入）

为工具选择加 2-3 个典型案例，显著提升工具调用准确率：

```
【示例】
用户："Go 语言的 goroutine 是什么？"
→ 分析：用户询问技术概念，知识库可能有相关文档
→ 行动：先调用 vector_search，无结果再考虑直接回答

用户："今天几号？"
→ 分析：询问时间，无需检索
→ 行动：直接调用 get_current_time
```

---

## 四、ReAct 循环优化（优先级：中）

### 4.1 当前问题

```go
const maxIterations = 6  // 固定上限，无自适应逻辑
```

- 最大 6 次迭代是硬编码，复杂问题可能不够，简单问题浪费
- 达到上限后返回"我需要更多信息"，用户体验差
- 同一工具可以被重复调用（无去重逻辑）
- 工具调用失败时直接继续，没有重试机制
- 工具间调用是串行的，彼此独立的工具可以并行

### 4.2 改进方向

**① 并行工具调用**（当 LLM 一次请求多个工具时）

```go
// 当 response.ToolCalls 长度 > 1 时，并行执行
var wg sync.WaitGroup
results := make([]toolResult, len(toolCalls))

for i, tc := range response.ToolCalls {
    wg.Add(1)
    go func(i int, tc schema.ToolCall) {
        defer wg.Done()
        result, err := agent.tools.CallTool(ctx, tc.Function.Name, tc.Function.Arguments)
        results[i] = toolResult{tc: tc, result: result, err: err}
    }(i, tc)
}
wg.Wait()
```

**② 工具调用去重**

```go
calledTools := make(map[string]int) // tool_name -> 调用次数
const maxSameToolCalls = 2

if calledTools[toolName] >= maxSameToolCalls {
    // 跳过，向 LLM 说明该工具已调用过
}
```

**③ 到达上限时的降级处理**

不返回"需要更多信息"，而是将已收集到的工具结果汇总，让 LLM 基于现有信息给出最佳答案。

**④ 工具失败时的重试与降级**

```go
// 工具失败 → 告知 LLM 具体错误 → LLM 决定是否换工具或直接回答
toolResult = fmt.Sprintf(
    "[工具 %s 执行失败] 原因：%v。请基于已有信息作答，或尝试其他工具。",
    toolName, err,
)
```

---

## 五、向量检索质量提升（优先级：中）

### 5.1 当前问题

| 参数/策略 | 当前值 | 问题 |
|-----------|--------|------|
| topK | 3 | 复杂问题可能需要更多上下文 |
| 相似度阈值 | 0.1 | 阈值过低，不相关文档也会被召回 |
| 分块大小 | 500 字符 | 对长段落可能截断语义 |
| 分块策略 | 固定字符数 | 不考虑段落边界 |
| 检索方式 | 纯向量检索 | 关键词匹配缺失 |

### 5.2 改进方向

**① 提高相似度阈值**

将阈值从 `0.1` 提高到 `0.5`，减少噪音文档干扰 LLM 生成。

**② 动态 topK**

根据问题复杂度动态调整 topK：
- 简短问题（< 10 字） → topK=2
- 普通问题 → topK=3
- 复杂问题（含多个关键词） → topK=5

**③ 语义感知分块**

不再按固定字符数分块，而是优先按段落/标题边界切割：

```go
// 先按 \n\n 分段，再按 size 合并相邻段落
// 保证每个 chunk 是完整的语义单元
func semanticChunk(content string, maxSize int) []string {
    paragraphs := strings.Split(content, "\n\n")
    // 将短段落合并，将超长段落再切分
}
```

**④ 检索结果注入格式优化**

目前将检索结果拼成字符串直接传给 LLM，改为结构化模板提升 LLM 理解：

```
【知识库检索结果 - 共 3 条】

[1] 来源：go_backend_interview.md（相似度：0.87）
内容：GMP 调度模型中，G 代表 goroutine...

[2] 来源：go_backend_interview.md（相似度：0.79）
内容：M 代表操作系统线程...

[3] ...

请基于以上内容回答用户问题，如内容不足请说明。
```

**⑤ 混合检索（Hybrid Search）**（可选，较复杂）

在向量检索之外增加关键词检索（BM25），对结果加权融合，提升精确匹配能力。

---

## 六、工具系统扩展（优先级：中）

### 6.1 当前工具的不足

| 工具 | 问题 |
|------|------|
| `vector_search` | 返回内容不含相似度分数，LLM 无法判断置信度 |
| `web_search` | Mock 模式下返回无意义固定文本，干扰 LLM 决策 |
| `get_weather` | 仅支持城市名，不支持"我在哪里"等模糊表达 |
| 所有工具 | 无调用耗时统计，无法监控性能 |

### 6.2 建议新增工具

**① 代码执行工具** `code_executor`

允许 LLM 生成并执行简单的 Go/Python 代码片段，用于数值计算、数据处理：

```go
// 在安全沙箱中执行代码（例如 WebAssembly 或 Docker 容器）
// 输入：代码字符串、语言类型
// 输出：stdout/stderr
```

**② 知识库文档列表工具** `list_documents`

让 LLM 知道当前知识库中有哪些文档，避免检索不存在的内容：

```go
// 返回当前 Milvus collection 中所有不重复的 source 字段值
// 输出：["go_backend_interview.md", "system_design.txt", ...]
```

**③ 多轮澄清工具** `ask_clarification`

当问题模糊时，允许 Agent 主动向用户提问，而不是猜测用户意图：

```go
// 触发条件：LLM 判断问题不够明确
// 前端收到此工具调用时，显示一个问题气泡，等待用户补充
```

### 6.3 工具注册机制改进

目前新增工具需要修改 `tools.go` 和 `GetToolInfos()` 两处，建议改为注册模式：

```go
type ToolRegistry struct {
    tools map[string]ToolHandler
}

func (r *ToolRegistry) Register(name string, info *schema.ToolInfo, handler ToolHandler) {
    r.tools[name] = handler
}

// 新增工具只需一行
registry.Register("list_documents", listDocInfo, listDocHandler)
```

---

## 七、知识库管理（优先级：中）

### 7.1 当前问题

- 上传文档后无法删除，知识库只增不减
- 无法查看已索引文档的详细信息（大小、分块数、索引时间）
- 重复上传同名文件会产生重复数据
- 无法更新已索引文档（先删后插）

### 7.2 建议新增接口

```
GET  /api/documents          — 列出所有已索引文档
DELETE /api/documents/:name  — 删除指定文档（按 source 过滤删除 Milvus 中的数据）
POST /api/documents/reindex  — 重新索引指定文档
```

### 7.3 去重逻辑

上传时检查 Milvus 中是否已存在同名 source，若存在则先删除旧数据再插入：

```go
func (c *MilvusClient) DeleteBySource(ctx context.Context, source string) error {
    expr := fmt.Sprintf(`source == "%s"`, source)
    return c.client.Delete(ctx, c.collectionName, "", expr)
}
```

### 7.4 前端知识库面板

在左侧侧边栏的文档列表中，为每个文档添加：
- 分块数量（来自上传接口返回的 `chunks_count`）
- 删除按钮（调用删除接口）
- 悬浮提示显示文件大小和上传时间

---

## 八、上下文窗口管理（优先级：低）

### 8.1 当前问题

```go
const maxHistoryMessages = 20
// 超过 20 条直接截断最旧的消息
```

简单截断会丢失重要的上下文信息（比如用户之前说明的背景）。

### 8.2 改进方向

**① 保留系统消息 + 第一条用户消息**

第一条用户消息往往包含最重要的背景，不应随意丢弃。

**② 消息摘要压缩**

当历史超过阈值时，调用一次 LLM 对旧消息做摘要，用摘要替换详细历史：

```go
if len(state.Messages) > 20 {
    summary := summarizeMessages(ctx, state.Messages[:10])
    state.Messages = append(
        []*schema.Message{schema.SystemMessage("对话摘要：" + summary)},
        state.Messages[10:]...,
    )
}
```

**③ Token 级别控制**

以 token 数（而非消息条数）为阈值，更准确地控制上下文窗口大小。

---

## 九、错误处理与可观测性（优先级：低）

### 9.1 当前问题

- 所有日志直接 `log.Printf` 到 stdout，无结构化格式
- 工具失败时仅打印日志，前端收到的是 LLM 二次包装的错误描述
- 没有 LLM 调用的耗时统计
- 没有 Agent 整体的成功率/失败率统计

### 9.2 改进方向

**① 结构化日志**

```go
// 使用 slog（Go 1.21 标准库）替代 log.Printf
slog.Info("tool called",
    "session", sessionID,
    "tool", toolName,
    "duration_ms", elapsed.Milliseconds(),
    "success", err == nil,
)
```

**② 前端错误分类展示**

将错误分为三类，在前端用不同样式展示：
- `tool_error`：某个工具调用失败，但 Agent 仍在运行
- `llm_error`：LLM 调用失败，无法继续
- `timeout`：请求超时（建议设置 60s 超时）

**③ 请求超时控制**

```go
ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
defer cancel()
```

---

## 优化优先级汇总

| 编号 | 优化项 | 优先级 | 改动范围 | 预估工作量 |
|------|--------|--------|----------|------------|
| 一 | 流式输出（SSE） | ⭐⭐⭐ 高 | 后端 handler + agent + 前端 | 大 |
| 二 | 前端过程反馈 | ⭐⭐⭐ 高 | 前端 JS/CSS | 中 |
| 三 | Prompt 优化 | ⭐⭐⭐ 高 | rag_agent.go | 小 |
| 四 | ReAct 循环优化 | ⭐⭐ 中 | rag_agent.go | 中 |
| 五 | 检索质量提升 | ⭐⭐ 中 | indexer + tools | 中 |
| 六 | 工具系统扩展 | ⭐⭐ 中 | tools.go | 中 |
| 七 | 知识库管理接口 | ⭐⭐ 中 | handler + vector | 中 |
| 八 | 上下文窗口管理 | ⭐ 低 | rag_agent.go | 小 |
| 九 | 可观测性 | ⭐ 低 | 全局 | 小 |

---

*文档生成时间：2026-03-26*
