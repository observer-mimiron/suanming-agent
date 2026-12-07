// 本文件属于模型基础设施，按连接配置构造向量模型。
// 路由语义与向量的使用由调用方负责。
package modelclient

import (
	"context"
	"log"
	"time"

	einoopenai "github.com/cloudwego/eino-ext/components/embedding/openai"
	"github.com/cloudwego/eino/components/embedding"
)

// EmbeddingConfig 指定向量模型的连接地址、模型名和密钥。
type EmbeddingConfig struct {
	APIKey  string
	BaseURL string
	Model   string
}

// NewEmbedder 根据配置构造 Eino Embedder。
// 用 eino-ext 的 openai embedding ext 指向 DashScope 的 OpenAI-compatible 端点
// （和知识库 KB 同款方案，支持自定义 base_url）。
// API key 为空时返回 nil, nil——调用方据此走 regex 兜底（router=nil）。
func NewEmbedder(ctx context.Context, cfg EmbeddingConfig) (embedding.Embedder, error) {
	if cfg.APIKey == "" {
		log.Println("WARNING: EMBEDDING_API_KEY not set — semantic router will fall back to regex")
		return nil, nil
	}

	embedder, err := einoopenai.NewEmbedder(ctx, &einoopenai.EmbeddingConfig{
		APIKey:     cfg.APIKey,
		BaseURL:    cfg.BaseURL,
		Model:      cfg.Model,
		HTTPClient: providerClient(true, 10*time.Second),
	})
	if err != nil {
		return nil, err
	}
	return embedder, nil
}
