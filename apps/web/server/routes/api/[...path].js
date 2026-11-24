import { proxyApiRequest } from '../../utils/apiProxy.js'

export default defineEventHandler((event) => {
  const { apiOrigin, trustedProxies } = useRuntimeConfig()
  return proxyApiRequest(event, { apiOrigin, trustedProxies })
})
