import { unzipSync } from 'fflate'

function parseWorkbookXML(bytes: Uint8Array): Document {
  const xml = new DOMParser().parseFromString(new TextDecoder().decode(bytes), 'application/xml')
  if (xml.getElementsByTagName('parsererror').length) throw new Error('XLSX 工作表已损坏。')
  return xml
}

function cellColumn(cell: Element): number {
  const letters = cell.getAttribute('r')?.match(/^[A-Z]+/)?.[0] || ''
  return Array.from(letters).reduce((value, letter) => value * 26 + letter.charCodeAt(0) - 64, 0) - 1
}

function excelDate(value: string, offset1904: boolean): string {
  if (!/^\d{1,6}(?:\.\d+)?$/.test(value)) return value
  const epoch = Date.UTC(1899, 11, 30)
  const date = new Date(epoch + Math.round((Number(value) + (offset1904 ? 1462 : 0)) * 86400) * 1000)
  return date.toISOString().slice(0, 19).replace('T', ' ')
}

export function readImportWorkbook(bytes: Uint8Array): string[][] {
  let expanded = 0
  const files = unzipSync(bytes, { filter: file => {
    if (!/^xl\/(?:sharedStrings\.xml|workbook\.xml|worksheets\/sheet\d+\.xml)$/.test(file.name)) return false
    expanded += file.originalSize
    if (expanded > 28 * 1024 * 1024) throw new Error('XLSX 解压后过大，请缩短导出范围。')
    return true
  } })
  const workbook = files['xl/workbook.xml']
  const shared = files['xl/sharedStrings.xml']
  if (!workbook) throw new Error('无法读取 XLSX 工作簿。')
  const date1904 = /^[1t]/.test(parseWorkbookXML(workbook).getElementsByTagName('workbookPr')[0]?.getAttribute('date1904') || '')
  const strings = shared ? Array.from(parseWorkbookXML(shared).getElementsByTagName('si'), node =>
    Array.from(node.getElementsByTagName('t'), text => text.textContent || '').join('')) : []
  for (const [name, bytes] of Object.entries(files).sort(([a], [b]) => a.localeCompare(b))) {
    if (!name.startsWith('xl/worksheets/')) continue
    const table: string[][] = []
    let dateColumn = -1
    for (const row of parseWorkbookXML(bytes).getElementsByTagName('row')) {
      const fields: string[] = []
      for (const cell of row.getElementsByTagName('c')) {
        const column = cellColumn(cell)
        if (column < 0 || column > 127) continue
        const raw = cell.getElementsByTagName('v')[0]?.textContent || ''
        const type = cell.getAttribute('t')
        while (fields.length <= column) fields.push('')
        if (cell.getElementsByTagName('f').length) {
          fields[column] = ''
        } else if (type === 's') {
          fields[column] = strings[Number(raw)] || ''
        } else if (type === 'inlineStr') {
          fields[column] = Array.from(cell.getElementsByTagName('t'), text => text.textContent || '').join('')
        } else if (column === dateColumn && (type === null || type === 'n')) {
          fields[column] = excelDate(raw, date1904)
        } else {
          fields[column] = raw
        }
      }
      if (dateColumn === -1 && fields.some(field => field.trim() === '交易单号')) {
        dateColumn = fields.findIndex(field => field.trim() === '交易时间')
      }
      table.push(fields)
    }
    if (dateColumn !== -1) return table
  }
  throw new Error('XLSX 中没有识别到微信支付交易工作表。')
}

interface PDFText {
  text: string
  x: number
  y: number
  width: number
}

function textBands(items: PDFText[]): PDFText[][] {
  const bands: PDFText[][] = []
  items.sort((a, b) => b.y - a.y || a.x - b.x)
  for (const item of items) {
    const previous = bands.at(-1)
    const top = previous?.[0]
    if (previous && top && top.y - item.y < 2.5) previous.push(item)
    else bands.push([item])
  }
  return bands.map(band => band.sort((a, b) => a.x - b.x))
}

const bocomHeader = ['交易日期', '交易时间', '交易类型', '借贷状态', '交易金额', '余额', '对方账号', '对方户名', '交易地点', '摘要']
const headerEnglish = ['TransDate', 'TransTime', 'TradingType', 'DcFlg', 'TransAmt', 'Balance', '', '', 'TradingPlace', 'Abstract']

function bocomColumnCenters(band: PDFText[], labels: string[]): number[] | undefined {
  const centers = labels.map(label => {
    const cell = band.find(item => item.text.replace(/\s/g, '') === label)
    return cell ? cell.x + cell.width / 2 : -1
  })
  return centers[0] !== -1 && centers[1] !== -1 && centers[3] !== -1 && centers[4] !== -1 && centers[5] !== -1 ? centers : undefined
}

function readBocomBand(band: PDFText[], centers: number[]): string[] | undefined {
  const day = band.find(item => item.x + item.width / 2 < ((centers[0] || 0) + (centers[1] || 0)) / 2 &&
    /^\d{4}-\d{2}-\d{2}$/.test(item.text))
  if (!day) return undefined
  const time = band.find(item => /^\d{2}:\d{2}:\d{2}$/.test(item.text))
  if (!time) {
    if (day.x < (centers[1] || 120)) throw new Error('交行 PDF 中有明细行缺少交易时间，请检查文件版式。')
    return undefined
  }
  const fields = centers.map(() => '')
  for (const item of band) {
    let nearest = -1
    let distance = Infinity
    centers.forEach((center, i) => {
      if (center === -1) return
      const diff = Math.abs(item.x + item.width / 2 - center)
      if (diff < distance) { nearest = i; distance = diff }
    })
    if (nearest !== -1) fields[nearest] = (fields[nearest] + ' ' + item.text).trim()
  }
  const dc = fields[3]
  const amount = fields[4]
  const balance = fields[5]
  if ((dc !== 'D' && dc !== 'C') || !amount || !balance) {
    throw new Error('交行 PDF 中有明细行无法确定借贷方向、金额或余额，请检查文件版式。')
  }
  const asOfDate = day.text
  return [asOfDate, time.text, dc === 'C' ? amount : '', dc === 'D' ? amount : '', balance,
    fields[7] || '', [fields[2], fields[9]].filter(Boolean).join(' · ')]
}

export async function readBocomPDF(bytes: ArrayBuffer, password: string): Promise<{table: string[][]; funding: string}> {
  const [pdf, worker] = await Promise.all([import('pdfjs-dist'), import('pdfjs-dist/build/pdf.worker.min.mjs?url')])
  pdf.GlobalWorkerOptions.workerSrc = worker.default
  const loading = pdf.getDocument({ data: new Uint8Array(bytes), password: password || undefined, disableFontFace: true })
  let passwordError = ''
  // Handle the password callback once so an incorrect password cannot leave the reader waiting.
  loading.onPassword = (_retry: (password: string) => void, reason: number) => {
    passwordError = reason === 2 ? 'PDF 密码不正确。' : '此 PDF 已加密，请填写打开密码。'
    void loading.destroy().catch(() => {})
  }
  try {
    const doc = await loading.promise
    if (doc.numPages > 200) throw new Error('PDF 超过 200 页，请缩短账单导出范围。')
    const records: string[][] = []
    let centers: number[] | undefined
    let last4 = ''
    let currency = ''
    let headingSeen = false
    for (let pageNo = 1; pageNo <= doc.numPages; pageNo++) {
      const page = await doc.getPage(pageNo)
      const content = await page.getTextContent()
      const items = content.items.flatMap(item => {
        if (!('str' in item) || !item.str.trim()) return []
        return [{ text: item.str.normalize('NFKC').trim(), x: item.transform[4] || 0, y: item.transform[5] || 0, width: item.width }]
      })
      const allText = items.map(item => item.text).join(' ')
      if (/交通银行/.test(allText.replace(/\s/g, '')) || /Bank of Communications/i.test(allText)) headingSeen = true
      const account = allText.match(/(?:账号\s*\/\s*卡号|Account\s*\/\s*Card\s*No)\s*[:：]?\s*(?:Account\s*\/\s*Card\s*No\s*[:：]?\s*)?([\d* ]{8,28})/i)?.[1]
      if (account) last4 ||= account.trim().slice(-4)
      const unit = allText.match(/(?:币\s*种\s*(?:Currency)?|Currency)\s*[:：]?\s*(CNY|RMB|人民币|USD|美元|EUR|欧元|JPY|日元|156)/i)?.[1]
      if (unit) currency ||= unit
      let insideTable = false
      const bands = textBands(items)
      const repeatedHeader = bands.some(band => bocomColumnCenters(band, bocomHeader) || bocomColumnCenters(band, headerEnglish))
      for (const band of bands) {
        const header = bocomColumnCenters(band, bocomHeader) || bocomColumnCenters(band, headerEnglish)
        if (header) {
          if (centers) header.forEach((center, i) => { if (center === -1) header[i] = centers?.[i] ?? -1 })
          centers = header
          insideTable = true
          continue
        }
        if ((!insideTable && repeatedHeader) || !centers) continue
        const record = readBocomBand(band, centers)
        if (record) records.push(record)
      }
      if (items.length === 0) throw new Error('PDF 包含无法读取文本的页，首版支持可复制文字的交行流水。')
    }
    if (!headingSeen || !centers || records.length === 0) throw new Error('无法识别交通银行借记卡的电子流水版式。请使用手机银行导出的原生文本 PDF。')
    if (!currency) throw new Error('无法识别交行 PDF 的币种。')
    return {
      funding: /^\d{4}$/.test(last4) ? '银行卡尾号 ' + last4 : '该银行卡',
      table: [['交易日期', '交易时间', '收入金额', '支出金额', '余额', '对方户名', '摘要', '币种'],
        ...records.map(record => [...record, currency])],
    }
  } catch (error) {
    if (passwordError) throw new Error(passwordError)
    throw error
  } finally {
    await loading.destroy().catch(() => {})
  }
}
