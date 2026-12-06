import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { parse, compileScript } from '@vue/compiler-sfc'
import { JSDOM } from 'jsdom'

test('bot settings contains memory, journal and access and saves memories', async () => {
  const dom = new JSDOM('<div id="root"></div>')
  for (const key of ['window', 'document', 'Document', 'Element', 'HTMLElement', 'SVGElement'])
    globalThis[key] = dom.window[key]
  globalThis.botSettingsCalls = []
  const { descriptor } = parse(readFileSync(new URL('../src/components/BotSettings.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'bot-panel-test', inlineTemplate: true })
  const dir = mkdtempSync(new URL('../node_modules/.bot-panel-test-', import.meta.url))
  writeFileSync(
    dir + '/component.mjs',
    script.content
      .replace(
        /import \{ call, on \} from ['"]\.\.\/shared\/api['"]/,
        `
        const on = () => () => {}
        const openURL = () => {}
        const call = async (method, ...args) => { globalThis.botSettingsCalls.push([method, ...args]); return method === 'BotState' ? {
          name: 'A very long bot name', defaultPrompt: 'Help the user', models: [], messages: [], memory: [], routines: [],
          computer: { status: 'off' }, desktop: { status: 'off' }
        } : method === 'SetBotMemory' ? null : [] }`,
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }')
      .replaceAll("'../shared/bot'", JSON.stringify(new URL('../src/shared/bot.js', import.meta.url).href))
      .replaceAll("'../shared/markdown'", JSON.stringify(new URL('../src/shared/markdown.js', import.meta.url).href)),
  )
  let app
  try {
    const { default: Bot } = await import(pathToFileURL(dir + '/component.mjs').href)
    const { createApp } = await import('vue')
    app = createApp(Bot)
    app.mount('#root')
    const flush = () => new Promise((resolve) => setImmediate(resolve))
    await flush()
    for (const title of ['Memory', 'Journal', 'Access']) {
      assert.ok([...document.querySelectorAll('h3')].some((heading) => heading.textContent.trim() === title))
    }
    assert.equal(document.querySelector('[role="tablist"]'), null)
    const input = document.querySelector('[aria-label="Add a Memory"]')
    input.value = 'Prefers concise replies'
    input.dispatchEvent(new dom.window.Event('input', { bubbles: true }))
    input.closest('form').dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }))
    await flush()
    assert.ok(
      globalThis.botSettingsCalls.some(
        ([method, id, text]) => method === 'SetBotMemory' && id === '' && text === 'Prefers concise replies',
      ),
    )
    assert.ok(globalThis.botSettingsCalls.some(([method]) => method === 'BotJournal'))
  } finally {
    app?.unmount()
    dom.window.close()
    rmSync(dir, { recursive: true, force: true })
  }
})
