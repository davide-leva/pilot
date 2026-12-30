import { tr, locale } from './i18n.ts'
import React, { useId } from 'react'
import { percent } from './dockerData'

const time = (t) =>
  new Date(t).toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
const rate = (n) =>
  Number.isFinite(n)
    ? n.toLocaleString(locale, { maximumFractionDigits: 2 }) + ' Mb/s'
    : '—'
export type ChartSeries = {
  points: ReturnType<typeof import('./metrics').samples>
  start: number
  end: number
  hover: number | null
  setHover: (index: number | null) => void
}

export function MetricChart({
  title,
  icon: Icon,
  metric,
  points,
  start,
  end,
  hover,
  setHover,
  caption,
  controls,
  compact = false,
}: ChartSeries & {
  title: string
  icon: import('lucide-react').LucideIcon
  metric: string
  caption?: React.ReactNode
  controls?: React.ReactNode
  compact?: boolean
}) {
  const id = useId()
  const network = metric === 'down'
  const keys = network ? ['down', 'up'] : [metric]
  const values = points
    .flatMap((p) => keys.map((k) => p[k]))
    .filter(Number.isFinite)
  const max = network
    ? Math.max(1, Math.ceil(Math.max(0, ...values) / 5) * 5)
    : 100
  const x = (p) => (500 * (p.time - start)) / (end - start)
  const y = (v) => 110 - (110 * Math.max(0, Math.min(v, max))) / max
  const selected = points[hover] || points.at(-1)
  function series(key) {
    const segments = []
    let previous
    for (const point of points) {
      if (!Number.isFinite(point[key])) {
        previous = null
        continue
      }
      if (
        !previous ||
        point.time - previous.time >
          Math.max(60000, (point.interval_seconds || 0) * 3000)
      )
        segments.push([])
      segments.at(-1).push([x(point), y(point[key])])
      previous = point
    }
    return segments.map((segment, i) => {
      const path = 'M' + segment.join('L')
      return (
        <g key={i} className={key}>
          {key !== 'up' && (
            <path
              d={path + 'V110H' + segment[0][0] + 'Z'}
              fill={'url(#' + id + ')'}
            />
          )}
          <path
            d={path}
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            vectorEffect="non-scaling-stroke"
            strokeLinejoin="round"
          />
          {segment.length === 1 && (
            <circle
              cx={segment[0][0]}
              cy={segment[0][1]}
              r="3"
              fill="currentColor"
            />
          )}
        </g>
      )
    })
  }
  function inspect(e) {
    const rect = e.currentTarget.getBoundingClientRect()
    const t = start + ((end - start) * (e.clientX - rect.left)) / rect.width
    let closest = 0
    points.forEach((p, i) => {
      if (Math.abs(p.time - t) < Math.abs(points[closest].time - t)) closest = i
    })
    setHover(closest)
  }
  return (
    <section aria-label={title} className={'panel chart ' + metric}>
      {!compact && (
        <>
          <div className="line">
            <Icon />
            <h3>{title}</h3>
            <span>
              {hover != null && selected ? time(selected.time) : caption}
            </span>
          </div>
          {controls}
          <div className="reading">
            {network ? (
              <>
                <strong>↓ {rate(selected?.down)}</strong>
                <strong className="up">↑ {rate(selected?.up)}</strong>
              </>
            ) : (
              percent(selected?.[metric])
            )}
          </div>
        </>
      )}{' '}
      {values.length ? (
        <div
          className="plot"
          onPointerMove={inspect}
          onPointerDown={inspect}
          onPointerLeave={() => setHover(null)}
          tabIndex={0}
          role="slider"
          aria-label={title}
          aria-valuemin={0}
          aria-valuemax={points.length - 1}
          aria-valuenow={hover ?? points.length - 1}
          aria-valuetext={
            time(selected.time) +
            ' ' +
            (network
              ? rate(selected.down) + ' / ' + rate(selected.up)
              : percent(selected[metric]))
          }
          onBlur={() => setHover(null)}
          onKeyDown={(e) => {
            if (e.key === 'Escape') setHover(null)
            if (['ArrowRight', 'ArrowLeft'].includes(e.key)) {
              e.preventDefault()
              setHover(
                Math.min(
                  points.length - 1,
                  Math.max(
                    0,
                    (hover ?? points.length - 1) +
                      (e.key === 'ArrowRight' ? 1 : -1),
                  ),
                ),
              )
            }
          }}
        >
          <div className="ticks">
            {[max, max / 2, 0].map((v) => (
              <span key={v}>
                {v.toLocaleString(locale)}
                {network ? '' : '%'}
              </span>
            ))}
          </div>
          <svg
            viewBox="0 0 500 110"
            preserveAspectRatio="none"
            aria-hidden="true"
          >
            <defs>
              <linearGradient id={id} x2="0" y2="1">
                <stop stopColor="currentColor" stopOpacity=".23" />
                <stop offset="1" stopColor="currentColor" stopOpacity=".025" />
              </linearGradient>
            </defs>
            <path
              d="M0 0H500M0 55H500M0 110H500"
              stroke="var(--line)"
              strokeDasharray="4 4"
            />
            {keys.map(series)}
            {hover != null && selected && (
              <>
                <path
                  d={'M' + x(selected) + ' 0v110'}
                  stroke="var(--muted)"
                  strokeDasharray="3 3"
                />
                {keys.map(
                  (k) =>
                    Number.isFinite(selected[k]) && (
                      <circle
                        key={k}
                        className={k}
                        cx={x(selected)}
                        cy={y(selected[k])}
                        r="4"
                        fill="currentColor"
                        stroke="var(--paper)"
                        strokeWidth="2"
                      />
                    ),
                )}
              </>
            )}
          </svg>
          <div className="times">
            {[0, 1, 2, 3, 4].map((i) => (
              <span key={i}>{time(start + ((end - start) * i) / 4)}</span>
            ))}
          </div>
        </div>
      ) : (
        <div className="no-samples">{tr('No sample in the range')}</div>
      )}
    </section>
  )
}
