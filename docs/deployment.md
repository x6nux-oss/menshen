# 部署与接入

按 [README](../README.md) 准备机器人与配置。从 [config.example.yaml](../config.example.yaml) 选择需要的配置项。环境变量优先于同名文件配置，例如 `MENSHEN_ADMIN_IDS="1,2,3"`。全部通过环境变量配置时可省略配置文件及其 Compose 挂载。

## 选择接入方式

- 长轮询适合只做配置管理。留空 `public_url` 时仅主 bot 接收更新，HTTP 仍提供 `/healthz`、`/metrics` 和按需开启的 pprof。已登记的工作 bot 保留记录，切回 webhook 并重启后恢复。
- 群内判定、工作 bot 和网页入口需要 webhook。将 `public_url` 设为公网 HTTPS 前缀，例如 `https://ad.example.com`。门神为已登记的 bot 设置回调，无需手工调用 `setWebhook`。

## 配置 HTTPS 反代

主机只将服务端口暴露到回环。下面的 nginx 示例放在已启用 TLS 的站点中，假设客户端直接连接 nginx。回调和签名链接的路径含凭据，避免将路径写入访问日志。

```nginx
location / {
    access_log off;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_pass http://127.0.0.1:8081;
}
```

只信任由受控代理覆盖的真实 IP 头。上述配置对应 `client_ip_header: X-Real-IP`。未配置时访客可能共享代理的限流窗口。多级代理需先在可信边界还原来源地址，见[运维说明](operations.md)。

使用 Turnstile 时，后台域名白名单应包含 `public_url` 的主机名。申诉签名详情页可显示 IP、浏览器 UA 和指纹信息。请限制链接的发放范围，不要在群里转发。

## 容器与数据

[Compose](../docker-compose.yml) 将 `./data` 挂到 `/app/data`。迁移前备份该卷。自定义 `db_path`、`archive_dir` 或模型目录时，确保它们指向持久卷。容器内监听 `0.0.0.0:8081`，由宿主机收窄端口映射。

`tg_proxy` 与 `ai_proxy` 留空会沿用进程的代理环境。容器内访问宿主机代理，Docker Desktop 可用 `host.docker.internal`，Linux 需确认宿主机网桥地址。

## 验收

启动后检查 `/healthz`。私聊主 bot 发 `/start`，按主菜单提示补齐工作 bot、群和模型。用群内普通消息验证演练记录，再检查私聊管理面板和可选的[本地识图](local-models.md)。
