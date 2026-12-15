import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { JSDOM } from 'jsdom'

const dist = process.argv[2] ?? join(import.meta.dirname, '../../internal/panel/webdist')

for (const entry of ['index', 'public', 'admin']) {
  const page = `${entry}.html`
  const prefix = entry === 'admin' ? '/admin/' : '/miniapp/'
  const { document } = new JSDOM(readFileSync(join(dist, page), 'utf8')).window
  assert.equal(document.querySelectorAll('#root').length, 1, `${page} 应有唯一的 #root`)

  function checkFile(url, pattern) {
    const path = url.slice(prefix.length)
    assert(url.startsWith(prefix) && pattern.test(path), `${page} 资源路径无效，${prefix} 下应匹配 ${pattern}，实际 ${url || '内联或空地址'}`)
    const file = statSync(join(dist, path), { throwIfNoEntry: false })
    assert(file?.isFile() && file.size > 0, `${page} 引用的资源缺失或为空 ${url}`)
  }

  const scripts = [...document.scripts]
  if (entry === 'index') {
    const sdk = scripts.shift()
    assert(
      sdk?.matches('head > script:not([async],[defer],[nomodule])') && ['', 'text/javascript', 'application/javascript'].includes(sdk.type),
      `${page} 首个脚本应为 head 中同步加载的 Telegram SDK`,
    )
    checkFile(sdk.src, /^telegram-web-app\.js$/)
    assert.equal(
      createHash('sha256').update(readFileSync(join(dist, 'telegram-web-app.js'))).digest('hex'),
      '3549138a7934039fe7dfd1291a4ee739bd2b705a614308053a8b08a87d85c451',
      'Telegram SDK 与已核验版本不符',
    )
  }

  for (const script of scripts) {
    assert(
      !script.hasAttribute('nomodule') && ['', 'module', 'text/javascript', 'application/javascript'].includes(script.type),
      `${page} 脚本类型不可执行 ${script.outerHTML}`,
    )
    checkFile(script.src, /^assets\/[\w.-]+\.js$/)
  }
  assert(scripts.some(script => script.src.startsWith(`${prefix}assets/${entry}.`)), `${page} 缺少 ${entry} 入口脚本`)

  const styles = document.querySelectorAll('link[rel~="stylesheet"]:not([disabled])')
  assert(styles.length, `${page} 缺少样式表`)
  for (const style of styles) checkFile(style.href, /^assets\/[\w.-]+\.css$/)
}
