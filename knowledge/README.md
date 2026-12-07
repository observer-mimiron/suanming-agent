# 命理知识库

知识库是独立的 Next.js 服务。古籍目录、章节和读书提要保存在 [wiki/](wiki/)，原始资料位于 [raw/](raw/)。例如，[《紫微斗数全书》目录](wiki/ref-ziwei-quanshu.md)链接到本库收录的星曜提要。

## 本地运行

在 `knowledge/` 下执行：

```sh
cp -n .env.example .env.local
npm ci --legacy-peer-deps
npm run dev
```

默认地址为 `http://localhost:3100`。在仓库根目录可用 `make knowledge-status` 查询状态。只读检索使用本地资料，导入和生成所用的模型凭据按功能配置。需要导入资料时，在本目录运行 `npm run cli -- --help` 查看 `ingest` 的输入格式。

## 聊天后端如何检索

后端使用 `KNOWLEDGE_MCP_URL` 指定服务地址，调用两个 HTTP 接口：

| 接口 | 用途 |
| --- | --- |
| `GET /api/wiki/graph` | 读取页面及其引用关系，供后端生成古籍目录 |
| `GET /api/wiki/retrieve?q=…` | 检索片段和出处，支持按领域筛选；有短引文时一并返回 |

例如，`knowledge_search` 用检索结果里的片段和来源构成 `passages`，领域执行器据此选取引文。知识库服务也提供独立的 [MCP 入口](src/mcp.ts)。[Go 端检索实现](../backend/internal/mcp/client.go)
