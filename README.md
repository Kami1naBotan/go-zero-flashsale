# FlashSale

一个面向生产场景设计的秒杀参考系统，基于 Go-Zero、MySQL、Redis、RabbitMQ、Kafka、etcd、Vue 和 Docker Compose 构建。

该项目重点处理高并发下单系统中真正关键的故障模式，包括：准入控制、防止超卖、重复提交、幂等消费、可靠的命令/事件投递、缓存降级、库存竞争、支付幂等、熔断，以及基础设施故障下的恢复能力。

## 架构

```mermaid
flowchart LR
    C[Web / API 客户端] --> API[Go-Zero REST API]
    API --> U[用户 RPC]
    API --> P[商品 RPC]
    API --> F[秒杀 RPC]

    U --> MYSQL[(MySQL)]
    U --> REDIS[(Redis)]
    P --> MYSQL
    P --> REDIS

    F --> REDIS
    F --> MYSQL
    F --> OC[命令 Outbox]
    OC --> RMQ[RabbitMQ]
    RMQ --> WORKER[订单 Worker]
    WORKER --> MYSQL
    WORKER --> EO[事件 Outbox]
    EO --> KAFKA[Kafka]
    KAFKA --> CONSUMERS[领域事件消费者]
```

### 核心请求链路

1. API 对调用方进行身份认证，并在秒杀 RPC 调用外围加入有界并发控制与熔断保护。
2. 在接收高成本订单处理之前，Redis 负责原子准入控制与重复请求保护。
3. 已接受的命令会先持久化到 MySQL，然后再进行异步发布。
4. Dispatcher 使用 Publisher Confirm 与重试元数据将命令发布到 RabbitMQ。
5. 订单 Worker 以幂等方式消费消息，在事务中完成库存与订单变更，并在同一本地事务中记录领域事件。
6. 事务性 Outbox Dispatcher 将领域事件发布到 Kafka。
7. 消费者通过 Inbox/幂等记录保证即使消息重复投递，也不会重复执行实际业务副作用。

## 工程特性

- **防止超卖：** 对准入库存与持久化库存进行保守校准；数据库更新使用事务性校验。
- **重复下单防护：** Redis 请求占位、数据库唯一约束、命令幂等键以及消息 Inbox 记录共同构成多层幂等边界。
- **可靠的 RabbitMQ 命令：** 使用持久化 Quorum Queue、死信处理、Publisher Confirm、命令 Outbox 重试、终止重试状态以及可安全重放的消费者。
- **可靠的 Kafka 事件：** 使用事务性事件 Outbox、确定性的聚合版本号、处理成功后显式提交 Offset，以及幂等消费。
- **Cache-Aside 韧性：** 支持商品正缓存/负缓存、有界缓存重建锁、TTL 抖动、写后失效，以及 Redis 读能力降级时回退到 MySQL。
- **服务稳定性：** 对进行中的秒杀请求数量进行有界限制，并提供 RPC 超时、熔断器以及健康/就绪检查端点。
- **支付安全：** 每个订单仅允许一个支付记录，支持回调签名校验、回调时间偏移校验、第三方交易号唯一性，以及支付完成状态的幂等转换。
- **故障测试：** 支持确定性故障注入，以及真实的 Redis/RabbitMQ/Kafka/服务宕机演练。
- **容器化技术栈：** 使用单个 Compose 文件即可启动完整应用与基础设施。

## 技术栈

| 层级 | 技术 |
| --- | --- |
| 后端 | Go 1.27、Go-Zero、gRPC |
| 持久化 | MySQL 8.4、GORM |
| 缓存 / 准入 | Redis 8 |
| 服务发现 | etcd 3.7 |
| 命令消息 | RabbitMQ 4 Quorum Queue |
| 领域事件 | Kafka 4 + 事务性 Outbox |
| 前端 | Vue 3、Vite 8、Axios |
| 运行时 | Docker Compose、distroless Go 运行时 |
| CI | GitHub Actions |

## 仓库目录结构

```text
.
├── api/                       # REST API、认证、稳定性中间件、Handler
├── services/
│   ├── user/rpc/              # 账号与验证码 RPC
│   ├── product/rpc/           # 商品/缓存 RPC
│   └── seckill/rpc/           # 内部秒杀/订单/支付 RPC
├── proto/                     # protobuf 源协议定义
├── pkg/
│   ├── database/              # MySQL 初始化
│   ├── envx/                  # 环境变量覆盖
│   ├── faultinjection/        # 确定性故障点
│   ├── idempotency/           # 幂等辅助工具
│   ├── messaging/             # RabbitMQ / Kafka 基础设施
│   └── stability/             # 并发闸门与熔断器
├── web/app/                   # Vue 前端
├── deploy/
│   ├── config/                # 容器服务配置
│   ├── mysql/schema.sql       # 干净的基线数据库结构
│   └── docker-compose.yml
├── tests/
│   ├── integration/
│   ├── load/
│   ├── fault/
│   └── chaos/
└── scripts/                   # Windows 初始化/生成/验证脚本
```

## 快速开始

### 前置条件

- Docker Desktop / Docker Engine，并支持 Compose v2
- 本地开发可选依赖：Go 1.27、Node.js 24、Python 3.13+

### 1. 创建本地环境配置

PowerShell：

```powershell
Copy-Item .env.example .env
```

Bash：

```bash
cp .env.example .env
```

仓库中提交的配置值仅用于开发占位。在共享环境中使用前，请修改所有 `change-me-*` 凭据。

### 2. 启动完整技术栈

```powershell
docker compose -f deploy/docker-compose.yml up -d --build
```

打开：

- Web UI：`http://localhost:8080`
- API 就绪检查：`http://localhost:8081/readyz`
- RabbitMQ 管理界面：`http://localhost:15672`

### 3. 本地预置账号

基线数据库结构会创建仅用于开发环境的账号，使整个技术栈启动后可立即使用：

| 角色 | 账号 | 密码 |
| --- | --- | --- |
| 管理员 | `admin` | `change-me-admin-2026!` |
| 用户 | `demo@example.com` | `change-me-user-2026!` |

不要在本地开发之外的环境复用这些凭据。任何共享部署都应删除或替换这些预置账号。

### 已存在的 MySQL 数据卷

仓库目前使用单一且干净的基线数据库结构。如果本地存在旧版数据库卷，请在首次运行本版本之前重置：

```powershell
docker compose -f deploy/docker-compose.yml down -v
docker compose -f deploy/docker-compose.yml up -d --build
```

## REST API

公共 API 使用 `/api/v1`，并采用稳定的外部字段名称，例如 `stock_quantity`、`image_url`、`description`、`flash_sale_id`、`idempotency_key` 和 `provider_transaction_id`。

| 方法 | 接口 | 用途 |
| --- | --- | --- |
| POST | `/api/v1/admin/auth/login` | 管理员登录 |
| POST | `/api/v1/auth/login` | 用户登录 |
| POST | `/api/v1/auth/register` | 用户注册 |
| POST | `/api/v1/auth/verification-codes` | 发送验证码 |
| GET | `/api/v1/products` | 商品列表 |
| GET | `/api/v1/products/detail?id={id}` | 商品详情 |
| GET | `/api/v1/flash-sales` | 进行中的秒杀活动 |
| GET | `/api/v1/flash-sales/detail?id={id}` | 秒杀活动详情 |
| POST | `/api/v1/flash-sales/orders` | 提交幂等订单命令 |
| GET | `/api/v1/flash-sales/orders/result?flash_sale_id={id}` | 查询异步订单结果 |
| POST | `/api/v1/payments` | 创建支付 |
| POST | `/api/v1/payments/callback` | 带签名的支付服务商回调 |

管理员 CRUD 路由位于 `/api/v1/admin/...` 下。模拟支付路由位于 `/api/v1/dev/...` 下，默认禁用。

请求示例与状态行为请参阅 [docs/api.md](docs/api.md)。

## 验证

### 静态检查 / 单元验证

```bash
make fmt-check
make test
make vet
make build
make compose-check
```

### Windows 下的完整 Docker 验证

```powershell
PowerShell -ExecutionPolicy Bypass -File scripts/verify.ps1
```

验证流水线会执行：

1. Compose 配置校验与完整构建。
2. 正常端到端 Smoke 流程。
3. 确定性的事务/消息故障窗口测试。
4. 并发负载与共享商品库存竞争测试。
5. Redis、RabbitMQ、Kafka 与 RPC 宕机/恢复演练。
6. 数据库/消息一致性检查。
7. 将仅用于开发的故障注入/Mock 开关恢复到之前状态。

也可以从仓库根目录单独运行各测试套件：

```bash
python tests/integration/smoke_test.py
python tests/load/load_test.py
python tests/fault/fault_test.py
python tests/chaos/chaos_test.py
python tests/integration/consistency_audit.py
```

## 默认安全配置

- Git 会忽略 `.env`，仓库只提交 `.env.example`。
- JWT 管理员/用户密钥彼此独立，并在启动时校验。
- 支付回调要求 HMAC 签名，并限制时间戳允许偏移范围。
- Mock 支付、故障注入和验证码暴露默认关闭。
- CORS 来源可配置，而不是硬编码为 `*`。
- 密码使用 bcrypt 存储；明确不支持明文密码和 MD5 密码兼容。
- 面向生产的运行时镜像使用 distroless，并以非 root 用户运行。

在将该技术栈暴露到本地环境之外之前，请阅读 [SECURITY.md](SECURITY.md)。

## 消息与一致性模型

本应用有意让 RabbitMQ 与 Kafka 承担不同职责：

- **RabbitMQ** 用于传输异步订单命令，其核心关注点是排队、逐消息确认、死信处理与重新投递行为。
- **Kafka** 用于传输持久化领域事件，适合使用仅追加事件流与彼此独立的消费者组。
- **MySQL Outbox 表** 用于连接本地事务与两个消息代理，确保业务状态先提交，再认为发布流程成功。
- **Inbox/幂等记录** 用于确保消息代理重复投递时仍然安全。

详细权衡请参阅 [docs/design-decisions.md](docs/design-decisions.md)。

## CI

GitHub Actions 会验证：

- Go 格式化
- 单元测试与 Race Test
- `go vet`
- 所有 Go 服务构建
- Vue 依赖安装/构建
- Python 测试工具语法
- Docker Compose 配置
- 仓库中不存在本地环境/IDE 产物以及带编号的开发阶段标记

## Module 路径

本仓库是一个可执行应用，目前使用较短的 Go Module 路径 `flashsale`。如果项目未来成为可被外部导入的公共 Go 库，应在一次协调完成的 protobuf 重新生成中，将 Module/Import 路径统一修改为选定的 GitHub Owner 路径，而不是只局部改写已生成的 Descriptor。

## 许可证

MIT。详见 [LICENSE](LICENSE)。
