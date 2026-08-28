import { reactive } from 'vue'

const USER_TOKEN_KEY = 'flashsale_user_access_token'
const USER_EMAIL_KEY = 'flashsale_email'
const ADMIN_TOKEN_KEY = 'flashsale_admin_access_token'
const ADMIN_USERNAME_KEY = 'flashsale_admin_username'

export const session = reactive({
  userToken: localStorage.getItem(USER_TOKEN_KEY) || '',
  userEmail: localStorage.getItem(USER_EMAIL_KEY) || '',
  adminToken: localStorage.getItem(ADMIN_TOKEN_KEY) || '',
  adminUsername: localStorage.getItem(ADMIN_USERNAME_KEY) || '',
})

function refreshFromStorage() {
  session.userToken = localStorage.getItem(USER_TOKEN_KEY) || ''
  session.userEmail = localStorage.getItem(USER_EMAIL_KEY) || ''
  session.adminToken = localStorage.getItem(ADMIN_TOKEN_KEY) || ''
  session.adminUsername = localStorage.getItem(ADMIN_USERNAME_KEY) || ''
}

export function loginUser(email, token) {
  // A browser session is intentionally single-role. Logging in as a user
  // invalidates the locally stored admin session and vice versa.
  localStorage.removeItem(ADMIN_TOKEN_KEY)
  localStorage.removeItem(ADMIN_USERNAME_KEY)
  localStorage.setItem(USER_EMAIL_KEY, email)
  localStorage.setItem(USER_TOKEN_KEY, token)
  refreshFromStorage()
}

export function logoutUser() {
  localStorage.removeItem(USER_TOKEN_KEY)
  session.userToken = ''
}

export function loginAdmin(username, token) {
  localStorage.removeItem(USER_TOKEN_KEY)
  localStorage.removeItem(USER_EMAIL_KEY)
  localStorage.setItem(ADMIN_USERNAME_KEY, username)
  localStorage.setItem(ADMIN_TOKEN_KEY, token)
  refreshFromStorage()
}

export function logoutAdmin() {
  localStorage.removeItem(ADMIN_TOKEN_KEY)
  localStorage.removeItem(ADMIN_USERNAME_KEY)
  session.adminToken = ''
  session.adminUsername = ''
}

export function enforceSingleRole(preferredRole = 'user') {
  if (!(session.userToken && session.adminToken)) return
  if (preferredRole === 'admin') {
    localStorage.removeItem(USER_TOKEN_KEY)
    localStorage.removeItem(USER_EMAIL_KEY)
  } else {
    localStorage.removeItem(ADMIN_TOKEN_KEY)
    localStorage.removeItem(ADMIN_USERNAME_KEY)
  }
  refreshFromStorage()
}

export function installSessionSync() {
  const handler = (event) => {
    if ([USER_TOKEN_KEY, USER_EMAIL_KEY, ADMIN_TOKEN_KEY, ADMIN_USERNAME_KEY].includes(event.key)) {
      refreshFromStorage()
    }
  }
  window.addEventListener('storage', handler)
  return () => window.removeEventListener('storage', handler)
}
