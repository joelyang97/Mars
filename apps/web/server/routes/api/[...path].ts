// 同源反代：浏览器只跟 Nuxt 说话，Go 的 Set-Cookie 由 proxyRequest 原样透传。
// 显式写路由而不是用 routeRules.proxy——后者在 SSR 内部 fetch 时的行为不够可预测。
export default defineEventHandler((event) => {
  const { apiOrigin } = useRuntimeConfig()
  const target = `${apiOrigin}${event.path}`
  return proxyRequest(event, target)
})
