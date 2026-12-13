import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { parse, compileScript } from '@vue/compiler-sfc'
import { JSDOM } from 'jsdom'

test('a long model list stays inside the window and scrolls', async () => {
  const dom = new JSDOM('<div class="app-shell"><div id="root"></div></div>')
  for (const key of ['window', 'document', 'Element', 'HTMLElement', 'SVGElement']) globalThis[key] = dom.window[key]
  globalThis.innerWidth = 1200
  globalThis.innerHeight = 700
  const { descriptor } = parse(readFileSync(new URL('../src/components/ChatModelPicker.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'chat-model-test', inlineTemplate: true })
  const dir = mkdtempSync(new URL('../node_modules/.chat-model-test-', import.meta.url))
  writeFileSync(
    dir + '/component.mjs',
    script.content
      .replace(
        /import \{ launchOptions \} from ['"]\.\.\/shared\/agentModels['"]/,
        'const launchOptions = async () => globalThis.pickerOptions',
      )
      .replace(/import \{ menuKeys \} from ['"]\.\.\/shared\/menu['"]/, 'const menuKeys = () => {}')
      .replace(
        /import \{ effortLabel, modelEfforts \} from ['"]\.\.\/shared\/workItems['"]/,
        'const modelEfforts = () => []; const effortLabel = (e) => e',
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }'),
  )
  let app
  try {
    const { createApp, h, nextTick } = await import('vue')
    globalThis.pickerOptions = {
      models: Array.from({ length: 20 }, (_, i) => ({ id: 'model-' + i, name: 'Model ' + i, efforts: [] })),
      efforts: [],
    }
    // jsdom has no layout: the composer sits mid-window and the full list is 900px tall.
    Object.defineProperty(dom.window.HTMLElement.prototype, 'scrollHeight', {
      configurable: true,
      get() {
        return this.classList.contains('chat-model-menu') ? 900 : 0
      },
    })
    dom.window.HTMLElement.prototype.getBoundingClientRect = function () {
      return { top: 300, bottom: 330, left: 800, right: 1000, width: 200, height: 30 }
    }
    const { default: ChatModelPicker } = await import(pathToFileURL(dir + '/component.mjs').href)
    app = createApp({ render: () => h(ChatModelPicker, { session: { agent: 'antigravity' } }) })
    app.mount('#root')
    for (let i = 0; i < 5; i++) await nextTick()
    document.querySelector('.chat-model').click()
    for (let i = 0; i < 5; i++) await nextTick()
    const menu = document.querySelector('.chat-model-menu')
    assert.ok(menu.querySelector('[title="model-19"]'), 'the last model is listed')
    const top = parseFloat(menu.style.top),
      maxHeight = parseFloat(menu.style.maxHeight)
    // Below the composer has more room (356px) than above it (286px), so the list opens there.
    assert.equal(top, 336)
    assert.equal(maxHeight, 356)
    assert.ok(top + maxHeight <= innerHeight - 8, 'the menu ends inside the window')

    // With room above for the whole list, it opens above the composer at its full height.
    globalThis.innerHeight = 2000
    dom.window.HTMLElement.prototype.getBoundingClientRect = function () {
      return { top: 1500, bottom: 1530, left: 800, right: 1000, width: 200, height: 30 }
    }
    document.querySelector('.chat-model').click()
    await nextTick()
    document.querySelector('.chat-model').click()
    for (let i = 0; i < 5; i++) await nextTick()
    const reopened = document.querySelector('.chat-model-menu')
    assert.equal(parseFloat(reopened.style.top), 1500 - 6 - 900)
  } finally {
    app?.unmount()
    rmSync(dir, { recursive: true, force: true })
  }
})
