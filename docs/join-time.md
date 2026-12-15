# 入群时间：API 文档

门神通过 Bot API 记录新成员的入群事件，并用 bot token 通过 MTProto 回查历史入群时间。

## 查询和补全

在群里发送 `/jtime` 查自己，回复成员消息发送 `/jtime` 查对方，也可填写用户 ID 或 `@用户名`。结果未知时，首见时间表示该用户最晚在那时已在群里。

管理员可在 Mini App 群详情点「补全历史入群时间」。批量补全只填写未知的时间，适用于使用 MTProto `channels.*` 接口的超级群和频道。

MTProto 使用 bot token 及客户端应用标识 `tg_api_id`、`tg_api_hash`。门神默认使用内置的公开 Telegram Desktop 标识。共享标识可能被限流，应用标识可在 Telegram 申请。设置 `tg_api_id: 0` 或空串可关闭 MTProto，入群回查及历史图片回捞同时停用。申请入口是 [my.telegram.org](https://my.telegram.org/)。

## 外部接口

Bot API 支持通过 HTTPS 查询群与成员资料。设置 `TOKEN`、`CHAT_ID` 和 `USER_ID` 后，可使用以下命令。

```bash
curl --get "https://api.telegram.org/bot${TOKEN}/getChat" --data-urlencode "chat_id=${CHAT_ID}"
curl --get "https://api.telegram.org/bot${TOKEN}/getChatMember" --data-urlencode "chat_id=${CHAT_ID}" --data-urlencode "user_id=${USER_ID}"
```

`getChat` 返回群资料，`getChatMember` 返回成员状态和资料。需要成员记录的 `date` 时使用 MTProto。注意保护命令和日志中的 bot token。

MTProto 是二进制协议，需要使用 MTProto 客户端。`channels.getParticipant` 可单查，`channels.getParticipants` 可批量或按名字查。门神使用 Go 客户端 `gotd/td`。群实体需要 access hash，公开群用户名通常更容易解析，私有群依赖会话中已有的实体信息。

## 成员记录的时间语义

| 记录 | `date` 的含义 |
|---|---|
| 普通成员、管理员 | 入群时间 |
| 受限成员且 `left=false` | 实测为入群时间 |
| 受限成员且 `left=true` | 移出时间，不能当作入群时间 |
| 群主、已退群成员 | 没有可用的入群时间 |

两个群的历史对照中，有 348 条普通成员和 53 条受限成员记录与 Bot API 实时入群记录一致。另有 4 名受限成员的处罚时间晚于入群时间，返回值均为入群时间。上游行为可能变化。

## 错误与限制

- Bot API 返回 `400 user not found` 时按未知处理。`CHAT_ADMIN_REQUIRED` 表示发起查询的 bot 缺少群管理员权限。
- MTProto `USER_NOT_PARTICIPANT` 表示目标不在群。`CHANNEL_INVALID` 表示群实体或身份可能无效。遇到 `FLOOD_WAIT_X` 时按平台指定时间等待。
- 批量查询可能漏人，历史观察中大型群的分页约在一万条附近截断，可用单查补漏。公开群可检查群用户名，私有群需要 bot 的会话能解析该群。
- `channels.getAdminLog`、`messages.getChatInviteImporters` 和 `messages.getExportedChatInvites` 曾在 bot 登录时返回 `BOT_METHOD_INVALID`。
