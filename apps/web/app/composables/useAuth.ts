export interface AuthUser {
  id: string
  email: string
  displayName: string
  role: string
}

export function useAuth() {
  // useState 而不是 Pinia：跨页面共享的客户端状态目前只有“当前用户”一项
  const user = useState<AuthUser | null>('auth:user', () => null)

  // SSR 时必须用 useRequestFetch，它会带上浏览器发来的 Cookie；
  // 用普通 $fetch 会渲染成未登录，客户端再闪一下——Nuxt 鉴权最经典的 bug。
  async function fetchMe(): Promise<AuthUser | null> {
    const requestFetch = useRequestFetch()
    try {
      const res = await requestFetch<{ user: AuthUser }>('/api/auth/me')
      user.value = res.user
    } catch {
      user.value = null
    }
    return user.value
  }

  async function login(email: string, password: string): Promise<AuthUser> {
    const res = await $fetch<{ user: AuthUser }>('/api/auth/login', {
      method: 'POST',
      body: { email, password },
    })
    user.value = res.user
    return res.user
  }

  async function logout(): Promise<void> {
    try {
      await $fetch('/api/auth/logout', { method: 'POST' })
    } finally {
      user.value = null
    }
  }

  return { user, fetchMe, login, logout }
}
