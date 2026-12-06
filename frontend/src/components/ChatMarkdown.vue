<script setup>
import { computed } from 'vue'
import { renderChatMarkdown } from '../shared/markdown'

const props = defineProps({ text: String })
const html = computed(() => renderChatMarkdown(props.text))
</script>

<template>
  <div class="markdown" v-html="html" />
</template>
