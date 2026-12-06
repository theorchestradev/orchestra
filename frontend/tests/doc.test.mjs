import test from 'node:test'
import assert from 'node:assert/strict'
import createDOMPurify from 'dompurify'
import { JSDOM } from 'jsdom'
import { changedBlock, changedRange, clampDocSplit, docPrintHTML, docBlocks, docMarkdown } from '../src/shared/doc.js'

const { window } = new JSDOM('')
const purifier = createDOMPurify(window)

// Renders a document the way DocView does: one wrapper per block, remembered as untouched.
function editor(source) {
  const root = window.document.createElement('div'),
    original = new Map(),
    blocks = docBlocks(source, purifier)
  for (const block of blocks) {
    const element = window.document.createElement('div')
    element.innerHTML = block.html
    root.append(element)
    original.set(element, { raw: block.raw, html: element.innerHTML })
  }
  return { root, original, definitions: blocks.definitions }
}

const source = `# RFC: Editor

Intro with a [link][ref] and **bold**.

* star list
* second

| A | B |
|:--|--:|
| 1 | 2 |

[ref]: https://example.com
`

test('an untouched document keeps its Markdown as written', () => {
  const { root, original, definitions } = editor(source)
  assert.equal(
    docMarkdown(root, original, definitions),
    '# RFC: Editor\n\nIntro with a [link][ref] and **bold**.\n\n* star list\n* second\n\n| A | B |\n|:--|--:|\n| 1 | 2 |\n\n[ref]: https://example.com\n',
  )
})

test('only edited blocks are converted from the page', () => {
  const { root, original } = editor(source)
  root.children[1].querySelector('p').innerHTML = 'New <b>bold</b> and <i>italic</i> with <code>a`b</code> and 2*3'
  const markdown = docMarkdown(root, original)
  assert.match(markdown, /^# RFC: Editor\n\nNew \*\*bold\*\* and \*italic\* with ``a`b`` and 2\\\*3\n\n\* star list/)
})

test('converts blocks the user created', () => {
  const root = window.document.createElement('div')
  root.innerHTML =
    '<h2>Goals</h2><div>First line<br>second line<br></div><ul><li><span class="task-mark" aria-checked="true"></span> Done<ul><li>nested</li></ul></li><li><span class="task-mark" aria-checked="false"></span> Next</li></ul><ol start="3"><li>three</li><li>four</li></ol><blockquote><p>quoted</p><p>twice</p></blockquote><pre><code class="language-go">fmt.Println()\n</code></pre><p># not a heading</p><p><br></p><hr>'
  assert.equal(
    docMarkdown(root, new Map()),
    '## Goals\n\nFirst line\\\nsecond line\n\n- [x] Done\n  - nested\n- [ ] Next\n\n3. three\n4. four\n\n> quoted\n>\n> twice\n\n```go\nfmt.Println()\n```\n\n\\# not a heading\n\n---\n',
  )
})

test('round-trips converted Markdown', () => {
  const root = window.document.createElement('div')
  for (const block of docBlocks('Text with `code`, *em*, ~~old~~ and [a](https://a.dev).\n', purifier))
    root.insertAdjacentHTML('beforeend', block.html)
  assert.equal(docMarkdown(root, new Map()), 'Text with `code`, *em*, ~~old~~ and [a](https://a.dev).\n')
})

test('follows the first block the agent changed', () => {
  const before = docBlocks('# T\n\nA\n', purifier)
  assert.equal(changedBlock([], before), -1)
  assert.equal(changedBlock(before, docBlocks('# T\n\nA\n\n## B\n', purifier)), 2)
  assert.equal(changedBlock(before, docBlocks('# T\n\nA!\n', purifier)), 1)
  assert.equal(changedBlock(before, before), -1)
  assert.deepEqual(
    docBlocks('# T\n\n## Part *one*\n', purifier).map((block) => block.heading),
    [
      { depth: 1, text: 'T' },
      { depth: 2, text: 'Part *one*' },
    ],
  )
})

test('keeps the split in range', () => {
  assert.equal(clampDocSplit(0.05), 0.2)
  assert.equal(clampDocSplit(0.5), 0.5)
  assert.equal(clampDocSplit(0.95), 0.8)
})

test('highlights fenced code and keeps its fence when edited', () => {
  const [block] = docBlocks('```go\nfunc main() {}\n```\n', purifier)
  assert.match(block.html, /<code class="hljs language-go">.*<span class="hljs-keyword">func<\/span>/)
  const root = window.document.createElement('div')
  root.innerHTML = block.html
  root.querySelector('.hljs-keyword').textContent = 'fn'
  assert.equal(docMarkdown(root, new Map()), '```go\nfn main() {}\n```\n')
  assert.match(docBlocks('```nope\n<b>x</b>\n```\n', purifier)[0].html, /class="hljs language-nope">&lt;b&gt;x/)
})

test('changedRange spans the blocks the agent added or changed', () => {
  const before = docBlocks('# T\n\nA\n\nZ\n', purifier)
  assert.equal(changedRange([], before), null)
  assert.equal(changedRange(before, before), null)
  assert.deepEqual(changedRange(before, docBlocks('# T\n\nA\n\nB\n\nC\n\nZ\n', purifier)), { start: 2, end: 4 })
  assert.deepEqual(changedRange(before, docBlocks('# T\n\nA!\n\nZ\n', purifier)), { start: 1, end: 2 })
  assert.deepEqual(changedRange(before, docBlocks('# T\n\nA\n\nZ\n\nEnd\n', purifier)), { start: 3, end: 4 })
  // Only removing blocks leaves nothing to show being written.
  assert.equal(changedRange(before, docBlocks('# T\n\nZ\n', purifier)), null)
})

test('docPrintHTML prints the rendered blocks under an escaped title', () => {
  const html = docPrintHTML('Q&A <draft>', docBlocks('# Title\n\n- [x] Done\n', purifier))
  assert.match(html, /<title>Q&amp;A &lt;draft&gt;<\/title>/)
  assert.match(html, /<h1[^>]*>Title<\/h1>/)
  assert.match(html, /task-mark[^>]*aria-checked="true"/)
})
