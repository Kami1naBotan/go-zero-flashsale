# 安全策略

## 支持的配置

本仓库设计用于通过 Docker Compose 在本地运行。在将其暴露到不受信任的网络之前，请完成以下事项：

- 替换所有 `change-me-*` 凭据以及 JWT/支付相关密钥。
- 删除或替换 `deploy/mysql/schema.sql` 中预置的管理员/用户启动账号。
- 保持 `PAYMENT_ENABLE_MOCK=false`。
- 保持 `FAULT_INJECTION_ENABLED=false`。
- 保持 `MAIL_EXPOSE_CODE=false`。
- 将 `CORS_ALLOWED_ORIGINS` 配置为准确且可信的前端来源。
- 在入口网关/反向代理处启用 TLS，并保护消息代理与数据库网络。
- 通过密钥管理机制配置真实 SMTP 凭据，而不是将其提交到仓库文件中。
- 当 RabbitMQ 管理端、MySQL、Redis、Kafka 和 etcd 无需对外访问时，应限制其宿主机端口暴露。

## 密钥与敏感信息

不要提交 `.env`、私钥、第三方服务商密钥、生产数据库凭据或真实用户数据。仓库已忽略 `.env` 文件。

## 漏洞报告

对于公开 Fork 的仓库，请在 GitHub 中启用私密漏洞报告，或在仓库设置中提供私密的安全联系渠道。不要在公开 Issue 中发布可被利用的生产凭据或私人用户数据。
