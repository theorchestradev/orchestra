import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { parse, compileScript } from '@vue/compiler-sfc'
import { JSDOM } from 'jsdom'

test('workspace Linear and Jira forms route credentials and sources through their own workspace', async () => {
  const dom = new JSDOM('<div id="root"></div>')
  const globals = ['window', 'document', 'Document', 'Element', 'HTMLElement', 'SVGElement']
  for (const key of globals) globalThis[key] = dom.window[key]
  const { descriptor } = parse(readFileSync(new URL('../src/components/WorkspaceSources.vue', import.meta.url), 'utf8'))
  const script = compileScript(descriptor, { id: 'workspace-sources-test', inlineTemplate: true })
  const dir = mkdtempSync(new URL('../node_modules/.workspace-sources-', import.meta.url))
  writeFileSync(
    dir + '/component.mjs',
    script.content
      .replace(
        /import \{ call, openURL \} from ['"]\.\.\/shared\/api['"]/,
        'const call = (...args) => globalThis.linearCall(...args); const openURL = () => {}',
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }')
      .replace(
        /['"]\.\.\/shared\/workItems['"]/,
        JSON.stringify(new URL('../src/shared/workItems.js', import.meta.url).href),
      ),
  )
  const calls = []
  globalThis.linearCall = async (method, workspace, value, shown) => {
    calls.push([method, workspace, value, shown])
    if (method === 'LinearAccount') return {}
    if (method === 'ConnectLinear') return { id: 'account', name: 'Account' }
    if (method === 'LinearChoices') return value ? [] : [{ id: 'team', name: 'Team' }]
    if (method === 'SaveLinearSource') return { workspaces: [] }
    if (method === 'JiraAccount') return {}
    if (method === 'ConnectJira') return { id: 'jira', name: 'Account', site: 'acme.atlassian.net' }
    if (method === 'JiraProjects') return [{ id: 'ENG', name: 'Engineering' }]
    if (method === 'SaveJiraSource') return { workspaces: [] }
  }
  let app
  try {
    const { createApp, h, nextTick } = await import('vue')
    const { default: View } = await import(pathToFileURL(dir + '/component.mjs').href)
    const workspace = {
      id: 'workspace-a',
      name: 'Client',
      repositories: [],
      linearSources: [],
      sources: [
        { id: 'github:issues:r', provider: 'github', kind: 'workItems', name: 'o/r' },
        { id: 'github:pulls:r', provider: 'github', kind: 'reviews', name: 'o/r', hidden: true },
      ],
    }
    app = createApp({ render: () => h(View, { workspace }) })
    app.mount('#root')
    const settle = async () => {
      await nextTick()
      await new Promise((r) => setTimeout(r, 0))
      await nextTick()
    }
    await settle()
    assert.deepEqual(
      Array.from(document.querySelectorAll('h3'), (h) => h.textContent),
      ['Work Items', 'Reviews'],
    )
    const linearForm = () => document.querySelector('form:not(.jira-form)')
    const jiraForm = () => document.querySelector('form.jira-form')
    const type = (input, value) => {
      input.value = value
      input.dispatchEvent(new dom.window.Event('input', { bubbles: true }))
    }
    // Jira connects with the site, email and token, then adds a source for a project.
    const [site, email, token] = jiraForm().querySelectorAll('input')
    type(site, 'acme')
    type(email, 'me@acme.dev')
    type(token, 'jira-token')
    jiraForm().dispatchEvent(new dom.window.Event('submit', { cancelable: true }))
    await settle()
    assert.ok(
      calls.some(
        ([method, id, value, shown]) =>
          method === 'ConnectJira' && id === workspace.id && value === 'acme' && shown === 'me@acme.dev',
      ),
    )
    const project = jiraForm().querySelector('select')
    project.value = 'ENG'
    project.dispatchEvent(new dom.window.Event('change', { bubbles: true }))
    type(jiraForm().querySelector('input'), 'assignee = currentUser()')
    await settle()
    jiraForm().dispatchEvent(new dom.window.Event('submit', { cancelable: true }))
    await settle()
    assert.ok(
      calls.some(
        ([method, id, source]) =>
          method === 'SaveJiraSource' &&
          id === workspace.id &&
          source.projectKey === 'ENG' &&
          source.jql === 'assignee = currentUser()',
      ),
    )
    assert.equal(jiraForm(), null)
    type(linearForm().querySelector('input[type="password"]'), 'test-key')
    linearForm().dispatchEvent(new dom.window.Event('submit', { cancelable: true }))
    await settle()
    assert.ok(
      calls.some(([method, id, key]) => method === 'ConnectLinear' && id === workspace.id && key === 'test-key'),
    )
    const select = linearForm().querySelector('select')
    select.value = 'team'
    select.dispatchEvent(new dom.window.Event('change', { bubbles: true }))
    await settle()
    linearForm().dispatchEvent(new dom.window.Event('submit', { cancelable: true }))
    await settle()
    assert.ok(
      calls.some(
        ([method, id, source]) => method === 'SaveLinearSource' && id === workspace.id && source.teamID === 'team',
      ),
    )
    // Saving closes the source form; it opens again only to add another source.
    const addButton = () =>
      Array.from(document.querySelectorAll('button')).find((b) => b.textContent.trim() === 'Add Linear Source')
    assert.equal(linearForm(), null)
    addButton().click()
    await settle()
    assert.ok(linearForm().querySelector('select'))
    Array.from(document.querySelectorAll('button'))
      .find((b) => b.textContent.includes('Cancel'))
      .click()
    await settle()
    assert.equal(linearForm(), null)
    assert.ok(addButton())
    Array.from(document.querySelectorAll('button'))
      .find((b) => b.textContent.includes('Disconnect'))
      .click()
    await settle()
    assert.ok(calls.some(([method, id]) => method === 'DisconnectLinear' && id === workspace.id))
    assert.ok(linearForm().querySelector('input[type="password"]'))
    // Each source has its own switch, which shows or hides it by ID.
    const switches = document.querySelectorAll('[role="switch"]')
    assert.deepEqual(
      Array.from(switches, (s) => s.getAttribute('aria-checked')),
      ['true', 'false'],
    )
    switches[0].click()
    switches[1].click()
    await settle()
    assert.ok(calls.some((c) => c[0] === 'ShowWorkspaceSource' && c[2] === 'github:issues:r' && c[3] === false))
    assert.ok(calls.some((c) => c[0] === 'ShowWorkspaceSource' && c[2] === 'github:pulls:r' && c[3] === true))
    assert.ok(calls.every(([, id]) => id === workspace.id))
  } finally {
    app?.unmount()
    dom.window.close()
    rmSync(dir, { recursive: true, force: true })
    delete globalThis.linearCall
    for (const key of globals) delete globalThis[key]
  }
})
