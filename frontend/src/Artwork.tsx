import React from 'react'

function DockerArtwork({ count }) {
  const total = Math.min(30, Math.max(0, Math.trunc(count ?? 0)))
  const columns = total <= 6 ? 3 : total <= 12 ? 4 : total <= 20 ? 5 : 6
  // Fit the cargo on the deck and center the last, partially filled row.
  const scale = Math.min(1, 4.2 / columns)

  const hull =
    'M-48 2H18Q29 2 34-6Q28-14 32-24Q42-20 43-11Q53-14 59-7Q53 0 42-1C33 20 15 32-11 32Q-46 32-48 2Z'
  return (
    <g transform="translate(-3 0)">
      <g transform={`translate(-8 0) scale(${scale})`}>
        {Array.from({ length: total }, (_, index) => {
          const row = Math.floor(index / columns)
          const width = Math.min(columns, total - row * columns)
          const x = ((index % columns) - (width - 1) / 2) * 16 - 7
          const y = -12 - row * 14
          return (
            <g key={index} transform={`translate(${x} ${y})`}>
              <rect
                width="14"
                height="12"
                rx="1.5"
                fill="var(--avel-surface)"
              />
              <rect width="14" height="12" rx="1.5" />
              <path d="M4 3v6m3-6v6m3-6v6" strokeWidth="1.1" />
            </g>
          )
        })}
      </g>
      <path d={hull} fill="var(--avel-surface)" />
      <path d={hull} />
      <circle cx="-34" cy="10" r="2" fill="currentColor" />
      <path
        d="M-44 16Q-35 21-26 16M-12 18Q1 19 11 14Q6 24-4 26Q-10 24-12 18Z"
        fill="none"
      />
      <path d="M-43 30h10m-3 5h9m38-2h18m-6-5h11" opacity=".65" />
    </g>
  )
}

export function Artwork({
  kind,
  id = kind,
  containerCount,
}: {
  kind: string
  id?: string
  containerCount?: number
}) {
  return (
    <svg
      className="art"
      viewBox="0 0 170 120"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.45"
      strokeLinejoin="round"
      strokeLinecap="round"
      aria-hidden="true"
    >
      <defs>
        <pattern
          id={id + 'grid'}
          width="28"
          height="16"
          patternUnits="userSpaceOnUse"
        >
          <path d="M0 0L28 16M28 0L0 16" strokeWidth=".65" />
          <circle cx="14" cy="8" r="1" />
        </pattern>
        <linearGradient id={id} x2="0.8" y2="1">
          <stop stopColor="var(--avel-surface)" />
          <stop offset="1" stopColor="currentColor" stopOpacity=".24" />
        </linearGradient>
      </defs>
      <path
        d="M0 0H170V120H0Z"
        fill={'url(#' + id + 'grid)'}
        opacity=".16"
        stroke="none"
      />
      <g transform="translate(93 58)">
        <g opacity=".65">
          <path
            d="M-25 13l-21 12h-23m98-16 21 12h26M-28-9l-17-10h-13m82 8 18-11h20"
            strokeDasharray="3 3"
          />
          {[
            [-46, 25],
            [50, 21],
            [-45, -19],
            [42, -22],
          ].map(([x, y]) => (
            <circle key={x} cx={x} cy={y} r="2.8" fill="var(--avel-surface)" />
          ))}
        </g>
        <g fill={'url(#' + id + ')'}>
          {kind === 'docker' ? (
            <DockerArtwork count={containerCount} />
          ) : kind === 'pve-vm' ? (
            <g>
              <path d="M-19 31 0 21 19 31 0 41Z" />
              <path d="M-5 15V29L1 32 6 29V15Z" />
              {[-10, 0, 10].map((x, i) => (
                <g key={x} transform={'translate(' + x + ' ' + x * 0.52 + ')'}>
                  <path
                    d="M-28-9 22-35 28-32V6L-22 32-28 29Z"
                    fill="var(--avel-surface)"
                  />
                  <path d="M-28-9 22-35 28-32V6L-22 32-28 29Z M-28-9 -22-6 28-32M-22-6V32" />
                  {i === 2 && (
                    <path
                      d="M-17-2 23-23V2L-17 23ZM-5 3 0 5-5 12M4 8l7-4"
                      fill="none"
                    />
                  )}
                </g>
              ))}
            </g>
          ) : kind === 'pve-lxc' ? (
            [
              [-18, 8],
              [18, 8],
              [0, -19],
            ].map(([x, y]) => (
              <g key={x} transform={'translate(' + x + ' ' + y + ')'}>
                <path
                  d="M0-17 16-8V10L0 19-16 10V-8Z"
                  fill="var(--avel-surface)"
                />
                <path d="M0-17 16-8V10L0 19-16 10V-8Z" />
                <path
                  d="M-16-8 0 1 16-8M0 1V19M-12 0l8 4m-8 1 8 4"
                  fill="none"
                />
              </g>
            ))
          ) : kind === 'pve-storage' ? (
            [16, 0, -16].map((y) => (
              <g key={y} transform={'translate(0 ' + y + ')'}>
                <path
                  d="M-30-8V8a30 13 0 0 0 60 0V-8Z"
                  fill="var(--avel-surface)"
                />
                <path d="M-30-8V8a30 13 0 0 0 60 0V-8Z" />
                <ellipse cy="-8" rx="30" ry="13" fill="var(--avel-surface)" />
                <ellipse cy="-8" rx="30" ry="13" />
                <path d="M-19 9l2 1m5 1 2 .5" strokeWidth="2.5" />
              </g>
            ))
          ) : kind === 'records' ? (
            <g transform="rotate(-16)">
              <circle r="33" fill="var(--avel-surface)" />
              <circle r="33" />
              <g fill="none">
                <ellipse rx="16" ry="33" />
                <ellipse rx="33" ry="13" />
                <path d="M-28-17Q0-34 28-17M-28 17Q0 34 28 17M0-33V33M-33 0H33" />
              </g>
              {[
                [16, 0],
                [-13, -22],
                [-13, 12],
                [27, -17],
              ].map(([x, y]) => (
                <circle
                  key={y}
                  cx={x}
                  cy={y}
                  r="3"
                  fill="var(--avel-surface)"
                  strokeWidth="2"
                />
              ))}
            </g>
          ) : kind === 'routes' ? (
            [19, 0, -19].map((y) => (
              <g key={y} transform={'translate(0 ' + y + ')'}>
                <path
                  d="M-35-3 0-20 35-3V6L0 23-35 6Z"
                  fill="var(--avel-surface)"
                />
                <path d="M-35-3 0-20 35-3V6L0 23-35 6Z" />
                <path d="M-35-3 0 14 35-3M0 14V23M-28 5l9 4.5M23 7l1-.5m4-2 1-.5" />
              </g>
            ))
          ) : (
            <g transform="rotate(10)">
              <path
                d="M-30-25Q-12-27 0-37Q12-27 30-25V-4Q30 21 0 39Q-30 21-30-4Z"
                fill="var(--avel-surface)"
              />
              <path d="M-30-25Q-12-27 0-37Q12-27 30-25V-4Q30 21 0 39Q-30 21-30-4Z" />
              <path
                d="M-24-20Q-11-22 0-30Q11-22 24-20V-4Q24 17 0 32Q-24 17-24-4Z"
                fill="none"
              />
              <path d="m-11 0 8 8 15-17" strokeWidth="4" fill="none" />
            </g>
          )}
        </g>
      </g>
    </svg>
  )
}
