// Return the range and text for one Enter operation. All offsets are textarea offsets.
export function yamlEnter(text: string, start: number, end = start) {
  const lineStart = text.lastIndexOf('\n', start - 1) + 1
  const left = text.slice(lineStart, start)
  const indent = left.match(/^[ \t]*/)![0]
  const content = left.slice(indent.length)
  const atEnd = /^[ \t]*(?:\n|$)/.test(text.slice(end))
  const item = /^-([ \t]+|$)/.exec(content)
  // A second Enter on an empty item exits the list without leaving a stray dash.
  if (item && atEnd && !content.slice(item[0].length).trim()) {
    return { start: lineStart + indent.length, end, insert: '' }
  }
  let next = indent
  if (atEnd && /^[\w.-]+:\s*(?:#.*)?$/.test(content)) {
    // Use the file's existing indentation (Go-generated YAML normally uses four spaces).
    const unit = text.match(/^([ \t]+)\S/m)?.[1] ?? '  '
    const adjacent = text.slice(end).match(/^[ \t]*\n([ \t]*)(-\s|\S)/)
    const list = /^(rules|proxy-groups|proxies|use|filter-list):/.test(content)
    if (adjacent && (adjacent[1].length > indent.length || (list && adjacent[2].startsWith('-') && adjacent[1] === indent))) {
      next = adjacent[1]
    } else {
      next += unit
    }
    if (list) next += '- '
  } else if (item && atEnd) {
    // A mapping inside a sequence continues with its next field.
    next += /^[\w.-]+:(?:\s|$)/.test(content.slice(item[0].length))
      ? ' '.repeat(item[0].length) : '- '
  }
  return { start, end, insert: '\n' + next }
}
