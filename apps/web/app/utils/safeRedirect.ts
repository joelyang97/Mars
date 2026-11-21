// 回跳目标只接受站内相对路径，挡掉 ?redirect=//evil.example 这类开放重定向。
// 放在 utils/ 而不是 middleware/：Nuxt 只自动导入 composables/、utils/、components/，
// 页面与 middleware 都能直接调用它，不需要跨模块 import。
export function safeRedirectTarget(raw: unknown): string {
  const path = typeof raw === 'string' ? raw : '/'
  const relative = path.startsWith('/') && !path.startsWith('//') && !path.includes('\\')
  return relative && path.length <= 512 ? path : '/'
}
