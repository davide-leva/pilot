// Each column advances independently. A spanning card synchronizes only
// the columns it covers, leaving the remaining column available alongside.
export function placePanels(count, panels) {
  const ends = Array(count).fill(1)
  const slots = panels.map(
    ({ minWidth = 1, width = minWidth, column, rows }) => {
      const span = Math.min(count, Math.max(minWidth, width))
      // Pick the first contiguous group with the lowest available starting row.
      const height = (start) => Math.max(...ends.slice(start, start + span))
      let start = 0
      if (column && column <= count) start = Math.min(column - 1, count - span)
      else {
        for (let i = 1; i <= count - span; i++)
          if (height(i) < height(start)) start = i
      }
      const row = height(start)
      ends.fill(row + rows, start, start + span)
      return { column: start + 1, span, row, rows }
    },
  )
  return { slots, ends }
}
