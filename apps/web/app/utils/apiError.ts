// code 取自 services/api/internal/errs/errs.go 的 8 个常量，是稳定契约；
// message 只用于展示、不参与控制流，缺失时退回本地文案。
const DEFAULT_ERROR_MESSAGES: Record<string, string> = {
  validation_failed: '参数不合法',
  invalid_credentials: '邮箱或密码错误',
  unauthorized: '登录已过期，请重新登录',
  forbidden: '没有权限执行该操作',
  not_found: '资源不存在，可能已被删除',
  conflict: '操作冲突，请刷新后重试',
  too_many_requests: '操作太频繁，请稍后再试',
  internal: '服务异常，请稍后重试',
}

export interface ParsedApiError {
  code: string
  message: string
}

export function parseApiError(error: unknown): ParsedApiError {
  const data = (error as { data?: { error?: { code?: unknown; message?: unknown } } } | null)?.data
  return {
    code: typeof data?.error?.code === 'string' ? data.error.code : '',
    message: typeof data?.error?.message === 'string' ? data.error.message : '',
  }
}

export interface ApiErrorFormatOptions {
  passthroughCodes?: readonly string[]
  overrides?: Readonly<Record<string, string>>
}

export function formatApiErrorMessage(
  error: unknown,
  fallback: string,
  options: ApiErrorFormatOptions = {},
): string {
  const { code, message } = parseApiError(error)
  if (!code) return fallback
  if (options.passthroughCodes?.includes(code) && message) return message
  return options.overrides?.[code] ?? DEFAULT_ERROR_MESSAGES[code] ?? fallback
}

// 外链只放行 http/https：第三方内容中的链接不能直接放进 href。
export function isSafeExternalLink(link: string): boolean {
  return /^https?:\/\//i.test(link)
}
