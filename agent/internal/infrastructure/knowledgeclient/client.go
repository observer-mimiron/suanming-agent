// Package knowledgeclient 提供知识库 HTTP 访问。
// 本文件配置连接、分类检索失败并记录传输错误；选材与解释由消费方负责。
package knowledgeclient

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

// Client 通过同一个 HTTP 客户端访问指定地址的知识检索和目录接口。
type Client struct {
	baseURL string
	client  *http.Client
}

const (
	// SearchFailureTimeout 表示知识库请求超过客户端等待上限。
	SearchFailureTimeout = "timeout"
	// SearchFailureHTTP 表示知识库返回了非成功 HTTP 状态。
	SearchFailureHTTP = "http_error"
	// SearchFailureParse 表示知识库成功响应无法按检索合同解析。
	SearchFailureParse = "parse_error"
	// SearchFailureService 表示未被进一步识别的知识库服务故障。
	SearchFailureService = "service_error"
)

type searchFailure struct {
	kind string
	err  error
}

// Error 返回底层知识库故障文本。
func (e *searchFailure) Error() string { return e.err.Error() }

// Unwrap 暴露底层错误，保留标准库的超时和网络错误判断能力。
func (e *searchFailure) Unwrap() error { return e.err }

// SearchFailureKind 将知识库检索错误归类为可安全记录的失败原因。
func SearchFailureKind(err error) string {
	var classified *searchFailure
	if errors.As(err, &classified) {
		return classified.kind
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return SearchFailureTimeout
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) && networkErr.Timeout() {
		return SearchFailureTimeout
	}
	return SearchFailureService
}

// NewClient 创建访问指定知识库地址的 HTTP 客户端。
func NewClient(baseURL string) *Client {
	ensureLogDir()
	// 个别古籍 hybrid 检索已接近十秒；留出余量避免把慢响应误作空结果。
	return &Client{baseURL: baseURL, client: &http.Client{Timeout: 15 * time.Second}}
}

// ——— error logging ———

var mcpLogPath = "logs/mcp_error.log"

func ensureLogDir() {
	os.MkdirAll("logs", 0755)
}

func logMCP(method string, err error) {
	f, openErr := os.OpenFile(mcpLogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if openErr != nil {
		log.Printf("mcp: cannot open error log: %v", openErr)
		return
	}
	defer f.Close()
	logger := log.New(f, "", log.LstdFlags)
	// ponytail: global file lock; per-client lock if contention matters.
	logger.Printf("%s: %v", method, err)
	// Also write to stderr so `go run` shows it immediately.
	log.Printf("mcp error [%s]: %v", method, err)
}
