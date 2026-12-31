import type { LedgerAccount, LedgerCategory, LedgerCategoryKind, LedgerCurrency, LedgerKind, LedgerPreset } from './ledger'
import { ledgerMinorInput } from './ledger.ts'

export const importSources = {
  alipay: { label: '支付宝', accept: '.csv', guide: '我的 → 账单 → 开具交易流水证明 → 用于个人对账。选择解压后的 CSV。' },
  wechat: { label: '微信支付', accept: '.xlsx,.csv', guide: '钱包 → 账单 → 下载账单 → 用于个人对账。选择解压后的 XLSX 或 CSV。' },
  jd: { label: '京东金融', accept: '.csv', guide: '我的账单 → 账单导出（仅限个人对账）。选择解压后的 CSV。' },
  icbc: { label: '中国工商银行', accept: '.csv', guide: '个人网银 → 我的账户 → 历史明细 → 下载。选择个人借记卡或信用卡 CSV。' },
  bocom: { label: '中国交通银行', accept: '.pdf', guide: '手机银行 → 交易明细 → 导出交易明细 → 电子版。选择可复制文字的 PDF。' },
} as const

export type ImportSource = keyof typeof importSources

export interface StatementLine {
  row: number
  reference: string
  originalReference?: string
  date: string
  time: string
  kind?: LedgerKind
  currency: LedgerCurrency
  amountMinor: number
  note: string
  funding: string
  direction?: 'in' | 'out'
  counterFunding?: string
  balanceMinor?: number
  issue?: string
  reviewable?: boolean
  skipped?: boolean
}

export interface StatementEntry extends StatementLine {
  key: string
  digest: string
  originalKey?: string
  sourceFileId?: string
  sourceFileName?: string
  sourceChannel?: ImportSource
}

export interface StatementClosing {
  date: string
  amountMinor: number
  funding: string
  source?: ImportSource
}

export interface StatementFundingSummary {
  funding: string
  currency: LedgerCurrency
  count: number
  minDate: string
  maxDate: string
}

export interface Statement {
  rows: StatementEntry[]
  closing?: StatementClosing
  dateRange?: { start: string; end: string }
  fundingSummary: StatementFundingSummary[]
}

export interface ParsedStatementFile {
  id: string
  fileName: string
  source: ImportSource
  statement: Statement
}

export interface AccountSourceStream {
  id: string
  fileId: string
  fileName: string
  source: ImportSource
  funding: string
  currency: LedgerCurrency
  count: number
  minDate: string
  maxDate: string
  selected: boolean
  autoExcludedReason?: string
}

export function importChunks(rows: { key: string }[], closing?: unknown): string[][] {
  const encoder = new TextEncoder()
  const chunks: string[][] = []
  let current: string[] = []
  let size = encoder.encode(JSON.stringify({ rows: [], closing })).length + 1_024
  const overhead = size
  for (const row of rows) {
    // Leave room for a per-row mapping, refund reference and confirmation added in review.
    const bytes = encoder.encode(JSON.stringify(row)).length + 280
    if (current.length >= 75 || size + bytes > 64 * 1_024) {
      chunks.push(current)
      current = []
      size = overhead
    }
    current.push(row.key)
    size += bytes
  }
  if (current.length > 0) chunks.push(current)
  return chunks
}

export function parseImportCSV(text: string): string[][] {
  const rows: string[][] = []
  let row: string[] = []
  let field = ''
  let quoted = false
  let finishedQuote = false
  for (let i = 0; i < text.length; i++) {
    const char = text.charAt(i)
    if (quoted) {
      if (char === '"') {
        if (text[i + 1] === '"') { field += '"'; i++ }
        else { quoted = false; finishedQuote = true }
      } else {
        field += char
      }
      continue
    }
    if (char === '"' && field.trim() === '' && !finishedQuote) {
      field = ''
      quoted = true
    } else if (char === ',') {
      row.push(field)
      field = ''
      finishedQuote = false
    } else if (char === '\r' || char === '\n') {
      row.push(field)
      rows.push(row)
      row = []
      field = ''
      finishedQuote = false
      if (char === '\r' && text[i + 1] === '\n') i++
    } else if (!finishedQuote || char.trim() !== '') {
      field += char
    }
  }
  if (quoted) throw new Error('CSV 引号未闭合，账单可能已损坏。')
  if (row.length > 0 || field !== '') rows.push([...row, field])
  return rows
}

function clean(value: string): string {
  return value.normalize('NFKC').trim()
}

function safeText(value: string): string {
  return clean(value).replace(/\b\d{8,}\b/g, '…').replace(/[\u0000-\u001f\u007f]/g, ' ').slice(0, 220)
}

export function importMoney(value: string, currency: LedgerCurrency): number | undefined {
  const text = clean(value).replace(/^[¥￥]/, '').trim()
  const match = /^([+-]?)(\d+|\d{1,3}(?:,\d{3})+)(?:\.(\d{1,2}))?$/.exec(text)
  if (!match?.[2]) return undefined
  const whole = Number(match[2].replaceAll(',', ''))
  const decimal = Number((match[3] || '').padEnd(2, '0'))
  if (currency === 'JPY' && decimal !== 0) return undefined
  const amount = currency === 'JPY' ? whole : whole * 100 + decimal
  return Number.isSafeInteger(amount) ? (match[1] === '-' ? -amount : amount) : undefined
}

function importDate(value: string): string {
  const match = /^(\d{4})(?:[-/.年]?)(\d{2})(?:[-/.月]?)(\d{2})(?:日)?(?:\s|T|$)/.exec(clean(value))
  if (!match?.[1] || !match[2] || !match[3] || match[1] === '0000') return ''
  const day = [match[1], match[2], match[3]].join('-')
  const parsed = new Date(day + 'T00:00:00Z')
  return !Number.isNaN(parsed.getTime()) && parsed.toISOString().slice(0, 10) === day ? day : ''
}

const columns = {
  alipay: [['交易时间'], ['交易分类'], ['收/支'], ['金额', '金额(元)'], ['交易订单号'], ['交易状态']],
  wechat: [['交易时间'], ['交易类型'], ['收/支'], ['金额(元)', '金额'], ['交易单号'], ['当前状态']],
  jd: [['交易时间'], ['交易分类'], ['收/支'], ['金额', '金额(元)'], ['交易订单号'], ['交易状态'], ['商户名称', '商户']],
  icbc: [['交易日期', '记账日期'], ['记账金额(收入)'], ['记账金额(支出)'], ['记账币种']],
  bocom: [['记账日期', '交易日期'], ['收入金额', '收入'], ['支出金额', '支出'], ['余额', '账户余额']],
} as const

export function guessStatementSource(fileName: string): ImportSource | undefined {
  const lower = fileName.toLowerCase()
  if (lower.endsWith('.xlsx')) return 'wechat'
  if (lower.endsWith('.pdf')) return 'bocom'
  if (/alipay|支付宝/.test(lower)) return 'alipay'
  if (/wechat|微信/.test(lower)) return 'wechat'
  if (/jd|京东/.test(lower)) return 'jd'
  if (/icbc|工行|工商/.test(lower)) return 'icbc'
  return undefined
}

function findHeaderRowIndex(table: string[][], source: ImportSource): number {
  const headers = columns[source]
  return table.findIndex(line => {
    const names = line.map(clean)
    return headers.every(options => options.some(name => names.includes(name)))
  })
}

export function detectStatementSourceFromTable(table: string[][]): ImportSource | undefined {
  const sources: ImportSource[] = ['jd', 'alipay', 'wechat', 'icbc', 'bocom']
  for (const source of sources) {
    if (findHeaderRowIndex(table, source) !== -1) return source
  }
  return undefined
}

function postedCurrency(label: string): LedgerCurrency | undefined {
  if (/^(?:CNY|RMB|人民币|156)$/i.test(label)) return 'CNY'
  if (/^(?:USD|美元|840)$/i.test(label)) return 'USD'
  if (/^(?:EUR|欧元|978)$/i.test(label)) return 'EUR'
  if (/^(?:JPY|日元|392)$/i.test(label)) return 'JPY'
  return undefined
}

function bankLine(cell: (...labels: string[]) => string, row: number, date: string, time: string, funding: string, source: 'icbc' | 'bocom'): StatementLine {
  const currencyCell = cell('记账币种', '币种')
  const currency = currencyCell ? postedCurrency(currencyCell) : source === 'bocom' ? 'CNY' : undefined
  const entry: StatementLine = {
    row, date, time, reference: '', currency: currency || 'CNY', amountMinor: 0, funding,
    note: safeText([cell('摘要', '交易摘要', '交易方式'), cell('对方户名', '交易对手', '交易场所')].filter(Boolean).join(' · ')),
  }
  if (!currency) return { ...entry, issue: '无法识别实际记账币种' }
  const income = cell('记账金额(收入)', '收入金额', '收入')
  const expense = cell('记账金额(支出)', '支出金额', '支出')
  const absent = (value: string) => ['', '-', '—', '/', '--'].includes(value)
  const received = absent(income) ? 0 : importMoney(income, currency)
  const paid = absent(expense) ? 0 : importMoney(expense, currency)
  if (received === undefined || paid === undefined || received < 0 || paid < 0 || (received > 0 && paid > 0)) {
    return { ...entry, issue: '无法可靠识别本行的记账金额或方向' }
  }
  entry.balanceMinor = importMoney(cell('余额', '账户余额'), currency)
  if (received === 0 && paid === 0) return { ...entry, skipped: true, issue: '账单没有实际动账金额' }
  entry.amountMinor = received || paid
  entry.direction = received ? 'in' : 'out'
  entry.kind = received ? 'income' : 'expense'
  if (received && /退款|退货|退汇|冲正/.test(entry.note)) entry.kind = 'refund'
  if (/还款|转账存入|转帐存入|提现|ATM取款|现金支取|零钱充值|余额充值|本人账户|互转/.test(entry.note) ||
    (received && /^(?:转账|转帐)(?:\s*·|$)/.test(entry.note))) {
    entry.kind = 'transfer'
  }
  return entry
}

function paymentLine(cell: (...labels: string[]) => string, row: number, date: string, time: string, source: 'alipay' | 'wechat' | 'jd'): StatementLine {
  const status = cell('交易状态', '当前状态')
  const type = cell('交易类型', '交易分类')
  const direction = cell('收/支')
  const product = cell('商品说明', '商品', '交易说明')
  const counterparty = cell('交易对方', '商户名称', '商户')
  const payment = cell('收/付款方式', '支付方式')
  const statedCurrency = cell('币种', '交易币种')
  const currency = statedCurrency ? postedCurrency(statedCurrency) : 'CNY'
  const amountCell = cell('金额', '金额(元)')
  const refund = /退款成功|已退款|已全额退款|已退还|已全额退回/.test(status) && (/退款|退还/.test(type) || /^退款[-—]/.test(product) || status === '退款成功')
  const paymentReference = cell('交易订单号', '交易单号').replace(/^['\u0060]/, '')
  const validReference = /^[0-9A-Za-z_-]{8,90}$/.test(paymentReference)
  const entry: StatementLine = {
    row, date, time, currency: currency || 'CNY', amountMinor: 0, reference: validReference ? (refund ? 'refund:' : 'payment:') + paymentReference : '',
    note: safeText([...new Set([counterparty, product].filter(value => value && value !== '/'))].join(' · ')),
    funding: safeText(payment && payment !== '/' ? payment : /已存入零钱/.test(status) ? '零钱' : '付款方式未注明'),
  }
  if (!currency) return { ...entry, issue: '无法识别账单币种' }
  if (/交易关闭|已关闭|失败|未支付|待支付|等待付款|已取消|已撤销|退款中|处理中|待收款/.test(status)) {
    return { ...entry, skipped: true, issue: '账单未显示已完成的资金变动' }
  }
  if (!status || !/成功|已存入|已收款|已收钱|确认收货|等待确认收货|完成|已到账|已转账|已退款|已退还|已全额退款/.test(status)) {
    return { ...entry, issue: '无法确认交易是否已结算' }
  }
  const amount = importMoney(amountCell.replace(/\(已(?:全额)?退款[^)]*\)$/, ''), currency)
  if (amount === 0) return { ...entry, skipped: true, issue: '账单没有实际动账金额' }
  if (amount === undefined || amount < 0) return { ...entry, issue: '无法识别账单金额' }
  entry.amountMinor = amount
  if (refund) {
    entry.kind = 'refund'
    entry.direction = 'in'
    if (source === 'alipay' && validReference && paymentReference.includes('_')) {
      entry.originalReference = 'payment:' + paymentReference.split('_')[0]
    }
    return entry
  }
  const wallet = source === 'alipay' ? '余额' : source === 'wechat' ? '零钱' : '钱包余额'
  if (/混合支付|组合支付/.test(payment) || payment.includes(' + ')) {
    return { ...entry, issue: '组合支付的各账户分摊金额不明确' }
  }
  if (/提现/.test(type)) {
    if (/服务费\s*[¥￥]?\s*[1-9]|服务费\s*[¥￥]?\s*0\.0*[1-9]|手续费\s*[¥￥]?\s*[1-9]|手续费\s*[¥￥]?\s*0\.0*[1-9]/.test(cell('备注'))) {
      return { ...entry, issue: '提现包含手续费，需分别核对到账金额和手续费后手工记账' }
    }
    return { ...entry, kind: 'transfer', direction: 'in', counterFunding: wallet }
  }
  if (/余额充值|零钱充值|钱包充值|信用卡还款|花呗还款|白条还款|转入零钱通|零钱通转出|账户互转/.test(type + ' ' + product)) {
    return { ...entry, kind: 'transfer', direction: 'out',
      counterFunding: /余额充值|零钱充值|钱包充值/.test(type) ? wallet : undefined }
  }
  if (/不计收支|中性|^\u002f$/.test(direction) && /已全额退款/.test(amountCell)) {
    return { ...entry, kind: 'expense', direction: 'out', issue: '全额退款需与实际到账退款一起核对', reviewable: true }
  }
  if (direction === '收入' || direction === '支出') {
    return { ...entry, kind: direction === '收入' ? 'income' : 'expense', direction: direction === '收入' ? 'in' : 'out' }
  }
  return { ...entry, issue: '账单未明确收支方向，请核对交易类型', reviewable: true }
}

export function parseStatementTable(table: string[][], source: ImportSource, bankFunding = '该银行卡'): StatementLine[] {
  const index = findHeaderRowIndex(table, source)
  if (index === -1) throw new Error('没有识别到该渠道的账单表头，请核对来源和文件格式。')
  const names = table[index]?.map(clean) || []
  const lines: StatementLine[] = []
  for (let i = index + 1; i < table.length; i++) {
    const cells = table[i]
    if (!cells?.some(cell => cell.trim())) continue
    const cell = (...fields: string[]) => {
      for (const field of fields) {
        const position = names.indexOf(field)
        if (position !== -1 && cells[position]?.trim()) return clean(cells[position])
      }
      return ''
    }
    const rawDate = cell('记账日期', '交易日期', '交易时间')
    if (/合计|汇总|总计/.test(rawDate || cells[0] || '')) continue
    const day = importDate(rawDate)
    const time = (rawDate.match(/\d{2}:\d{2}:\d{2}/) || cell('交易时间').match(/\d{2}:\d{2}:\d{2}/))?.[0] || ''
    if (!day && !rawDate.match(/^\d/) && !cell('记账金额(收入)', '记账金额(支出)', '金额', '金额(元)', '收入金额', '支出金额')) continue
    const line = source === 'icbc' || source === 'bocom'
      ? bankLine(cell, i + 1, day, time, bankFunding, source)
      : paymentLine(cell, i + 1, day, time, source)
    if (!day) { line.issue = '无法识别交易日期'; line.skipped = false; line.reviewable = false }
    lines.push(line)
  }
  return lines
}

async function digest(data: BufferSource | string): Promise<string> {
  const buffer = typeof data === 'string' ? new TextEncoder().encode(data) : data
  return Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', buffer)), byte => byte.toString(16).padStart(2, '0')).join('')
}

export async function identifyStatement(rows: StatementLine[], source: ImportSource, fileHash: string, accountScope = ''): Promise<StatementEntry[]> {
  const references = new Map<string, number>()
  for (const row of rows) {
    if (row.reference && !row.skipped) references.set(row.reference, (references.get(row.reference) || 0) + 1)
  }
  const keyFor = (reference: string) => digest(JSON.stringify([source, accountScope, reference]))
  return Promise.all(rows.map(async row => {
    const repeated = Boolean(row.reference && (references.get(row.reference) || 0) > 1)
    const key = row.reference && !repeated ? await keyFor(row.reference) : await digest(JSON.stringify([source, fileHash, row.row]))
    return {
      ...row, key,
      digest: await digest(JSON.stringify([row.date, row.time, row.kind, row.direction, row.currency, row.amountMinor, row.funding])),
      originalKey: row.originalReference && (references.get(row.originalReference) || 0) <= 1 ? await keyFor(row.originalReference) : undefined,
      issue: row.issue || (repeated ? '本文件内交易编号重复，请核对是否为独立流水' : undefined),
      reviewable: row.issue ? row.reviewable : repeated,
      sourceChannel: source,
    }
  }))
}

export function summarizeStatement(rows: StatementEntry[]): {
  dateRange?: { start: string; end: string }
  fundingSummary: StatementFundingSummary[]
} {
  let minDate = ''
  let maxDate = ''
  const byFunding = new Map<string, StatementFundingSummary>()
  for (const row of rows) {
    if (row.skipped || !row.date || !row.amountMinor) continue
    if (!minDate || row.date < minDate) minDate = row.date
    if (!maxDate || row.date > maxDate) maxDate = row.date
    const key = `${row.currency}:${row.funding}`
    const prev = byFunding.get(key)
    if (!prev) {
      byFunding.set(key, { funding: row.funding, currency: row.currency, count: 1, minDate: row.date, maxDate: row.date })
    } else {
      prev.count++
      if (row.date < prev.minDate) prev.minDate = row.date
      if (row.date > prev.maxDate) prev.maxDate = row.date
    }
  }
  return {
    dateRange: minDate ? { start: minDate, end: maxDate } : undefined,
    fundingSummary: Array.from(byFunding.values()),
  }
}

function validateStatementFile(file: File): void {
  if (file.size === 0 || file.size > 15 * 1024 * 1024) throw new Error('请选择 15 MiB 以内且非空的账单文件。')
}

function decodeStatementCSV(buffer: ArrayBuffer): string[][] {
  let text: string
  try { text = new TextDecoder('utf-8', { fatal: true }).decode(buffer) }
  catch { text = new TextDecoder('gb18030', { fatal: true }).decode(buffer) }
  return parseImportCSV(text)
}

export async function readLedgerStatement(file: File, source: ImportSource, password: string): Promise<Statement> {
  validateStatementFile(file)
  return parseLedgerStatement(file.name, source, password, await file.arrayBuffer())
}

async function parseLedgerStatement(name: string, source: ImportSource, password: string, buffer: ArrayBuffer, csv?: string[][]): Promise<Statement> {
  const extension = '.' + name.split('.').at(-1)?.toLowerCase()
  if (!importSources[source].accept.split(',').includes(extension)) throw new Error('文件格式与所选渠道不匹配。')
  const fileHash = await digest(buffer)
  let table: string[][]
  let scope = '该银行卡'
  if (extension === '.xlsx') {
    const { readImportWorkbook } = await import('./ledger-import-documents')
    table = readImportWorkbook(new Uint8Array(buffer))
  } else if (extension === '.pdf') {
    const { readBocomPDF } = await import('./ledger-import-documents')
    const parsed = await readBocomPDF(buffer, password)
    table = parsed.table
    scope = parsed.funding
  } else {
    table = csv ?? decodeStatementCSV(buffer)
    if (source === 'icbc') {
      const headerIdx = findHeaderRowIndex(table, 'icbc')
      const headerNames = headerIdx !== -1 ? (table[headerIdx] || []).map(clean) : []
      const preambleText = table.slice(0, headerIdx === -1 ? 8 : Math.min(8, headerIdx)).flat().join(' ')
      const last4 = preambleText.match(/(?:\*{3,}|尾号[\s:：]*)\s*(\d{4})\b/)?.[1]
        ?? preambleText.match(/\b\d{12,15}(\d{4})\b/)?.[1]
      const explicitCredit = /信用卡|贷记卡|牡丹卡/.test(preambleText)
      const isDebit = !explicitCredit && (/借记卡|储蓄卡|子账户类别[\s:：]*(?:活期|定期)/.test(preambleText) || headerNames.includes('钞/汇'))
      const isCredit = explicitCredit || (!isDebit && headerNames.includes('交易日期') && headerNames.includes('记账日期'))
      if (isCredit) scope = last4 ? '信用卡尾号 ' + last4 : '该信用卡'
      else if (isDebit) scope = last4 ? '借记卡尾号 ' + last4 : '该借记卡'
      else if (last4) scope = '银行卡尾号 ' + last4
    }
  }
  const lines = parseStatementTable(table, source, scope)
  if (lines.length === 0) throw new Error('该账单没有交易明细。')
  if (lines.length > 10_000) throw new Error('每个文件最多导入 10,000 行，请按时间段重新导出。')
  const preamble = table.slice(0, 6).flat().join(' ')
  const accountScope = (source === 'alipay' || source === 'jd')
    ? clean(preamble.match(/(?:支付宝账户|京东账号名)\s*[：:]\s*([^\s，,]+)/)?.[1] || '').toLowerCase()
    : ''
  const rows = await identifyStatement(lines, source, fileHash, accountScope)
  const postings = rows.filter(row => !row.skipped)
  const newest = postings.reduce<StatementEntry | undefined>((last, row) =>
    !last || row.date + row.time > last.date + last.time ? row : last, undefined)
  const sameInstant = newest && postings.filter(row => row.date === newest.date && row.time === newest.time).length
  const currencyCount = new Set(postings.map(row => row.currency)).size
  // 工行个人网银明细按入账倒序排，同日无时间列时第一条为当日末笔。
  const closing = (source === 'icbc' || source === 'bocom') && newest?.date &&
    newest.balanceMinor !== undefined && (source === 'icbc' || sameInstant === 1) && currencyCount === 1
    ? { date: newest.date, amountMinor: newest.balanceMinor, funding: newest.funding, source }
    : undefined
  const summary = summarizeStatement(rows)
  return { rows, closing, ...summary }
}

export async function readLedgerStatementAuto(file: File, preferredSource?: ImportSource, password = ''): Promise<{ source: ImportSource; statement: Statement }> {
  validateStatementFile(file)
  const extension = '.' + file.name.split('.').at(-1)?.toLowerCase()
  let source = preferredSource ?? guessStatementSource(file.name)
  let buffer: ArrayBuffer | undefined
  let csv: string[][] | undefined
  if (!source && extension === '.csv') {
    buffer = await file.arrayBuffer()
    csv = decodeStatementCSV(buffer)
    source = detectStatementSourceFromTable(csv)
  }
  if (!source) {
    throw new Error('未能自动识别该文件的账单渠道，请手动选择渠道后再解析。')
  }
  const statement = await parseLedgerStatement(file.name, source, password, buffer ?? await file.arrayBuffer(), csv)
  return { source, statement }
}

export function defaultStatementCategory(
  categories: readonly LedgerCategory[],
  kind: LedgerCategoryKind,
  name: string,
): string {
  const list = categories.filter(category => category.kind === kind && !category.archived)
  return list.find(category => category.name === name)?.id || list[0]?.id || ''
}

export function formatClosingBalanceInput(
  closing: StatementClosing | undefined,
  account: Pick<LedgerAccount, 'kind' | 'currency'> | undefined,
): string {
  if (!closing || !account) return ''
  if (account.kind === 'credit') {
    return closing.amountMinor <= 0 ? ledgerMinorInput(-closing.amountMinor, account.currency) : ''
  }
  return ledgerMinorInput(closing.amountMinor, account.currency)
}

const commonOtherBankKeywords = '招商|招行|建设|建行|农业|农行|中国银行|中行|浦发|民生|兴业|中信|光大|广发|平安|邮储|华夏'
const officialBankKeywords: Record<'icbc' | 'bocom', string> = {
  icbc: '工商|工行',
  bocom: '交通|交行',
}
const ownBankPatterns: Record<'icbc' | 'bocom', RegExp> = {
  icbc: new RegExp(officialBankKeywords.icbc, 'i'),
  bocom: new RegExp(officialBankKeywords.bocom, 'i'),
}
const otherBankPatterns: Record<'icbc' | 'bocom', RegExp> = {
  icbc: new RegExp(`${officialBankKeywords.bocom}|${commonOtherBankKeywords}`, 'i'),
  bocom: new RegExp(`${officialBankKeywords.icbc}|${commonOtherBankKeywords}`, 'i'),
}

export function guessAccountForFunding(accounts: LedgerAccount[], name: string, currency: LedgerCurrency, source: ImportSource): string {
  const active = accounts.filter(a => !a.archived && a.currency === currency)
  const preset = /花呗/.test(name) ? 'huabei' : /白条/.test(name) ? 'jd_baitiao' :
    /零钱$/.test(name) ? 'wechat_balance' : name === '余额' && source === 'alipay' ? 'alipay_balance' : ''
  const tail = /(?:\((\d{4})\)|尾号\s*(\d{4}))/.exec(name)
  const digits = tail?.[1] || tail?.[2]
  const preferredPreset: LedgerPreset | '' = /信用卡|贷记卡/.test(name)
    ? 'credit_card'
    : /借记卡|储蓄卡/.test(name)
      ? 'bank_card'
      : ''
  const bankRe = source === 'icbc' || source === 'bocom' ? ownBankPatterns[source] : undefined
  const accountText = (account: LedgerAccount) => `${account.name} ${account.institution || ''}`

  const matches = active.filter(account =>
    (preset && account.preset === preset) || (digits && account.name.includes(digits)),
  )
  if (matches.length === 1) return matches[0]?.id || ''
  if (matches.length > 1) {
    let narrowed = preferredPreset ? matches.filter(a => a.preset === preferredPreset) : matches
    if (narrowed.length > 1 && bankRe) {
      const byBank = narrowed.filter(a => bankRe.test(accountText(a)))
      if (byBank.length > 0) narrowed = byBank
    }
    if (narrowed.length === 1) return narrowed[0]?.id || ''
    return ''
  }

  if (bankRe && (source === 'icbc' || source === 'bocom')) {
    const cardAccounts = active.filter(account =>
      preferredPreset ? account.preset === preferredPreset : (account.preset === 'bank_card' || account.preset === 'credit_card'),
    )
    const bankMatches = cardAccounts.filter(account => bankRe.test(accountText(account)))
    if (bankMatches.length === 1) return bankMatches[0]?.id || ''
    if (bankMatches.length > 1) return ''

    const unaffiliated = cardAccounts.filter(account => !otherBankPatterns[source].test(accountText(account)))
    if (unaffiliated.length === 1) return unaffiliated[0]?.id || ''
  }
  return ''
}

export function isOfficialBankSource(source: ImportSource): boolean {
  return source === 'icbc' || source === 'bocom'
}

export function statementCoverage(sources: ImportSource[], preset: LedgerPreset): 'full' | 'partial' {
  if (sources.length === 0) return 'partial'
  switch (preset) {
    case 'bank_card':
    case 'credit_card':
      return sources.some(isOfficialBankSource) ? 'full' : 'partial'
    case 'alipay_balance':
    case 'huabei':
      return sources.includes('alipay') ? 'full' : 'partial'
    case 'wechat_balance':
      return sources.includes('wechat') ? 'full' : 'partial'
    case 'jd_baitiao':
      return sources.includes('jd') ? 'full' : 'partial'
    default:
      return 'partial'
  }
}

export function autoAssignAccountSources(
  selectedAccounts: LedgerAccount[],
  parsedFiles: ParsedStatementFile[],
): Map<string, AccountSourceStream[]> {
  const assignments = new Map<string, AccountSourceStream[]>()
  for (const account of selectedAccounts) assignments.set(account.id, [])

  for (const file of parsedFiles) {
    for (const item of file.statement.fundingSummary) {
      const matchedId = guessAccountForFunding(selectedAccounts, item.funding, item.currency, file.source)
      if (!matchedId) continue
      const list = assignments.get(matchedId)
      if (!list) continue
      list.push({
        id: `${file.id}::${item.currency}:${item.funding}`,
        fileId: file.id,
        fileName: file.fileName,
        source: file.source,
        funding: item.funding,
        currency: item.currency,
        count: item.count,
        minDate: item.minDate,
        maxDate: item.maxDate,
        selected: true,
      })
    }
  }

  // 若银行卡/信用卡账户同时匹配了官方银行明细与聚合渠道扣款，自动排除聚合渠道项以防重复对账。
  for (const account of selectedAccounts) {
    if (account.preset !== 'bank_card' && account.preset !== 'credit_card') continue
    const streams = assignments.get(account.id) || []
    const hasOfficialBank = streams.some(stream => isOfficialBankSource(stream.source))
    if (!hasOfficialBank) continue
    for (const stream of streams) {
      if (!isOfficialBankSource(stream.source)) {
        stream.selected = false
        stream.autoExcludedReason = '已选用官方银行明细作为全量依据，自动排除聚合渠道重复项'
      }
    }
  }

  return assignments
}

export function mergeAccountStatements(
  files: ParsedStatementFile[],
  selectedStreams: AccountSourceStream[],
): {
  rows: StatementEntry[]
  duplicateRemovedCount: number
  dateRange?: { start: string; end: string }
  closing?: StatementClosing
  sources: ImportSource[]
} {
  const fileById = new Map(files.map(file => [file.id, file]))
  const seenKeys = new Set<string>()
  const seenBankFingerprints = new Set<string>()
  const rows: StatementEntry[] = []
  let duplicateRemovedCount = 0
  const closingCandidates: StatementClosing[] = []
  const sourceSet = new Set<ImportSource>()

  for (const stream of selectedStreams) {
    if (!stream.selected) continue
    const file = fileById.get(stream.fileId)
    if (!file) continue
    sourceSet.add(file.source)
    for (const entry of file.statement.rows) {
      if (entry.currency !== stream.currency || entry.funding !== stream.funding) continue
      if (entry.reference && seenKeys.has(entry.key)) {
        duplicateRemovedCount++
        continue
      }
      if (!entry.reference && !entry.skipped) {
        const fingerprint = JSON.stringify([
          file.source, entry.date, entry.time, entry.direction || '', entry.currency,
          entry.amountMinor, entry.balanceMinor ?? null, entry.note,
        ])
        if (seenBankFingerprints.has(fingerprint)) {
          duplicateRemovedCount++
          continue
        }
        seenBankFingerprints.add(fingerprint)
      }
      if (entry.reference) seenKeys.add(entry.key)
      rows.push({
        ...entry,
        sourceFileId: file.id,
        sourceFileName: file.fileName,
        sourceChannel: file.source,
      })
    }
    const closing = file.statement.closing
    if (closing && closing.funding === stream.funding) {
      closingCandidates.push({ ...closing, source: file.source })
    }
  }

  const summary = summarizeStatement(rows)
  const closing = closingCandidates.reduce<StatementClosing | undefined>((latest, item) =>
    !latest || item.date >= latest.date ? item : latest, undefined)

  return {
    rows,
    duplicateRemovedCount,
    dateRange: summary.dateRange,
    closing,
    sources: Array.from(sourceSet),
  }
}
