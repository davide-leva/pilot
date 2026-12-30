import React, { useId } from 'react'
import './pilot-bot.css'

export function PilotBot({ greeting = false, busy = false }) {
  const id = useId()
  const paint = (name) => 'url(#' + id + name + ')'
  const star = 'M0 -7 Q1 -1 6 0 Q1 1 0 7 Q-1 1 -6 0 Q-1 -1 0 -7'
  return (
    <svg
      className={'pilot-bot' + (greeting ? ' greeting' : '')}
      data-busy={busy}
      viewBox={greeting ? '0 0 120 108' : '10 2 100 98'}
      aria-hidden="true"
      focusable="false"
    >
      <defs>
        <linearGradient id={id + 'shell'} x1="20%" y1="0%" x2="75%" y2="100%">
          <stop stopColor="#ffffff" />
          <stop offset=".48" stopColor="#e0f4ff" />
          <stop offset="1" stopColor="#88abff" />
        </linearGradient>
        <linearGradient id={id + 'blue'} x2=".45" y2="1">
          <stop stopColor="#65dfff" />
          <stop offset=".48" stopColor="#3986ff" />
          <stop offset="1" stopColor="#5447ce" />
        </linearGradient>
        <linearGradient id={id + 'glass'} x1=".2" y1="0" x2=".55" y2="1">
          <stop stopColor="#29487f" />
          <stop offset=".55" stopColor="#102549" />
          <stop offset="1" stopColor="#182e61" />
        </linearGradient>
      </defs>
      {greeting && (
        <>
          <ellipse
            className="bot-shadow"
            cx="60"
            cy="101"
            rx="23"
            ry="3.5"
            fill="var(--blue)"
            opacity=".17"
          />
          <g transform="translate(15 30)">
            <path className="bot-star" fill="#539dff" d={star} />
          </g>
          <g transform="translate(98 16) scale(.8)">
            <path className="bot-star late" fill="#ae83ff" d={star} />
          </g>
          <circle cx="107" cy="35" r="2" fill="#60ddce" />
          <circle cx="21" cy="16" r="1.6" fill="#92aaff" />
        </>
      )}
      <g className="bot-hover" strokeLinejoin="round" strokeLinecap="round">
        <path
          d="M43 69 Q36 79 46 89 Q60 98 74 89 Q84 79 77 69"
          fill={paint('blue')}
          stroke="#305bd3"
          strokeWidth="2"
        />
        <path
          d="M47 77 Q60 80 73 77 Q70 91 60 91 Q50 91 47 77"
          fill={paint('shell')}
        />
        <path d="M55 81 L60 83 L65 81 L60 87Z" fill="#3276ea" />
        <g fill={paint('shell')} stroke="#507ee2" strokeWidth="2">
          <path
            className="bot-hand"
            d="M36 70 C29 69 17 58 16 69 C15 78 28 88 34 82 Q39 77 36 70Z"
          />
          <path d="M84 70 Q92 69 96 81 C99 92 87 90 81 80Z" />
        </g>
        <g className="bot-head">
          <path
            d="M60 26 Q60 18 67 13"
            stroke="#4777df"
            strokeWidth="3"
            fill="none"
          />
          <circle
            className="bot-light"
            cx="68"
            cy="12"
            r="6"
            fill="#38dfcf"
            stroke="#267bc7"
            strokeWidth="2"
          />
          <circle cx="66.5" cy="10" r="1.7" fill="white" />
          <rect
            x="17"
            y="41"
            width="86"
            height="22"
            rx="9"
            fill={paint('blue')}
            stroke="#365cca"
            strokeWidth="2"
          />
          <path
            d="M24 50 C24 27 38 22 60 22 S96 27 96 50 Q96 75 60 75 Q24 75 24 50Z"
            fill={paint('shell')}
            stroke="#507ee2"
            strokeWidth="2"
          />
          <path
            d="M34 34 Q41 26 59 26"
            stroke="white"
            strokeWidth="3"
            fill="none"
          />
          <rect
            x="31"
            y="33"
            width="58"
            height="34"
            rx="16"
            fill={paint('glass')}
            stroke="#85b5ff"
            strokeWidth="1.6"
          />
          <path
            d="M38 43 Q42 37 50 37 H65"
            stroke="#89caff"
            strokeOpacity=".38"
            strokeWidth="2"
            fill="none"
          />
          <g className="bot-eyes" fill="#7af6ff">
            <rect x="44" y="43" width="6" height="12" rx="3" />
            <rect x="70" y="43" width="6" height="12" rx="3" />
          </g>
          <path
            d="M56 55 Q60 60 64 55"
            stroke="#a2fbff"
            strokeWidth="2.4"
            fill="none"
          />
          <path d="M40 56 H43 M77 56 H80" stroke="#fe97bb" strokeWidth="2.5" />
        </g>
      </g>
    </svg>
  )
}
