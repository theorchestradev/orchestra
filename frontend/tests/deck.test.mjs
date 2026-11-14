import assert from 'node:assert/strict'
import test from 'node:test'
import {
  changedSlide,
  clampDeckRail,
  clampDeckSplit,
  deckSlides,
  fontLabel,
  hexColor,
  slideScale,
  slideTranslation,
} from '../src/shared/deck.js'

test('deck slides are HTML files in numeric name order', () => {
  const names = deckSlides([
    { name: '10-end.html' },
    { name: 'DECK.md' },
    { name: 'assets', directory: true },
    { name: '2-intro.html' },
    { name: '01-title.HTML' },
  ]).map((entry) => entry.name)
  assert.deepEqual(names, ['01-title.HTML', '2-intro.html', '10-end.html'])
})

test('slides scale to the tighter side of the stage', () => {
  assert.equal(slideScale(1968, 2000), 1)
  assert.equal(slideScale(1008, 2000), 0.5)
  assert.equal(slideScale(4000, 588), 0.5)
})

test('deck sizes stay in range', () => {
  assert.equal(clampDeckSplit(0.05), 0.2)
  assert.equal(clampDeckSplit(0.5), 0.5)
  assert.equal(clampDeckRail(400), 320)
  assert.equal(clampDeckRail(150.4), 150)
})

test('the deck follows the first new or changed slide', () => {
  const a = { path: 'a', content: '1' },
    b = { path: 'b', content: '2' }
  assert.equal(changedSlide([], [a, b]), -1)
  assert.equal(changedSlide([a, b], [a, b]), -1)
  assert.equal(changedSlide([a], [a, b]), 1)
  assert.equal(changedSlide([a, b], [{ ...a, content: '3' }, b]), 0)
})

test('the toolbar names fonts and colors the way its controls expect', () => {
  assert.equal(fontLabel('system-ui, sans-serif'), 'System')
  assert.equal(fontLabel('"helvetica neue", Arial'), 'Helvetica Neue')
  assert.equal(fontLabel("'Inter', sans-serif"), 'Inter')
  assert.equal(hexColor('rgb(20, 22, 28)'), '#14161c')
  assert.equal(hexColor('rgba(255, 0, 128, 0.5)'), '#ff0080')
  assert.equal(hexColor('transparent'), '#000000')
})

test('moved text keeps its translate in slide pixels', () => {
  assert.deepEqual(slideTranslation({ style: { translate: '' } }), [0, 0])
  assert.deepEqual(slideTranslation({ style: { translate: '12px' } }), [12, 0])
  assert.deepEqual(slideTranslation({ style: { translate: '-30px 45.5px' } }), [-30, 45.5])
})
