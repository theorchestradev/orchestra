import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { parse, compileScript } from '@vue/compiler-sfc'
import { JSDOM } from 'jsdom'

test('central file view highlights source, renders Markdown, ignores stale reads and handles missing files', async () => {
  const dom = new JSDOM('<div id="root"></div>')
  for (const key of ['window', 'document', 'Element', 'HTMLElement', 'SVGElement']) globalThis[key] = dom.window[key]
  let resolveOld,
    closed = false
  const opened = []
  globalThis.fileViewOpen = (url) => opened.push(url)
  globalThis.fileViewCall = async (method, id, path) => {
    assert.equal(method, 'SessionFiles')
    if (path === 'old.go')
      return new Promise((resolve) => {
        resolveOld = resolve
      })
    if (path === 'missing.go') throw Error('File no longer exists')
    if (path === 'docs/PLAN.md')
      return {
        content:
          '# Plan\n\n- [x] Done\n\n| a | b |\n| - | - |\n| 1 | 2 |\n\n<script>alert(1)</script><img src="https://x/y.png"><iframe></iframe>\n\n[web](https://example.com/) [local](other.md) ![Diagram](https://example.com/diagram.png)\n',
      }
    assert.equal(id, 'session-two')
    return { content: 'package main\nfunc main() {}\n' }
  }
  const { descriptor } = parse(readFileSync(new URL('../src/components/FileView.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'file-view-test', inlineTemplate: true })
  const dir = mkdtempSync(new URL('../node_modules/.file-view-test-', import.meta.url))
  const markdown = parse(readFileSync(new URL('../src/components/ChatMarkdown.vue', import.meta.url), 'utf8'))
  writeFileSync(
    dir + '/markdown.mjs',
    compileScript(markdown.descriptor, { id: 'chat-markdown-test', inlineTemplate: true })
      .content.replace(
        "'../shared/markdown'",
        JSON.stringify(new URL('../src/shared/markdown.js', import.meta.url).href),
      )
      .replace(/import \{ call \} from ['"]\.\.\/shared\/api['"]/, 'const call = globalThis.fileViewCall'),
  )
  writeFileSync(
    dir + '/view.mjs',
    script.content
      .replace(
        /import \{ call, openURL \} from ['"]\.\.\/shared\/api['"]/,
        'const call = globalThis.fileViewCall, openURL = globalThis.fileViewOpen',
      )
      .replace("'./ChatMarkdown.vue'", "'./markdown.mjs'")
      .replace("'../shared/platform.js'", JSON.stringify(new URL('../src/shared/platform.js', import.meta.url).href))
      .replace("'../shared/syntax.js'", JSON.stringify(new URL('../src/shared/syntax.js', import.meta.url).href))
      .replace("'../shared/openIn.js'", JSON.stringify(new URL('../src/shared/openIn.js', import.meta.url).href))
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }'),
  )
  let app
  try {
    const { default: View } = await import(pathToFileURL(dir + '/view.mjs').href)
    const { createApp, h, ref } = await import('vue')
    const file = ref({ id: 'old', sessionID: 'session-one', path: 'old.go' })
    app = createApp({
      render: () =>
        h(View, {
          file: file.value,
          session: { name: 'Agent' },
          onClose: () => {
            closed = true
          },
        }),
    })
    const flush = () => new Promise((resolve) => setImmediate(resolve))
    app.mount('#root')
    await flush()
    file.value = { id: 'new', sessionID: 'session-two', path: 'main.go' }
    await flush()
    resolveOld({ content: 'old content' })
    await flush()
    assert.equal(document.querySelector('pre').textContent, 'package main\nfunc main() {}\n')
    assert.ok(document.querySelector('code .hljs-keyword'))
    assert.deepEqual(
      [...document.querySelectorAll('.file-line-numbers span')].map((line) => line.textContent),
      ['1', '2', '3'],
    )
    assert.equal(document.querySelector('.file-line-numbers').getAttribute('aria-hidden'), 'true')
    assert.equal(document.querySelector('[aria-label="Refresh file"]'), null)
    assert.equal(document.querySelector('h2').textContent, 'main.go')
    document.querySelector('[aria-label="Close file"]').click()
    assert.equal(closed, true)
    file.value = { id: 'missing', sessionID: 'session-two', path: 'missing.go' }
    await flush()
    assert.match(document.querySelector('[role="alert"]').textContent, /File no longer exists/)
    assert.equal(document.querySelector('pre'), null)

    // Code files have no Markdown toggle; Markdown files open rendered and switch to source.
    file.value = { id: 'main', sessionID: 'session-two', path: 'main.go' }
    await flush()
    assert.equal(document.querySelector('[aria-label="Markdown view"]'), null)
    file.value = { id: 'plan', sessionID: 'session-two', path: 'docs/PLAN.md' }
    await flush()
    const article = document.querySelector('.file-markdown-scroll .markdown')
    assert.equal(article.querySelector('h1').textContent, 'Plan')
    assert.ok(article.querySelector('table'))
    assert.equal(article.querySelector('.task-mark').getAttribute('aria-checked'), 'true')
    assert.equal(article.querySelector('script, img, iframe'), null)
    article.querySelector('.chat-image-load').click()
    assert.equal(article.querySelector('img').getAttribute('src'), 'https://example.com/diagram.png')
    assert.equal(document.querySelector('[aria-label="Preview"]').getAttribute('aria-pressed'), 'true')
    article.querySelector('a[href^="https:"]').click()
    article.querySelector('a[href="other.md"]').click()
    assert.deepEqual(opened, ['https://example.com/'])
    document.querySelector('[aria-label="Source"]').click()
    await flush()
    assert.equal(document.querySelector('.file-markdown-scroll'), null)
    assert.match(document.querySelector('pre').textContent, /^# Plan/)
    document
      .querySelector('section')
      .dispatchEvent(
        new dom.window.KeyboardEvent('keydown', { code: 'KeyE', ctrlKey: true, metaKey: true, bubbles: true }),
      )
    await flush()
    assert.ok(document.querySelector('.file-markdown-scroll'))
  } finally {
    app?.unmount()
    dom.window.close()
    rmSync(dir, { recursive: true, force: true })
    delete globalThis.fileViewCall
    delete globalThis.fileViewOpen
    for (const key of ['window', 'document', 'Element', 'HTMLElement', 'SVGElement']) delete globalThis[key]
  }
})
