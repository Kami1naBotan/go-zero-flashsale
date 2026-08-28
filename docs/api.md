# REST API 规范

## 基础 URL

本地直接访问 API：

```text
http://localhost:8081
```

Web 容器会将 `/api/` 代理到 API 服务，因此浏览器调用可以保持同源。

## 身份认证

需要认证的路由接受以下请求头：

```http
Authorization: Bearer <jwt>
```

管理员 JWT 与普通用户 JWT 使用不同的签名密钥签发。

## 通用状态码行为

HTTP 状态码使用真实的传输层状态码；为兼容现有客户端，JSON 中的 `code` 值与 HTTP 状态码保持一致。

| HTTP | 含义 |
| ---: | --- |
| 200 | 查询成功或命令已完成 |
| 202 | 异步订单命令已接受 |
| 400 | 请求无效 |
| 401 | 凭证缺失/无效，或回调签名无效 |
| 403 | 账号已禁用或角色权限不足 |
| 404 | 资源不存在 / 开发环境端点已禁用 |
| 409 | 重复/冲突的业务状态，或库存不足 |
| 429 | 达到准入/限流上限 |
| 503 | 依赖不可用或熔断器已打开 |

## 示例

### 登录

```http
POST /api/v1/auth/login
Content-Type: application/json

{
  "email": "demo@example.com",
  "password": "change-me-user-2026!"
}
```

### 商品列表

```http
GET /api/v1/products?page=1&page_size=20
```

### 提交订单

```http
POST /api/v1/flash-sales/orders
Authorization: Bearer <jwt>
Content-Type: application/json

{
  "flash_sale_id": 1,
  "idempotency_key": "b9303c77-1795-4b45-9696-599787ec49d3"
}
```

对于同一用户、同一秒杀活动以及同一个幂等键，可以安全地进行重试。

### 查询订单结果

```http
GET /api/v1/flash-sales/orders/result?flash_sale_id=1
Authorization: Bearer <jwt>
```

### 支付回调签名

回调使用以下请求头（或等价的 JSON 字段）：

```text
X-Payment-Timestamp: <unix-seconds>
X-Payment-Signature: <hex-hmac-sha256>
```

参与签名的原始数据为：

```text
<payment_id>\n<provider_transaction_id>\n<timestamp>
```

API 会在调用支付 RPC 之前拒绝过期时间戳以及无效的 HMAC 值。
