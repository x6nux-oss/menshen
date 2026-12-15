# clef-gateway

此 Worker 通过当前账号的 AI binding 调用 Workers AI，支持 Clef 和其他模型。调用方使用单独的 `API_TOKEN`，无需获取 Cloudflare 账号凭据。

## 部署

为 Cloudflare 账号开通 Workers 和 Workers AI。登录后，按提示将一个长随机串保存为 `API_TOKEN`。

```bash
cd cloudflare/clef-gateway
npm ci
npx wrangler login
npx wrangler secret put API_TOKEN
npm run deploy
```

持有 `API_TOKEN` 的人可以消耗本账号额度。仅发给可信调用方，必要时在 Cloudflare WAF 限流。在 [wrangler.jsonc](wrangler.jsonc) 的 `vars` 中可选填 `ACCOUNT_ID` 限定账号路径，或填 `GATEWAY_ID` 经 AI Gateway 转发。

## 接入门神

在上游渠道选择 **Cloudflare Workers AI**。基址填部署输出的 Worker 地址，追加 `/client/v4/accounts/<账号 ID>`。密钥填 `API_TOKEN`，模型 ID 可填 `@cf/cloudflare/clef`。即使没配置 `ACCOUNT_ID`，路径也需要非空的账号段。

## 其他客户端

将 `BASE` 设为上面的完整基址，`TOKEN` 设为 `API_TOKEN`。调用 `POST /ai/run/{model}` 时发送 JSON，关闭流式输出。

```bash
curl -sS "$BASE/ai/run/@cf/cloudflare/clef" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"model":"clef","state":"Checkout is down.","questions":{"urgent":{"type":"noul","instructions":"Is this urgent?"}}}'
```

成功时读取 `result`，失败时查看 `errors`。遇到 401 先核对 secret，404 检查账号与路径，429 检查额度。更多请求与返回示例见[离线测试](test/worker.test.js)。
