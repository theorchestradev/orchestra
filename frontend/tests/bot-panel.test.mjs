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
        const call = async (method, ...args) => { globalThis.botSettingsCalls.push([method, ...args]); return ['BotState', 'SetBotMascot'].includes(method) ? {
          mascot: args[0], name: 'A very long bot name', defaultPrompt: 'Help the user', models: [], messages: [], memory: [], routines: [],
          computer: { status: 'off' }, desktop: { status: 'off' }
        } : method === 'SetBotMemory' ? null : [] }`,
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }')
      .replaceAll("'../shared/bot'", JSON.stringify(new URL('../src/shared/bot.js', import.meta.url).href))
      .replace(
        /import ChatMarkdown from ['"]\.\/ChatMarkdown.vue['"]/,
        'const ChatMarkdown = { props: ["text"], render() { return this.text } }',
      ),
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
    const none = document.querySelector('.bot-mascot-option[aria-pressed="true"]')
    const fox = [...document.querySelectorAll('.bot-mascot-option')].find(
      (button) => button.textContent.trim() === 'Fox',
    )
    assert.equal(none.textContent.trim(), 'None')
    assert.equal(none.querySelector('img'), null)
    fox.click()
    await flush()
    assert.deepEqual(
      globalThis.botSettingsCalls.find(([method]) => method === 'SetBotMascot'),
      ['SetBotMascot', 'fox'],
    )
    assert.equal(fox.getAttribute('aria-pressed'), 'true')
    none.click()
    await flush()
    assert.deepEqual(globalThis.botSettingsCalls.at(-1), ['SetBotMascot', 'classic'])
    assert.equal(none.getAttribute('aria-pressed'), 'true')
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

test('bot view pages the conversation and toggles the details panel', async () => {
  const dom = new JSDOM('<div id="root"></div>')
  for (const key of ['window', 'document', 'Document', 'Element', 'HTMLElement', 'SVGElement'])
    globalThis[key] = dom.window[key]
  globalThis.botSettingsCalls = []
  globalThis.botEvents = {}
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  const { descriptor } = parse(readFileSync(new URL('../src/components/Bot.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'bot-panel-test', inlineTemplate: true })
  const dir = mkdtempSync(new URL('../node_modules/.bot-panel-test-', import.meta.url))
  writeFileSync(
    dir + '/component.mjs',
    script.content
      .replace(
        /import \{ call, on, openURL \} from ['"]\.\.\/shared\/api['"]/,
        `
        const on = (event, handler) => { globalThis.botEvents[event] = handler; return () => {} }
        const message = (id) => ({ id, role: 'user', text: id, createdAt: 1 })
        const openURL = () => {}
        const call = async (method, ...args) => { globalThis.botSettingsCalls.push([method, ...args]); return method === 'BotState' ? {
          name: 'A very long bot name', defaultPrompt: 'Help the user', models: [], messages: [message('recent')], messageCount: 2, memory: [], routines: [],
          computer: { status: 'off' }, desktop: { status: 'off' }
        } : method === 'BotMessagesBefore' ? [message('older')] : [] }`,
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }')
      .replace(/import Modal from ['"]\.\/Modal.vue['"]/, 'const Modal = { render: () => null }')
      .replace(/import \{ Renderer \} from ['"]@openuidev\/vue-lang['"]/, 'const Renderer = { render: () => null }')
      .replace(
        /import \{ actionMessage, botLibrary, setBotLinkOpener, splitReply \} from ['"]\.\.\/shared\/botUI['"]/,
        'const actionMessage = () => {}; const botLibrary = {}; const setBotLinkOpener = () => {}; const splitReply = () => []',
      )
      .replaceAll("'../shared/bot'", JSON.stringify(new URL('../src/shared/bot.js', import.meta.url).href))
      .replace(
        /import ChatMarkdown from ['"]\.\/ChatMarkdown.vue['"]/,
        'const ChatMarkdown = { props: ["text"], render() { return this.text } }',
      ),
  )
  let app
  try {
    const { default: Bot } = await import(pathToFileURL(dir + '/component.mjs').href)
    const { createApp } = await import('vue')
    app = createApp(Bot)
    const instance = app.mount('#root')
    const flush = () => new Promise((resolve) => setImmediate(resolve))
    await flush()
    const thread = document.querySelector('.bot-thread')
    const recent = thread.querySelector('article')
    assert.equal(recent.textContent.trim(), 'recent')
    recent.getBoundingClientRect = () => ({ top: thread.querySelector('article') === recent ? 100 : 200 })
    Object.defineProperty(thread, 'scrollHeight', { value: 600 })
    thread.dispatchEvent(new dom.window.Event('scroll'))
    thread.dispatchEvent(new dom.window.Event('scroll'))
    await flush()
    assert.deepEqual(
      globalThis.botSettingsCalls.filter(([method]) => method === 'BotMessagesBefore'),
      [['BotMessagesBefore', 'recent']],
    )
    assert.deepEqual(
      [...thread.querySelectorAll('article')].map((article) => article.textContent.trim()),
      ['older', 'recent'],
    )
    assert.equal(thread.querySelectorAll('article')[1], recent)
    assert.equal(thread.scrollTop, 100)
    thread.scrollTop = 0
    thread.dispatchEvent(new dom.window.WheelEvent('wheel', { deltaY: -10 }))
    await flush()
    assert.equal(globalThis.botSettingsCalls.filter(([method]) => method === 'BotMessagesBefore').length, 1)
    globalThis.botEvents.bot({
      name: 'Bot',
      mascot: 'fox',
      models: [],
      messages: [{ id: 'recent', role: 'user', text: 'recent', createdAt: 1 }],
      messageCount: 2,
      computer: { status: 'off' },
      desktop: { status: 'off' },
    })
    await flush()
    assert.equal(thread.querySelectorAll('article').length, 2)
    assert.equal(document.querySelector('.bot-panel .bot-orb img').getAttribute('src'), '/mascots/fox.webp')
    assert.equal(document.querySelector('.bot-header').style.display, 'none')
    instance.togglePanel()
    await flush()
    assert.equal(document.querySelector('.bot-panel'), null)
    assert.equal(document.querySelector('.bot-header').style.display, '')
    assert.equal(document.activeElement, document.querySelector('.bot-title'))
    assert.equal(document.querySelector('.bot-title img').getAttribute('src'), '/mascots/fox.webp')
    instance.togglePanel()
    await flush()
    assert.ok(document.querySelector('.bot-panel'))
    document.querySelector('.bot-computer-open').click()
    await flush()
    assert.ok(document.querySelector('.bot-screen'))
    instance.togglePanel()
    await flush()
    assert.equal(document.querySelector('.bot-screen'), null)
    assert.equal(document.querySelector('.bot-panel'), null)
  } finally {
    app?.unmount()
    dom.window.close()
    rmSync(dir, { recursive: true, force: true })
  }
})
