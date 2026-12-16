export function zoomAt(view, factor, x, y) {
  const zoom = Math.max(0.15, Math.min(2, view.zoom * factor))
  if (zoom === view.zoom) return view
  const ratio = zoom / view.zoom
  return {
    zoom,
    x: x + (view.x - x) * ratio,
    y: y + (view.y - y) * ratio,
  }
}

export function scrollMap(view, delta, bounds) {
  const { width, height, left, top, w, h } = bounds
  if (delta.zoom) {
    // Limit coarse mouse-wheel steps without discarding small pinch gestures.
    const step = Math.max(-100, Math.min(100, delta.y))
    return zoomAt(view, Math.exp(-step * 0.0025), delta.anchorX, delta.anchorY)
  }
  // Leave some space around the network, but don't scroll it out of reach.
  function pan(offset, amount, start, length, size) {
    if (!amount) return offset
    const center = size / 2 - (start + length / 2) * view.zoom
    const range = Math.max(0, (length * view.zoom - size) / 2) + size * 0.25
    // A previous drag may already be beyond the wheel limits.
    const min = Math.min(offset, center - range)
    const max = Math.max(offset, center + range)
    return Math.max(min, Math.min(max, offset - amount))
  }
  return {
    zoom: view.zoom,
    x: pan(view.x, delta.x, left, w, width),
    y: pan(view.y, delta.y, top, h, height),
  }
}
