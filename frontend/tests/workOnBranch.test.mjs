import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { parse, compileScript } from '@vue/compiler-sfc'
import { JSDOM } from 'jsdom'

test('Work on previews the session branch and folder, and passes a typed branch', async () => {
  const dom = new JSDOM('<div class="app-shell"><div id="root"></div></div>')
  for (const key of ['window', 'document', 'Element', 'HTMLElement', 'SVGElement']) globalThis[key] = dom.window[key]
  globalThis.innerWidth = 900
  globalThis.innerHeight = 650
  const { descriptor } = parse(readFileSync(new URL('../src/components/WorkOnButton.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'work-on-branch-test', inlineTemplate: true })
  const dir = mkdtempSync(new URL('../node_modules/.work-on-branch-test-', import.meta.url))
  writeFileSync(
    dir + '/component.mjs',
    script.content
      .replace(
        /import \{ call \} from ['"]\.\.\/shared\/api['"]/,
        'const call = (...args) => globalThis.branchCall(...args)',
      )
      .replace(
        /import \{ agents \} from ['"]\.\.\/shared\/appearance['"]/,
        'const agents = [{ id: "codex", name: "Codex" }]',
      )
      .replace(
        /import \{ modelEfforts, effortLabel \} from ['"]\.\.\/shared\/workItems['"]/,
        'const modelEfforts = () => []; const effortLabel = e => e',
      )
      .replace(/import \{ findProfile \} from ['"]\.\.\/shared\/profiles['"]/, 'const findProfile = () => null')
      .replace(
        /import \{ launchOptions \} from ['"]\.\.\/shared\/agentModels['"]/,
        'const launchOptions = (...args) => globalThis.branchCall("AgentLaunchOptions", ...args)',
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }'),
  )
  let app
  try {
    const { createApp, h, nextTick } = await import('vue')
    const calls = [],
      emitted = []
    const workItem = { provider: 'linear', id: 'uuid', identifier: 'ENG-1', title: 'Fix' }
    globalThis.branchCall = async (method, ...args) => {
      if (method !== 'NewSessionBranch') return { models: [] }
      calls.push(args)
      return args[5] === 'taken'
        ? { branch: 'taken', error: 'The branch taken already exists. Choose another name.' }
        : { branch: args[5] || 'leo/eng-1-fix', folder: 'leo-eng-1-fix', directory: '/w/leo-eng-1-fix' }
    }
    const { default: WorkOnButton } = await import(pathToFileURL(dir + '/component.mjs').href)
    app = createApp({
      render: () =>
        h(WorkOnButton, {
          label: 'Work on',
          defaultAgent: 'codex',
          visible: true,
          repositoryId: 'app',
          session: { workspaceID: 'w', name: 'ENG-1 Fix', workItem },
          onWork: (choice) => emitted.push(choice),
        }),
    })
    app.mount('#root')
    const settle = async () => {
      for (let i = 0; i < 3; i++) {
        await nextTick()
        await new Promise((resolve) => setTimeout(resolve, 200))
      }
    }
    document.querySelector('.split-toggle').click()
    await settle()
    const input = document.querySelector('input[aria-describedby="work-on-branch-preview"]')
    assert.equal(input.placeholder, 'leo/eng-1-fix')
    assert.equal(document.getElementById('work-on-branch-preview').querySelector('code').title, '/w/leo-eng-1-fix')
    assert.deepEqual(calls.at(-1), ['w', 'app', 'codex', 'ENG-1 Fix', workItem, ''])
    input.value = 'taken'
    input.dispatchEvent(new dom.window.Event('input'))
    await settle()
    assert.match(document.getElementById('work-on-branch-preview').textContent, /already exists/)
    assert.equal(document.querySelector('button[type="submit"]').disabled, true)
    input.value = ' feat/eng-1 '
    input.dispatchEvent(new dom.window.Event('input'))
    await settle()
    document.querySelector('form').dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }))
    await settle()
    assert.deepEqual(emitted, [{ agent: 'codex', model: '', effort: '', profileID: '', branch: 'feat/eng-1' }])
  } finally {
    app?.unmount()
    rmSync(dir, { recursive: true, force: true })
  }
})
