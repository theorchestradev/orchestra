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
        const call = async (method, ...args) => { globalThis.botSettingsCalls.push([method, ...args]); return ['BotState', 'SetBotMascot', 'SetBotDebug', 'SetBotProvider', 'SetBotConnectors'].includes(method) ? {
          mascot: method === 'SetBotMascot' ? args[0] : '', debug: method === 'SetBotDebug' && args[0], provider: method === 'SetBotProvider' ? args[0] : method === 'SetBotConnectors' ? 'openai' : 'anthropic', connectors: method === 'SetBotConnectors' ? args[0] : [], name: 'A very long bot name', defaultPrompt: 'Help the user', models: [], messages: [], memory: [], routines: [],
          computer: { status: 'off' }, desktop: { status: 'off' }
        } : method === 'BotConnectors' && globalThis.botSettingsCalls.some(([name]) => name === 'SetBotProvider')
          ? [{ name: 'fixture-mcp', status: 'configured' }] : method === 'AgentModels' ? [{ id: 'fixture-openai', name: 'Fixture OpenAI' }] : method === 'BotJournal' ? [{
          day: '2026-12-09', entries: Array.from({ length: 8 }, (_, index) => ({ index, text: 'Entry ' + index })),
        }] : method === 'SetBotMemory' || method === 'OpenBotJournalFolder' ? null : [] }`,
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
    const debug = document.querySelector('#bot-debug')
    assert.equal(debug.getAttribute('aria-checked'), 'false')
    debug.click()
    await flush()
    assert.deepEqual(globalThis.botSettingsCalls.at(-1), ['SetBotDebug', true])
    assert.equal(debug.getAttribute('aria-checked'), 'true')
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
    assert.deepEqual(
      [...document.querySelectorAll('.bot-journal-entry p')].map((entry) => entry.textContent),
      ['Entry 7', 'Entry 6', 'Entry 5', 'Entry 4', 'Entry 3'],
    )
    document.querySelector('.bot-journal .standard-button').click()
    await flush()
    assert.deepEqual(globalThis.botSettingsCalls.at(-1), ['OpenBotJournalFolder'])
    const [provider, model] = document.querySelectorAll('.bot-model select')
    assert.equal(provider.value, 'anthropic')
    provider.value = 'openai'
    provider.dispatchEvent(new dom.window.Event('change', { bubbles: true }))
    await flush()
    assert.deepEqual(globalThis.botSettingsCalls.slice(-3), [
      ['SetBotProvider', 'openai'],
      ['BotConnectors'],
      ['AgentModels', 'codex'],
    ])
    assert.ok(model.querySelector('option[value="fixture-openai"]'))
    const connector = document.querySelector('[aria-label="Let the bot use fixture-mcp"]')
    assert.equal(connector.getAttribute('aria-checked'), 'false')
    connector.click()
    await flush()
    assert.deepEqual(globalThis.botSettingsCalls.at(-1), ['SetBotConnectors', ['fixture-mcp']])
    assert.equal(connector.getAttribute('aria-checked'), 'true')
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
        /import \{ call, on, onFileDrop, openURL \} from ['"]\.\.\/shared\/api['"]/,
        `
        const on = (event, handler) => { globalThis.botEvents[event] = handler; return () => {} }
        const onFileDrop = () => () => {}
        const message = (id) => ({ id, role: 'user', text: id, createdAt: 1 })
        const openURL = () => {}
        const call = async (method, ...args) => { globalThis.botSettingsCalls.push([method, ...args]); return method === 'BotState' ? {
          name: 'A very long bot name', defaultPrompt: 'Help the user', models: [], messages: [message('recent')], messageCount: 2, memory: [], routines: [],
          computer: { status: 'off' }, desktop: { status: 'off' }
        } : method === 'BotMessagesBefore' ? [message('older')] : [] }`,
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }')
      .replace(/import Modal from ['"]\.\/Modal.vue['"]/, 'const Modal = { render: () => null }')
      .replace(/import Attachments from ['"]\.\/Attachments.vue['"]/, 'const Attachments = { render: () => null }')
      .replaceAll("'../shared/chat'", JSON.stringify(new URL('../src/shared/chat.js', import.meta.url).href))
      .replace(/import \{ Renderer \} from ['"]@openuidev\/vue-lang['"]/, 'const Renderer = { render: () => null }')
      .replace(
        /import \{ actionMessage, botLibrary, setBotLinkOpener, splitReply \} from ['"]\.\.\/shared\/botUI['"]/,
        'const actionMessage = () => {}; const botLibrary = {}; const setBotLinkOpener = () => {}; const splitReply = (text) => [{ kind: "markdown", text }]',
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
    const state = {
      name: 'Bot',
      mascot: 'fox',
      models: [],
      messages: [
        { id: 'recent', role: 'user', text: 'recent', createdAt: 1 },
        {
          id: 'reply',
          role: 'assistant',
          text: 'Done.',
          createdAt: 2,
          steps: [
            { command: 'List files', output: 'README.md' },
            { command: 'Send email', approval: 'request' },
          ],
        },
      ],
      messageCount: 3,
      computer: { status: 'off' },
      desktop: { status: 'off' },
    }
    globalThis.botEvents.bot(state)
    await flush()
    assert.equal(thread.querySelectorAll('article').length, 3)
    assert.match(thread.textContent, /Done[.]/)
    assert.ok(thread.querySelector('.bot-approval'))
    assert.equal(thread.querySelector('.bot-step'), null)
    globalThis.botEvents.bot({ ...state, debug: true })
    await flush()
    assert.match(thread.querySelector('.bot-step').textContent, /List files.*README[.]md/)
    globalThis.botEvents.bot({ ...state, debug: false })
    await flush()
    assert.equal(thread.querySelector('.bot-step'), null)
    assert.ok(thread.querySelector('.bot-approval'))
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
