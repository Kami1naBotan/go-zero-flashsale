<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import api, { apiErrorMessage, bearer } from '../api'
import { loginAdmin, logoutAdmin, session } from '../lib/session'

const notice = reactive({ type: '', text: '' })
const loading = reactive({ login: false, product: false, flashSale: false })
const products = ref([])
const flashSales = ref([])

const auth = reactive({ username: session.adminUsername || '', password: '' })
const loggedIn = computed(() => Boolean(session.adminToken))

const productForm = reactive({
  name: '',
  price: 299,
  stock_quantity: 10,
  unit: 'piece',
  image_url: '',
  description: '',
})

const flashSaleForm = reactive({
  name: '',
  price: 199,
  stock_quantity: 5,
  product_id: null,
  start_time: '',
  end_time: '',
})

function notify(type, text) {
  notice.type = type
  notice.text = text
  window.setTimeout(() => {
    if (notice.text === text) notice.text = ''
  }, 6000)
}

function formatLocal(date) {
  const pad = (value) => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

function defaultFlashSaleWindow() {
  flashSaleForm.start_time = formatLocal(new Date(Date.now() - 60_000))
  flashSaleForm.end_time = formatLocal(new Date(Date.now() + 24 * 60 * 60 * 1000))
}

async function adminLogin() {
  if (!auth.username.trim() || !auth.password) return notify('error', '请输入管理员用户名和密码。')
  loading.login = true
  try {
    const { data } = await api.post('/api/v1/admin/auth/login', {
      username: auth.username.trim(),
      password: auth.password,
    })
    if (data.code !== 200 || !data.token) throw new Error(data.msg || '管理员登录失败。')
    loginAdmin(auth.username.trim(), data.token)
    auth.password = ''
    notify('success', '管理员登录成功。用户会话已自动退出。')
    await Promise.allSettled([loadProducts(), loadFlashSales()])
  } catch (error) {
    notify('error', apiErrorMessage(error, '管理员登录失败。'))
  } finally {
    loading.login = false
  }
}

function logout() {
  logoutAdmin()
  notify('info', '已退出管理员账号。')
}

async function loadProducts() {
  try {
    const { data } = await api.get('/api/v1/products', { params: { page: 1, page_size: 50 } })
    products.value = data.products || []
    if (!flashSaleForm.product_id && products.value.length) flashSaleForm.product_id = products.value[0].id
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

async function addProduct() {
  if (!session.adminToken) return notify('error', '请先登录管理员。')
  if (!productForm.name.trim()) return notify('error', '请输入商品名称。')
  if (Number(productForm.price) < 0 || Number(productForm.stock_quantity) < 0) return notify('error', '价格和库存不能为负数。')

  loading.product = true
  try {
    const { data } = await api.post('/api/v1/admin/products', productForm, bearer(session.adminToken))
    notify('success', data.msg || '商品创建成功。')
    productForm.name = ''
    productForm.description = ''
    await loadProducts()
  } catch (error) {
    notify('error', apiErrorMessage(error, '商品创建失败。'))
  } finally {
    loading.product = false
  }
}

async function addFlashSale() {
  if (!session.adminToken) return notify('error', '请先登录管理员。')
  if (!flashSaleForm.name.trim()) return notify('error', '请输入活动名称。')
  if (!flashSaleForm.product_id) return notify('error', '请选择商品。')
  if (!flashSaleForm.start_time || !flashSaleForm.end_time) defaultFlashSaleWindow()

  loading.flashSale = true
  try {
    const payload = {
      ...flashSaleForm,
      product_id: Number(flashSaleForm.product_id),
      price: Number(flashSaleForm.price),
      stock_quantity: Number(flashSaleForm.stock_quantity),
    }
    const { data } = await api.post('/api/v1/admin/flash-sales', payload, bearer(session.adminToken))
    notify('success', data.msg || '秒杀活动创建成功。')
    flashSaleForm.name = ''
    await loadFlashSales()
  } catch (error) {
    notify('error', apiErrorMessage(error, '秒杀活动创建失败。'))
  } finally {
    loading.flashSale = false
  }
}

watch(() => session.adminUsername, (value) => {
  if (value) auth.username = value
})

onMounted(() => {
  defaultFlashSaleWindow()
  if (session.adminToken) Promise.allSettled([loadProducts(), loadFlashSales()])
})
</script>

<template>
  <section class="page-head admin-head">
    <div>
      <p class="eyebrow">Administration</p>
      <h1>FlashSale 管理后台</h1>
      <p>商品与秒杀活动管理仅在管理员会话中开放，用户端业务不会出现在此页面。</p>
    </div>
    <div v-if="loggedIn" class="identity-chip admin">
      <span class="identity-dot"></span>
      <div><small>管理员</small><strong>{{ session.adminUsername }}</strong></div>
      <button class="ghost small" @click="logout">退出</button>
    </div>
  </section>

  <div v-if="notice.text" class="notice" :class="notice.type" role="status">{{ notice.text }}</div>

  <section v-if="!loggedIn" class="card admin-login-card">
    <div class="auth-copy">
      <span class="pill danger">ADMIN</span>
      <h2>管理员身份验证</h2>
      <p>登录管理员会自动清除本浏览器中的用户 JWT，避免一个界面同时持有两种角色权限。</p>
      <a class="text-link" href="/">← 返回用户端</a>
    </div>
    <div class="auth-panel">
      <label>用户名<input v-model="auth.username" autocomplete="username" /></label>
      <label>密码<input v-model="auth.password" type="password" autocomplete="current-password" @keyup.enter="adminLogin" /></label>
      <button class="primary wide" :disabled="loading.login" @click="adminLogin">{{ loading.login ? '登录中…' : '登录管理后台' }}</button>
    </div>
  </section>

  <template v-else>
    <section class="stats-grid">
      <div class="stat-card"><span>商品</span><strong>{{ products.length }}</strong><small>当前加载数量</small></div>
      <div class="stat-card"><span>秒杀活动</span><strong>{{ flashSales.length }}</strong><small>当前加载数量</small></div>
      <div class="stat-card"><span>权限状态</span><strong class="compact">ADMIN</strong><small>管理员 JWT 有效</small></div>
    </section>

    <section class="dashboard-grid">
      <div class="card">
        <div class="section-head"><div><p class="eyebrow">Product</p><h2>新增商品</h2></div></div>
        <div class="form-grid">
          <label class="span-2">名称<input v-model="productForm.name" placeholder="例如：机械键盘 Pro" /></label>
          <label>价格<input v-model.number="productForm.price" type="number" min="0" step="0.01" /></label>
          <label>库存<input v-model.number="productForm.stock_quantity" type="number" min="0" /></label>
          <label>单位<input v-model="productForm.unit" /></label>
          <label>图片 URL<input v-model="productForm.image_url" placeholder="可选" /></label>
          <label class="span-2">描述<textarea v-model="productForm.description" rows="3" placeholder="商品描述（可选）"></textarea></label>
        </div>
        <button :disabled="loading.product" @click="addProduct">{{ loading.product ? '创建中…' : '创建商品' }}</button>
      </div>

      <div class="card">
        <div class="section-head"><div><p class="eyebrow">Flash Sale</p><h2>新增秒杀活动</h2></div></div>
        <div class="form-grid">
          <label class="span-2">活动名称<input v-model="flashSaleForm.name" placeholder="例如：键盘限时秒杀" /></label>
          <label class="span-2">商品
            <select v-model.number="flashSaleForm.product_id">
              <option :value="null" disabled>请选择商品</option>
              <option v-for="item in products" :key="item.id" :value="item.id">#{{ item.id }} {{ item.name }}</option>
            </select>
          </label>
          <label>秒杀价格<input v-model.number="flashSaleForm.price" type="number" min="0" step="0.01" /></label>
          <label>活动库存<input v-model.number="flashSaleForm.stock_quantity" type="number" min="0" /></label>
          <label>开始时间<input v-model="flashSaleForm.start_time" /></label>
          <label>结束时间<input v-model="flashSaleForm.end_time" /></label>
        </div>
        <button :disabled="loading.flashSale" @click="addFlashSale">{{ loading.flashSale ? '创建中…' : '创建秒杀活动' }}</button>
      </div>
    </section>

    <section class="card">
      <div class="section-head"><div><p class="eyebrow">Inventory</p><h2>商品列表</h2></div><button class="ghost" @click="loadProducts">刷新</button></div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>ID</th><th>商品</th><th>价格</th><th>真实库存</th></tr></thead>
          <tbody><tr v-for="item in products" :key="item.id"><td>#{{ item.id }}</td><td>{{ item.name }}</td><td>¥{{ item.price }}</td><td>{{ item.stock_quantity }}</td></tr></tbody>
        </table>
      </div>
    </section>

    <section class="card">
      <div class="section-head"><div><p class="eyebrow">Campaigns</p><h2>秒杀活动</h2></div><button class="ghost" @click="loadFlashSales">刷新</button></div>
      <div class="items">
        <article v-for="item in flashSales" :key="item.id" class="item">
          <div class="item-meta"><span>#{{ item.id }}</span><span>库存 {{ item.stock_quantity }}</span></div>
          <h3>{{ item.name }}</h3><p>{{ item.product_name }}</p><strong>¥{{ item.price }}</strong>
        </article>
        <div v-if="!flashSales.length" class="empty-state">暂无秒杀活动。</div>
      </div>
    </section>
  </template>
</template>
