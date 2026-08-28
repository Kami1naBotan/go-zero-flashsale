# 设计决策

## RabbitMQ 用于命令，Kafka 用于领域事件

订单创建被建模为一条命令：它具有明确的 Worker 端副作用、确认语义、重试机制以及死信处理路径。RabbitMQ 的 Quorum Queue 很适合这一类工作流。

已经提交的业务变更会产生领域事件，这些事件可能被多个下游能力独立消费。Kafka 用于承载这一事件流。

两个消息中间件都不会被视为事实数据源。MySQL Outbox 记录会与业务变更一起提交，Dispatcher 再从这些记录中进行发布。

## Redis 准入库存不是持久化库存

Redis 提供快速的并发边界以及重复请求占位能力。MySQL 仍然是持久化事实数据源。因此，在可能仍存在尚未处理完成的持久化命令时，重建/对账逻辑会采用保守值来恢复准入库存。

## 缓存故障不能演变为数据库故障

商品读取采用 Cache-Aside 模式，并为 Redis 操作配置较短且有上限的超时时间。当 Redis 读取失败时，会回退到 MySQL，而不是耗尽整个 RPC 调用时限。负缓存以及短时缓存重建锁可以降低缓存穿透和缓存击穿风险。

## 幂等性存在于多个边界

对于异步系统而言，仅依靠一种幂等机制是不够的。本实现使用：

- API 提供的 `idempotency_key`。
- 准入阶段 Redis 中的用户/活动占位记录。
- 用于订单和命令身份的数据库唯一约束。
- RabbitMQ `message_id` 加 `message_inbox` 处理记录。
- Event Outbox 中聚合版本的唯一性。
- 支付/订单唯一约束以及支付渠道交易号唯一性。

## 稳定的内部 RPC 线协议

公开 REST 契约和数据库 Schema 使用规范化的 FlashSale 术语。现有内部 Protobuf Wire Package 仍沿用已经建立的 `seckill` 服务/类型名称。本次发布中会有意保持这些标识符稳定，因为修改 Protobuf 的 Package/Service 名称属于协同式破坏性 RPC 变更，并且必须一起重新生成相应的 Descriptor。

未来如果进行破坏性 RPC 版本升级，应引入 `flashsale.v2`（或其他明确版本），而不是手动修改生成的 `.pb.go` Descriptor。

## 金额表示方式

MySQL 使用 `DECIMAL(11,2)` 存储金额。当前内部 Protobuf 契约使用浮点数表示价格；为了保持本次发布中的 Wire Compatibility，该方式暂时保留。

对于未来破坏性的 v2 RPC 契约，建议端到端使用整数最小货币单位，例如 `price_cents int64` / `amount_cents int64`。这样可以消除浮点表示歧义，并且应在 Protobuf、Go Model、REST View、测试和客户端之间统一修改。

## 异步订单记录中的用户身份

当前 RPC 命令链路使用已经认证的用户邮箱作为稳定身份标识。因此数据库 Schema 会在订单、支付以及 Outbox 记录中保留 `user_email`，同时用户表本身拥有不可变的数字 `id`。

未来进行身份契约调整时，应通过 JWT Claim 和 Protobuf Message 传递 `user_id int64`，仅将邮箱作为可选快照保留，并将唯一约束迁移为 `(user_id, flash_sale_id)`。

## 仅用于开发环境的控制项

故障注入和模拟支付端点有助于可靠性测试，但默认处于禁用状态。验证脚本仅会在相关测试执行期间启用这些能力，测试结束后会按照之前的运行模式重新创建受影响的服务。
