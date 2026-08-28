import axios from 'axios'

const api = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '',
  timeout: 10_000,
  headers: {
    Accept: 'application/json',
    'Content-Type': 'application/json',
  },
})

export function bearer(token) {
  return token ? { headers: { Authorization: `Bearer ${token}` } } : {}
}

export function apiErrorMessage(error, fallback = '请求失败，请稍后重试。') {
  if (error?.response?.data?.msg) return error.response.data.msg
  if (error?.response?.data?.message) return error.response.data.message
  if (error?.code === 'ECONNABORTED') return '请求超时，请检查服务状态后重试。'
  if (error?.message === 'Network Error') return '无法连接 API，请确认后端服务与 Nginx 代理正常。'
  return error?.message || fallback
}

export default api
