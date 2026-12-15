# 运维、备份与恢复

## 健康检查与采集

反代与编排使用 `/healthz` 判断是否接流量。返回 503 时先读返回原因和进程日志，核查数据库、运行中的 bot 和最近一次输入。Webhook 模式下群组长时间无新消息可能正常，可按群活跃程度配置独立断流告警。

`/metrics` 和手动启用的 `/debug/pprof/` 默认仅允许进程直连的回环请求。经反代抓取时配置 `metrics_token`，并限制访问这些端点的监控网段。转发头会让回环请求按外部访问鉴权。抓取配置示例：

```yaml
scrape_configs:
  - job_name: menshen
    scrape_interval: 30s
    scheme: https
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/menshen-token
    static_configs:
      - targets: ["ad.example.com"]
```

判定变慢时先对比全链路、AI 上游和本地视觉耗时，再看各队列是否积压、是否丢更新。需要临时采样时开启 `pprof_enabled`，在服务所在主机运行 `go tool pprof -top http://127.0.0.1:8081/debug/pprof/heap`，结束后关闭。

### 公开端点限流

访问页面集中出现 429 时，检查反代是否覆盖并传入 `client_ip_header` 指定的请求头。否则访客可能共用代理的限流额度。参见[路由实现](../main.go)和[部署与接入](deployment.md)。

## 告警阈值

以下阈值是起点。按活跃量与数据盘余量调整，至少观察一个业务周期再收紧。`MenshenInputSilent` 适用于 webhook，`MenshenNotReady` 需要 blackbox exporter 探测 `/healthz`。备份关闭时停用对应告警。

```yaml
groups:
  - name: menshen
    rules:
      - alert: MenshenDown
        expr: up{job="menshen"} == 0
        for: 2m
      - alert: MenshenNotReady
        expr: probe_success{job="menshen-healthz"} == 0
        for: 5m
      - alert: MenshenInputSilent
        expr: time() - menshen_last_update_timestamp_seconds > 3600
        for: 10m
      - alert: MenshenWebhookDrops
        expr: increase(menshen_webhook_updates_total{result="dropped"}[5m]) > 0
        for: 5m
      - alert: MenshenQueueBacklog
        expr: menshen_queue_depth{queue="updates"} > 200
        for: 5m
      - alert: MenshenJudgeBacklog
        expr: menshen_queue_depth{queue=~"ad|review"} > 800
        for: 10m
      - alert: MenshenAIErrorRate
        expr: |
          sum(rate(menshen_ai_requests_total{status="error"}[10m]))
            / sum(rate(menshen_ai_requests_total[10m])) > 0.2
        for: 10m
      - alert: MenshenAIFailStreak
        expr: menshen_ai_fail_streak >= 5
        for: 5m
      - alert: MenshenJudgementSlow
        expr: histogram_quantile(0.95,
          sum by (le) (rate(menshen_judgement_duration_seconds_bucket[10m]))) > 20
        for: 10m
      - alert: MenshenPanics
        expr: increase(menshen_panics_total[10m]) > 0
      - alert: MenshenDBFreelistHigh
        expr: menshen_db_free_bytes / menshen_db_size_bytes > 0.5
        for: 1h
      - alert: MenshenArchiveGrowing
        expr: deriv(menshen_archive_size_bytes[6h]) * 3600 > 1e8 # 100 MB/h
        for: 1h
      - alert: MenshenBackupMissing
        expr: absent(menshen_backup_last_success_timestamp_seconds)
        for: 26h
      - alert: MenshenBackupStale
        expr: time() - menshen_backup_last_success_timestamp_seconds > 172800
        for: 1h
      - alert: MenshenGoroutineLeak
        expr: menshen_goroutines > 2000
        for: 30m
```

## 数据与凭据

SQLite、日志和备份可能包含明文凭据，归档也包含用户内容。限制宿主机数据目录的访问权限，外发前加密，避免把数据文件发到聊天、工单或公开存储。反代日志请屏蔽 webhook 和签名链接路径中的凭据。

- bot token 泄漏后，立即在 BotFather 执行 `/revoke`，停服并备份。按原 `bot_id` 更新数据库中对应的 `bots.token`，主 bot 还需同步更新配置文件或环境变量。避免把新 token 写入命令历史。重启后核对回调和群配置。请勿通过移除 bot 轮换凭据，移除会清空其群配置。
- 模型 API Key 和验证码 secret 在服务方轮换，再更新面板或部署配置。修改进程配置后重启服务。
- `web_secret` 泄漏时先停服并备份数据库，再使用 `sqlite3 /app/data/data.db "DELETE FROM settings WHERE k='web_secret';"` 删除该项。随后启动 webhook 服务，它会生成新密钥。此前的签名链接、面板会话和未兑换的 Cap 令牌会失效，需让相关用户重新获取。

## 备份

在全局设置的「备份与维护」调整自动备份与保留期。备份目录默认在数据库同级的 `backups/`。按需要保留归档，定期把数据备份复制到独立机器、卷或对象存储，并限制访问。收到备份失败告警时先查空间、权限和应用日志。

可在运行服务的主机手动触发备份。该命令无需 Telegram 凭据，退出前会校验快照。

```sh
./menshen -config /app/config.yaml -backup-now
```

容器内用 `docker compose exec menshen /app/menshen -config /app/config.yaml -backup-now`。记录命令打印的 UTC 备份目录。

## 恢复

**先停服，再替换。** 停止 `menshen` 容器或系统服务，确认 SQLite 没有写入进程。根据实际 `db_path` 选数据目录，用 `-verify-db` 检查计划恢复的 `data.db`。随后运行[恢复脚本](../scripts/restore.sh)。

```sh
backup="/app/data/backups/${BACKUP_ID:?请先设置要恢复的备份目录名}"
/app/menshen -verify-db "$backup/data.db" && BIN=/app/menshen scripts/restore.sh "$backup" /app/data data.db
```

脚本要求目标数据目录可写，将旧库和被替换的归档保存在 `.bak-<时间戳>` 路径。若部署使用自定义 `archive_dir`，启动前核对归档位置并按需移回。恢复后启动服务，确认 `/healthz`、管理员私聊 `/status` 及启动日志正常，再抽查群配置、名单和申诉。确认无误后再清理旧库与归档。

在临时目录进行恢复演练可运行 `BIN=/绝对路径/menshen scripts/backup-drill.sh`。入口见 [backup-drill.sh](../scripts/backup-drill.sh)。

## 磁盘增长

从 `/status` 和监控区分库、WAL、空闲页、归档及备份增长。归档和备份偏大时按实际留存要求调整保留天数与备份份数。旧库首次全量 `VACUUM` 会重写数据库并持写锁，安排在低峰，预留数据盘空间。归档删除不可逆，调整前先核对异地备份。
