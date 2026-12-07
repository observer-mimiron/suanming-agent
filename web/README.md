# 聊天前端

Vue 3 聊天页接收后端推送的回答、命盘卡片和本轮诊断。开发时，Vite 将 `/api` 请求代理到 `http://localhost:8080`。要连同后端和知识库一起启动，见[本地开发](../README.md#本地开发)。

在 `web/` 下运行：

```sh
npm ci
npm run dev        # 打开终端显示的地址，默认 http://localhost:5173
npm run test:unit  # 运行 Vitest
npm run build      # 运行类型检查并生成 dist/
```

本地 Docker 镜像会把构建产物复制到 `/app/web/dist`，由 Go 服务从同一端口提供页面和 API。[本地部署](../deploy/app/README.md)
