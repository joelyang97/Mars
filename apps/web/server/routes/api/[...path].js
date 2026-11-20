// 同源反代：浏览器只跟 Nuxt 说话，Go 的 Set-Cookie 由 proxyRequest 原样透传。
// 显式写路由而不是用 routeRules.proxy——后者在 SSR 内部 fetch 时的行为不够可预测。
// 用 .js 而不是 .ts：这是服务端唯一的 TypeScript 文件，改成 JS 后构建不再需要 esbuild 转译。
export default defineEventHandler((event) => {
  const { apiOrigin } = useRuntimeConfig()

  // 反代会改写 Host（Go 看到的是 127.0.0.1:8080），
  // 但 Go 的跨站校验需要知道浏览器地址栏里的源，所以把原始 Host 带过去。
  const host = event.headers?.get?.('host') || event.node?.req?.headers?.host
  if (host && event.node?.req?.headers) {
    event.node.req.headers['x-forwarded-host'] = host
  }

  return proxyRequest(event, `${apiOrigin}${event.path}`)
})
