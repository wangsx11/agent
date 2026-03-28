# RAG Agent - 智能对话系统

基于 Go 语言、Eino 框架、Gin 框架和 Milvus 向量数据库的 RAG（检索增强生成）智能对话系统。

## 功能特点

- **知识库索引**：上传 TXT/Markdown 文件，自动分块、向量化并存储到 Milvus
- **RAG 对话**：基于向量检索的智能问答，自动选择工具（知识库/网络搜索）
- **ReAct Agent**：采用 ReAct 模式的 Agent，自动决定调用哪个工具
- **简洁前端**：纯 HTML/CSS/JS 实现的美观界面

## 技术架构

```
┌─────────────────────────────────────────────────────────┐
│                      前端 (Web)                          │
│    ┌─────────────────┐        ┌─────────────────┐      │
│    │   文件上传区域    │        │    对话区域      │      │
│    └────────┬────────┘        └────────┬────────┘      │
└─────────────┼───────────────────────────┼────────────────┘
              │                           │
              ▼                           ▼
┌─────────────────────────────────────────────────────────┐
│                   Gin HTTP Server                        │
│    ┌─────────────────┐        ┌─────────────────┐      │
│    │  /api/upload    │        │   /api/chat     │      │
│    └────────┬────────┘        └────────┬────────┘      │
└─────────────┼───────────────────────────┼────────────────┘
              │                           │
              ▼                           ▼
┌─────────────────────────────────────────────────────────┐
│                    RAG Agent                             │
│    ┌─────────────────────────────────────────────────┐  │
│    │              Eino ReAct Agent                    │  │
│    │  ┌──────────────┐    ┌──────────────┐          │  │
│    │  │ Vector Search │    │ Web Search   │          │  │
│    │  │    Tool      │    │    Tool      │          │  │
│    │  └───────┬──────┘    └───────┬──────┘          │  │
│    └──────────┼───────────────────┼──────────────────┘  │
└───────────────┼───────────────────┼─────────────────────┘
                │                   │
                ▼                   ▼
┌─────────────────────────────────────────────────────────┐
│                  外部服务                                │
│    ┌─────────────────┐    ┌─────────────────┐          │
│    │   Milvus        │    │  LLM API        │          │
│    │   (向量存储)     │    │  (对话生成)      │          │
│    └─────────────────┘    └─────────────────┘          │
│    ┌─────────────────┐    ┌─────────────────┐          │
│    │  Embedding API  │    │  Search API     │          │
│    │  (向量化)       │    │  (可选)          │          │
│    └─────────────────┘    └─────────────────┘          │
└─────────────────────────────────────────────────────────┘
```

## 项目结构

```
agent-demo/
├── main.go                     # 程序入口
├── go.mod                      # Go 模块文件
├── go.sum                      # 依赖锁定
├── .env.example                # 环境变量示例
├── config/
│   └── config.go               # 配置管理
├── internal/
│   ├── handler/
│   │   ├── upload.go           # 文件上传接口
│   │   └── chat.go             # 对话接口
│   ├── agent/
│   │   ├── rag_agent.go        # Eino Agent 实现
│   │   └── tools.go            # 工具定义
│   ├── indexer/
│   │   └── indexer.go          # 文档索引逻辑
│   ├── vector/
│   │   └── milvus_client.go    # Milvus 客户端
│   └── embed/
│       └── embedder.go         # Embedding API 客户端
├── web/
│   ├── index.html              # 前端页面
│   ├── style.css               # 样式文件
│   └── script.js               # 前端交互逻辑
└── README.md                   # 本文档
```

## 环境准备

### 1. 系统要求

- **Go 版本**: 1.21 或更高
- **Milvus**: 2.3.x 或更高（推荐使用 Docker 部署）
- **操作系统**: Linux/macOS/Windows (WSL)

### 2. 安装 Go

访问 [Go 官方网站](https://go.dev/dl/) 下载并安装 Go 1.21+。

验证安装：
```bash
go version
# 输出类似: go version go1.21.x linux/amd64
```

### 3. 启动 Milvus

使用 Docker 启动 Milvus（推荐）：

```bash
# 创建网络
docker network create milvus

# 启动 etcd（Milvus 依赖）
docker run -d \
    --name etcd \
    --network milvus \
    -p 2379:2379 \
    -p 2389:2389 \
    -e ALLOW_NONE_AUTHENTICATION=yes \
    -e ETCD_AUTO_COMPACTION_MODE=revision \
    -e ETCD_AUTO_COMPACTION_RETENTION=1000 \
    -e ETCD_QUOTA_BACKEND_BYTES=4294967296 \
    -e ETCD_SNAPSHOT_COUNT=50000 \
    bitnami/etcd:latest

# 启动 Milvus
docker run -d \
    --name milvus \
    --network milvus \
    -p 19530:19530 \
    -p 9091:9091 \
    -e ETCD_ENDPOINTS=etcd:2379 \
    -e COMMON_STORAGYPE=local \
    milvusdb/milvus:v2.3.5
```

等待 Milvus 启动完成（约 30 秒）：
```bash
# 检查 Milvus 状态
docker logs milvus 2>&1 | tail -20
```

## API Key 获取指南

### 1. SiliconFlow（推荐 - 国内可用）

SiliconFlow 是一个国内可用的 AI API 平台，支持 OpenAI 兼容格式。

**注册地址**: https://siliconflow.cn/

**步骤**:
1. 访问 https://siliconflow.cn/ 并注册账号
2. 完成实名认证（国内平台需要）
3. 进入控制台，点击「API Key」创建新的 Key
4. 充值或使用免费额度（新用户有免费额度）

**推荐配置**:
```bash
# Embedding 配置
EMBEDDING_API_KEY=你的API-Key
EMBEDDING_BASE_URL=https://api.siliconflow.cn/v1
EMBEDDING_MODEL=Pro/text-embedding-2

# LLM 配置
LLM_API_KEY=你的API-Key
LLM_BASE_URL=https://api.siliconflow.cn/v1
LLM_MODEL=/
```

### 2.  AI（国内可用）

 AI 是国内的 LLM 提供商，有免费额度。

**注册地址**: https://open.bigmodel.cn/

**步骤**:
1. 访问并注册账号
2. 进入控制台 → API Keys → 创建新 Key
3. 获取免费 Token 额度

**推荐配置**:
```bash
# Embedding 配置
EMBEDDING_API_KEY=你的API-Key
EMBEDDING_BASE_URL=https://open.bigmodel.cn/api/paas/v4
EMBEDDING_MODEL=embedding-2

# LLM 配置
LLM_API_KEY=你的API-Key
LLM_BASE_URL=https://open.bigmodel.cn/api/paas/v4
LLM_MODEL=-flash
```

### 3. OpenAI（需要海外账号）

如果你有 OpenAI 账号，可以使用 OpenAI API。

**注册地址**: https://platform.openai.com/

**步骤**:
1. 访问并注册账号
2. 绑定信用卡（部分地区支持）
3. 创建 API Key：https://platform.openai.com/api-keys

**推荐配置**:
```bash
# Embedding 配置
EMBEDDING_API_KEY=sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxx
EMBEDDING_BASE_URL=https://api.openai.com/v1
EMBEDDING_MODEL=text-embedding-3-small

# LLM 配置
LLM_API_KEY=sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxx
LLM_BASE_URL=https://api.openai.com/v1
LLM_MODEL=gpt-3.5-turbo
```

### 4. 搜索 API（可选）

**SerpAPI** 提供 Google 搜索结果：
- 注册地址: https://serpapi.com/
- 免费额度: 100 次/月
- 如果不配置，将使用 Mock 模式（返回模拟搜索结果）

## 运行步骤

### 1. 克隆或创建项目

```bash
# 进入项目目录
cd agent-demo

# 或者克隆（如果已上传到 Git）
# git clone <repo-url> agent-demo
```

### 2. 配置环境变量

```bash
# 复制环境变量示例文件
cp .env.example .env

# 编辑 .env 文件，填入你的配置
vim .env
```

**最小配置示例**（使用 SiliconFlow）:
```bash
# .env 文件内容
SERVER_PORT=8080
MILVUS_HOST=localhost
MILVUS_PORT=19530

# SiliconFlow API（国内可用）
EMBEDDING_API_KEY=sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxx
EMBEDDING_BASE_URL=https://api.siliconflow.cn/v1
EMBEDDING_MODEL=Pro/text-embedding-2

LLM_API_KEY=sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxx
LLM_BASE_URL=https://api.siliconflow.cn/v1
LLM_MODEL=/-V2.5

# 搜索（使用 Mock 模式）
SEARCH_MOCK=true
```

### 3. 下载依赖

```bash
# 下载所有依赖
go mod tidy
```

如果 `go mod tidy` 失败（因为 go.mod 中的示例版本可能需要更新），手动创建依赖：

```bash
# 初始化 Go 模块（如果需要）
go mod init agent-demo

# 添加依赖
go get github.com/gin-gonic/gin@v1.9.1
go get github.com/gin-contrib/cors@v1.5.0
go get github.com/joho/godotenv@v1.5.1
go get github.com/milvus-io/milvus-sdk-go/v2@v2.3.5
go get github.com/cloudwego/eino@latest
```

### 4. 启动服务

```bash
# 运行服务
go run main.go
```

如果编译成功，你应该看到类似输出：

```
🚀 启动 RAG Agent 服务...
✓ 配置加载成功
📦 初始化 Milvus 客户端...
✓ Connected to Milvus at localhost:19530
✓ Collection 'document_chunks' already exists
🔗 初始化 Embedding 服务...
✓ Embedding 服务连接成功，向量维度: 1024
✓ 索引器初始化成功（分块大小: 500, 重叠: 50）
✓ Agent 工具初始化成功（Mock 模式: true）
🤖 初始化 RAG Agent...
✓ RAG Agent 初始化成功（模型: /）
🌐 服务启动成功，访问地址: http://localhost:8080
📄 前端页面: http://localhost:8080/
```

### 5. 访问前端页面

打开浏览器访问: http://localhost:8080/

## 测试方法

### 1. 使用 curl 测试 API

**健康检查**:
```bash
curl http://localhost:8080/health
```

**上传文件**:
```bash
# 创建测试文件
echo "这是一段测试文本。RAG（检索增强生成）是一种结合检索和生成的技术。它可以从向量数据库中检索相关文档，然后基于检索结果生成答案。" > test.txt

# 上传文件
curl -X POST http://localhost:8080/api/upload \
    -F "file=@test.txt"

# 预期响应:
# {"success":true,"message":"文件上传并索引成功","filename":"test.txt","chunks_count":1}
```

**对话接口**:
```bash
# 发送对话请求
curl -X POST http://localhost:8080/api/chat \
    -H "Content-Type: application/json" \
    -d '{
        "session_id": "test-session",
        "message": "什么是 RAG？"
    }'

# 预期响应:
# {"success":true,"answer":"RAG 是检索增强生成（Retrieval-Augmented Generation）的缩写...","tool_used":["vector_search"]}
```

### 2. 前端页面使用

#### 文件上传
1. 点击「选择文件」或拖拽文件到上传区域
2. 支持 `.txt` 和 `.md` 文件，最大 10MB
3. 上传成功后会显示索引状态和分块数量

#### 对话
1. 在输入框中输入问题
2. 按 Enter 或点击发送按钮
3. 查看 Agent 的回复和使用的工具

#### 工具说明
- **📚 向量检索**：从已上传的文档中检索相关内容
- **🌐 网络搜索**：从互联网搜索最新信息（目前是 Mock 模式）

## API 文档

### POST /api/upload

上传文件到知识库。

**请求**:
- Content-Type: `multipart/form-data`
- 字段: `file` (文件)

**响应**:
```json
{
    "success": true,
    "message": "文件上传并索引成功",
    "filename": "test.txt",
    "chunks_count": 5
}
```

### POST /api/chat

发送对话请求。

**请求**:
```json
{
    "session_id": "可选的会话ID",
    "message": "你的问题"
}
```

**响应**:
```json
{
    "success": true,
    "answer": "这是 Agent 的回答",
    "tool_used": ["vector_search"]
}
```

### DELETE /api/session

清除会话历史。

**请求**:
```
DELETE /api/session?session_id=xxx
```

## 常见问题

### 1. Milvus 连接失败

**问题**: `Failed to connect to Milvus`

**解决**:
```bash
# 检查 Milvus 是否运行
docker ps | grep milvus

# 检查端口是否可访问
telnet localhost 19530

# 查看 Milvus 日志
docker logs milvus
```

### 2. API Key 无效

**问题**: `API request failed with status 401`

**解决**:
1. 检查 `.env` 中的 API Key 是否正确
2. 检查 API Key 是否有额度
3. 确认 API Base URL 是否正确
4. 对于 OpenAI，确保使用正确的域名

### 3. 向量维度不匹配

**问题**: `dimension mismatch` 或插入失败

**解决**:
- 确保 Milvus Collection 的维度与 Embedding 模型输出维度一致
- SiliconFlow `Pro/text-embedding-2`: 1024 维
- OpenAI `text-embedding-3-small`: 1536 维
- OpenAI `text-embedding-3-large`: 3072 维
-  `embedding-2`: 1024 维

### 4. 网络超时

**问题**: Embedding 或 LLM API 请求超时

**解决**:
1. 检查网络连接
2. 确认 API 服务是否可访问（可能需要代理）
3. 增加超时时间（修改 `embed/embedder.go` 中的 Timeout）

### 5. 文件上传失败

**问题**: 上传文件时出现错误

**解决**:
1. 检查文件格式（仅支持 .txt 和 .md）
2. 检查文件大小（最大 10MB）
3. 检查文件编码（建议使用 UTF-8）
4. 查看服务端日志

### 6. 依赖���载失败

**问题**: `go mod tidy` 失败

**解决**:
```bash
# 使用国内镜像
go env -w GOPROXY=https://goproxy.cn,direct

# 清理缓存后重试
go clean -modcache
go mod tidy
```

## 配置参数说明

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `SERVER_PORT` | 8080 | HTTP 服务端口 |
| `MILVUS_HOST` | localhost | Milvus 服务地址 |
| `MILVUS_PORT` | 19530 | Milvus 服务端口 |
| `CHUNK_SIZE` | 500 | 文档分块大小（字符数） |
| `CHUNK_OVERLAP` | 50 | 分块重叠大小 |
| `TOP_K` | 3 | 检索返回的相关文档数量 |

## 性能优化建议

1. **批量向量化**: 如果上传大文件，可以修改 `indexer/indexer.go` 中的批量大小
2. **索引类型**: 当前使用 HNSW 索引，适合中小规模数据集
3. **Milvus 配置**: 生产环境建议增加内存和副本数

## 开发说明

### 添加新的 Embedding 模型

编辑 `internal/embed/embedder.go`，添加对新模型的支持。

### 添加新的工具

编辑 `internal/agent/tools.go`:
1. 实现新的工具函数
2. 在 `GetToolDescriptions()` 中添加描述
3. 在 `CallTool()` 中添加分支

### 自定义 ReAct 提示词

编辑 `internal/agent/rag_agent.go` 中的 `buildReActPrompt()` 方法。

## 许可证

MIT License

## 参考资料

- [Eino 框架文档](https://github.com/cloudwego/eino)
- [Milvus 文档](https://milvus.io/docs)
- [Gin 框架文档](https://gin-gonic.com/)
- [SiliconFlow API 文档](https://docs.siliconflow.cn/)
