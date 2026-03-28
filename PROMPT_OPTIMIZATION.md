# 第三条优化方案：Prompt 工程优化

> 对应 OPTIMIZATION.md 第三节，改动范围：`internal/agent/rag_agent.go`、`internal/agent/tools.go`

---

## 一、现状分析

### 1.1 定位当前代码

**`internal/agent/rag_agent.go` — `buildSystemPrompt()`**（第 109-139 行）

```go
func (agent *RAGAgent) buildSystemPrompt() string {
    toolDesc := agent.tools.GetToolDescriptions()

    return fmt.Sprintf(`你是一个智能助手，可以使用工具来回答用户的问题。

可用工具：
1. vector_search - %s
2. web_search - %s
3. get_current_time - %s
4. get_weather - %s

工作流程（ReAct 模式）：
1. 思考（Thought）：分析用户问题，判断是否需要使用工具
2. 行动（Action）：如果需要，选择合适的工具并执行
3. 观察（Observation）：查看工具返回的结果
4. 回答（Answer）：基于观察结果，给用户一个清晰的回答

重要规则：
- 只有当你确定可以在知识库中找到相关信息时才使用 vector_search
- ...`)
}
```

**`internal/agent/tools.go` — `GetToolDescriptions()`**（第 358-365 行）和 **`GetToolInfos()`**（第 381-434 行）

```go
// GetToolDescriptions — 返回纯文本描述，给 buildSystemPrompt 使用
func (t *Tools) GetToolDescriptions() map[string]string {
    return map[string]string{
        "vector_search": "向量检索工具：从知识库中检索相关文档。使用场景：...",
        "web_search":    "网络搜索工具：从互联网搜索最新信息。使用场景：...",
        ...
    }
}

// GetToolInfos — 返回 schema.ToolInfo，用于 LLM BindTools，Desc 字段内容与上方完全相同
func (t *Tools) GetToolInfos() []*schema.ToolInfo {
    return []*schema.ToolInfo{
        {Name: "vector_search", Desc: "向量检索工具：从知识库中检索相关文档。使用场景：..."},
        ...
    }
}
```

---

### 1.2 四个核心问题

| # | 问题 | 代码证据 | 实际影响 |
|---|------|----------|----------|
| 1 | **工具描述重复** | `GetToolDescriptions()` 与 `GetToolInfos()` 的 `Desc` 文本相同；`buildSystemPrompt` 再将描述文本拼入系统 Prompt | LLM 在 system message 和 tool schema 中看到相同描述两次，浪费 token，且两处若不同步会产生矛盾 |
| 2 | **无 few-shot 示例** | Prompt 只有规则，没有示例 | 工具选择不稳定，尤其是"知识库有没有相关内容"的判断，LLM 经常猜错 |
| 3 | **强制 ReAct 文字格式** | 要求输出"思考/行动/观察"字段，但实际使用 `tool_calls` 机制 | LLM 有时混淆：把工具调用写成文本，或在 content 中重复输出 tool_calls 内容，干扰解析 |
| 4 | **工具选择规则模糊** | `"只有确定可以在知识库中找到相关信息时才使用 vector_search"` — "确定"无法量化 | LLM 对知识库相关性判断摇摆，同类问题有时调用有时不调用 |

---

## 二、改造方案

### 2.1 消除工具描述重复

**核心思路**：工具的完整语义描述只放在 `GetToolInfos()` 的 `Desc` 字段（由 LLM BindTools 时自动注入 tool schema），系统 Prompt 中**不再重复列举工具描述**，改为只写工具选择规则。同时删除 `GetToolDescriptions()` 方法。

**改动 1：`tools.go` — 删除 `GetToolDescriptions()`，增强 `GetToolInfos()` 描述**

当前 `GetToolInfos()` 中工具描述较简短，需将原来分散在 `GetToolDescriptions()` 里的文字统一到 `GetToolInfos()` 的 `Desc` 中，确保只有一个事实来源：

```go
// 删除 GetToolDescriptions()，将描述全部维护在 GetToolInfos()

func (t *Tools) GetToolInfos() []*schema.ToolInfo {
    return []*schema.ToolInfo{
        {
            Name: "vector_search",
            // 描述只在这里维护，buildSystemPrompt 不再重复
            Desc: "从知识库中检索相关文档片段。适用：用户询问与已上传文档相关的内容，如技术概念、项目资料等。",
            ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
                "query": {
                    Type:     schema.String,
                    Desc:     "检索关键词或自然语言问题",
                    Required: true,
                },
            }),
        },
        {
            Name: "web_search",
            Desc: "从互联网实时搜索信息。适用：最新新闻、时事、近期发布的内容，或知识库中明确不存在的信息。",
            ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
                "query": {
                    Type:     schema.String,
                    Desc:     "搜索关键词",
                    Required: true,
                },
            }),
        },
        {
            Name: "get_current_time",
            Desc: "返回当前日期和时间（北京时间）。适用：用户询问现在几点、今天日期、星期几等时间相关问题。",
            ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
                "city": {
                    Type:     schema.String,
                    Desc:     "城市名（可选），不填则返回北京时间",
                    Required: false,
                },
            }),
        },
        {
            Name: "get_weather",
            Desc: "查询指定城市的实时天气。适用：用户询问某城市天气、温度、是否下雨等气象问题。",
            ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
                "city": {
                    Type:     schema.String,
                    Desc:     "城市名称，如：北京、上海、广州",
                    Required: true,
                },
            }),
        },
    }
}
```

---

### 2.2 重写 `buildSystemPrompt()`

新 Prompt 做三件事：
1. 明确角色定位
2. 用**决策树**形式写工具选择规则（可量化，LLM 易遵循）
3. 加入 2 个 few-shot 示例，覆盖最容易出错的两种场景

**改动 2：`rag_agent.go` — 替换 `buildSystemPrompt()`**

```go
// buildSystemPrompt 构建系统提示词
// 工具描述已由 BindTools 注入 tool schema，此处只写规则和示例，不重复描述工具。
func (agent *RAGAgent) buildSystemPrompt() string {
    return `你是一个基于知识库的智能问答助手。

【工具选择规则】
按以下顺序判断，匹配到第一条即停止：

1. 问题涉及时间/日期（"现在几点""今天几号""星期几"）
   → 调用 get_current_time

2. 问题涉及天气（"天气怎么样""会下雨吗""温度多少"）
   → 调用 get_weather（城市名从问题中提取，缺失则询问用户）

3. 问题涉及技术概念、知识点、或与"已上传的文档/资料"明确相关
   → 调用 vector_search；若返回"未在知识库中找到"，再考虑 web_search 或直接回答

4. 问题涉及近期发生的事件、最新数据、或明确要求搜索互联网
   → 调用 web_search

5. 以上均不符合（日常闲聊、逻辑推理、数学计算等）
   → 直接回答，不调用工具

【重要约束】
- 单次对话最多调用 5 次工具，超出后基于已有结果直接作答
- 同一工具相同参数不重复调用
- 工具失败时，告知用户原因并给出替代方案，不要重试相同调用
- 知识库返回空结果时，主动告知用户并询问是否需要网络搜索

【回答格式】
- 使用 Markdown，代码块须标注语言（如 ` + "```go）" + `
- 引用知识库内容时注明来源文档名（格式：「来源：xxx.md」）
- 回答简洁有条理，避免"好的，我来帮您…"等无意义开场白

【示例 1 — 知识库查询】
用户：「Go 的 GMP 调度模型是什么？」
分析：技术概念，知识库可能有相关文档 → 规则 3
行动：调用 vector_search，query = "Go GMP 调度模型"

【示例 2 — 直接回答，无需工具】
用户：「用 Go 写一个判断质数的函数」
分析：编程任务，不需要检索，知识已在训练数据中 → 规则 5
行动：直接回答，不调用工具`
}
```

---

### 2.3 修复 `Chat()` 中的死代码

当前代码存在一个额外问题：`Chat()` 方法在调用 `executeReActLoop()` 之前，构建了 `allMessages` 却从未使用：

**`rag_agent.go`**（第 95-97 行）
```go
// 构建消息列表（系统提示 + 历史消息）
var allMessages []*schema.Message
allMessages = append(allMessages, schema.SystemMessage(systemPrompt))
allMessages = append(allMessages, state.Messages...)
// ↑ allMessages 后续完全没有被使用
```

同时 `Chat()` 中声明了 `systemPrompt` 变量，但 Prompt 实际在 `buildMessages()` 内部重复构建。应一并清理。

**改动 3：清理 `Chat()` 中未使用的代码**

```go
func (agent *RAGAgent) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
    sessionID := req.SessionID
    if sessionID == "" {
        sessionID = "default"
    }

    state := agent.getOrCreateState(sessionID)
    log.Printf("[Session: %s] User: %s", sessionID, req.Message)

    state.Messages = append(state.Messages, schema.UserMessage(req.Message))

    const maxHistoryMessages = 20
    if len(state.Messages) > maxHistoryMessages {
        state.Messages = state.Messages[len(state.Messages)-maxHistoryMessages:]
    }

    // 直接执行 ReAct 循环（删除未使用的 systemPrompt 和 allMessages 变量）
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
```

---

## 三、完整改动汇总

### `internal/agent/tools.go`

| 位置 | 变更类型 | 说明 |
|------|----------|------|
| `GetToolDescriptions()` 整个方法 | **删除** | 无需单独维护文本描述，tool schema 已包含 |
| `GetToolInfos()` 各工具 `Desc` 字段 | **更新** | 精简措辞，去掉冗余"使用场景："前缀，与 Prompt 规则表述保持一致 |

### `internal/agent/rag_agent.go`

| 位置 | 变更类型 | 说明 |
|------|----------|------|
| `buildSystemPrompt()` 函数体 | **重写** | 去掉工具描述，改为决策树规则 + few-shot 示例 |
| `buildSystemPrompt()` 参数 | **简化** | 不再需要调用 `GetToolDescriptions()`，函数变为纯字符串 |
| `Chat()` 中 `systemPrompt` 和 `allMessages` 变量 | **删除** | 死代码清理，消除 Go 编译器"未使用变量"警告 |

---

## 四、改动影响评估

| 维度 | 改动前 | 改动后 |
|------|--------|--------|
| 系统 Prompt token 数（估算） | ~350 tokens | ~280 tokens（节省约 20%） |
| 工具描述维护点 | 2 处（`GetToolDescriptions` + `GetToolInfos`） | 1 处（仅 `GetToolInfos`） |
| 工具选择准确性 | 规则模糊，LLM 摇摆 | 决策树 + 示例，逻辑清晰 |
| ReAct 文字格式干扰 | 有（Prompt 要求输出"思考/行动/观察"） | 消除 |
| 涉及文件数 | — | 2 个（`tools.go`、`rag_agent.go`） |
| 是否影响对外接口 | — | 否（仅内部实现） |
| 是否需要重启服务 | — | 是（重新编译运行） |

---

## 五、实施步骤

```
步骤 1：修改 internal/agent/tools.go
  a. 删除 GetToolDescriptions() 方法（第 358-365 行）
  b. 更新 GetToolInfos() 各工具 Desc 字段（参见 2.1 节）

步骤 2：修改 internal/agent/rag_agent.go
  a. 重写 buildSystemPrompt()，删除 toolDesc 引用（参见 2.2 节）
  b. 清理 Chat() 中未使用的 systemPrompt、allMessages 变量（参见 2.3 节）

步骤 3：编译验证
  go build ./...

步骤 4：功能回归测试（手动覆盖以下场景）
  ✅ 询问知识库中存在的内容    → 应调用 vector_search
  ✅ 询问知识库中不存在的内容  → 应直接回答或跟进 web_search
  ✅ 询问时间/日期             → 应调用 get_current_time，不误触 web_search
  ✅ 询问天气                  → 应调用 get_weather
  ✅ 日常聊天/数学题/代码生成  → 不应调用任何工具
```

---

*文档生成时间：2026-03-26*
