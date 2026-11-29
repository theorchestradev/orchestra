// Writes the bot's generative UI prompt, built from the components in
// frontend/src/shared/botUI.js, to internal/core/bot_ui_prompt.txt for the Go side.
// Run it after changing those components: node scripts/BotUIPrompt.mjs
import { writeFileSync } from 'node:fs'
import { botUIPrompt } from '../frontend/src/shared/botUI.js'

writeFileSync(new URL('../internal/core/bot_ui_prompt.txt', import.meta.url), botUIPrompt() + '\n')
