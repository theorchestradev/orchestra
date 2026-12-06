import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { pathToFileURL } from 'node:url'
import { parse, compileScript } from '@vue/compiler-sfc'
import { JSDOM } from 'jsdom'

test('PR shows grouped checks and activity, and copies failure context', async () => {
  const dom = new JSDOM('<div id="root"></div>')
  for (const key of ['window', 'document', 'Element', 'HTMLElement', 'SVGElement']) globalThis[key] = dom.window[key]
  const calls = [],
    copied = [],
    opened = []
  let reply = {
    number: 9,
    url: 'https://github.com/o/r/pull/9',
    title: 'Session work',
    state: 'open',
    branch: 'feature',
    repository: 'o/r',
    checks: [
      { name: 'build', workflow: 'CI', status: 'success', duration: '16m 18s', url: 'https://example.invalid/build' },
      { name: 'tests', workflow: 'CI', status: 'failure', duration: '2m', jobID: 41 },
      { name: 'deploy', status: 'failure', url: 'https://example.invalid/deploy' },
    ],
    reviews: [{ id: 1, state: 'APPROVED', body: '', submitted_at: '2026-10-21T10:00:00Z', user: { login: 'a' } }],
    comments: [],
  }
  globalThis.pullRequestCall = async (method, ...args) => {
    calls.push([method, ...args])
    if (method === 'PullRequestCheckFailure') return 'Check: tests\nLog:\n```\nFAIL\n```'
    if (reply instanceof Error) throw reply
    return structuredClone(reply)
  }
  globalThis.pullRequestCopy = async (text) => copied.push(text)
  globalThis.pullRequestOpen = (url) => opened.push(url)
  const compile = (name) =>
    compileScript(parse(readFileSync(new URL('../src/components/' + name, import.meta.url), 'utf8')).descriptor, {
      id: name,
      inlineTemplate: true,
    }).content
  const dir = mkdtempSync(new URL('../node_modules/.pull-request-test-', import.meta.url))
  writeFileSync(
    dir + '/checks.mjs',
    compile('PullRequestChecks.vue')
      .replace(
        /import \{ copy, openURL \} from ['"]\.\.\/shared\/api['"]/,
        'const copy = (t) => globalThis.pullRequestCopy(t), openURL = (u) => globalThis.pullRequestOpen(u)',
      )
      .replace("'../shared/pullRequest'", JSON.stringify(new URL('../src/shared/pullRequest.js', import.meta.url).href))
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }'),
  )
  writeFileSync(
    dir + '/pullRequest.mjs',
    compile('SessionPullRequest.vue')
      .replace(
        /import \{ call \} from ['"]\.\.\/shared\/api['"]/,
        'const call = (...a) => globalThis.pullRequestCall(...a)',
      )
      .replace(
        /import \{ copy, openURL \} from ['"]\.\.\/shared\/api['"]/,
        'const copy = (t) => globalThis.pullRequestCopy(t), openURL = (u) => globalThis.pullRequestOpen(u)',
      )
      .replace(/import \{ relativeDate \} from ['"]\.\.\/shared\/appearance['"]/, 'const relativeDate = (d) => d')
      .replace(/import \{ sanitize \} from ['"]\.\.\/shared\/markdown['"]/, 'const sanitize = (h) => h')
      .replace("'../shared/pullRequest'", JSON.stringify(new URL('../src/shared/pullRequest.js', import.meta.url).href))
      .replace(/import Avatar from ['"]\.\/Avatar.vue['"]/, 'const Avatar = { render: () => null }')
      .replace(
        /import ConflictNotice from ['"]\.\/ConflictNotice.vue['"]/,
        'const ConflictNotice = globalThis.conflictStub',
      )
      .replace(/import Icon from ['"]\.\/Icon.vue['"]/, 'const Icon = { render: () => null }')
      .replace(/['"]\.\/PullRequestChecks.vue['"]/, "'./checks.mjs'"),
  )
  let app
  try {
    const { createApp, h, ref } = await import('vue')
    globalThis.conflictStub = {
      props: ['conflict'],
      emits: ['resolve'],
      setup:
        (props, { emit }) =>
        () =>
          h(
            'button',
            { class: 'conflict-stub', onClick: () => emit('resolve', { agent: 'codex' }) },
            props.conflict.base,
          ),
    }
    const {
      default: PullRequest,
      loadPullRequest,
      pullRequests,
    } = await import(pathToFileURL(dir + '/pullRequest.mjs').href)
    const session = ref({ id: 'one' })
    const resolved = []
    const flush = () => new Promise((resolve) => setImmediate(resolve))
    app = createApp({
      render: () =>
        h(PullRequest, { session: session.value, onResolve: (conflict, choice) => resolved.push([conflict, choice]) }),
    })
    app.mount('#root')
    await flush()
    assert.deepEqual(calls[0], ['SessionPullRequest', 'one', true])
    const text = () => document.querySelector('.session-pull-request').textContent
    assert.match(text(), /Session work\s*#9/)
    assert.match(text(), /Some checks were not successful/)
    assert.match(text(), /2 failing, 1 successful checks/)
    assert.match(text(), /1 approved/)
    const groups = () => [...document.querySelectorAll('.pr-check-list .pr-group-toggle')].map((b) => b.textContent)
    assert.deepEqual(groups(), ['2 failing checks', '1 successful check'])
    const names = () => [...document.querySelectorAll('.pr-check-name')].map((b) => b.textContent.trim())
    assert.deepEqual(names(), ['testsCI', 'deploy', 'buildCI'])
    document.querySelectorAll('.pr-check-name')[2].click()
    assert.deepEqual(opened, ['https://example.invalid/build'])

    document.querySelector('.pr-check-list .pr-group-toggle').click()
    await flush()
    assert.deepEqual(names(), ['buildCI'])
    document.querySelector('.pr-check-list .pr-group-toggle').click()
    await flush()

    document.querySelector('.pr-copy').click()
    await flush()
    assert.deepEqual(calls.at(-1), ['PullRequestCheckFailure', 'one', 41])
    assert.equal(copied.length, 1)
    assert.match(copied[0], /^Pull request #9: Session work\nhttps:\/\/github.com\/o\/r\/pull\/9\nBranch: feature/)
    assert.match(copied[0], /Check: tests\nLog:/)
    document.querySelector('.pr-copy-all').click()
    await flush()
    assert.match(copied[1], /Check: tests[\s\S]*---\n\nCheck: deploy\nStatus: failure/)
    assert.match(document.querySelector('.pr-copy-all').textContent, /Copied/)
    assert.equal(document.querySelector('.conflict-stub'), null)

    const reference = {
      provider: 'github',
      id: 'repo#9',
      url: 'https://github.com/o/r/pull/9',
      number: 9,
      review: true,
    }
    reply = { ...reply, conflicts: true, baseBranch: 'main', forkWithoutEdits: true, reference }
    session.value = { id: 'conflicted' }
    app._instance.update()
    await flush()
    document.querySelector('.conflict-stub').click()
    assert.deepEqual(resolved, [
      [
        {
          number: 9,
          title: 'Session work',
          url: 'https://github.com/o/r/pull/9',
          base: 'main',
          head: 'feature',
          forkWithoutEdits: true,
          reference,
        },
        { agent: 'codex' },
      ],
    ])

    reply = {
      ...reply,
      pullRequests: [
        { number: 9, title: 'First', state: 'open' },
        { number: 10, title: 'Second', state: 'draft' },
      ],
    }
    session.value = { id: 'multiple' }
    await flush()
    const selector = document.querySelector('select[aria-label="Pull request"]')
    assert.equal(selector.options.length, 2)
    reply = { ...reply, number: 10, title: 'Second', state: 'draft', comments: [], reviews: [] }
    selector.value = '10'
    selector.dispatchEvent(new window.Event('change'))
    await flush()
    assert.deepEqual(calls.at(-1), ['SelectSessionPullRequest', 'multiple', 10])
    assert.match(text(), /Second\s*#10/)
    assert.equal(pullRequests.get('multiple').number, 10)

    reply = { checks: [], branch: 'other', message: 'No pull request for other yet.' }
    session.value = { id: 'two' }
    app._instance.update()
    await flush()
    assert.match(text(), /No pull request for other yet\./)
    assert.equal(pullRequests.get('two').message, 'No pull request for other yet.')

    const originalCall = globalThis.pullRequestCall
    let finishOldRequest
    globalThis.pullRequestCall = () => new Promise((resolve) => (finishOldRequest = resolve))
    const late = loadPullRequest(session.value)
    globalThis.pullRequestCall = originalCall
    reply = { checks: [], branch: 'adopted', message: 'No pull request for the adopted checkout.' }
    session.value = { id: 'two', directoryRevision: 1 }
    await flush()
    finishOldRequest({ number: 42, title: 'Stale pull request', checks: [] })
    await late
    await flush()
    assert.match(text(), /No pull request for the adopted checkout\./)
    assert.equal(pullRequests.has('two'), false)

    reply = new Error('gh: HTTP 500')
    session.value = { id: 'three' }
    app._instance.update()
    await flush()
    assert.match(document.querySelector('[role="alert"]').textContent, /gh: HTTP 500/)
  } finally {
    app?.unmount()
    rmSync(dir, { recursive: true, force: true })
  }
})
