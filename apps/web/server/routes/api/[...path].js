// 同源反代：浏览器只跟 Nuxt 说话，Go 的 Set-Cookie 由 proxyRequest 原样透传。
// 显式写路由而不是用 routeRules.proxy——后者在 SSR 内部 fetch 时的行为不够可预测。
// 用 .js 而不是 .ts：这是服务端唯一的 TypeScript 文件，改成 JS 后构建不再需要 esbuild 转译。
export default defineEventHandler((event) => {
  const { apiOrigin } = useRuntimeConfig()
  return proxyRequest(event, `${apiOrigin}${event.path}`)
})
