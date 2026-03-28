package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"time"

	"agent-demo/internal/agent"

	"github.com/gin-gonic/gin"
)

// ChatHandler 对话处理器
type ChatHandler struct {
	agent *agent.RAGAgent
}

// NewChatHandler 创建对话处理器
func NewChatHandler(ag *agent.RAGAgent) *ChatHandler {
	return &ChatHandler{agent: ag}
}

// chatRequest 对话请求
type chatRequest struct {
	SessionID string `json:"session_id"`
	Message   string `json:"message" binding:"required"`
}

// Chat 处理对话请求 — SSE 流式响应
//
// 响应格式：text/event-stream
// 每行格式：data: {"type":"...","payload":{...}}\n\n
//
// 事件类型：
//   - tool_start : 开始调用工具
//   - tool_done  : 工具执行完毕
//   - delta      : 最终回答的文本增量
//   - done       : 全部完成
//   - error      : 发生错误
func (h *ChatHandler) Chat(c *gin.Context) {
	var req chatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"success": false, "error": "请求格式错误"})
		return
	}

	if len(req.Message) == 0 || len(req.Message) > 2000 {
		c.JSON(400, gin.H{"success": false, "error": "消息长度必须在 1-2000 字符之间"})
		return
	}

	log.Printf("[Chat SSE] Session: %s, Message: %.80s", req.SessionID, req.Message)

	// 设置 SSE 响应头
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	ctx, cancel := context.WithTimeout(c.Request.Context(), 120*time.Second)
	defer cancel()

	agentReq := agent.ChatRequest{
		SessionID: req.SessionID,
		Message:   req.Message,
	}

	// 用 channel 桥接 agent 回调和 gin Stream
	eventCh := make(chan agent.StreamEvent, 32)
	errCh := make(chan error, 1)

	go func() {
		err := h.agent.ChatStream(ctx, agentReq, func(evt agent.StreamEvent) {
			select {
			case eventCh <- evt:
			case <-ctx.Done():
			}
		})
		if err != nil {
			select {
			case errCh <- err:
			default:
			}
		}
		close(eventCh)
	}()

	c.Stream(func(w io.Writer) bool {
		select {
		case evt, ok := <-eventCh:
			if !ok {
				return false
			}
			writeSSEEvent(c, evt)
			return true

		case err := <-errCh:
			log.Printf("[Chat SSE] agent error: %v", err)
			writeSSEEvent(c, agent.StreamEvent{
				Type:    "error",
				Payload: agent.ErrorPayload{Message: "服务内部错误，请重试"},
			})
			return false

		case <-ctx.Done():
			return false
		}
	})
}

// writeSSEEvent 将事件序列化为 SSE 格式写入响应
func writeSSEEvent(c *gin.Context, evt agent.StreamEvent) {
	data, err := json.Marshal(evt)
	if err != nil {
		log.Printf("[SSE] marshal error: %v", err)
		return
	}
	fmt.Fprintf(c.Writer, "data: %s\n\n", data)
	c.Writer.Flush()
}

// ClearSession 清除会话
func (h *ChatHandler) ClearSession(c *gin.Context) {
	sessionID := c.Query("session_id")
	if sessionID == "" {
		sessionID = "default"
	}
	h.agent.ClearSession(sessionID)
	c.JSON(200, gin.H{"success": true, "message": "会话已清除"})
}
