// Package container 将应用使用的知识工具接到基础设施客户端。
// 查询范围由调用方传入，装配层只负责共享客户端与注册工具。
package container

import (
	"github.com/observer-mimiron/suanming-agent/internal/application/agent/tool"
	"github.com/observer-mimiron/suanming-agent/internal/infrastructure/knowledgeclient"
)

// RegisterKnowledgeTools 将原文检索与目录查询注册到同一工具表，复用传入的知识库连接。
func RegisterKnowledgeTools(reg *tool.Registry, client *knowledgeclient.Client) {
	reg.Register(tool.NewKnowledgeSearchTool(client))
	reg.Register(tool.NewKnowledgeCatalogTool(client))
}
