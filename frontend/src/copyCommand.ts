export async function copyCommand(
  command: string,
  element: HTMLElement | null,
) {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(command)
      return true
    }
  } catch {
    // Clipboard access may be restricted even on HTTPS.
  }
  // HTTP on a private network usually has no Clipboard API. Select only
  // the displayed command and leave it selected if copying is blocked.
  const selection = window.getSelection()
  if (!selection || !element?.isConnected || element.textContent !== command)
    return false
  const range = document.createRange()
  range.selectNodeContents(element)
  selection.removeAllRanges()
  selection.addRange(range)
  try {
    if (!document.execCommand('copy')) return false
    selection.removeAllRanges()
    return true
  } catch {
    return false
  }
}
