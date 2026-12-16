// Bundle the local demo in one file that also works without a web server.
import { readFile, writeFile } from 'node:fs/promises'
import { build } from 'vite'
process.env.PILOT_DEMO = '1'
const { output } = await build({
  build: {
    write: false,
    modulePreload: false,
    cssCodeSplit: false,
    assetsInlineLimit: 3 * 1024 * 1024,
    rollupOptions: { output: { inlineDynamicImports: true } },
  },
})
const js = output.find((asset) => asset.isEntry)
const css = output.find((asset) => asset.fileName.endsWith('.css'))
const licenses = await Promise.all(
  ['JetBrainsMono-OFL.txt', 'NerdFonts.md'].map((name) =>
    readFile('public/licenses/' + name, 'utf8'),
  ),
)
const html = await readFile('index.html', 'utf8')
await writeFile(
  'pilot-demo.html',
  html
    .replace(
      '</body>',
      () =>
        '<script type="text/plain" id="font-licenses">' +
        licenses.join('\n') +
        '</script></body>',
    )
    .replace('</head>', () => '<style>' + css.source + '</style></head>')
    .replace(
      /<script type="module" src="\/src\/main.jsx"><\/script>/,
      () =>
        '<script type="module">' +
        js.code.replaceAll('</script', '<\\/script') +
        '</script>',
    ),
)
