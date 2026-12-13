import { randomBytes } from 'node:crypto'
import { isIP } from 'node:net'
import { getProxyRequestHeaders, getRequestProtocol, sendProxy, setResponseHeader, setResponseStatus } from 'h3'

const MAX_BODY_BYTES = 64 << 10
const REQUEST_ID_PATTERN = /^[A-Za-z0-9._-]{1,64}$/

function safeRequestId(raw) {
  const value = typeof raw === 'string' ? raw : ''
  return REQUEST_ID_PATTERN.test(value) ? value : randomBytes(8).toString('hex')
}

function normalizeIP(address = '') {
  return address.startsWith('::ffff:') ? address.slice(7) : address
}

export function forwardingHeaders(event, trustedProxies) {
  const peer = normalizeIP(event.node.req.socket?.remoteAddress || '')
  const trusted = String(trustedProxies || '').split(',').map(value => normalizeIP(value.trim()))
  const headers = event.node.req.headers
  const fromProxy = trusted.includes(peer) && isIP(peer) !== 0
  const forwarded = String(headers['x-forwarded-for'] || '').split(',').map(value => normalizeIP(value.trim()))
  let client = peer
  if (fromProxy) {
    for (let index = forwarded.length - 1; index >= 0; index--) {
      if (!isIP(forwarded[index])) break
      client = forwarded[index]
      if (!trusted.includes(client)) break
    }
  }
  const scheme = getRequestProtocol(event, { xForwardedProto: fromProxy })
  const host = fromProxy
    ? String(headers['x-forwarded-host'] || headers.host || '').split(',')[0].trim()
    : headers.host || ''
  return {
    'x-forwarded-for': client,
    'x-forwarded-host': host,
    'x-forwarded-proto': scheme,
  }
}

async function limitedBody(event) {
  if (!['POST', 'PUT', 'PATCH', 'DELETE'].includes(event.method)) return undefined
  if (Number(event.node.req.headers['content-length']) > MAX_BODY_BYTES) return null
  return new Promise((resolve, reject) => {
    const chunks = []
    let length = 0
    const request = event.node.req
    function cleanup() {
      request.off('data', onData)
      request.off('end', onEnd)
      request.off('error', onError)
      request.off('aborted', onAborted)
    }
    function onData(chunk) {
      const buffer = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)
      length += buffer.length
      if (length > MAX_BODY_BYTES) {
        request.pause()
        cleanup()
        resolve(null)
        return
      }
      chunks.push(buffer)
    }
    function onEnd() {
      cleanup()
      resolve(Buffer.concat(chunks, length))
    }
    function onError(error) {
      cleanup()
      reject(error)
    }
    function onAborted() {
      onError(new Error('Request aborted'))
    }
    request.on('data', onData)
    request.once('end', onEnd)
    request.once('error', onError)
    request.once('aborted', onAborted)
  })
}

export async function proxyApiRequest(event, { apiOrigin, trustedProxies = '', timeout = 300_000 }) {
  const body = await limitedBody(event)
  if (body === null) {
    const requestId = safeRequestId(event.node.req.headers['x-request-id'])
    setResponseStatus(event, 413)
    setResponseHeader(event, 'connection', 'close')
    setResponseHeader(event, 'x-request-id', requestId)
    setResponseHeader(event, 'x-content-type-options', 'nosniff')
    return { error: { code: 'validation_failed', message: '请求体过大' }, requestId }
  }
  const clientAbort = new AbortController()
  const onClose = () => {
    if (!event.node.res.writableEnded) clientAbort.abort()
  }
  event.node.res.once('close', onClose)
  if (event.node.res.destroyed) onClose()
  try {
    return await sendProxy(event, `${apiOrigin.replace(/\/+$/, '')}${event.path}`, {
      fetchOptions: {
        method: event.method,
        headers: { ...getProxyRequestHeaders(event), ...forwardingHeaders(event, trustedProxies) },
        body,
        signal: AbortSignal.any([AbortSignal.timeout(timeout), clientAbort.signal]),
      },
    })
  } finally {
    event.node.res.off('close', onClose)
  }
}
