import { useEffect, useRef } from 'react'

export function useInvaders(enabled: boolean) {
  const logo = useRef<HTMLAnchorElement>(null)
  useEffect(() => {
    if (enabled && logo.current) return listen(logo.current)
  }, [enabled])
  return logo
}

function listen(logo: HTMLAnchorElement) {
  const code = [
    'ArrowUp',
    'ArrowUp',
    'ArrowDown',
    'ArrowDown',
    'ArrowLeft',
    'ArrowRight',
    'ArrowLeft',
    'ArrowRight',
    'b',
    'a',
  ]
  const controller = new AbortController()
  const { signal } = controller
  let keys: string[] = []
  let taps: number[] = []
  let busy = false
  let glitch: Animation | undefined
  async function launch() {
    if (busy) return
    busy = true
    try {
      const { play } = await import('./PilotInvaders')
      if (!signal.aborted)
        await play(logo.querySelector('path').getAttribute('d'), signal)
    } catch (error) {
      console.warn('Pilot Invaders unavailable', error)
    } finally {
      busy = false
    }
  }
  window.addEventListener(
    'keydown',
    (event) => {
      if (busy || event.repeat) return
      if (
        event.ctrlKey ||
        event.metaKey ||
        event.altKey ||
        event.isComposing ||
        event.defaultPrevented ||
        (event.target as Element).closest?.(
          'input,textarea,select,[contenteditable],[role="textbox"],[role="dialog"],dialog,.xterm',
        )
      ) {
        keys = []
        return
      }
      keys = [
        ...keys.slice(1 - code.length),
        event.key.length === 1 ? event.key.toLowerCase() : event.key,
      ]
      if (keys.join() === code.join()) {
        keys = []
        void launch()
      }
    },
    { signal },
  )
  logo.addEventListener(
    'click',
    (event) => {
      if (
        busy ||
        event.ctrlKey ||
        event.metaKey ||
        event.shiftKey ||
        event.altKey
      )
        return
      const now = performance.now()
      taps = [...taps.filter((t) => now - t < 3000), now]
      if (
        taps.length >= 5 &&
        !matchMedia('(prefers-reduced-motion: reduce)').matches
      ) {
        glitch?.cancel()
        glitch = logo.animate(
          [
            {
              transform: 'translateX(-3px)',
              filter: 'drop-shadow(4px 0 #ff4081)',
            },
            {
              transform: 'translateX(3px)',
              filter: 'drop-shadow(-4px 0 cyan)',
            },
            {},
          ],
          { duration: 140, iterations: 3 },
        )
      }
      if (taps.length === 7) {
        event.preventDefault()
        taps = []
        void launch()
      }
    },
    { signal },
  )
  return () => {
    controller.abort()
    glitch?.cancel()
  }
}
