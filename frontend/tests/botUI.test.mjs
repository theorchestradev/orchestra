import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createParser } from '@openuidev/vue-lang'
import { actionMessage, botLibrary, botUIPrompt, splitReply } from '../src/shared/botUI.js'

test('the Go copy of the bot UI prompt is current', () => {
  const saved = readFileSync(new URL('../../internal/core/bot_ui_prompt.txt', import.meta.url), 'utf8')
  assert.equal(saved, botUIPrompt() + '\n', 'run node scripts/BotUIPrompt.mjs')
})

test('replies split into Markdown and OpenUI parts in order', () => {
  assert.deepEqual(splitReply('Hi\n\n```openui\nroot = Stack([])\n```\nBye'), [
    { kind: 'markdown', text: 'Hi\n\n' },
    { kind: 'openui', text: 'root = Stack([])\n', open: false },
    { kind: 'markdown', text: '\nBye' },
  ])
  assert.deepEqual(splitReply('Plain **markdown**'), [{ kind: 'markdown', text: 'Plain **markdown**' }])
  // A block still streaming renders as it arrives.
  assert.deepEqual(splitReply('News:\n```openui\nroot = Stack([a])\na = NewsCa'), [
    { kind: 'markdown', text: 'News:\n' },
    { kind: 'openui', text: 'root = Stack([a])\na = NewsCa', open: true },
  ])
  // Other code blocks stay Markdown.
  assert.equal(splitReply('```js\nx()\n```')[0].kind, 'markdown')
})

test('the prompt example parses with the bot library', () => {
  const example = botUIPrompt().split('```openui\n')[1].split('```')[0]
  const result = createParser(botLibrary.toJSONSchema()).parse(example)
  assert.equal(result.meta.errors.length, 0, JSON.stringify(result.meta.errors))
  assert.equal(result.root.typeName, 'Stack')
})

test('a button sends its label and the values of the form it submits', () => {
  assert.equal(
    actionMessage({ type: 'continue_conversation', humanFriendlyMessage: 'Summarize', params: {} }),
    'Summarize',
  )
  assert.equal(actionMessage({ type: 'open_url', params: { url: 'https://example.com' } }), '')
  assert.equal(
    actionMessage({
      type: 'continue_conversation',
      humanFriendlyMessage: 'Plan My Trip',
      params: {},
      formName: 'trip',
      formState: {
        trip: {
          city: { value: 'Lisbon', componentType: 'Input' },
          days: { value: '3', componentType: 'Input' },
          notes: { value: '', componentType: 'TextArea' },
          museums: { value: true, componentType: 'Checkbox' },
        },
      },
    }),
    'Plan My Trip\n\n- city: Lisbon\n- days: 3\n- museums: yes',
  )
})

test('the form example parses with the bot library', () => {
  const example = botUIPrompt().split('```openui\n')[2].split('```')[0]
  const result = createParser(botLibrary.toJSONSchema()).parse(example)
  assert.equal(result.meta.errors.length, 0, JSON.stringify(result.meta.errors))
})
