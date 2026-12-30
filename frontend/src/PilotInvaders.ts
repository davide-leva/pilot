// A local arcade session. No Pilot API, global styles or persistent event handlers.
const bosses = ['OOM KILLER', 'KERNEL PANIC', 'DNS']
const cyan = '#57f5ff',
  pink = '#ff527f',
  gold = '#ffcf61',
  white = '#edfbff'
type Point = { x: number; y: number }
type Shot = Point & { vx: number; vy: number }
type Spark = Shot & { life: number; color: string }
type Phase = 'boot' | 'ready' | 'playing' | 'paused' | 'lost' | 'won'

export function play(mark: string, signal: AbortSignal) {
  const ship = new Path2D(mark)
  const modal = document.createElement('dialog')
  modal.setAttribute('aria-label', 'Pilot Invaders')
  modal.style.cssText =
    'position:fixed;inset:0;margin:0;padding:0;width:100%;height:100%;max-width:none;max-height:none;border:0;background:#040717;overflow:hidden;overscroll-behavior:none;color:white'
  modal.innerHTML = `
    <canvas tabindex="0" autofocus aria-label="Pilot Invaders. Move with arrows or drag. Auto-fire. P to pause. Escape to exit." style="display:block;width:100%;height:100%;touch-action:none"></canvas>
    <div style="position:absolute;top: max(10px,env(safe-area-inset-top));right:12px;display:flex;gap:8px">
      <button type="button" aria-label="Pause">Ⅱ</button>
      <button type="button" aria-label="Close Pilot Invaders">×</button>
    </div>`
  const canvas = modal.querySelector('canvas')
  const ctx = canvas.getContext('2d')
  const [pauseButton, closeButton] = modal.querySelectorAll('button')
  for (const button of [pauseButton, closeButton])
    button.style.cssText =
      'width:40px;height:40px;padding:0;border:1px solid #536489;border-radius:10px;background:#0d1832;color:white;font:22px monospace;cursor:pointer'
  const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches
  let best = 0,
    first = true
  try {
    best = Number(localStorage.getItem('pilot.invaders.best')) || 0
    first = !localStorage.getItem('pilot.invaders.unlocked')
    localStorage.setItem('pilot.invaders.unlocked', '1')
  } catch {
    /* Storage is optional. */
  }

  let phase: Phase = 'boot',
    frame = 0,
    last = performance.now(),
    age = 0,
    time = 0
  let level = 0,
    score = 0,
    lives = 3,
    shield = 0,
    rapid = 0,
    cooldown = 0,
    volley = 0
  let player = 0,
    target: number | null = null,
    bossHP = 0,
    direction = 1
  let enemies: Point[] = [],
    shots: Shot[] = [],
    sparks: Spark[] = []
  let drop: (Point & { kind: string }) | null = null
  const keys = new Set<string>()
  const stars = Array.from({ length: 180 }, () => ({
    x: Math.random(),
    y: Math.random(),
    z: Math.random(),
  }))
  // Keep the playfield stable across rotations and changes to browser chrome.
  const height = 720,
    width = Math.max(360, Math.min(960, (720 * innerWidth) / innerHeight))
  const floor = height - 85
  let scale = 1,
    offset = 0
  let dirty = true
  function resize() {
    const w = canvas.clientWidth,
      h = canvas.clientHeight,
      dpr = Math.min(devicePixelRatio, 2)
    canvas.width = w * dpr
    canvas.height = h * dpr
    scale = Math.min(w / width, h / height)
    offset = (w - width * scale) / 2
    ctx.setTransform(
      scale * dpr,
      0,
      0,
      scale * dpr,
      offset * dpr,
      ((h - height * scale) * dpr) / 2,
    )
    ctx.beginPath()
    ctx.rect(0, 0, width, height)
    ctx.clip()
    dirty = true
  }
  function change(next: Phase) {
    dirty = true
    phase = next
    keys.clear()
    target = null
    pauseButton.hidden = phase !== 'playing' && phase !== 'paused'
    pauseButton.textContent = phase === 'paused' ? '▶' : 'Ⅱ'
    pauseButton.setAttribute(
      'aria-label',
      phase === 'paused' ? 'Resume' : 'Pause',
    )
    canvas.dataset.phase = phase
  }
  function wave() {
    enemies = []
    shots = []
    drop = null
    time = 0
    direction = 1
    volley = 1
    bossHP = 0
    player = width / 2
    shield = 1.5
    cooldown = rapid = 0
    const columns = Math.min(10, Math.floor(width / 60))
    for (let row = 0; row < 3; row++)
      for (let col = 0; col < columns; col++)
        enemies.push({
          x: width / 2 + (col - (columns - 1) / 2) * 48,
          y: 150 + row * 46,
        })
  }
  function action() {
    if (phase === 'boot') change('ready')
    else if (phase === 'paused') change('playing')
    else if (phase !== 'playing') {
      level = score = 0
      lives = 3
      sparks = []
      wave()
      change('playing')
    }
  }
  function pause() {
    if (phase === 'playing') change('paused')
    else if (phase === 'paused') change('playing')
  }
  function points(n: number) {
    score += n
    if (score > best) {
      best = score
      try {
        localStorage.setItem('pilot.invaders.best', String(best))
      } catch {}
    }
  }
  function burst(p: Point, color: string) {
    for (let i = 0; i < (reduced ? 3 : 18); i++)
      sparks.push({
        ...p,
        vx: Math.random() * 240 - 120,
        vy: Math.random() * 240 - 120,
        life: 0.45,
        color,
      })
  }
  function update(dt: number) {
    time += dt
    shield -= dt
    rapid -= dt
    cooldown -= dt
    volley -= dt
    const move =
      Number(keys.has('ArrowRight') || keys.has('d')) -
      Number(keys.has('ArrowLeft') || keys.has('a'))
    const distance = target === null ? move * width : target - player
    const speed = Math.max(340, width * 0.7) * dt
    player = Math.max(
      22,
      Math.min(
        width - 22,
        player + Math.max(-speed, Math.min(speed, distance)),
      ),
    )
    if (cooldown <= 0) {
      shots.push({ x: player, y: floor - 14, vx: 0, vy: -600 })
      cooldown = rapid > 0 ? 0.085 : 0.19
    }
    const boss = bossHP > 0
    const radius = boss ? 48 : 18
    const dx = direction * (boss ? 130 + level * 30 : 50 + level * 18) * dt
    if (
      enemies.some((e) => Math.abs(e.x + dx - width / 2) > width / 2 - radius)
    ) {
      direction *= -1
      if (!boss) for (const e of enemies) e.y += 12
    } else for (const e of enemies) e.x += dx
    if (enemies.some((e) => e.y > floor - 30)) return change('lost')
    if (volley <= 0) {
      const e = enemies[Math.floor(Math.random() * enemies.length)]
      const aim = (player - e.x) * 0.28
      const spread = boss ? 1 + level : 0
      for (let i = -spread; i <= spread; i++)
        shots.push({
          x: e.x,
          y: e.y + 15,
          vx: aim + i * 66,
          vy: 190 + level * 38,
        })
      volley = (boss ? 0.95 : 1.15) - level * 0.13
    }
    for (const s of shots) {
      s.y += s.vy * dt
      s.x += s.vx * dt
      if (s.vy > 0) {
        if (
          shield <= 0 &&
          Math.abs(s.x - player) < 18 &&
          Math.abs(s.y - floor) < 13
        ) {
          burst(s, pink)
          s.y = height
          shield = 1.8
          if (--lives === 0) return change('lost')
        }
        continue
      }
      const hit = enemies.findIndex(
        (e) =>
          Math.abs(s.x - e.x) < radius &&
          Math.abs(s.y - e.y) < (boss ? 31 : 15),
      )
      if (hit < 0) continue
      burst(s, boss ? pink : cyan)
      s.y = -1
      if (boss && --bossHP > 0) continue
      const [enemy] = enemies.splice(hit, 1)
      points(boss ? 1000 : 100)
      if (!enemies.length) {
        if (boss) {
          if (++level === bosses.length) return change('won')
          return wave()
        }
        bossHP = 12 + level * 5
        enemies.push({ x: width / 2, y: 160 })
        volley = 1
        break
      }
      if (!drop && enemies.length % 5 === 0)
        drop = {
          ...enemy,
          kind: ['CPU', 'RAM', 'SSD'][(enemies.length / 5) % 3],
        }
    }
    shots = shots.filter((s) => s.y > 70 && s.y < height)
    if (drop) {
      drop.y += 150 * dt
      if (Math.abs(drop.y - floor) < 20 && Math.abs(drop.x - player) < 36) {
        if (drop.kind === 'CPU') rapid = 6
        if (drop.kind === 'RAM') lives = Math.min(5, lives + 1)
        if (drop.kind === 'SSD') shield = 6
        points(50)
        drop = null
      } else if (drop.y > height) drop = null
    }
    sparks = sparks.filter((s) => {
      s.x += s.vx * dt
      s.y += s.vy * dt
      return (s.life -= dt) > 0
    })
  }
  function rect(x: number, y: number, w: number, h: number, color: string) {
    ctx.fillStyle = color
    ctx.fillRect(x, y, w, h)
  }
  function text(
    value: string,
    x: number,
    y: number,
    size: number,
    color = white,
    align: CanvasTextAlign = 'center',
  ) {
    ctx.fillStyle = color
    ctx.font = 'bold ' + size + 'px monospace'
    ctx.textAlign = align
    ctx.fillText(value, x, y, width - 24)
  }
  function container(x: number, y: number, color: string, size = 1) {
    ctx.save()
    ctx.translate(x, y)
    ctx.scale(size, size)
    rect(-16, -11, 32, 22, color)
    rect(-14, -9, 28, 18, '#151834')
    for (let i = -12; i <= 12; i += 4) rect(i, -8, 1, 16, color + '70')
    rect(-12, -4, 24, 9, '#060921')
    for (const side of [-1, 1]) {
      rect(side * 7 - 3, -2, 6, 4, color)
      rect(side * 11 - 3, 11, 6, 3, color)
      rect(side * 17 - 2, -6, 4, 12, color)
    }
    ctx.restore()
  }
  function background() {
    const sky = ctx.createLinearGradient(0, 0, 0, height)
    sky.addColorStop(0, '#040717')
    sky.addColorStop(0.72, '#211245')
    sky.addColorStop(1, '#060a21')
    ctx.fillStyle = sky
    ctx.fillRect(0, 0, width, height)
    for (const s of stars) {
      ctx.globalAlpha = 0.22 + s.z * 0.6
      rect(
        s.x * width,
        (s.y * height + (reduced ? 0 : time * 24 * s.z)) % height,
        1 + s.z,
        1 + s.z,
        white,
      )
    }
    ctx.globalAlpha = 1
    const horizon = 520
    ctx.strokeStyle = '#7046c34d'
    ctx.beginPath()
    for (let i = -18; i <= 18; i++) {
      ctx.moveTo(width / 2 + i * 28, horizon)
      ctx.lineTo(width / 2 + i * 102, height)
    }
    for (let i = 0; i < 13; i++) {
      ctx.moveTo(0, horizon + i * i * 1.35)
      ctx.lineTo(width, horizon + i * i * 1.35)
    }
    ctx.stroke()
  }
  function draw() {
    const mid = width / 2
    background()
    if (phase === 'boot') {
      const lines = [
        'Unauthorized arcade access detected...',
        'Suspending productivity...',
        'Loading Pilot Invaders...',
        'Good luck, Commander.',
      ]
      lines.forEach((line, i) => {
        if (age > i * 0.48)
          text(
            '> ' + line,
            Math.max(14, mid - 220),
            280 + i * 32,
            16,
            cyan,
            'left',
          )
      })
      return
    }
    if (phase === 'ready') {
      text('A V E L   /   A R C A D E', mid, 112, 15, cyan)
      ctx.save()
      ctx.translate(mid, 0)
      ctx.transform(1, 0, -0.12, 1, 31, 0)
      const size = Math.min(110, width / 5.6)
      for (const [label, y, font] of [
        ['PILOT', 220, size * 0.84],
        ['INVADERS', 220 + size, size],
      ] as const) {
        text(label, 0, y + 7, font, '#7c265e')
        text(label, 0, y + 3, font, pink)
        text(label, 0, y, font, white)
      }
      ctx.restore()
      for (let i = -2; i <= 2; i++)
        container(
          mid + i * 62,
          400 + Math.abs(i) * 10 + (reduced ? 0 : Math.sin(time * 3 + i) * 4),
          [cyan, gold, pink][Math.abs(i)],
          i ? 1 : 1.45,
        )
      text('BEST  ' + String(best).padStart(6, '0'), mid, 482, 18, gold)
      rect(mid - 135, 542, 270, 50, cyan)
      text('▶  PRESS ENTER / TAP', mid, 574, 18, '#060921')
      text('← →  OR DRAG   ·   AUTO FIRE', mid, 628, 15)
      if (first)
        text('★ Secret unlocked — Root access to fun.', mid, 680, 14, gold)
      return
    }
    text('SCORE ' + String(score).padStart(6, '0'), 14, 34, 17, white, 'left')
    text('BEST  ' + String(best).padStart(6, '0'), 14, 56, 14, gold, 'left')
    text('WAVE 0' + Math.min(level + 1, 3), width - 14, 85, 15, cyan, 'right')
    text('♥ '.repeat(lives), 14, 85, 18, pink, 'left')
    if (bossHP) {
      text(bosses[level], mid, 104, 17, pink)
      rect(mid - 76, 112, 152, 4, '#40213c')
      rect(mid - 76, 112, (152 * bossHP) / (12 + level * 5), 4, pink)
    }
    for (const e of enemies)
      container(
        e.x,
        e.y,
        bossHP ? pink : [cyan, gold, pink][level],
        bossHP ? 2.45 : 1,
      )
    for (const s of shots) rect(s.x - 2, s.y - 7, 4, 14, s.vy < 0 ? cyan : pink)
    for (const s of sparks) {
      ctx.globalAlpha = s.life / 0.45
      rect(s.x, s.y, 4, 4, s.color)
    }
    ctx.globalAlpha = 1
    if (drop) {
      rect(drop.x - 18, drop.y - 12, 36, 22, gold)
      text(drop.kind, drop.x, drop.y + 4, 15, '#060921')
    }
    if (shield > 0) {
      ctx.strokeStyle = cyan
      ctx.beginPath()
      ctx.arc(player, floor, 30, 0, 2 * Math.PI)
      ctx.stroke()
    }
    ctx.save()
    ctx.translate(player - 22, floor - 14)
    ctx.scale(44 / 351, 28 / 226)
    ctx.fillStyle = rapid > 0 ? gold : cyan
    ctx.fill(ship)
    ctx.restore()
    text(
      rapid > 0
        ? 'CPU  /  RAPID FIRE'
        : shield > 0
          ? 'SSD  /  SHIELD'
          : '← →  MOVE    P  PAUSE    ESC  EXIT',
      mid,
      698,
      14,
      rapid > 0 ? gold : cyan,
    )
    if (phase !== 'playing') {
      rect(0, 0, width, height, '#040717e8')
      text(
        phase === 'won'
          ? 'FLEET SECURED'
          : phase === 'lost'
            ? 'GAME OVER'
            : 'PAUSED',
        mid,
        300,
        48,
        cyan,
      )
      text(
        phase === 'won'
          ? 'You are now qualified to deploy on Friday.'
          : 'SCORE  ' + score + '   BEST  ' + best,
        mid,
        356,
        17,
        gold,
      )
      text(
        phase === 'paused' ? 'ENTER / TAP TO RESUME' : 'ENTER / TAP TO RETRY',
        mid,
        428,
        18,
      )
    }
  }
  function tick(now: number) {
    const dt = Math.max(0, Math.min(0.04, (now - last) / 1000))
    last = now
    age += dt
    if (phase === 'boot' && (age > 2.25 || reduced)) change('ready')
    if (phase === 'playing') update(dt)
    else if (phase === 'ready') time += dt
    if (
      dirty ||
      phase === 'playing' ||
      phase === 'boot' ||
      (phase === 'ready' && !reduced)
    ) {
      draw()
      dirty = false
    }
    frame = requestAnimationFrame(tick)
  }
  return new Promise<void>((resolve) => {
    const session = new AbortController()
    const options = { signal: session.signal }
    function exit() {
      session.abort()
      cancelAnimationFrame(frame)
      modal.onclose = null
      modal.close()
      modal.remove()
      resolve()
    }
    signal.addEventListener('abort', exit, options)
    modal.onclose = exit
    closeButton.onclick = exit
    pauseButton.onclick = pause
    modal.oncancel = exit
    window.addEventListener('resize', resize, options)
    window.addEventListener(
      'blur',
      () => {
        if (phase === 'playing') pause()
      },
      options,
    )
    window.addEventListener(
      'keydown',
      (event) => {
        if (event.ctrlKey || event.metaKey || event.altKey) return
        const k = event.key.length === 1 ? event.key.toLowerCase() : event.key
        if (
          ![
            'Escape',
            'Enter',
            ' ',
            'ArrowLeft',
            'ArrowRight',
            'a',
            'd',
            'p',
          ].includes(k)
        )
          return
        event.stopImmediatePropagation()
        if (
          (k === 'Enter' || k === ' ') &&
          event.target instanceof HTMLButtonElement
        )
          return
        event.preventDefault()
        if (event.repeat) return
        if (k === 'Escape') exit()
        else if (k === 'p') pause()
        else if (k === 'Enter' || k === ' ') action()
        else {
          target = null
          keys.add(k)
        }
      },
      { ...options, capture: true },
    )
    window.addEventListener(
      'keyup',
      (e) => keys.delete(e.key.length === 1 ? e.key.toLowerCase() : e.key),
      options,
    )
    canvas.onpointerdown = (e) => {
      if (!e.isPrimary) return
      if (phase !== 'playing') return action()
      canvas.setPointerCapture(e.pointerId)
      target = (e.clientX - offset) / scale
    }
    canvas.onpointermove = (e) => {
      if (canvas.hasPointerCapture(e.pointerId))
        target = (e.clientX - offset) / scale
    }
    document.body.append(modal)
    change('boot')
    modal.showModal()
    resize()
    frame = requestAnimationFrame(tick)
  })
}
