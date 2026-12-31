import test from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const testsDir = dirname(fileURLToPath(import.meta.url))

// 守卫前端单测不通过读取 .vue 源码并 eval 的方式耦合页面组件，
// 倒逼可测业务逻辑下沉至 app/utils/*.ts 纯模块。
test('web tests import pure TS modules instead of reading .vue files or using eval', () => {
  const files = readdirSync(testsDir).filter(
    (name) => name.endsWith('.test.mjs') && name !== 'arch-guard.test.mjs',
  )
  assert.ok(files.length > 0, 'expected at least one .test.mjs file')

  const forbiddenPatterns = [
    { name: 'eval(...)', re: /\beval\s*\(/ },
    { name: 'new Function(...)', re: /\bnew\s+Function\s*\(/ },
    { name: 'reading .vue file in unit test', re: /readFileSync\([^)]*\.vue\b/ },
  ]

  for (const file of files) {
    const content = readFileSync(join(testsDir, file), 'utf8')
    for (const { name, re } of forbiddenPatterns) {
      assert.equal(
        re.test(content),
        false,
        `${file} must not use ${name}; extract testable logic into app/utils/*.ts instead`,
      )
    }
  }
})
