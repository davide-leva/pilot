import React from 'react'
import Markdown from 'react-markdown'
import gfm from 'remark-gfm'
import { AssistantBlock } from './AssistantBlock'

// Navigation stays in Pilot's source list. Model output never loads remote media.
const components: import('react-markdown').Components = {
  pre: AssistantBlock,
  a: ({ children }) => <>{children}</>,
  img: ({ alt }) => <>{alt}</>,
  table: ({ children }) => (
    <div className="ai-scroll">
      <table>{children}</table>
    </div>
  ),
  h1: ({ children }) => <h3>{children}</h3>,
  h2: ({ children }) => <h3>{children}</h3>,
}

export function AssistantMessage({ text }: { text: string }) {
  return (
    <div className="ai-text">
      <Markdown skipHtml remarkPlugins={[gfm]} components={components}>
        {text}
      </Markdown>
    </div>
  )
}
