import React from 'react'
import { Alert, Badge, Card, Progress, StatusPanel } from '@avel/ui'

const fields = (obj, ...keys) =>
  obj !== null &&
  typeof obj === 'object' &&
  Object.keys(obj).length === keys.length &&
  keys.every((key) => Object.hasOwn(obj, key))
const short = (value, limit) =>
  typeof value === 'string' && value.trim() !== '' && value.length <= limit
const tones = ['success', 'warning', 'danger', 'info']
const status = (item) => tones.includes(item.tone) && short(item.label, 48)

function block(data) {
  if (
    fields(data, 'type', 'label', 'value') &&
    data.type === 'Progress' &&
    short(data.label, 48) &&
    Number.isFinite(data.value) &&
    data.value >= 0 &&
    data.value <= 100
  )
    return (
      <Progress
        label={data.label + ' · ' + data.value + '%'}
        value={data.value}
      />
    )

  if (!short(data?.title, 100)) return null
  const { title, tone, label, text, rows } = data
  switch (data.type) {
    case 'Alert':
      if (
        fields(data, 'type', 'title', 'tone', 'text') &&
        tones.includes(tone) &&
        short(text, 400)
      )
        return (
          <Alert title={title} tone={tone}>
            {text}
          </Alert>
        )
      break
    case 'StatusPanel':
      if (
        fields(data, 'type', 'title', 'tone', 'label', 'text') &&
        status(data) &&
        short(text, 400)
      )
        return (
          <StatusPanel
            title={title}
            status={tone}
            statusLabel={label}
            description={text}
          />
        )
      break
    case 'Card':
      if (
        fields(data, 'type', 'title', 'rows') &&
        Array.isArray(rows) &&
        rows.length > 0 &&
        rows.length <= 12 &&
        rows.every(
          (row) =>
            fields(row, 'name', 'label', 'tone') &&
            short(row.name, 100) &&
            status(row),
        )
      )
        return (
          <Card className="ai-card">
            <strong>{title}</strong>
            <dl>
              {rows.map((row, i) => (
                <div key={i}>
                  <dt>{row.name}</dt>
                  <dd>
                    <Badge tone={row.tone}>{row.label}</Badge>
                  </dd>
                </div>
              ))}
            </dl>
          </Card>
        )
  }
  return null
}

// Inspect the parsed code fence only. Invalid or unknown blocks stay literal code.
export function AssistantBlock({
  node,
  children,
}: React.PropsWithChildren<import('react-markdown').ExtraProps>) {
  const code = node?.children[0]
  if (
    code?.type === 'element' &&
    Array.isArray(code.properties.className) &&
    code.properties.className.includes('language-avel-ui') &&
    code.children[0]?.type === 'text'
  ) {
    let data
    try {
      data = JSON.parse(code.children[0]?.value)
    } catch {
      return <pre>{children}</pre>
    }
    const component = block(data)
    if (component) return <div className="ai-widget">{component}</div>
  }
  return <pre>{children}</pre>
}
