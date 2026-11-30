<script setup>
import InterfaceChoice from './InterfaceChoice.vue'
import { supportsChat } from '../shared/chat'
defineProps({ session: Object, busy: Boolean })
const emit = defineEmits(['mode', 'stop'])
</script>
<template>
  <div v-if="supportsChat(session.agent)" class="session-interface">
    <span>Interface</span>
    <InterfaceChoice
      label="Session interface"
      :model-value="session.interfaceMode || 'cli'"
      :disabled="session.running || busy || (session.hasLaunched && !session.agentSessionID)"
      @update:model-value="emit('mode', $event)"
    />
    <span v-if="session.running" class="muted caption">Stop to change interface</span>
    <span v-else-if="session.hasLaunched && !session.agentSessionID" class="muted caption"
      >Conversation ID unavailable. Choose an interface when creating a new session.</span
    >
    <span v-else-if="session.hasLaunched" class="muted caption"
      >Resume to continue. Chat displays messages sent in Chat.</span
    >
    <button v-if="session.running" class="standard-button" :disabled="busy" @click="emit('stop')">Stop Session</button>
  </div>
</template>
