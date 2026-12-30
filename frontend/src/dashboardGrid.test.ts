import test from 'node:test'
import assert from 'node:assert/strict'
import { placePanels } from './dashboardGrid.ts'

test('three columns leave a continuous stack beside wide panels', () => {
  const { slots, ends } = placePanels(4, [
    { minWidth: 3, width: 3, rows: 30 },
    { rows: 5 },
    { rows: 10 },
    { minWidth: 3, width: 3, rows: 20 },
    { column: 4, rows: 10 },
    { minWidth: 3, width: 4, rows: 4 },
  ])
  assert.deepEqual(
    slots.map((s) => [s.column, s.row]),
    [
      [1, 1],
      [4, 1],
      [4, 6],
      [1, 31],
      [4, 16],
      [1, 51],
    ],
  )
  assert.deepEqual(ends, [55, 55, 55, 55])
})
test('pinned stacks keep their order and collapse on mobile', () => {
  const cards = [
    { column: 2, rows: 4 },
    { column: 2, rows: 3 },
    { column: 4, rows: 1 },
  ]
  assert.deepEqual(placePanels(2, cards).ends, [2, 8])
  assert.deepEqual(placePanels(1, cards).ends, [9])
})

test('resized cards occupy adjacent columns without overlapping pinned cards', () => {
  const { slots } = placePanels(4, [
    { column: 2, rows: 8 },
    { width: 2, rows: 5 },
    { column: 4, width: 3, rows: 4 },
    { width: 4, rows: 6 },
    { minWidth: 3, width: 1, rows: 5 },
  ])
  assert.deepEqual(
    slots.map((s) => [s.column, s.span, s.row]),
    [
      [2, 1, 1],
      [3, 2, 1],
      [2, 3, 9],
      [1, 4, 13],
      [1, 3, 19],
    ],
  )
  assert.equal(placePanels(2, [{ width: 4, rows: 1 }]).slots[0].span, 2)
})

test('two wide panels can share a row at their minimum width', () => {
  const { slots } = placePanels(4, [
    { minWidth: 2, width: 1, rows: 8 },
    { minWidth: 2, width: 2, rows: 5 },
  ])
  assert.deepEqual(
    slots.map((s) => [s.column, s.span, s.row]),
    [
      [1, 2, 1],
      [3, 2, 1],
    ],
  )
})
