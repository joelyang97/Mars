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

  // 直接暴露 Nuxt（前面没有 Caddy 等代理）时，H3 不会自动生成 XFF。
  // Go 的 RealIP 需要它来区分客户端，否则所有请求都会共享 127.0.0.1 的限流桶。
  // 已有 XFF 时保持原值，避免覆盖外层代理写入的真实客户端地址。
  if (!event.node?.req?.headers?.['x-forwarded-for']) {
    const remoteAddress = event.node?.req?.socket?.remoteAddress
    if (remoteAddress) event.node.req.headers['x-forwarded-for'] = remoteAddress
  }

  // 全量抓取是同步请求，默认上限下最坏约 200 秒；Go 侧会为该端点放宽写超时。
  return proxyRequest(event, `${apiOrigin}${event.path}`, {
    fetchOptions: { timeout: 300_000 },
  })
})
