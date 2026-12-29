# Video Bleach · 爆款口播洗稿工作台

参考 `XZchat` 前后端分离结构搭建的本地口播洗稿与 Seedance 提示词调优工作台：

- **后端 (`apps/backend`)**：Go 1.25 + Gin + GORM + SQLite + `chromedp`（抖音双通道无水印解析）+ FFmpeg + 火山引擎（方舟 LLM / Seedance / 语音 ASR & MegaTTS 声音复刻）
- **前端 (`apps/frontend`)**：React 18 + TypeScript + Vite + Ant Design 5 + Less

## 快速启动（本地开发）

### 1. 启动后端（默认监听 `:18085`）

```bash
cd apps/backend
go run ./cmd/api
```

> 首次启动会在 `.local/data/` 自动初始化 SQLite 数据库与本地 AES 加密密钥（无需手配 MySQL）。

### 2. 启动前端（默认监听 `http://127.0.0.1:15175`）

```bash
cd apps/frontend
pnpm install
pnpm dev
```

打开浏览器访问 `http://127.0.0.1:15175` 即可使用。

## 核心使用流程

1. **系统配置**：填入火山方舟 API Key（豆包洗稿 + Seedance 生成），以及火山语音服务凭证（ASR 语音转文字 + MegaTTS 声音复刻）；支持一键测试方舟连通性与持久化保存 4 套提示词模板。
2. **形象管理 & 音色管理**：上传人物形象参考图与干声音频样本。
3. **爆款口播制作（三栏工作台）**：
   - **左栏**：粘贴抖音分享链接 → 提取无水印视频（采用 Chrome CDP 拦截 `/aweme/v1/web/aweme/detail/` + 页面 SSR 状态树双通道，遇风控支持一键弹出可见浏览器完成验证）→ ASR 转逐字稿 → AI 拆解原视频语气与节奏 → 洗稿改写 → 生成标题与话题。
   - **中栏**：选择音色与形象图 → 在 **Seedance Prompt 实验室** 中实时调优语气模仿提示词 → 调用 Seedance 生成视频（自动记录 `v1 / v2 / v3...` 提示词版本）→ FFmpeg 烧录字幕与 BGM 混音。
   - **右栏**：成片与原视频同屏切换对照，随时回填历史 Prompt 版本继续迭代。

> **关于 Seedance `audio_url` 提示**：本地运行阶段，人物参考图会自动以 Base64 Data URI 传给火山方舟；若需同时向 Seedance 传入本地音频作为 `reference_audio`，可在「系统配置 -> 公网媒体基址」填入内网穿透地址（如 `ngrok http 18085` 得到的 `https://xxx.ngrok-free.app`）。
