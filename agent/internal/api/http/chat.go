// Package http 属于 HTTP 接入层，适配请求与咨询事件流。
// 本文件负责聊天请求、SSE 和可选调试日志，不决定咨询业务。
package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/observer-mimiron/suanming-agent/internal/api/sse"
	"github.com/observer-mimiron/suanming-agent/internal/application/consultation"
	"github.com/observer-mimiron/suanming-agent/internal/application/consultation/session"
)

// ChatHandler 将 HTTP 请求交给咨询入口，并向客户端发送事件。
type ChatHandler struct {
	runner    consultation.Runner
	debugHTTP bool
	debugDir  string
	traceID   func(context.Context) string
}

// NewChatHandler 创建聊天处理器。traceID 从事件上下文读取追踪标识，可为 nil。
func NewChatHandler(runner consultation.Runner, debugHTTP bool, debugDir string, traceID func(context.Context) string) *ChatHandler {
	return &ChatHandler{runner: runner, debugHTTP: debugHTTP, debugDir: debugDir, traceID: traceID}
}

// resolveSessionID 沿用旧版的空 ID 默认值与文件存储 ID 校验。
func resolveSessionID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "default", nil
	}
	if err := session.ValidateSessionID(id); err != nil {
		return "", err
	}
	return id, nil
}

// HandleChat 校验消息和会话 ID，再将咨询事件写入 SSE。
func (h *ChatHandler) HandleChat(c *gin.Context) {
	var req struct {
		Message   string `json:"message"`
		SessionID string `json:"session_id"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "bad request"})
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		c.JSON(400, gin.H{"error": "message is required"})
		return
	}
	sessionID, err := resolveSessionID(req.SessionID)
	if err != nil {
		c.JSON(400, gin.H{"error": "invalid session_id"})
		return
	}

	sw := sse.NewWriter(c)
	var dbgFile *os.File
	if h.debugHTTP {
		if err := os.MkdirAll(h.debugDir, 0755); err != nil {
			log.Printf("[handler] create debug directory: %v", err)
		} else {
			sid := sessionID
			if len(sid) > 8 {
				sid = sid[:8]
			}
			name := fmt.Sprintf("%s/%s-%s.jsonl", h.debugDir, time.Now().Format("150405"), sid)
			dbgFile, err = os.Create(name)
			if err != nil {
				log.Printf("[handler] create debug log: %v", err)
			} else {
				defer dbgFile.Close()
			}
		}
	}

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	sink := &sseEventSink{sw: sw, sessionID: sessionID, cancel: cancel, traceID: h.traceID}
	if dbgFile != nil {
		sink.dbgEnc = json.NewEncoder(dbgFile)
	}
	if err := h.runner.Run(ctx, sink, sessionID, req.Message); err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("[handler] consultation.Run session=%s error: %v", sessionID, err)
	}
}

// sseEventSink 将咨询事件写入 SSE，调试模式下同时记录 JSONL。
type sseEventSink struct {
	sw        sse.Sender
	dbgEnc    *json.Encoder
	sessionID string
	cancel    context.CancelFunc
	traceID   func(context.Context) string
}

// Emit 写入一个事件；客户端写入失败时取消本轮，释放下游资源。
func (s *sseEventSink) Emit(ctx context.Context, event consultation.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.dbgEnc != nil {
		traceID := ""
		if s.traceID != nil {
			traceID = s.traceID(ctx)
		}
		_ = s.dbgEnc.Encode(debugEntry{
			Timestamp: time.Now().Format(time.RFC3339Nano),
			SessionID: s.sessionID,
			TraceID:   traceID,
			EventType: event.Type,
			Payload:   event.Data,
		})
	}
	if err := s.sw.Send(event.Type, event.Data); err != nil {
		if s.cancel != nil {
			s.cancel()
		}
		return err
	}
	return nil
}

// debugEntry 是调试模式下每条 SSE 事件的 JSONL 记录。
type debugEntry struct {
	Timestamp string `json:"timestamp"`
	SessionID string `json:"session_id"`
	TraceID   string `json:"trace_id"`
	EventType string `json:"event_type"`
	Payload   any    `json:"payload"`
}
