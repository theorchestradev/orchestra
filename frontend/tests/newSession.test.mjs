import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'

test('New Session enables local creation and requires a directory only for remote hosts', async () => {
  const source = readFileSync(new URL('../src/App.vue', import.meta.url), 'utf8')
  const template = source.match(/<button\s+type="submit"[^>]*>\s*Create Session\s*<\/button>/)[0]
  for (const [overrides, disabled] of [
    [{}, false],
    [{ busy: true }, true],
    [{ sessionAgent: '' }, true],
    [{ sessionHost: 'server' }, true],
    [{ sessionHost: 'server', remoteDirectory: '   ' }, true],
    [{ sessionHost: 'server', remoteDirectory: '~/project' }, false],
  ]) {
    const html = await renderToString(
      createSSRApp({
        template,
        data: () => ({ busy: false, sessionAgent: 'claude', sessionHost: '', remoteDirectory: '', ...overrides }),
      }),
    )
    assert.equal(/\sdisabled(?:[\s=>])/.test(html), disabled, JSON.stringify(overrides))
  }
})
