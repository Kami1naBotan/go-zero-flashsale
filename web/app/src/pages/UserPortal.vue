<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import api, { apiErrorMessage, bearer } from '../api'
import { loginUser, logoutUser, session } from '../lib/session'

const authMode = ref('login')
const notice = reactive({ type: '', text: '' })
const loading = reactive({ login: false, code: false, register: false, order: false, payment: false })
const products = ref([])
const flashSales = ref([])
const resendSeconds = ref(0)
let resendTimer = null

const form = reactive({
  email: session.userEmail || '',
  password: '',
  passwordConfirmation: '',
  code: '',
})

const currentOrder = reactive({
  orderId: '',
  status: '',
  paymentId: '',
})

const normalizedEmail = computed(() => form.email.trim().toLowerCase())
const loggedIn = computed(() => Boolean(session.userToken))
const mockPaymentHint = ref('')

function notify(type, text) {
  notice.type = type
  notice.text = text
  window.setTimeout(() => {
    if (notice.text === text) notice.text = ''
  }, 6000)
}

function validEmail(value) {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value)
}

function resetOrder() {
  currentOrder.orderId = ''
  currentOrder.status = ''
  currentOrder.paymentId = ''
}

async function loadProducts() {
  try {
    const { data } = await api.get('/api/v1/products', { params: { page: 1, page_size: 50 } })
    products.value = data.products || []
  } catch (error) {
    notify('error', apiErrorMessage(error, '商品列表加载失败。'))
  }
}

async function loadFlashSales() {
  try {
    const { data } = await api.get('/api/v1/flash-sales', { params: { page: 1, page_size: 50 } })
    flashSales.value = data.flash_sales || []
  } catch (error) {
    notify('error', apiErrorMessage(error, '秒杀活动加载失败。'))
  }
}

async function login() {
  if (!validEmail(normalizedEmail.value)) return notify('error', '请输入有效邮箱。')
  if (!form.password) return notify('error', '请输入密码。')

  loading.login = true
  try {
    const { data } = await api.post('/api/v1/auth/login', {
      email: normalizedEmail.value,
      password: form.password,
    })
    if (data.code !== 200 || !data.token) throw new Error(data.msg || '登录失败。')

    loginUser(normalizedEmail.value, data.token)
    form.email = normalizedEmail.value
    form.password = ''
    resetOrder()
    notify('success', '登录成功。管理员会话已自动退出。')
  } catch (error) {
    notify('error', apiErrorMessage(error, '登录失败，请检查邮箱和密码。'))
  } finally {
    loading.login = false
  }
}

function startResendCountdown() {
  clearInterval(resendTimer)
  resendSeconds.value = 60
  resendTimer = window.setInterval(() => {
    resendSeconds.value -= 1
    if (resendSeconds.value <= 0) clearInterval(resendTimer)
  }, 1000)
}

async function sendCode() {
  if (!validEmail(normalizedEmail.value)) return notify('error', '请先填写有效邮箱。')
  if (resendSeconds.value > 0) return

  loading.code = true
  try {
    const { data } = await api.post('/api/v1/auth/verification-codes', { email: normalizedEmail.value })
    const msg = data.msg || '验证码请求已提交。'
    const devCode = msg.match(/(?:验证码[:：]?\s*)(\d{4,8})/)?.[1]
    if (devCode) form.code = devCode
    startResendCountdown()
    notify('success', devCode ? `验证码已生成并自动填入：${devCode}` : msg)
  } catch (error) {
    notify('error', apiErrorMessage(error, '验证码发送失败。'))
  } finally {
    loading.code = false
  }
}

async function register() {
  if (!validEmail(normalizedEmail.value)) return notify('error', '请输入有效邮箱。')
  if (!/^\d{4,8}$/.test(form.code.trim())) return notify('error', '请输入收到的验证码。')
  if (form.password.length < 8) return notify('error', '密码至少需要 8 位。')
  if (form.password !== form.passwordConfirmation) return notify('error', '两次输入的密码不一致。')

  loading.register = true
  try {
    const { data } = await api.post('/api/v1/auth/register', {
      email: normalizedEmail.value,
      code: form.code.trim(),
      password: form.password,
      password_confirmation: form.passwordConfirmation,
    })
    if (data.code < 200 || data.code >= 300) throw new Error(data.msg || '注册失败。')
    notify('success', `${data.msg || '注册成功'}，现在可以登录。`)
    authMode.value = 'login'
    form.code = ''
    form.passwordConfirmation = ''
  } catch (error) {
    notify('error', apiErrorMessage(error, '注册失败。'))
  } finally {
    loading.register = false
  }
}

function logout() {
  logoutUser()
  resetOrder()
  notify('info', '已退出用户账号。')
}

async function submitOrder(item) {
  if (!session.userToken) return notify('error', '请先登录用户账号。')
  loading.order = true
  resetOrder()
  currentOrder.status = 'SUBMITTING'

  try {
    const { data } = await api.post('/api/v1/flash-sales/orders', {
      flash_sale_id: item.id,
      idempotency_key: crypto.randomUUID(),
    }, bearer(session.userToken))

    if (![200, 202].includes(data.code)) throw new Error(data.msg || '下单失败。')
    notify('success', data.msg || '已进入异步下单队列。')

    for (let i = 0; i < 60; i += 1) {
      await new Promise((resolve) => window.setTimeout(resolve, 500))
      const result = await api.get('/api/v1/flash-sales/orders/result', {
        ...bearer(session.userToken),
        params: { flash_sale_id: item.id },
      })
      currentOrder.status = result.data.status || 'PENDING'
      currentOrder.orderId = result.data.order_id || ''
      if (currentOrder.orderId || ['FAILED', 'SOLD_OUT', 'PAID'].includes(currentOrder.status)) break
    }

    if (currentOrder.orderId) notify('success', `订单已创建：${currentOrder.orderId}`)
    else if (currentOrder.status === 'SOLD_OUT') notify('error', '库存不足，本次抢购失败。')
    else if (currentOrder.status === 'FAILED') notify('error', '订单创建失败。')
    else notify('info', '订单仍在处理中，请稍后重试。')
  } catch (error) {
    currentOrder.status = 'FAILED'
    notify('error', apiErrorMessage(error, '下单失败。'))
  } finally {
    loading.order = false
  }
}

async function createPayment() {
  if (!currentOrder.orderId || !session.userToken) return notify('error', '请先创建订单。')
  loading.payment = true
  try {
    const { data } = await api.post('/api/v1/payments', {
      order_id: currentOrder.orderId,
    }, bearer(session.userToken))
    currentOrder.paymentId = data.payment_id || currentOrder.paymentId
    currentOrder.status = data.status || currentOrder.status
    notify('success', data.msg || '支付单已创建。')
  } catch (error) {
    notify('error', apiErrorMessage(error, '支付单创建失败。'))
  } finally {
    loading.payment = false
  }
}

async function mockPaid() {
  if (!currentOrder.orderId || !session.userToken) return notify('error', '请先创建订单。')
  loading.payment = true
  mockPaymentHint.value = ''
  try {
    const { data } = await api.post('/api/v1/dev/payments/mock', {
      order_id: currentOrder.orderId,
      provider_transaction_id: `mock-${crypto.randomUUID()}`,
    }, bearer(session.userToken))
    currentOrder.paymentId = data.payment_id || currentOrder.paymentId
    currentOrder.status = data.status || currentOrder.status
    notify('success', data.msg || '本地模拟支付成功。')
  } catch (error) {
    if (error?.response?.status === 404) {
      mockPaymentHint.value = '模拟支付默认关闭。仅本地开发时在根目录 .env 设置 PAYMENT_ENABLE_MOCK=true，然后重新创建 api 容器。'
    }
    notify('error', apiErrorMessage(error, '模拟支付失败。'))
  } finally {
    loading.payment = false
  }
}

watch(() => session.userEmail, (value) => {
  if (value) form.email = value
})

onMounted(() => {
  Promise.allSettled([loadProducts(), loadFlashSales()])
})
</script>

<template>
  <section class="page-head">
    <div>
      <p class="eyebrow">Customer Portal</p>
      <h1>秒杀用户端</h1>
      <p>注册、登录、参与秒杀并完成支付。管理员功能已从用户端彻底分离。</p>
    </div>
    <div v-if="loggedIn" class="identity-chip">
      <span class="identity-dot"></span>
      <div><small>当前用户</small><strong>{{ session.userEmail }}</strong></div>
      <button class="ghost small" @click="logout">退出</button>
    </div>
  </section>

  <div v-if="notice.text" class="notice" :class="notice.type" role="status">{{ notice.text }}</div>

  <section v-if="!loggedIn" class="card auth-card">
    <div class="auth-copy">
      <span class="pill">USER</span>
      <h2>{{ authMode === 'login' ? '用户登录' : '创建用户账号' }}</h2>
      <p>用户登录后只能访问用户侧业务。若随后登录管理员账号，本用户 JWT 会被自动清除。</p>
    </div>

    <div class="auth-panel">
      <div class="tabs">
        <button :class="{ active: authMode === 'login' }" @click="authMode = 'login'">登录</button>
        <button :class="{ active: authMode === 'register' }" @click="authMode = 'register'">注册</button>
      </div>

      <label>邮箱<input v-model="form.email" autocomplete="email" placeholder="you@example.com" /></label>
      <label>密码<input v-model="form.password" type="password" :autocomplete="authMode === 'login' ? 'current-password' : 'new-password'" /></label>

      <template v-if="authMode === 'register'">
        <label>确认密码<input v-model="form.passwordConfirmation" type="password" autocomplete="new-password" /></label>
        <label>验证码
          <div class="input-action">
            <input v-model="form.code" inputmode="numeric" maxlength="8" placeholder="请输入验证码" />
            <button class="secondary" :disabled="loading.code || resendSeconds > 0" @click="sendCode">
              {{ resendSeconds > 0 ? `${resendSeconds}s 后重发` : (loading.code ? '发送中…' : '发送验证码') }}
            </button>
          </div>
        </label>
        <p class="form-help">本地 `MAIL_MODE=log` 时，验证码会写入 user-rpc 日志；若启用 `MAIL_EXPOSE_CODE=true`，页面会自动回填验证码。</p>
        <button class="primary wide" :disabled="loading.register" @click="register">{{ loading.register ? '注册中…' : '注册账号' }}</button>
      </template>

      <button v-else class="primary wide" :disabled="loading.login" @click="login">{{ loading.login ? '登录中…' : '登录用户端' }}</button>
    </div>
  </section>

  <template v-else>
    <section class="dashboard-grid">
      <div class="card order-card">
        <div class="section-head">
          <div><p class="eyebrow">Order</p><h2>当前订单</h2></div>
          <span class="order-state" :class="String(currentOrder.status).toLowerCase()">{{ currentOrder.status || '未下单' }}</span>
        </div>
        <dl>
          <dt>用户</dt><dd>{{ session.userEmail }}</dd>
          <dt>订单号</dt><dd>{{ currentOrder.orderId || '-' }}</dd>
          <dt>支付单</dt><dd>{{ currentOrder.paymentId || '-' }}</dd>
        </dl>
        <div class="actions">
          <button :disabled="!currentOrder.orderId || loading.payment" @click="createPayment">创建支付单</button>
          <button class="secondary" :disabled="!currentOrder.orderId || loading.payment" @click="mockPaid">本地模拟支付</button>
        </div>
        <p v-if="mockPaymentHint" class="form-help warning">{{ mockPaymentHint }}</p>
      </div>

      <div class="card guide-card">
        <p class="eyebrow">Flow</p>
        <h2>用户操作链路</h2>
        <ol class="flow-list">
          <li class="done">用户 JWT 已就绪</li>
          <li :class="{ done: currentOrder.orderId }">Redis 准入并异步创建订单</li>
          <li :class="{ done: currentOrder.paymentId }">创建支付单</li>
          <li :class="{ done: currentOrder.status === 'PAID' }">支付完成</li>
        </ol>
      </div>
    </section>

    <section class="card">
      <div class="section-head">
        <div><p class="eyebrow">Flash Sales</p><h2>正在进行的秒杀</h2></div>
        <button class="ghost" @click="loadFlashSales">刷新</button>
      </div>
      <div class="items">
        <article v-for="item in flashSales" :key="item.id" class="item sale-item">
          <div class="item-meta"><span>活动 #{{ item.id }}</span><span>库存 {{ item.stock_quantity }}</span></div>
          <h3>{{ item.name }}</h3>
          <p>{{ item.product_name || `商品 #${item.product_id || '-'}` }}</p>
          <div class="price">¥{{ item.price }}</div>
          <button :disabled="loading.order" @click="submitOrder(item)">{{ loading.order ? '处理中…' : '立即抢购' }}</button>
        </article>
        <div v-if="!flashSales.length" class="empty-state">当前没有可参与的秒杀活动。</div>
      </div>
    </section>

    <section class="card">
      <div class="section-head">
        <div><p class="eyebrow">Catalog</p><h2>商品列表</h2></div>
        <button class="ghost" @click="loadProducts">刷新</button>
      </div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>ID</th><th>商品</th><th>价格</th><th>真实库存</th></tr></thead>
          <tbody><tr v-for="item in products" :key="item.id"><td>#{{ item.id }}</td><td>{{ item.name }}</td><td>¥{{ item.price }}</td><td>{{ item.stock_quantity }}</td></tr></tbody>
        </table>
      </div>
    </section>
  </template>
</template>
