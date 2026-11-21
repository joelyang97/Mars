// 同源反代：浏览器只跟 Nuxt 说话，Go 的 Set-Cookie 由 proxyRequest 原样透传。
// 显式写路由而不是用 routeRules.proxy——后者在 SSR 内部 fetch 时的行为不够可预测。
export default defineEventHandler((event) => {
  const { apiOrigin } = useRuntimeConfig()

  // 反代会改写 Host（Go 看到的是 127.0.0.1:8080），
  // 而 Go 的 SameOriginOnly 需要知道浏览器地址栏里的源才能放行写请求，
  // 所以把浏览器发来的原始 Host 显式放进 X-Forwarded-Host 一起转发。
  const host = event.headers?.get?.('host') || event.node?.req?.headers?.host
  if (host && event.node?.req?.headers) {
    event.node.req.headers['x-forwarded-host'] = host
  }

  // 全量抓取是同步请求，上游最坏耗时是「源数量 × RSS_FETCH_TIMEOUT」，
  // 不设上限会一直占着这条连接，所以给一个显式预算。
  return proxyRequest(event, `${apiOrigin}${event.path}`, {
    fetchOptions: { timeout: 120_000 },
  })
})
