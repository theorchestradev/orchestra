<script setup>
import { computed } from 'vue'
import { renderChatMarkdown } from '../shared/markdown'
import { call } from '../shared/api'

const props = defineProps({ text: String, sessionId: String })
const html = computed(() => renderChatMarkdown(props.text))

async function loadImage(event) {
  const link = event.target.closest('a.chat-image-load')
  if (!link) return
  event.preventDefault()
  event.stopPropagation()
  if (link.getAttribute('aria-busy') === 'true') return
  link.setAttribute('aria-busy', 'true')
  try {
    const path = link.dataset.imagePath || ''
    let src
    if (/^https:\/\//i.test(path)) {
      const url = new URL(path)
      if (url.username || url.password) throw new Error()
      src = url.href
    } else if (props.sessionId && /^(?![a-z][a-z\d+.-]*:|[\\/])/i.test(path)) {
      src = (await call('SessionFiles', props.sessionId, decodeURIComponent(path))).image
    }
    if (!src) throw new Error()
    const image = document.createElement('img')
    image.alt = link.dataset.imageAlt || ''
    image.referrerPolicy = 'no-referrer'
    image.addEventListener(
      'error',
      () => {
        link.textContent = 'Image unavailable. Retry'
        image.replaceWith(link)
      },
      { once: true },
    )
    image.src = src
    link.replaceWith(image)
  } catch {
    link.textContent = 'Image unavailable. Retry'
  } finally {
    link.removeAttribute('aria-busy')
  }
}
</script>

<template>
  <div class="markdown" @click="loadImage" v-html="html" />
</template>
