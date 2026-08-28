import axios from 'axios'
const api = axios.create({
    baseURL: import.meta.env.VITE_API_BASE_URL || '',
    timeout: 10_000,
    headers: { Accept: 'application/json' },
})
export function bearer(token) {
    return token ? { headers: { Authorization: `Bearer ${token}` } } : {}
}
export default api