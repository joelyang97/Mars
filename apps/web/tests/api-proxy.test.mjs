import assert from 'node:assert/strict'
import { once } from 'node:events'
import { createServer, request } from 'node:http'
import { test } from 'node:test'
import { createApp, eventHandler, toNodeListener } from 'h3'
import { proxyApiRequest } from '../server/utils/apiProxy.js'

async function listen(context, handler) {
  const server = createServer(handler)
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  context.after(() => {
    server.closeAllConnections()
    return new Promise(resolve => server.close(resolve))
  })
  return `http://127.0.0.1:${server.address().port}`
}

async function fixture(context, options = {}) {
  const upstream = await listen(context, async (incoming, response) => {
    if (incoming.url === '/hang') return
    const chunks = []
    for await (const chunk of incoming) chunks.push(chunk)
    response.setHeader('content-type', 'application/json')
    response.end(JSON.stringify({ headers: incoming.headers, body: Buffer.concat(chunks).toString() }))
  })
  const app = createApp().use(eventHandler(event => proxyApiRequest(event, { apiOrigin: upstream, ...options })))
  return listen(context, toNodeListener(app))
}

test('direct ingress replaces untrusted forwarding headers', async context => {
  const origin = await fixture(context)
  const result = await fetch(origin + '/echo', {
    method: 'POST',
    headers: { 'x-forwarded-for': '192.0.2.20', 'x-forwarded-host': 'forged.example', 'x-forwarded-proto': 'https' },
    body: '{"value":1}',
  }).then(response => response.json())
  assert.equal(result.headers['x-forwarded-for'], '127.0.0.1')
  assert.equal(result.headers['x-forwarded-host'], new URL(origin).host)
  assert.equal(result.headers['x-forwarded-proto'], 'http')
  assert.equal(result.body, '{"value":1}')
})

test('trusted proxy chain selects the nearest untrusted client', async context => {
  const origin = await fixture(context, { trustedProxies: '127.0.0.1' })
  const result = await fetch(origin + '/echo', {
    headers: {
      'x-forwarded-for': '192.0.2.99, 198.51.100.12, 127.0.0.1',
      'x-forwarded-host': 'site.example',
      'x-forwarded-proto': 'https',
    },
  }).then(response => response.json())
  assert.equal(result.headers['x-forwarded-for'], '198.51.100.12')
  assert.equal(result.headers['x-forwarded-host'], 'site.example')
  assert.equal(result.headers['x-forwarded-proto'], 'https')
})

test('rejects a declared oversized body with the API error envelope', async context => {
  const origin = await fixture(context)
  const response = await fetch(origin + '/echo', {
    method: 'POST',
    headers: { 'x-request-id': 'bad id with spaces' },
    body: 'a'.repeat(65537),
  })
  assert.equal(response.status, 413)
  const body = await response.json()
  assert.equal(body.error.code, 'validation_failed')
  assert.equal(body.requestId, response.headers.get('x-request-id'))
  assert.notEqual(body.requestId, 'bad id with spaces')
  assert.match(body.requestId, /^[A-Za-z0-9._-]{1,64}$/)
})

test('counts chunked bytes and accepts exactly 64 KiB', async context => {
  const origin = await fixture(context)
  const exact = await fetch(origin + '/echo', { method: 'POST', body: 'a'.repeat(65536) })
  assert.equal(exact.status, 200)
  const result = await new Promise((resolve, reject) => {
    const outgoing = request(origin + '/echo', { method: 'POST' }, response => {
      response.resume()
      response.on('end', () => resolve(response.statusCode))
    })
    outgoing.on('error', reject)
    outgoing.write('a'.repeat(32768))
    outgoing.end('b'.repeat(32769))
  })
  assert.equal(result, 413)
})

test('aborts an upstream that exceeds the deadline', async context => {
  const origin = await fixture(context, { timeout: 25 })
  const response = await fetch(origin + '/hang', { signal: AbortSignal.timeout(2000) })
  assert.equal(response.status, 502)
})

test('disconnect after a POST body cancels the pending upstream response', { timeout: 3000 }, async context => {
  let disconnect
  const closed = new Promise(resolve => { disconnect = resolve })
  let bodyReceived
  const received = new Promise(resolve => { bodyReceived = resolve })
  const upstream = await listen(context, async (incoming, response) => {
    response.once('close', disconnect)
    const chunks = []
    for await (const chunk of incoming) chunks.push(chunk)
    bodyReceived(Buffer.concat(chunks).toString())
  })
  const app = createApp().use(eventHandler(event => proxyApiRequest(event, { apiOrigin: upstream })))
  const origin = await listen(context, toNodeListener(app))
  const outgoing = request(origin + '/echo', { method: 'POST' })
  outgoing.on('error', () => {})
  context.after(() => outgoing.destroy())
  outgoing.end('{"value":1}')
  assert.equal(await received, '{"value":1}')
  outgoing.destroy()
  await closed
})
