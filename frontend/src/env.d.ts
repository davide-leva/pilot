declare const __PILOT_OLD_IMPORT__: boolean
declare const __PILOT_VERSION__: string | null

interface Window {
  showSaveFilePicker?: (options: {
    suggestedName: string
  }) => Promise<FileSystemFileHandle>
}

declare namespace React {
  interface CSSProperties {
    '--metric-width'?: number | string
  }
}
