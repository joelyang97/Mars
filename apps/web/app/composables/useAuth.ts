import type { AnyServerRouteMethod, TypedFetchOptions } from '#app'

type SessionFetchOptions = TypedFetchOptions<string, AnyServerRouteMethod>

export interface AuthUser {
  id: string
  email: string
  displayName: string
  role: string
}

/** 认证相关的最小错误形状：ofetch 的 FetchError 在这两个字段上与它结构一致。 */
export interface AuthError {
  statusCode?: number
  response?: { status?: number }
}

/** 从任意错误里取出 HTTP 状态码；拿不到就返回 0（网络错误、莫名异常）。 */
function httpStatus(error: unknown): number {
  const e = error as AuthError | null
  const fromResponse = e?.response?.status
  if (typeof fromResponse === 'number') return fromResponse
  if (typeof e?.statusCode === 'number') return e.statusCode
  return 0
}

export function useAuth() {
  // useState 而不是 Pinia：跨页面共享的客户端状态目前只有“当前用户”一项
  const user = useState<AuthUser | null>('auth:user', () => null)
  const requestFetch = useSessionFetch()

  // SSR 时必须用 useRequestFetch，它会带上浏览器发来的 Cookie；
  // 用普通 $fetch 会渲染成未登录，客户端再闪一下——Nuxt 鉴权最经典的 bug。
  //
  // 只有 401 才代表“这个人没登录”。5xx 与网络错误原样抛出，
  // 否则后端挂掉会被伪装成未登录，用户永远搞不清是密码错了还是服务没起来。
  async function fetchMe(): Promise<AuthUser | null> {
    try {
      const res = await requestFetch<{ user: AuthUser }>('/api/auth/me')
      user.value = res.user
    } catch (error: unknown) {
      if (httpStatus(error) === 401) {
        user.value = null
      } else {
        throw error
      }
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
    } catch (error: unknown) {
      // 会话已经被服务端删掉时，401 等价于登出成功；其他错误保留本地状态，
      // 避免页面显示“未登录”但 Cookie 仍然有效。
      if (httpStatus(error) !== 401) throw error
    }
    user.value = null
  }

  return { user, fetchMe, login, logout }
}

/**
 * 带会话失效处理的服务端取数。
 *
 * - SSR 与客户端都走 useRequestFetch()，保证服务端渲染时带上浏览器发来的 Cookie。
 * - 遇 401 时清空共享的 user 状态并跳回登录页，带上来时的路径以便登录后回到原处。
 *   其它错误（5xx、网络）原样抛出，由调用方决定怎么降级。
 */
export function useAuthorizedFetch() {
  const requestFetch = useSessionFetch()
  const user = useState<AuthUser | null>('auth:user', () => null)
  const route = useRoute()

  return async function authorizedFetch<T>(path: string, options?: SessionFetchOptions): Promise<T> {
    try {
      return await requestFetch<T>(path, options)
    } catch (error: unknown) {
      if (httpStatus(error) === 401) {
        user.value = null
        if (route.path !== '/login') {
          const current = route.fullPath || '/'
          await navigateTo({ path: '/login', query: { redirect: current } })
        }
      }
      throw error
    }
  }
}

function useSessionFetch() {
  const requestFetch = useRequestFetch()
  const event = useRequestEvent()
  return async function sessionFetch<T>(path: string, options?: SessionFetchOptions): Promise<T> {
    const hooks = options?.onResponse
      ? Array.isArray(options.onResponse) ? options.onResponse : [options.onResponse]
      : []
    return requestFetch<T, string, AnyServerRouteMethod>(path, {
      ...options,
      onResponse: [
        async ({ response }) => {
          if (import.meta.server && event) {
            const { appendResponseHeader, getResponseHeader } = await import('h3')
            const existing = getResponseHeader(event, 'set-cookie')
            const seen = new Set<string>(
              Array.isArray(existing) ? existing.map(String) : existing ? [String(existing)] : [],
            )
            for (const cookie of response.headers.getSetCookie()) {
              if (!seen.has(cookie)) {
                seen.add(cookie)
                appendResponseHeader(event, 'set-cookie', cookie)
              }
            }
          }
        },
        ...hooks,
      ],
    })
  }
}
