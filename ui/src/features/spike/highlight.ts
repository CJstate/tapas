// Spike (issue #26): code colours for the chat from the highlighter Tapas
// already has (features/files/fileSyntax: Shiki's JavaScript engine, colours
// as --code-* variables). No WebAssembly and no HTML string with style
// attributes, both of which the gateway's page policy refuses.
import type { CodeHighlighterPlugin, HighlightResult } from 'streamdown'
import type { Language } from '../files/fileKind'
import { tokenize } from '../files/fileSyntax'

const NAMES: Record<string, Exclude<Language, 'plain'>> = {
  python: 'python', py: 'python', markdown: 'markdown', md: 'markdown', json: 'json', yaml: 'yaml', yml: 'yaml',
  javascript: 'javascript', js: 'javascript', jsx: 'jsx', typescript: 'typescript', ts: 'typescript', tsx: 'tsx',
  html: 'html', css: 'css', sql: 'sql', shell: 'shell', sh: 'shell', bash: 'shell', shellscript: 'shell',
}

export const languageOf = (name: string): Language => NAMES[name.toLowerCase()] ?? 'plain'

export async function highlight(code: string, language: string): Promise<HighlightResult | null> {
  const lines = await tokenize(code, languageOf(language))
  return lines && { tokens: lines.map((l) => l.map((t) => ({ content: t.content, color: t.color }))) }
}

/** Streamdown's code plugin, answered by the Tapas highlighter. */
export const tapasCode: CodeHighlighterPlugin = {
  name: 'shiki',
  type: 'code-highlighter',
  getSupportedLanguages: () => Object.keys(NAMES),
  getThemes: () => ['javo-code', 'javo-code'],
  supportsLanguage: (l) => languageOf(l) !== 'plain',
  highlight({ code, language }, callback) {
    void highlight(code, language).then((r) => r && callback?.(r))
    return null
  },
}
