# 命理大师

<p align="center">
  <img src="docs/screenshots/app-viewport.png" alt="命理大师应用预览" width="760">
</p>

> 一个面向中文命理咨询的 AI Agent 应用，也是一个用 Go 构建可控 Agent runtime 的实践项目。

命理大师覆盖八字、奇门和紫微三类咨询。项目重点不是让模型自由生成一段回答，而是把路由、命盘准备、知识检索、多轮会话、结果校验和 SSE 展示组织成一条可观察、可验证的执行链。

## 特性

- 八字、奇门、紫微统一接入同一运行时
- 多轮追问与多对象资料隔离
- 确定性命盘计算和 artifact 预填充
- 受控知识库检索，展示古籍参考来源
- SSE 推送回答、组件和处理过程
- 本地 TurnTrace / OpenTelemetry / Langfuse 观测
- Go 合同测试与最小在线 smoke 回归

## 架构

```mermaid
flowchart LR
    FE["Vue 3 前端 :5173"] --> API["Gin / Go Runtime :8080"]
    API --> KB["知识库 :3100"]
    API --> OBS["TurnTrace / OTel / Langfuse"]
```

例如，已有本人八字盘、没有待答问题时，问“我的日主是什么？”可以直接查盘。需要解读时，路由层先识别对象、方法和问题，Manager 再准备命盘、派给相应专家，核验后发出最终回答。若用户同时询问两个人，主控会分别绑定资料；缺少一人的资料时，可以保留另一人已经完成的部分。

八字主线的编排、检索与展示位于 `backend/internal/specialists/bazi/`。八字、奇门和紫微都通过 `specialists.Runner` 接收主控派发的任务。

各层职责、数据合同和依赖方向见 [架构总览](docs/architecture.md)。

## 技术栈

| 层 | 技术 | 作用 |
|---|---|---|
| 前端 | Vue 3、TypeScript、Vite、SSE | 聊天、命盘卡片和过程展示 |
| API / Runtime | Go、Gin | 路由、会话、执行编排和 SSE |
| Agent 编排 | Eino ADK | 路由、领域 runner 和工具适配 |
| 命理计算 | `lunar-go` + 原生 Go | 八字、奇门、紫微确定性计算 |
| 知识检索 | 独立 Next.js 服务、HTTP 检索接口 | 命理资料检索和来源展示 |
| 观测 | TurnTrace、OpenTelemetry、Langfuse | 运行记录和评测观测 |

## 快速开始

### 本地开发

后端要求 Go 1.25.0 或更高版本。以下命令使用 Node.js 22.12+、npm、Bash、Make、tmux、curl、lsof 和 Python 3，可在装有这些工具的 Unix 环境（包括 WSL2 Ubuntu）执行。启动脚本会先停止占用 8080、3100 的进程，请为本项目预留这两个端口。

```bash
cp -n backend/.env.example backend/.env
cp -n knowledge/.env.example knowledge/.env.local
# 在 backend/.env 填写 LLM_API_KEY，知识库配置见 knowledge/README.md

(cd knowledge && npm ci --legacy-peer-deps)
(cd web && npm ci)
make dev-core
```

`make dev-core` 启动知识库、Go 后端和前端；需要本地 Langfuse 时，准备好 Docker Compose 后使用 `make dev`。

访问：

- 应用：http://localhost:5173（如端口被占用，以 `make frontend-status` 显示的地址为准）
- 后端健康检查：http://localhost:8080/api/health
- 知识库状态：http://localhost:3100/api/status

常用命令：

```bash
make status
make restart-core
make backend-restart
make knowledge-restart
make frontend-restart
```

### 本地 Docker

`deploy/app/` 提供本地演示用 Docker Compose，启动 Go 后端（托管镜像内的前端静态文件）和知识库：

```bash
cd deploy/app
cp -n .env.example .env
# 在 .env 填写 LLM_API_KEY
docker compose up -d --build
```

访问主应用：http://localhost:8080

详细说明见 [Docker 部署](deploy/app/README.md)。这套 Compose 面向本地开发和演示，不是线上正式部署方案。

## 验证

基础检查：

```bash
go test ./backend/...
make build
(cd web && npm run build)
```

在线聊天冒烟（需要可用的模型、Langfuse 和 `flock` 命令）：

```bash
make regression
```

`make regression` 先运行 Go 合同测试，再回放聊天冒烟用例，报告默认写到 `/tmp/suanming-agent/runtime-smoke-report.json`。主评测用 `make eval-agent` 保存完整原答，再用 `make eval-agent-review` 评分，报告写到本地 `eval/reports/current/`。指定典籍的解释另有[古籍专项](eval/README.md#古籍专项)。[评测命令与目录契约](eval/README.md)

## 项目结构

```text
suanming-agent/
├── backend/      # Go API、runtime、路由、工具、specialists 和 SSE
├── web/          # Vue 3 前端
├── knowledge/    # 独立知识库服务和资料
├── deploy/       # 本地 Docker 部署与可选观测栈
├── eval/         # 合同测试、数据集和回归脚本
├── docs/         # 架构、数据链路和验收标准
└── PROGRESS.md   # 当前实施状态快照
```

## 文档

- [架构总览](docs/architecture.md)：运行时 owner、边界和数据合同
- [术语表](docs/glossary.md)：项目中常用的领域和运行时术语
- [验收标准](docs/acceptance-criteria.md)：功能和回归要求
- [Docker 部署](deploy/app/README.md)：本地 Compose 入口
- [评测说明](eval/README.md)：数据集、回归和 Langfuse
- [前端开发](web/README.md) · [知识库开发](knowledge/README.md)
- [当前进度](PROGRESS.md)：已完成事项、未决问题和下一步

## 免责声明

本项目用于学习和工程实践，命理内容仅供娱乐与文化研究参考，不构成医疗、法律、投资或其他专业建议。
