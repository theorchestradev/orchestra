import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { parse, compileScript } from '@vue/compiler-sfc'
import { JSDOM } from 'jsdom'

test('deck exports show pending, saved actions, cancellation and retry for both formats', async () => {
  const dom = new JSDOM('<div class="app-shell"><div id="root"></div></div>')
  for (const key of ['window', 'document', 'Element', 'HTMLElement', 'SVGElement']) globalThis[key] = dom.window[key]
  globalThis.innerWidth = 1024
  globalThis.ResizeObserver = class {
    observe() {}
    disconnect() {}
  }
  globalThis.requestAnimationFrame = (fn) => fn()
  const dir = mkdtempSync(new URL('../node_modules/.deck-export-test-', import.meta.url))
  function compile(name) {
    const { descriptor } = parse(readFileSync(new URL(`../src/components/${name}.vue`, import.meta.url), 'utf8'))
    return compileScript(descriptor, { id: name, inlineTemplate: true })
      .content.replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }')
      .replace(/from ['"]\.\.\/shared\/([^'"]+)['"]/g, (_, file) => {
        const path = file.endsWith('.js') ? file : file + '.js'
        return `from ${JSON.stringify(new URL('../src/shared/' + path, import.meta.url).href)}`
      })
  }
  let finish, fail, app
  const calls = []
  globalThis.deckExportCall = async (method, ...args) => {
    calls.push([method, ...args])
    if (method === 'SessionFiles')
      return args[1] === 'slides'
        ? { entries: [{ name: '01.html', path: 'slides/01.html' }] }
        : { content: '<h1>Slide</h1>' }
    if (method === 'OpenExportedFile') return
    return new Promise((resolve, reject) => {
      finish = resolve
      fail = reject
    })
  }
  try {
    writeFileSync(dir + '/ExportButton.mjs', compile('ExportButton'))
    writeFileSync(
      dir + '/DeckView.mjs',
      compile('DeckView')
        .replace(/import \{ call \} from [^\n]+/, 'const call = globalThis.deckExportCall')
        .replace("'./ExportButton.vue'", "'./ExportButton.mjs'")
        .replace(/import SlideStage from [^\n]+/, 'const SlideStage = { render: () => null }')
        .replace(/import SlideProperties from [^\n]+/, 'const SlideProperties = { render: () => null }'),
    )
    const { default: DeckView } = await import(pathToFileURL(dir + '/DeckView.mjs').href)
    const { createApp } = await import('vue')
    const flush = () => new Promise((resolve) => setImmediate(resolve))
    app = createApp(DeckView, { session: { id: 'deck', deck: 'slides' }, visible: true, split: 0.5, railWidth: 180 })
    app.mount('#root')
    await flush()
    const button = (text) => [...document.querySelectorAll('button')].find((b) => b.textContent.trim() === text)
    async function start(format) {
      button('Export').click()
      await flush()
      document.querySelectorAll('[role="menuitem"]')[format === 'PDF' ? 0 : 1].click()
      await flush()
      const busy = document.querySelector('.export-button')
      assert.equal(busy.disabled, true)
      assert.equal(busy.getAttribute('aria-busy'), 'true')
      assert.match(busy.textContent, new RegExp('Exporting ' + format))
      assert.ok(busy.querySelector('.spinner'))
      assert.equal(document.querySelector('.export-menu'), null)
    }
    for (const [format, path] of [
      ['PDF', '/tmp/My deck.pdf'],
      ['PowerPoint', 'C:\\Decks\\My deck.pptx'],
    ]) {
      await start(format)
      finish(path)
      await flush()
      assert.match(document.querySelector('.deck-export-notice').textContent, new RegExp(format + ' exported'))
      assert.match(document.querySelector('.deck-export-copy').textContent, /My deck\.(pdf|pptx)/)
      button('Open').click()
      const reveal = button('Open Folder') || button('Show in Finder')
      reveal.click()
      await flush()
      assert.ok(
        calls.some(([method, file, reveal]) => method === 'OpenExportedFile' && file === path && reveal === false),
      )
      assert.ok(
        calls.some(([method, file, reveal]) => method === 'OpenExportedFile' && file === path && reveal === true),
      )
      document.querySelector('[aria-label="Dismiss export notification"]').click()
      await flush()
      assert.equal(document.querySelector('.deck-export-notice'), null)
    }
    await start('PDF')
    finish('')
    await flush()
    assert.equal(document.querySelector('.deck-export-notice'), null)
    assert.equal(document.querySelector('.export-button').disabled, false)
    await start('PowerPoint')
    fail(Error('Disk is full'))
    await flush()
    assert.match(document.querySelector('[role="alert"]').textContent, /Export failed.*Disk is full/s)
    button('Try Again').click()
    await flush()
    assert.equal(calls.at(-1)[0], 'ExportDeckPPTX')
    finish('/tmp/retry.pptx')
    await flush()
    assert.match(document.querySelector('.deck-export-notice').textContent, /PowerPoint exported/)
  } finally {
    app?.unmount()
    dom.window.close()
    rmSync(dir, { recursive: true, force: true })
    delete globalThis.deckExportCall
  }
})
