<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { call } from '../shared/api'
import { changedBlock, clampDocSplit, docBlocks, docMarkdown, maxDocSplit, minDocSplit } from '../shared/doc.js'
import Icon from './Icon.vue'
// split is the terminal's share of the row; the document takes the rest. agent names the
// session's agent on the block it wrote last.
const props = defineProps({ session: Object, visible: Boolean, split: Number, agent: String })
const emit = defineEmits(['resize', 'resized', 'error'])
const editor = ref(null),
  root = ref(null),
  error = ref(''),
  message = ref(''),
  loaded = ref(false),
  blocks = ref([]),
  outlineOpen = ref(false),
  // Saving, Saved or empty, for the header's status.
  status = ref(''),
  blockStyle = ref('p')
// source is the file as last read or saved; edits are saved against it so an agent's change
// made meanwhile is never overwritten.
let source = null,
  original = new Map(),
  dirty = false,
  saving = null,
  saveTimer,
  pollTimer,
  request = 0
const outline = computed(() =>
  blocks.value.map((block, index) => ({ ...block.heading, index })).filter((heading) => heading.depth),
)

// The caret as its block and the text before it there, so it survives the blocks being rebuilt.
function caret() {
  const selection = getSelection()
  if (!selection.rangeCount || !editor.value.contains(selection.anchorNode)) return null
  const range = selection.getRangeAt(0)
  const block = [...editor.value.children].findIndex((child) => child.contains(range.startContainer))
  if (block < 0) return null
  const before = document.createRange()
  before.selectNodeContents(editor.value.children[block])
  before.setEnd(range.startContainer, range.startOffset)
  return { block, offset: before.toString().length }
}
function restoreCaret(position) {
  const block = position && editor.value.children[Math.min(position.block, editor.value.children.length - 1)]
  if (!block) return
  const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT)
  let offset = position.offset,
    node
  while ((node = walker.nextNode())) {
    if (offset <= node.length) break
    offset -= node.length
  }
  const range = document.createRange()
  if (node) range.setStart(node, offset)
  else range.selectNodeContents(block)
  range.collapse(true)
  getSelection().removeAllRanges()
  getSelection().addRange(range)
}

// Each block gets its own wrapper, remembered with the HTML it was rendered with, so saving
// keeps the Markdown of every block the user did not touch.
function render(next) {
  const position = document.activeElement === editor.value ? caret() : null
  original = new Map()
  editor.value.replaceChildren(
    ...next.map((block) => {
      const element = document.createElement('div')
      element.className = 'doc-block'
      element.innerHTML = block.html
      for (const mark of element.querySelectorAll('.task-mark')) {
        mark.removeAttribute('aria-disabled')
        mark.setAttribute('contenteditable', 'false')
      }
      original.set(element, { raw: block.raw, html: element.innerHTML })
      return element
    }),
  )
  if (position) restoreCaret(position)
}

// Agents write during a turn, so the document is read again while it is on screen.
async function refresh() {
  const id = ++request
  try {
    const file = await call('SessionFiles', props.session.id, props.session.doc)
    if (id !== request) return
    error.value = ''
    message.value = file.message
    // Unsaved edits win until they are saved; a save against an older file is refused.
    if (file.message || file.content === source || dirty || saving) return
    const next = docBlocks(file.content)
    const changed = source === null ? -1 : changedBlock(blocks.value, next)
    source = file.content
    blocks.value = next
    await nextTick()
    render(next)
    // Follow the agent: mark the block it just wrote and keep it in view.
    if (changed >= 0) {
      const element = editor.value.children[changed]
      element?.classList.add('doc-agent')
      element?.setAttribute('data-agent', props.agent)
      if (document.activeElement !== editor.value) element?.scrollIntoView({ block: 'nearest' })
    }
  } catch (e) {
    if (id === request) error.value = String(e)
  } finally {
    if (id === request) loaded.value = true
  }
}
function schedule() {
  clearTimeout(pollTimer)
  if (props.visible) pollTimer = setTimeout(() => refresh().finally(schedule), 1000)
}
watch(
  () => [props.session.id, props.visible],
  ([, visible]) => {
    if (visible) refresh().finally(schedule)
    else {
      clearTimeout(pollTimer)
      save()
    }
  },
  { immediate: true },
)

function edited() {
  dirty = true
  status.value = ''
  for (const element of editor.value.querySelectorAll('.doc-agent')) element.classList.remove('doc-agent')
  clearTimeout(saveTimer)
  saveTimer = setTimeout(save, 600)
}
async function save() {
  clearTimeout(saveTimer)
  if (!dirty || saving || !editor.value) return saving
  dirty = false
  const content = docMarkdown(editor.value, original, blocks.value.definitions)
  if (content === source) return
  status.value = 'Saving…'
  saving = call('WriteDoc', props.session.id, content, source)
    .then(() => {
      // The page stays as edited; the blocks follow the file so the outline updates and the
      // agent's next change is found against the user's version.
      source = content
      blocks.value = docBlocks(content)
      status.value = 'Saved'
    })
    .catch((e) => {
      // The file changed under the edit: show what is there now.
      emit('error', String(e))
      status.value = ''
      source = null
    })
    .finally(() => {
      saving = null
      if (dirty) save()
      else if (source === null) refresh()
    })
  return saving
}

// Pasted text arrives as plain text, so another app's markup never reaches the document.
function paste(event) {
  event.preventDefault()
  document.execCommand('insertText', false, event.clipboardData.getData('text/plain'))
}
function toggleTask(event) {
  const mark = event.target.closest('.task-mark')
  if (!mark) return
  event.preventDefault()
  mark.setAttribute('aria-checked', String(mark.getAttribute('aria-checked') !== 'true'))
  edited()
}

// Toolbar actions edit the selection in place; the buttons keep focus in the editor.
const currentElement = () => {
  const node = getSelection().anchorNode
  return editor.value?.contains(node) ? (node.nodeType === 1 ? node : node.parentElement) : null
}
function format(command, value) {
  editor.value.focus()
  document.execCommand(command, false, value)
  edited()
  updateStyle()
}
function setStyle(tag) {
  editor.value.focus()
  restoreCaret(styleCaret)
  format('formatBlock', `<${tag}>`)
}
function inlineCode() {
  const text = getSelection().toString()
  if (!text) return
  const code = document.createElement('code')
  code.textContent = text
  format('insertHTML', code.outerHTML)
}
function checklist() {
  if (!currentElement()?.closest('ul')) format('insertUnorderedList')
  const list = currentElement()?.closest('ul')
  if (!list) return
  for (const item of list.children) {
    if (item.tagName !== 'LI' || item.querySelector(':scope > .task-mark')) continue
    const mark = document.createElement('span')
    mark.className = 'task-mark'
    mark.setAttribute('role', 'checkbox')
    mark.setAttribute('aria-checked', 'false')
    mark.setAttribute('contenteditable', 'false')
    item.prepend(mark, ' ')
  }
  edited()
}
let styleCaret = null
function updateStyle() {
  const block = currentElement()?.closest('h1, h2, h3, h4, h5, h6, blockquote, p, li')
  blockStyle.value = block && /^H[1-3]$/.test(block.tagName) ? block.tagName.toLowerCase() : 'p'
  styleCaret = caret()
}
function shortcut(event) {
  if (!(event.metaKey || event.ctrlKey) || event.altKey) return
  const command = { b: 'bold', i: 'italic' }[event.key.toLowerCase()]
  if (!command || event.shiftKey) return
  event.preventDefault()
  format(command)
}
function jump(index) {
  editor.value.children[index]?.scrollIntoView({ block: 'start', behavior: 'smooth' })
}

// The divider sets the terminal's share of the row.
let dragCleanup
function drag() {
  const row = root.value.parentElement.getBoundingClientRect()
  const move = (e) => emit('resize', { docSplit: clampDocSplit((e.clientX - row.left) / row.width) })
  const stop = () => {
    removeEventListener('pointermove', move)
    removeEventListener('pointerup', stop)
    dragCleanup = null
    emit('resized')
  }
  addEventListener('pointermove', move)
  addEventListener('pointerup', stop)
  dragCleanup = stop
}
function resizeKeys(event) {
  const step = event.shiftKey ? 0.08 : 0.02
  const next = {
    ArrowLeft: props.split - step,
    ArrowRight: props.split + step,
    Home: minDocSplit,
    End: maxDocSplit,
  }[event.key]
  if (next === undefined) return
  event.preventDefault()
  emit('resize', { docSplit: clampDocSplit(next) })
  emit('resized')
}
onBeforeUnmount(() => {
  save()
  request++
  clearTimeout(pollTimer)
  dragCleanup?.()
})
</script>
<template>
  <section ref="root" class="doc-view" aria-label="Document" :style="{ flexBasis: (1 - split) * 100 + '%' }">
    <div
      class="diff-resizer"
      role="separator"
      tabindex="0"
      aria-label="Resize terminal and document"
      aria-orientation="vertical"
      :aria-valuenow="Math.round(split * 100)"
      :aria-valuemin="minDocSplit * 100"
      :aria-valuemax="maxDocSplit * 100"
      @pointerdown.prevent="drag"
      @keydown="resizeKeys"
    />
    <header class="doc-header">
      <button
        class="icon-button"
        :class="{ selected: outlineOpen }"
        :aria-pressed="outlineOpen"
        aria-label="Outline"
        title="Outline"
        :disabled="!outline.length"
        @click="outlineOpen = !outlineOpen"
      >
        <Icon name="list.outline" :size="14" />
      </button>
      <h2 class="truncate">{{ session.name }}</h2>
      <span class="muted caption truncate" :title="session.doc">{{ session.doc }}</span>
      <span class="spacer" />
      <span class="muted caption" role="status">{{ status }}</span>
    </header>
    <div v-if="error" class="diff-empty" role="alert">
      <p>{{ error }}</p>
      <button class="standard-button" @click="refresh">Try Again</button>
    </div>
    <div v-else-if="message" class="diff-empty" role="status">
      <p>{{ message }}</p>
    </div>
    <div v-show="!error && !message" class="doc-body">
      <nav v-if="outlineOpen && outline.length" class="doc-outline" aria-label="Outline">
        <button
          v-for="heading in outline"
          :key="heading.index"
          class="truncate"
          :style="{ paddingLeft: 8 + (heading.depth - 1) * 12 + 'px' }"
          :title="heading.text"
          @click="jump(heading.index)"
        >
          {{ heading.text }}
        </button>
      </nav>
      <div class="doc-scroll">
        <span v-if="!loaded" class="spinner" />
        <div
          ref="editor"
          class="markdown doc-editor"
          contenteditable="true"
          role="textbox"
          aria-multiline="true"
          :aria-label="session.name"
          spellcheck="true"
          @input="edited"
          @blur="save"
          @paste="paste"
          @mousedown="toggleTask"
          @keydown="shortcut"
          @keyup="updateStyle"
          @mouseup="updateStyle"
        />
      </div>
      <div class="doc-toolbar" role="toolbar" aria-label="Formatting">
        <div class="theme-select general-select doc-style">
          <select
            aria-label="Text style"
            :value="blockStyle"
            @mousedown="updateStyle"
            @change="setStyle($event.target.value)"
          >
            <option value="p">Text</option>
            <option value="h1">Heading 1</option>
            <option value="h2">Heading 2</option>
            <option value="h3">Heading 3</option></select
          ><Icon name="chevron.up.chevron.down" :size="10" />
        </div>
        <button class="icon-button" aria-label="Bold" title="Bold (⌘B)" @mousedown.prevent @click="format('bold')">
          <Icon name="bold" :size="14" /></button
        ><button
          class="icon-button"
          aria-label="Italic"
          title="Italic (⌘I)"
          @mousedown.prevent
          @click="format('italic')"
        >
          <Icon name="italic" :size="14" /></button
        ><button class="icon-button" aria-label="Code" title="Code" @mousedown.prevent @click="inlineCode">
          <Icon name="chevron.left.forwardslash.chevron.right" :size="14" /></button
        ><span class="doc-toolbar-rule" /><button
          class="icon-button"
          aria-label="Bulleted List"
          title="Bulleted List"
          @mousedown.prevent
          @click="format('insertUnorderedList')"
        >
          <Icon name="list.bullet" :size="14" /></button
        ><button
          class="icon-button"
          aria-label="Numbered List"
          title="Numbered List"
          @mousedown.prevent
          @click="format('insertOrderedList')"
        >
          <Icon name="list.number" :size="14" /></button
        ><button class="icon-button" aria-label="Checklist" title="Checklist" @mousedown.prevent @click="checklist">
          <Icon name="checklist" :size="14" /></button
        ><button
          class="icon-button"
          aria-label="Quote"
          title="Quote"
          @mousedown.prevent
          @click="format('formatBlock', '<blockquote>')"
        >
          <Icon name="text.quote" :size="14" />
        </button>
      </div>
    </div>
  </section>
</template>
