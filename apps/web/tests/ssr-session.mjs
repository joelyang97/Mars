import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { createServer } from 'node:http'
import { test } from 'node:test'
import { setTimeout } from 'node:timers/promises'

test('login and SSR preserve sessions, dashboard previews and home links', async context => {
  const renewedCookie = `mars_sid=fixture; HttpOnly; SameSite=Lax; Path=/; Expires=${new Date(Date.now() + 86400_000).toUTCString()}`
  const user = { id: 'fixture', email: 'ssr@example.com', displayName: 'SSR', role: 'owner' }
  const assetRequests = []
  const upstream = createServer((incoming, response) => {
    response.setHeader('content-type', 'application/json')
    if (incoming.url === '/api/auth/login') {
      response.setHeader('set-cookie', renewedCookie)
      response.end(JSON.stringify({ user }))
      return
    }
    if (!incoming.headers.cookie?.includes('mars_sid=fixture')) {
      response.statusCode = 401
      response.end(JSON.stringify({ error: { code: 'unauthorized', message: '未登录' }, requestId: '' }))
      return
    }
    response.setHeader('set-cookie', renewedCookie)
    if (incoming.url === '/api/auth/me') {
      response.end(JSON.stringify({ user }))
    } else if (incoming.url === '/api/rss/feeds') {
      response.end(JSON.stringify({ feeds: [] }))
    } else if (incoming.url.startsWith('/api/rss/items')) {
      response.end(JSON.stringify({ items: [], total: 0 }))
    } else if (incoming.url === '/api/world-clock/zones') {
      const zones = ['Asia/Shanghai', 'Asia/Tokyo', 'Europe/London', 'America/New_York', 'Europe/Paris']
        .map((timezone, index) => ({ id: String(index), timezone }))
      response.end(JSON.stringify({ zones }))
    } else if (incoming.url === '/api/todo/tags') {
      response.end(JSON.stringify({ tags: [] }))
    } else if (incoming.url.startsWith('/api/todo/board')) {
      response.end(JSON.stringify({ today: '2026-12-31', overdue: [], todayItems: [], upcoming: [], undated: [] }))
    } else if (incoming.url.startsWith('/api/todo/occurrences')) {
      response.end(JSON.stringify({ entries: [] }))
    } else if (incoming.url === '/api/todo/recurring') {
      response.end(JSON.stringify({ rules: [] }))
    } else if (incoming.url.startsWith('/api/todo/history')) {
      response.end(JSON.stringify({ items: [], total: 0 }))
    } else if (incoming.url.startsWith('/api/ledger/budget/plans')) {
      response.end(JSON.stringify({
        book: { initialized: true, currency: 'CNY', timeZone: 'Asia/Shanghai', today: '2026-12-25', currentMonth: '2026-12' },
        month: '2027-01', canEdit: true, maxPlanMonth: '2031-12', plannedTotalMinor: 150000,
        reference: { recentMonths: 3, avgIncomeMinor: 1500000, avgNetExpenseMinor: 420000 },
        categories: [{ categoryId: 'cat-1', name: '餐饮', archived: false, plannedMinor: 150000, lastMonthPlannedMinor: 150000, lastMonthActualMinor: 120000 }],
      }))
    } else if (incoming.url.startsWith('/api/ledger/budget/review')) {
      response.end(JSON.stringify({
        book: { initialized: true, currency: 'CNY', timeZone: 'Asia/Shanghai', today: '2026-12-25', currentMonth: '2026-12' },
        scope: 'year', baseline: 'plan', month: null, year: 2026, cutoffMonth: '2026-12',
        summary: {
          hasBaseline: true, plannedTotalMinor: 1800000, ytdPlannedMinor: 1800000, remainingPlannedMinor: 0,
          envelopeTotalMinor: 1800000, actualTotalMinor: 1500000, baselineCoveredActualMinor: 1500000,
          unplannedActualMinor: 0, unplannedCategoryCount: 0, varianceMinor: 300000, executionRateBps: 8333,
          overspentCategoryCount: 0, overspentMonthCount: 0,
        },
        monthlyTrend: [], categories: [],
        adjustments: {
          allocate: { count: 12, amountMinor: 1800000 }, move: { count: 0, amountMinor: 0 },
          coverOverspending: { count: 0, amountMinor: 0 }, return: { count: 0, amountMinor: 0 },
          unplannedTotalCount: 0, unplannedTotalAmountMinor: 0, topCategories: [],
        },
        carryover: {
          asOfMonth: '2026-12', totalEndingCarryoverMinor: 300000, budgetFundsMinor: 2000000,
          carryoverShareBps: 1500, topCategories: [], stagnantCategories: [],
        },
      }))
    } else if (incoming.url.startsWith('/api/ledger/budget')) {
      response.end(JSON.stringify({
        book: { initialized: true, currency: 'CNY', timeZone: 'Asia/Shanghai', today: '2026-12-25', currentMonth: '2026-12' },
        month: '2026-12', asOfDate: '2026-12-25', canEdit: true,
        budgetFundsMinor: 2000000, unassignedMinor: 500000, hasPlan: true, plannedTotalMinor: 150000,
        categories: [{ categoryId: 'cat-1', name: '餐饮', archived: false, carryoverMinor: 0, netAssignedMinor: 100000, netUsedMinor: 80000, availableMinor: 20000, plannedMinor: 150000 }],
      }))
    } else if (incoming.url.startsWith('/api/ledger/assets/')) {
      assetRequests.push(incoming.url)
      if (incoming.url === '/api/ledger/assets/overview') {
        response.end(JSON.stringify({
          book: { initialized: true, currency: 'CNY', timeZone: 'Asia/Shanghai', today: '2026-12-25', currentMonth: '2026-12' },
          asOfDate: '2026-12-25', hasAnyAccounts: true, beforeEarliestOpening: false,
          cnyAssetsMinor: 123456, cnyLiabilitiesMinor: 0, cnyNetWorthMinor: 123456,
          totalAssetsMinor: 123456, totalLiabilitiesMinor: 0, totalNetWorthMinor: 123456,
          partialTotal: false, staleCount: 0, unconvertedCount: 0, missingValuationCount: 0,
          cashAssetsMinor: 123456, investmentAssetsMinor: 0, receivableAssetsMinor: 0, physicalAssetsMinor: 0,
          shortTermDebtMinor: 0, loanDebtMinor: 0, monthStartDate: '2026-11-30', monthDeltaMinor: 0,
          items: [], conversions: [], todos: [],
        }))
      } else {
        response.statusCode = 503
        response.end(JSON.stringify({ error: { code: 'internal', message: 'fixture' }, requestId: '' }))
      }
    } else {
      response.statusCode = 503
      response.end(JSON.stringify({ error: { code: 'internal', message: 'fixture' }, requestId: '' }))
    }
  })
  upstream.listen(0, '127.0.0.1')
  await once(upstream, 'listening')
  context.after(() => {
    upstream.closeAllConnections()
    return new Promise(resolve => upstream.close(resolve))
  })
  const portProbe = createServer()
  portProbe.listen(0, '127.0.0.1')
  await once(portProbe, 'listening')
  const port = portProbe.address().port
  await new Promise(resolve => portProbe.close(resolve))
  let output = ''
  const server = spawn(process.execPath, ['.output/server/index.mjs'], {
    cwd: new URL('..', import.meta.url),
    env: {
      ...process.env,
      NITRO_HOST: '127.0.0.1',
      NITRO_PORT: String(port),
      NUXT_API_ORIGIN: `http://127.0.0.1:${upstream.address().port}`,
      NUXT_TRUSTED_PROXIES: '',
    },
    windowsHide: true,
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  server.stdout.on('data', chunk => { output += chunk })
  server.stderr.on('data', chunk => { output += chunk })
  context.after(async () => {
    if (server.exitCode === null) {
      server.kill()
      await once(server, 'exit')
    }
  })
  const origin = `http://127.0.0.1:${port}`
  let ready = false
  for (let attempt = 0; attempt < 60; attempt++) {
    if (server.exitCode !== null) throw new Error(output)
    try {
      const response = await fetch(origin + '/login')
      if (response.status >= 500) throw new Error('SSR server error')
      if (response.status === 200) {
        ready = true
        break
      }
    } catch {
      if (output.includes('[request error]')) throw new Error(output.slice(-4000))
    }
    await setTimeout(100)
  }
  assert.equal(ready, true, output)
  const loginPage = await fetch(origin + '/login')
  const loginHTML = await loginPage.text()
  assert.match(loginHTML, /<form\b[^>]*\bmethod="post"/)
  assert.match(loginHTML, /<button\b[^>]*\btype="submit"[^>]*\bdisabled(?:\s|>)/)

  const login = await fetch(origin + '/api/auth/login', {
    method: 'POST',
    headers: { 'content-type': 'application/json', origin },
    body: '{}',
  })
  assert.equal(login.status, 200)
  assert.ok(login.headers.getSetCookie().includes(renewedCookie))
  const authenticated = { headers: { cookie: 'mars_sid=fixture' }, redirect: 'manual' }
  const home = await fetch(origin + '/', authenticated)
  assert.equal(home.status, 200, output)
  assert.ok(home.headers.getSetCookie().includes(renewedCookie), 'SSR 必须把续期 Cookie 送回浏览器')
  const homeHTML = await home.text()
  assert.match(homeHTML, /ssr@example\.com/)
  const brandLink = /<a\b(?=[^>]*\bhref="\/")(?=[^>]*\baria-label="MARS 主页")[^>]*>MARS<\/a>/
  assert.match(homeHTML, brandLink)
  assert.doesNotMatch(homeHTML, /href="#world-clock"/, '主页顶栏不应包含世界时钟锚点')
  assert.equal(homeHTML.match(/aria-label="移除 [^"]+ 时区"/g)?.length, 4)
  assert.match(homeHTML, /展开全部（5）/)
  for (const path of ['/todo', '/rss', '/rss/feeds']) {
    const page = await fetch(origin + path, authenticated)
    assert.equal(page.status, 200, path)
    const html = await page.text()
    assert.match(html, brandLink, path + ' 的品牌链接应返回主页')
    assert.ok(!html.includes('主页 ↗'), path + ' 顶栏不应包含右上角主页按钮')
  }

  const assets = await fetch(origin + '/ledger/assets', authenticated)
  assert.equal(assets.status, 200, output)
  assert.ok(assets.headers.getSetCookie().includes(renewedCookie))
  const assetsHTML = await assets.text()
  assert.match(assetsHTML, brandLink, '/ledger/assets 的品牌链接应返回主页')
  assert.ok(!assetsHTML.includes('主页 ↗'), '/ledger/assets 顶栏不应包含右上角主页按钮')
  assert.ok(assetsHTML.includes('>¥1,234.56</'), 'SSR 应显示资产概览')
  assert.ok(assetsHTML.includes('正在加载净资产趋势'), 'SSR 应先渲染趋势占位')
  assert.deepEqual(assetRequests, ['/api/ledger/assets/overview'])

  for (const [path, marker] of [
    ['/ledger/budget', '按计划一键拨款'],
    ['/ledger/budget/plan', '预算计划'],
    ['/ledger/budget/review', '预算复盘'],
  ]) {
    const page = await fetch(origin + path, authenticated)
    assert.equal(page.status, 200, path)
    const html = await page.text()
    assert.match(html, brandLink, path + ' 的品牌链接应返回主页')
    assert.ok(!html.includes('主页 ↗'), path + ' 顶栏不应包含右上角主页按钮')
    assert.ok(html.includes(marker), `${path} SSR 应渲染 ${marker}`)
  }
})
