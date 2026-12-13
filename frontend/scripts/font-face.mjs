import { createHash } from 'node:crypto'

/** The inclusive code point ranges that hold exactly these code points. */
export function ranges(points) {
  const result = []
  for (const point of [...points].sort((a, b) => a - b)) {
    const last = result.at(-1)
    if (last && point === last[1] + 1) last[1] = point
    else result.push([point, point])
  }
  return result
}

/**
 * One `@font-face` rule. A subset file's rule names the file's digest, which
 * ties the committed file to the ranges declared for it.
 */
export function fontFace(face, file, unicodeRanges, content) {
  const hex = (point) => point.toString(16).toUpperCase()
  const terms = unicodeRanges.map(([from, to]) =>
    from === to ? `U+${hex(from)}` : `U+${hex(from)}-${hex(to)}`
  )
  const lines = []
  for (let index = 0; index < terms.length; index += 8)
    lines.push(`    ${terms.slice(index, index + 8).join(', ')}`)
  const digest = content
    ? `/* ${file.split('/').at(-1)} sha256 ${createHash('sha256').update(content).digest('hex')} */\n`
    : ''
  return `${digest}@font-face {
  font-family: '${face.family}';
  font-style: normal;
  font-weight: ${face.weight};
  font-display: swap;
  src: url(../${file.slice('src/'.length)}) format('woff2');
  unicode-range:
${lines.join(',\n')};
}
`
}
