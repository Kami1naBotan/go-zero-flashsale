<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import api, { bearer } from './api'

const health = ref('checking')
const message = ref('')
const products = ref([])
const flashSales = ref([])
const busy = ref(false)
const currentOrder = reactive({ orderId: '', status: '', paymentId: '' })

const auth = reactive({
  email: localStorage.getItem('flashsale_email') || '',
  password: '',
  code: '',
  token: localStorage.getItem('flashsale_user_access_token') || '',
})

const admin = reactive({
  username: '',
  password: '',
  token: localStorage.getItem('flashsale_admin_access_token') || '',
})

const productForm = reactive({
  name: 'Mechanical Keyboard Pro',
  price: 299,
  stock_quantity: 10,
  unit: 'piece',
  image_url: '',
  description: 'Created from the FlashSale web client',
})

const flashSaleForm = reactive({
  name: 'Keyboard Launch Sale',
  price: 199,
  stock_quantity: 5,
  product_id: 1,
  start_time: '',
  end_time: '',
})

const loggedEmail = computed(() => auth.email.trim().toLowerCase())

function show(value) {
  message.value = typeof value === 'string' ? value : JSON.stringify(value, null, 2)
}

function formatLocal(date) {
  const pad = (value) => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

function defaultFlashSaleWindow() {
  flashSaleForm.start_time = formatLocal(new Date(Date.now() - 60_000))
  flashSaleForm.end_time = formatLocal(new Date(Date.now() + 24 * 60 * 60 * 1000))
}

async function checkHealth() {
  try {
    const { data } = await api.get('/api/v1/health/ready')
    health.value = data.code === 200 ? 'ready' : 'not-ready'
  } catch {
    health.value = 'not-ready'
  }
}

async function loadProducts() {
  const { data } = await api.get('/api/v1/products', { params: { page: 1, page_size: 50 } })
  products.value = data.products || []
}

async function loadFlashSales() {
  const { data } = await api.get('/api/v1/flash-sales', { params: { page: 1, page_size: 50 } })
  flashSales.value = data.flash_sales || []
}

async function login() {
  const { data } = await api.post('/api/v1/auth/login', { email: loggedEmail.value, password: auth.password })
  if (data.code === 200 && data.token) {
    auth.token = data.token
    localStorage.setItem('flashsale_email', loggedEmail.value)
    localStorage.setItem('flashsale_user_access_token', data.token)
  }
  show(data)
}

async function adminLogin() {
  const { data } = await api.post('/api/v1/admin/auth/login', { username: admin.username, password: admin.password })
  if (data.code === 200 && data.token) {
    admin.token = data.token
    localStorage.setItem('flashsale_admin_access_token', data.token)
  }
  show(data)
}

async function sendCode() {
  const { data } = await api.post('/api/v1/auth/verification-codes', { email: loggedEmail.value })
  show(data)
}

async function register() {
  const { data } = await api.post('/api/v1/auth/register', {
    email: loggedEmail.value,
    code: auth.code,
    password: auth.password,
    password_confirmation: auth.password,
  })
  show(data)
}

async function addProduct() {
  if (!admin.token) return show('请先登录管理员。')
  const { data } = await api.post('/api/v1/admin/products', productForm, bearer(admin.token))
  show(data)
  await loadProducts()
}

async function addFlashSale() {
  if (!admin.token) return show('请先登录管理员。')
  if (!flashSaleForm.start_time || !flashSaleForm.end_time) defaultFlashSaleWindow()
  const { data } = await api.post('/api/v1/admin/flash-sales', flashSaleForm, bearer(admin.token))
  show(data)
  await loadFlashSales()
}

async function submitOrder(item) {
  if (!auth.token) return show('请先登录前台用户。')

  busy.value = true
  currentOrder.orderId = ''
  currentOrder.status = 'SUBMITTING'
  currentOrder.paymentId = ''
  const requestId = crypto.randomUUID()

  try {
    const { data } = await api.post('/api/v1/flash-sales/orders', {
      flash_sale_id: item.id,
      idempotency_key: requestId,
    }, bearer(auth.token))
    show(data)
    if (data.code !== 202 && data.code !== 200) return

    for (let i = 0; i < 60; i += 1) {
      await new Promise((resolve) => setTimeout(resolve, 500))
      const result = await api.get('/api/v1/flash-sales/orders/result', {
        ...bearer(auth.token),
        params: { flash_sale_id: item.id },
      })
      currentOrder.status = result.data.status || 'PENDING'
      currentOrder.orderId = result.data.order_id || ''
      if (currentOrder.orderId || ['FAILED', 'SOLD_OUT', 'PAID'].includes(currentOrder.status)) {
        show(result.data)
        break
      }
    }
  } finally {
    busy.value = false
  }
}

async function createPayment() {
  if (!currentOrder.orderId || !auth.token) return
  const { data } = await api.post('/api/v1/payments', { order_id: currentOrder.orderId }, bearer(auth.token))
  currentOrder.paymentId = data.payment_id || ''
  currentOrder.status = data.status || currentOrder.status
  show(data)
}

async function mockPaid() {
  if (!currentOrder.orderId || !auth.token) return
  const { data } = await api.post('/api/v1/dev/payments/mock', {
    order_id: currentOrder.orderId,
    provider_transaction_id: `mock-${crypto.randomUUID()}`,
  }, bearer(auth.token))
  currentOrder.paymentId = data.payment_id || currentOrder.paymentId
  currentOrder.status = data.status || currentOrder.status
  show(data)
}

onMounted(async () => {
  defaultFlashSaleWindow()
  await Promise.allSettled([checkHealth(), loadProducts(), loadFlashSales()])
})
</script>

<template>
  <main class="shell">
    <header class="hero">
      <div>
        <p class="eyebrow">High-Concurrency Flash Sale Platform</p>
        <h1>FlashSale</h1>
        <p>JWT → Redis → Command Outbox → RabbitMQ → MySQL → Event Outbox → Kafka</p>
      </div>
      <span class="status" :class="health">API {{ health }}</span>
    </header>

    <section class="card grid two">
      <div>
        <h2>前台用户</h2>
        <label>邮箱<input v-model="auth.email" /></label>
        <label>密码<input v-model="auth.password" type="password" /></label>
        <label>验证码<input v-model="auth.code" placeholder="注册时填写" /></label>
        <div class="actions">
          <button @click="login">登录并获取 JWT</button>
          <button class="secondary" @click="sendCode">发送验证码</button>
          <button class="secondary" @click="register">注册</button>
        </div>
        <p class="muted">Front JWT: {{ auth.token ? '已获取' : '未登录' }}</p>
      </div>
      <div>
        <h2>管理员</h2>
        <label>用户名<input v-model="admin.username" /></label>
        <label>密码<input v-model="admin.password" type="password" /></label>
        <button @click="adminLogin">管理员登录</button>
        <p class="muted">Admin JWT: {{ admin.token ? '已获取' : '未登录' }}</p>
      </div>
    </section>

    <section class="card">
      <h2>当前订单</h2>
      <dl>
        <dt>Email</dt><dd>{{ loggedEmail }}</dd>
        <dt>Order</dt><dd>{{ currentOrder.orderId || '-' }}</dd>
        <dt>Status</dt><dd>{{ currentOrder.status || '-' }}</dd>
        <dt>Payment</dt><dd>{{ currentOrder.paymentId || '-' }}</dd>
      </dl>
      <div class="actions">
        <button :disabled="!currentOrder.orderId" @click="createPayment">创建支付单</button>
        <button :disabled="!currentOrder.orderId" @click="mockPaid">本地模拟支付成功</button>
      </div>
    </section>

    <section class="card">
      <div class="section-head"><h2>正在进行的秒杀</h2><button class="secondary" @click="loadFlashSales">刷新</button></div>
      <div class="items">
        <article v-for="item in flashSales" :key="item.id" class="item">
          <h3>{{ item.name }}</h3><p>{{ item.product_name }}</p><strong>¥{{ item.price }}</strong>
          <span>活动库存 {{ item.stock_quantity }}</span>
          <button :disabled="busy || !auth.token" @click="submitOrder(item)">立即抢购</button>
        </article>
        <p v-if="!flashSales.length" class="muted">当前没有进行中的活动。</p>
      </div>
    </section>

    <section class="card grid two">
      <div>
        <h2>管理员：新增商品</h2>
        <label>名称<input v-model="productForm.name" /></label>
        <label>价格<input v-model.number="productForm.price" type="number" /></label>
        <label>库存<input v-model.number="productForm.stock_quantity" type="number" /></label>
        <button :disabled="!admin.token" @click="addProduct">新增商品</button>
      </div>
      <div>
        <h2>管理员：新增秒杀</h2>
        <label>活动名<input v-model="flashSaleForm.name" /></label>
        <label>商品 ID<input v-model.number="flashSaleForm.product_id" type="number" /></label>
        <label>秒杀价格<input v-model.number="flashSaleForm.price" type="number" /></label>
        <label>活动库存<input v-model.number="flashSaleForm.stock_quantity" type="number" /></label>
        <button :disabled="!admin.token" @click="addFlashSale">新增活动</button>
      </div>
    </section>

    <section class="card">
      <div class="section-head"><h2>商品列表</h2><button class="secondary" @click="loadProducts">刷新</button></div>
      <table>
        <thead><tr><th>ID</th><th>商品</th><th>价格</th><th>真实库存</th></tr></thead>
        <tbody><tr v-for="item in products" :key="item.id"><td>{{ item.id }}</td><td>{{ item.name }}</td><td>¥{{ item.price }}</td><td>{{ item.stock_quantity }}</td></tr></tbody>
      </table>
    </section>

    <section class="card console"><h2>最近响应</h2><pre>{{ message || '等待操作…' }}</pre></section>
  </main>
</template>
