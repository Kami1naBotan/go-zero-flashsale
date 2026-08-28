# 发布检查清单

在发布新的公开版本或部署到本地开发环境之外之前，请使用此检查清单。

## 仓库

- 使用 Go 1.27 执行 `gofmt`、单元测试、竞态测试、`go vet` 以及所有服务的构建。
- 执行 `docker compose -f deploy/docker-compose.yml config` 和完整的 `scripts/verify.ps1` 验证套件。
- 在可联网环境中于 `web/app` 下执行 `pnpm install`，并提交生成的 `pnpm-lock.yaml`，以保证前端依赖解析具备可复现性。
- 确认仓库未跟踪 `.env`、IDE 元数据、运行日志、缓存、数据库转储或真实凭证。
- 如果最终 GitHub 仓库使用规范的 Go Module Path，例如 `github.com/<owner>/flashsale`，应在一次协同变更中更新 `go.mod`、Go Import、Protobuf `go_package` 配置，重新生成全部 Protobuf 产物，并重新执行完整验证套件。

## 密钥与账号

- 替换所有 `change-me-*` 值。
- 对于共享环境，删除或替换 `deploy/mysql/schema.sql` 中的本地 Bootstrap 账号。
- 将生产环境密钥保存在部署平台的 Secret Manager 中，而不是仓库文件内。

## 仅用于开发环境的能力

确认以下能力保持禁用，除非目标环境明确需要启用：

```text
PAYMENT_ENABLE_MOCK=false
FAULT_INJECTION_ENABLED=false
MAIL_EXPOSE_CODE=false
```

## 网络暴露

- 当不需要直接从宿主机访问时，限制 MySQL、Redis、etcd、RabbitMQ Management 和 Kafka 端口的暴露。
- 配置精确的 CORS Origin。
- 在可信的 Ingress 或反向代理处终止 TLS。
