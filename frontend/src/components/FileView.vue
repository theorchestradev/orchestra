<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { call, openURL } from '../shared/api'
import ChatMarkdown from './ChatMarkdown.vue'
import { mac, shortcutLabel } from '../shared/platform.js'
import { fileLanguage, renderCode } from '../shared/syntax.js'
import { worktreeName } from '../shared/openIn.js'
import Icon from './Icon.vue'
const props = defineProps({ file: Object, session: Object })
const emit = defineEmits(['close'])
const preview = ref(null),
  error = ref(''),
  mode = ref('preview')
const markdown = computed(() => fileLanguage(props.file.path) === 'markdown')
// Agent-written files are untrusted, so the preview drops media like Chat does and never loads remote images.
const rendered = computed(() => markdown.value && mode.value === 'preview' && preview.value?.content)
const highlighted = computed(() => renderCode(props.file.path, preview.value?.content || 'Empty file.'))
const lineNumbers = computed(() =>
  Array.from({ length: (preview.value?.content || '').split('\n').length }, (_, index) => index + 1),
)
let request = 0,
  timer
async function refresh() {
  const current = ++request
  error.value = ''
  try {
    const result = await call('SessionFiles', props.file.sessionID, props.file.path)
    if (current === request) preview.value = result
  } catch (e) {
    if (current === request) {
      error.value = String(e)
      preview.value = null
    }
  }
}
watch(
  () => props.file.id,
  () => {
    preview.value = null
    refresh()
  },
  { immediate: true },
)
watch([() => props.session?.activity, () => props.session?.running], () => {
  clearTimeout(timer)
  timer = setTimeout(refresh, 400)
})
function keys(event) {
  if (!markdown.value) return
  if ((mac ? event.metaKey : event.ctrlKey) && !event.shiftKey && !event.altKey && event.code === 'KeyE') {
    event.preventDefault()
    mode.value = mode.value === 'preview' ? 'source' : 'preview'
  }
}
// Web links open in the external browser; other targets never navigate the webview.
function linkClick(event) {
  const link = event.target.closest('a')
  if (!link) return
  event.preventDefault()
  if (/^(https?|mailto):/i.test(link.getAttribute('href') || '')) openURL(link.href)
}
onBeforeUnmount(() => {
  request++
  clearTimeout(timer)
})
</script>
<template>
  <section class="session-file-preview" aria-label="File preview" @keydown="keys">
    <header>
      <div class="file-view-title">
        <h2 class="truncate" :title="file.path">{{ file.path }}</h2>
        <span class="muted caption">{{ [worktreeName(session), 'Read-only'].filter(Boolean).join(' · ') }}</span>
      </div>
      <div v-if="markdown" class="scratchpad-mode file-view-mode" role="group" aria-label="Markdown view">
        <button
          v-for="value in ['preview', 'source']"
          :key="value"
          class="icon-button"
          :aria-label="value === 'preview' ? 'Preview' : 'Source'"
          :title="(value === 'preview' ? 'Preview' : 'Source') + ' (' + shortcutLabel('⌘E') + ' toggles)'"
          :aria-pressed="mode === value"
          :class="{ selected: mode === value }"
          @click="mode = value"
        >
          <Icon :name="value === 'preview' ? 'book' : 'note.text'" :size="14" />
        </button>
      </div>
      <button class="icon-button" aria-label="Close file" title="Close file" @click="emit('close')">
        <Icon name="xmark" :size="12" />
      </button>
    </header>
    <div v-if="error" class="diff-empty" role="alert">
      <p>{{ error }}</p>
      <button class="standard-button" @click="refresh">Try Again</button>
    </div>
    <div v-else-if="!preview" class="diff-empty"><span class="spinner" /></div>
    <p v-else-if="preview.message || preview.directory" class="diff-placeholder muted" role="status">
      {{ preview.message || 'This path is now a folder.' }}
    </p>
    <div v-else-if="preview.image" class="file-markdown-scroll markdown">
      <img :src="preview.image" :alt="file.path" />
    </div>
    <div
      v-else-if="rendered"
      class="file-markdown-scroll"
      tabindex="0"
      :aria-label="file.path + ', rendered'"
      @click="linkClick"
      @auxclick.prevent
    >
      <ChatMarkdown :text="rendered" :session-id="file.sessionID" />
    </div>
    <div v-else class="file-code-scroll" tabindex="0" :aria-label="file.path">
      <div class="file-line-numbers" aria-hidden="true">
        <span v-for="number in lineNumbers" :key="number">{{ number }}</span>
      </div>
      <pre><code :class="'language-' + fileLanguage(file.path)" v-html="highlighted"></code></pre>
    </div>
  </section>
</template>
