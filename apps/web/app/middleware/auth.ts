export default defineNuxtRouteMiddleware(async (to) => {
  const { user, fetchMe } = useAuth()

  // 拿不到身份时不再静默放行：服务不可用要能与「未登录」区分开，
  // 否则后端挂掉会被伪装成登录页，用户输完密码还是进不去。
  async function ensureUser(): Promise<boolean> {
    if (user.value) return true
    // fetchMe 只把 401 归一成 null；5xx 与网络错误继续向上抛给 Nuxt，
    // 由错误页明确告诉用户是服务问题，而不是“未登录”。
    await fetchMe()
    return user.value !== null
  }

  // SSR 阶段也走这里，所以已登录的人不会先看到登录表单再被跳走。
  if (to.path === '/login') {
    if (await ensureUser()) {
      return navigateTo(safeRedirectTarget(to.query.redirect), { replace: true })
    }
    return
  }

  if (await ensureUser()) return

  // 只有 401（确认未登录）会落到这里；5xx 与网络错误已在 fetchMe 向上抛出。
  return navigateTo({ path: '/login', query: { redirect: to.fullPath } })
})
