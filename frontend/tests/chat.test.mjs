import test from 'node:test'
import assert from 'node:assert/strict'
import { JSDOM } from 'jsdom'
import createDOMPurify from 'dompurify'
import { renderChatMarkdown } from '../src/shared/markdown.js'
import { applyChatUpdate } from '../src/shared/chat.js'

test('chat reconciles a snapshot with buffered streaming updates without duplicates', () => {
  let state = { revision: -1, messages: [], ready: false, busy: false }
  const first = { id: 'a', role: 'assistant', text: 'Hel' }
  state = applyChatUpdate(state, { revision: 2, messages: [first], ready: true, busy: true })
  state = applyChatUpdate(state, { revision: 1, message: { ...first, text: 'H' } })
  assert.equal(state.messages[0].text, 'Hel')
  const earlier = state
  state = applyChatUpdate(state, { revision: 3, message: { ...first, text: 'Hello' }, ready: true, busy: true })
  assert.equal(state.messages.length, 1)
  assert.equal(state.messages[0].text, 'Hello')
  assert.equal(earlier.messages[0].text, 'Hel')
  state = applyChatUpdate(state, {
    revision: 4,
    message: { id: 'p', role: 'permission', status: 'pending' },
    busy: true,
  })
  assert.equal(state.messages.length, 2)
  state = applyChatUpdate(state, {
    revision: 5,
    message: { id: 'p', role: 'permission', status: 'answered' },
    busy: false,
  })
  assert.equal(state.messages.length, 2)
  assert.equal(state.messages[1].status, 'answered')
  assert.equal(state.busy, false)
})

test('history eviction applies to an attached chat', () => {
  const state = { revision: 3, messages: [{ id: 'old' }, { id: 'current' }] }
  const update = { revision: 4, message: { id: 'new' }, dropped: ['old'] }
  assert.deepEqual(
    applyChatUpdate(state, update).messages.map(({ id }) => id),
    ['current', 'new'],
  )
})

test('rebuilt history replaces the records a chat showed before it', () => {
  // The view attached before the agent was ready, then the history rebuilt from the transcript arrives.
  let state = { revision: -1, messages: [], ready: false, busy: false }
  state = applyChatUpdate(state, { revision: 1, messages: [{ id: 'u1', text: 'Saved' }], ready: false })
  state = applyChatUpdate(state, {
    revision: 2,
    messages: [
      { id: 'u1', text: 'From the CLI' },
      { id: 'a1', text: 'CLI reply' },
    ],
  })
  state = applyChatUpdate(state, { revision: 3, messages: null, ready: true })
  assert.deepEqual(
    state.messages.map(({ text }) => text),
    ['From the CLI', 'CLI reply'],
  )
})

test('agent Markdown renders code without remote media or executable HTML', () => {
  const { window } = new JSDOM('')
  const purifier = createDOMPurify(window)
  const input =
    '[Open](https://example.invalid) ![tracking](https://example.invalid/image) <input><script>alert(1)</script>'
  const rendered = renderChatMarkdown(input, purifier)
  assert.match(rendered, /<a href="https:\/\/example.invalid">Open<\/a>/)
  assert.doesNotMatch(rendered, /<(img|input|script)/)
  assert.match(renderChatMarkdown('    fmt.Println(1)', purifier), /<pre><code>fmt\.Println\(1\)/)
  window.close()
})

test('chat renders a LaTeX determinant as display math while code stays literal', () => {
  const { window } = new JSDOM('')
  const purifier = createDOMPurify(window)
  const determinant = String.raw`$$
\begin{vmatrix}
1 & 2 & -3 & 4 \\
0 & 1 & 0 & 0 \\
0 & 9 & 2 & 0 \\
0 & -10 & 5 & 5
\end{vmatrix}
$$`
  const rendered = renderChatMarkdown(
    `${determinant}\n\nInline: \`$x^2$\` and:\n\n\`\`\`tex\n$$y^2$$\n\`\`\``,
    purifier,
  )
  assert.match(rendered, /<math[^>]*display="block"/)
  assert.match(rendered, /<mtable>/)
  assert.equal((rendered.match(/<mtr>/g) || []).length, 4)
  assert.equal((rendered.match(/<mtd>/g) || []).length, 16)
  assert.match(rendered, /<mo>-<\/mo>/)
  assert.match(rendered, /<code>\$x\^2\$<\/code>/)
  assert.match(rendered, /<pre><code class="language-tex">\$\$y\^2\$\$\n<\/code><\/pre>/)
  window.close()
})

test('chat keeps prices and shell variables as text but renders inline math', () => {
  const { window } = new JSDOM('')
  const purifier = createDOMPurify(window)
  for (const text of ['It costs $5 a month and $10 a year.', 'Export $PATH and then echo $HOME.']) {
    assert.doesNotMatch(renderChatMarkdown(text, purifier), /<math/)
  }
  assert.match(renderChatMarkdown('Area is $x^2$ here.', purifier), /<math[^>]*display="inline"/)
  window.close()
})

test('chat lists attached files after the message', async () => {
  const { withAttachments, fileName } = await import('../src/shared/chat.js')
  assert.equal(withAttachments('Hi', []), 'Hi')
  assert.equal(withAttachments('Look', ['/a/b.png', '/c d.txt']), 'Look\n\nAttached files:\n- /a/b.png\n- /c d.txt')
  assert.equal(withAttachments('  ', ['/a/b.png']), 'Attached files:\n- /a/b.png')
  assert.equal(fileName('/a/b.png'), 'b.png')
})

test('chat pastes clipboard images as attachments and leaves text alone', async () => {
  const { pastedImages, base64 } = await import('../src/shared/chat.js')
  const png = new Blob([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], { type: 'image/png' })
  const text = new Blob(['hello'], { type: 'text/plain' })
  assert.deepEqual(pastedImages({ files: [text, png] }), [png])
  assert.deepEqual(pastedImages({ files: [] }), [])
  assert.deepEqual(pastedImages(null), [])
  assert.equal(await base64(png), 'iVBORw==')
  const large = new Uint8Array(0x8000 * 2 + 3).map((_, i) => i % 256)
  assert.equal(await base64(new Blob([large])), Buffer.from(large).toString('base64'))
})

test('sent messages show their attached files apart from the text', async () => {
  const { withAttachments, splitAttachments, isImagePath } = await import('../src/shared/chat.js')
  const files = ['/a/b.png', '/c d.txt']
  assert.deepEqual(splitAttachments(withAttachments('Look\n\nhere', files)), { text: 'Look\n\nhere', paths: files })
  assert.deepEqual(splitAttachments(withAttachments('', files)), { text: '', paths: files })
  assert.deepEqual(splitAttachments('Attached files: none'), { text: 'Attached files: none', paths: [] })
  assert.deepEqual(splitAttachments('Hi'), { text: 'Hi', paths: [] })
  assert.ok(isImagePath('/x/Shot.JPEG') && !isImagePath('/x/notes.txt'))
})
