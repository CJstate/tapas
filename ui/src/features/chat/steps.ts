// A work step's words: what pi's tool call does, in plain language, as the
// Intelligence Hub's work steps say it ("Read sales.csv"). While it runs the
// step says it in the present ("Reading sales.csv"). Pi's own tools are
// named; any other tool goes by its name.

type Words = { doing: string; done: string }

/** The last part of a path, so a step stays one short line. */
function base(path: string): string {
  const parts = path.replace(/\/+$/, '').split('/')
  return parts.at(-1) || path
}

/** The first line of a command, cut to a length that fits the row. */
function short(text: string, max = 60): string {
  const line = text.trim().split('\n')[0]
  return line.length > max ? `${line.slice(0, max - 1)}…` : line
}

function str(input: unknown, key: string): string | undefined {
  if (!input || typeof input !== 'object') return undefined
  const v = (input as Record<string, unknown>)[key]
  return typeof v === 'string' && v.trim() ? v : undefined
}

/** "some_tool" reads as "Some tool". */
function humanize(name: string): string {
  const words = name.replace(/[_-]+/g, ' ').trim()
  return words ? words[0].toUpperCase() + words.slice(1) : name
}

function wordsOf(tool: string, input: unknown): Words {
  const path = str(input, 'path')
  const file = path ? base(path) : undefined
  const pattern = str(input, 'pattern')
  const command = str(input, 'command')
  switch (tool) {
    case 'read':
      return file ? { doing: `Reading ${file}`, done: `Read ${file}` } : { doing: 'Reading a file', done: 'Read a file' }
    case 'write':
      return file ? { doing: `Writing ${file}`, done: `Wrote ${file}` } : { doing: 'Writing a file', done: 'Wrote a file' }
    case 'edit':
      return file ? { doing: `Editing ${file}`, done: `Edited ${file}` } : { doing: 'Editing a file', done: 'Edited a file' }
    case 'bash':
      return command ? { doing: `Running ${short(command)}`, done: `Ran ${short(command)}` } : { doing: 'Running a command', done: 'Ran a command' }
    case 'grep':
      return pattern ? { doing: `Searching for ${short(pattern, 40)}`, done: `Searched for ${short(pattern, 40)}` } : { doing: 'Searching files', done: 'Searched files' }
    case 'find':
      return pattern ? { doing: `Finding ${short(pattern, 40)}`, done: `Found ${short(pattern, 40)}` } : { doing: 'Finding files', done: 'Found files' }
    case 'ls':
      return { doing: `Listing ${file ?? 'the folder'}`, done: `Listed ${file ?? 'the folder'}` }
    default:
      return { doing: humanize(tool), done: humanize(tool) }
  }
}

/** The step's title: in the present while it runs, else in the past. */
export function stepTitle(tool: string, input: unknown, running: boolean): string {
  const w = wordsOf(tool, input)
  return running ? w.doing : w.done
}
