# 申诉链路离线演示

在仓库根目录运行 `go run ./scripts/e2e`，或加 `-bin /绝对路径/menshen` 复用二进制。预先准备好 Go 依赖后，演示只需访问本机回环地址。它会启动真实服务，以临时数据库和本机替身验证处罚、申诉、人机验证与兑换解禁码。

失败时先看报错步骤和末尾诊断信息。`-fail initial` 模拟模型返回空响应，`-fail turnstile` 模拟人机验证未通过，这两种模式都会以非零状态退出。具体断言见[演示脚本](../scripts/e2e/main.go)。

生产环境请使用官方验证地址，保留 `turnstile_verify_url` 为空。真实 Telegram 投递、Turnstile 域名白名单、模型判定质量和计费需另行核实。
