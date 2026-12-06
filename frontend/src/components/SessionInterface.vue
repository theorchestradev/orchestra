<script setup>
import { computed } from 'vue'
import { supportsChat } from '../shared/chat'
const props = defineProps({ session: Object, busy: Boolean })
const emit = defineEmits(['mode'])
const next = computed(() => (props.session.interfaceMode === 'chat' ? 'cli' : 'chat'))
const label = computed(() => (next.value === 'chat' ? 'Switch to Chat' : 'Switch to CLI'))
// Switching resumes the same conversation, so a launched session needs the agent's conversation ID.
const unavailable = computed(() => props.session.hasLaunched && !props.session.agentSessionID)
const hint = computed(() =>
  unavailable.value
    ? 'Conversation ID unavailable. Choose an interface when creating a new session.'
    : props.session.running
      ? label.value + '. Orchestra restarts the session in the same conversation.'
      : label.value,
)
</script>
<template>
  <button
    v-if="supportsChat(session.agent)"
    type="button"
    class="standard-button interface-button"
    :disabled="busy || unavailable"
    :title="hint"
    @click="emit('mode', next)"
  >
    {{ label }}
  </button>
</template>
