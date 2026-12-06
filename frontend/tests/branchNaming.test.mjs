import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { parse, compileScript } from '@vue/compiler-sfc'
import { JSDOM } from 'jsdom'
import { branchFormatName, branchNamingUses } from '../src/shared/branchNaming.js'

test('branch formats name their fields', () => {
  assert.equal(branchFormatName(), 'Orchestra Default')
  assert.equal(branchFormatName('username'), 'Username/Identifier-Title')
  assert.equal(branchNamingUses({ format: 'username' }, 'username'), true)
  assert.equal(branchNamingUses({ format: 'username' }, 'type'), false)
  assert.equal(branchNamingUses({ format: 'custom', template: '{type}/{title}' }, 'type'), true)
  assert.equal(branchNamingUses({}, 'username'), false)
})

async function mount(props) {
  const dom = new JSDOM('<div id="root"></div>')
  for (const key of ['window', 'document', 'Element', 'HTMLElement', 'SVGElement']) globalThis[key] = dom.window[key]
  const { descriptor } = parse(readFileSync(new URL('../src/components/BranchNaming.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'branch-naming-test', inlineTemplate: true })
  const dir = mkdtempSync(new URL('../node_modules/.branch-naming-test-', import.meta.url))
  writeFileSync(
    dir + '/component.mjs',
    script.content
      .replace(
        /import \{ call \} from ['"]\.\.\/shared\/api['"]/,
        'const call = (...args) => globalThis.branchCall(...args)',
      )
      .replace(
        /from ['"]\.\.\/shared\/branchNaming['"]/,
        `from '${new URL('../src/shared/branchNaming.js', import.meta.url).href}'`,
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }'),
  )
  const { createApp, h, nextTick, reactive } = await import('vue')
  const calls = [],
    changes = []
  globalThis.branchCall = async (method, naming) => {
    calls.push(naming)
    return naming.format === 'custom' && !naming.template.includes('{title}')
      ? { error: 'Include {identifier} or {title} so each session gets its own branch.', examples: [] }
      : { examples: [{ label: 'Linear issue ENG-123', branch: 'b/' + (naming.format || 'default'), folder: 'f' }] }
  }
  const { default: BranchNaming } = await import(pathToFileURL(dir + '/component.mjs').href)
  const state = reactive(props)
  const app = createApp({ render: () => h(BranchNaming, { ...state, onChange: (value) => changes.push(value) }) })
  app.mount('#root')
  const settle = async () => {
    for (let i = 0; i < 3; i++) {
      await nextTick()
      await new Promise((resolve) => setTimeout(resolve, 0))
    }
  }
  await settle()
  const cleanup = () => {
    app.unmount()
    rmSync(dir, { recursive: true, force: true })
  }
  return { dom, state, calls, changes, settle, cleanup }
}

test('Branch Naming previews drafts and saves only valid formats', async () => {
  const { dom, calls, changes, settle, cleanup } = await mount({ naming: {} })
  try {
    const select = document.querySelector('select')
    assert.equal(select.getAttribute('aria-describedby'), 'branch-naming-description')
    assert.equal(document.querySelector('option[value="inherit"]'), null)
    assert.match(document.querySelector('dd').textContent, /b\/default/)
    select.value = 'custom'
    select.dispatchEvent(new dom.window.Event('change'))
    await settle()
    assert.deepEqual(changes.at(-1), {
      format: 'custom',
      template: '{username}/{identifier}-{title}',
      username: undefined,
      type: undefined,
    })
    assert.ok(document.getElementById('branch-naming-username'))
    const template = document.getElementById('branch-naming-template')
    template.value = '{username}/'
    template.dispatchEvent(new dom.window.Event('input'))
    await settle()
    assert.match(document.querySelector('[role="alert"]').textContent, /Include \{identifier\}/)
    assert.equal(template.getAttribute('aria-invalid'), 'true')
    const saved = changes.length
    template.dispatchEvent(new dom.window.Event('change'))
    await settle()
    assert.equal(changes.length, saved, 'an invalid format was saved')
    assert.equal(calls.at(-1).template, '{username}/')
  } finally {
    cleanup()
  }
})

test('a workspace inherits the global format until it overrides it, and can return to it', async () => {
  const { dom, state, changes, settle, cleanup } = await mount({
    id: 'workspace-branch',
    naming: null,
    inherited: { format: 'username', username: 'leo' },
  })
  try {
    const select = document.querySelector('select')
    assert.equal(select.value, 'inherit')
    assert.match(
      document.querySelector('option[value="inherit"]').textContent,
      /Use Default \(Username\/Identifier-Title\)/,
    )
    assert.equal(document.getElementById('workspace-branch-username'), null)
    assert.match(document.querySelector('dd').textContent, /b\/username/)
    select.value = 'type'
    select.dispatchEvent(new dom.window.Event('change'))
    await settle()
    assert.deepEqual(changes.at(-1), { format: 'type', template: '', username: 'leo', type: undefined })
    state.naming = changes.at(-1)
    await settle()
    assert.ok(document.getElementById('workspace-branch-type'))
    select.value = 'inherit'
    select.dispatchEvent(new dom.window.Event('change'))
    await settle()
    assert.equal(changes.at(-1), null)
  } finally {
    cleanup()
  }
})
