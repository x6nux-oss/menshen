# 门神 Menshen

门神为 Telegram 群组识别广告，支持按群删除消息、禁言或封禁。管理员可在 Telegram 私聊、Mini App 或桌面面板管理多个机器人，处理申诉并查看模型开销。

## 快速开始

用 [BotFather](https://t.me/BotFather) 申请主 bot 和工作 bot，准备管理员的 Telegram 数字 ID。主 bot 只做配置管理。要在群内判定广告，需为工作 bot 配好公网 HTTPS 回调，见[部署与接入](docs/deployment.md)。

### Docker

```bash
git clone https://github.com/x6nux-oss/menshen.git
cd menshen
cp config.example.yaml config.yaml
```

在 `config.yaml` 填写 `bot_token`、`admin_ids` 和 `public_url`。删除 [docker-compose.yml](docker-compose.yml) 中整个示例 `environment` 段，避免示例值覆盖文件。也可直接在 Compose 中配置环境变量，具体键名见[配置示例](config.example.yaml)。

运行 `docker compose up -d` 从源码构建。要用预构建镜像，把整个 `build` 段换成 `image: ghcr.io/x6nux-oss/menshen:latest` 或指定版本，再启动。

### 本地构建

Go 和 Node.js 版本要求见 [go.mod](go.mod) 和 [web/package.json](web/package.json)。需要网页时先构建前端，再编译二进制。

```bash
npm ci --prefix web
npm --prefix web run build
CGO_ENABLED=0 go build -o menshen .
./menshen -config config.yaml
```

图片识别默认关闭。首次启用或从旧远程识图迁移时，参照[本地 OCR / NSFW](docs/local-models.md) 下载模型。

## 第一次使用

1. 私聊主 bot 发 `/start`，添加 AI 上游、模型和单价，选定默认判定模型并开启总开关。
2. 在「我的机器人」接入工作 bot，拉进目标群，授予删除消息与封禁成员权限，在面板添加群 `chat_id`。主 bot 被拉进群会自动退出。
3. 检查主菜单的缺项提示和群管理员权限。若调整过 BotFather 的隐私模式，将工作 bot 移出后重新加入。
4. 新群先开演练，结合误判和近 24 小时开销校准阈值后再正式处置。

群内发 `/check` 可复查成员。群管理员用 `/ban` 仅封禁，用 `/banad` 标记广告并处置。私聊 `/status` 查看运行状态与近 24 小时统计，`/ban` 与 `/gban` 用于跨群处置。

开启消息存档后，文本、图片和判定流水按群写到 `archive_dir`。管理员私聊 `/export` 可从仍有留底的记录补写。旧图片能否找回取决于流水保留期和 bot 的历史访问权限。数据库含明文密钥，请一并保护数据卷和备份。

## 使用与运维

- [面板与命令](docs/panel.md)、[处置与申诉](docs/how-it-works.md)、[入群时间](docs/join-time.md)
- [配置排查](docs/deployment.md)、[监控、备份与恢复](docs/operations.md)
- [本地识图](docs/local-models.md)、[性能与成本测量](docs/performance.md)
- [Cloudflare Workers AI 兼容网关](cloudflare/clef-gateway/README.md)

## 开发与发布

[CI 工作流](.github/workflows/docker.yml) 和[前端脚本](web/package.json) 定义构建与检查。可单独运行[申诉演示](scripts/e2e/main.go)、[恢复演练](scripts/backup-drill.sh) 和[性能基线](scripts/perf-baseline.sh)。

发布镜像时先递增 [main.go](main.go) 的 `version` 并提交，在该提交打同名 `v` 前缀标签，执行 `git push origin <标签>`。预发布版本使用 `vX.Y.Z-rc.1` 等标签，保留现有 `latest`。
