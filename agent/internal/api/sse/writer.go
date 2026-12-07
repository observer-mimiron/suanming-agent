// Package sse 属于 HTTP 接入层，负责将事件编码并写入 Gin 响应。
// 本包不决定事件内容、业务执行或会话状态。

package sse

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

// Sender 是 SSE 事件推送的抽象接口。
type Sender interface {
	Send(eventType string, data any) error
}

// Writer 将事件写入 Gin 的流式响应。
type Writer struct {
	c *gin.Context
}

// NewWriter 创建一个 SSE Writer，设置 Gin 响应的 SSE 相关头信息。
func NewWriter(c *gin.Context) *Writer {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	return &Writer{c: c}
}

// Send 编码并发送一个事件，编码或写入失败时返回错误。
func (w *Writer) Send(eventType string, data any) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("sse marshal: %w", err)
	}
	safeData := strings.ReplaceAll(string(jsonData), "\n", "\\n")
	_, err = fmt.Fprintf(w.c.Writer, "event: %s\ndata: %s\n\n", eventType, safeData)
	w.c.Writer.Flush()
	return err
}

// DebugWriter 包装 Writer 并将事件同时记录到日志文件。
type DebugWriter struct {
	*Writer
	dbg *os.File
}

// NewWriterWithDebug 创建一个 DebugWriter，将 SSE 事件同时写入日志文件。
func NewWriterWithDebug(c *gin.Context, dbg *os.File) *DebugWriter {
	return &DebugWriter{Writer: NewWriter(c), dbg: dbg}
}

// Send 写入调试日志后发送事件，返回流式响应的写入错误。
func (dw *DebugWriter) Send(eventType string, data any) error {
	if dw.dbg != nil {
		jd, _ := json.Marshal(data)
		fmt.Fprintf(dw.dbg, "[%s] %s\n", eventType, string(jd))
	}
	return dw.Writer.Send(eventType, data)
}
