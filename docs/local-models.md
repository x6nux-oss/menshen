# 本地 OCR / NSFW

图片识别默认关闭。原先只用远程视觉的安装需手动下载并启用本地模型。图片由本机 CPU 处理，提取的文字、NSFW 分数和二维码标记会作为证据交给广告判定模型。

## 容器部署

首次下载需要访问模型源。在桌面管理面板或 Telegram Mini App 的全局设置、模型页点「一键下载」，完成校验和预热后启用。运行时下载目录为 `/app/data/models`，随数据卷持久化。

目标机器不能连接模型源时，可在联网的构建机预加载。模型放在 `/opt/menshen/models`，挂载空数据卷仍可用。启动后到模型页手工开启。

```bash
PRELOAD_LOCAL_MODELS=1 docker compose build
docker compose up -d
```

只需下载到已有数据卷时，可运行 `docker compose run --rm --no-deps --entrypoint /app/menshen menshen -download-models`。

## 非容器部署

参照 [Dockerfile](../Dockerfile) 选择 Python 和系统运行库，按[本地构建](../README.md#本地构建)准备二进制。建议使用独立虚拟环境，视频抽帧还需 `ffmpeg`。

```bash
python3 -m venv .venv
.venv/bin/python -m pip install -r internal/localvision/requirements.txt
export MENSHEN_LOCAL_MODELS_PYTHON="$PWD/.venv/bin/python"
export MENSHEN_LOCAL_MODELS_DIR="$PWD/models"
./menshen -download-models
./menshen -config config.yaml
```

下载命令无需 bot 凭据，也不会开启模型。要离线迁移，复制已校验的文件至目标机的模型目录，确认运行用户可读。其他目录及线程设置见[配置示例](../config.example.yaml)。

## 排错与分发

「就绪」仅表示文件校验通过。准备启用时若预热失败，核对日志中的解释器、[依赖](../internal/localvision/requirements.txt)和目标架构。升级后若校验失败，对照[清单](../internal/localvision/models.json)重新下载。

预加载模型再分发时请遵守[上游许可](../internal/localvision/MODELS.md)。镜像内的来源说明和许可文本在 `/usr/share/licenses/menshen/local-models/`。
