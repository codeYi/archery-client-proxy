import { referencedTables } from './sqlCompletion'
import type { SQLCheck } from '../bridge'
import 'monaco-editor/esm/nls.messages.zh-cn.js'
import 'monaco-editor/esm/vs/editor/contrib/hover/browser/hoverContribution.js'
import {
  editor,
  languages,
  MarkerSeverity,
  KeyCode,
  KeyMod,
  Range,
} from 'monaco-editor/esm/vs/editor/editor.api.js'
import EditorWorker from 'monaco-editor/esm/vs/editor/editor.worker.js?worker'
import { conf, language } from 'monaco-editor/esm/vs/basic-languages/mysql/mysql.js'
import 'monaco-editor/esm/vs/editor/browser/coreCommands.js'
import 'monaco-editor/esm/vs/editor/contrib/bracketMatching/browser/bracketMatching.js'
import 'monaco-editor/esm/vs/editor/contrib/clipboard/browser/clipboard.js'
import 'monaco-editor/esm/vs/editor/contrib/comment/browser/comment.js'
import 'monaco-editor/esm/vs/editor/contrib/contextmenu/browser/contextmenu.js'
import 'monaco-editor/esm/vs/editor/contrib/find/browser/findController.js'
import 'monaco-editor/esm/vs/editor/contrib/linesOperations/browser/linesOperations.js'
import 'monaco-editor/esm/vs/editor/contrib/placeholderText/browser/placeholderText.contribution.js'
import 'monaco-editor/esm/vs/editor/contrib/snippet/browser/snippetController2.js'
import 'monaco-editor/esm/vs/editor/contrib/suggest/browser/suggestController.js'
import 'monaco-editor/esm/vs/editor/contrib/tokenization/browser/tokenization.js'
import 'monaco-editor/esm/vs/editor/contrib/wordOperations/browser/wordOperations.js'
import 'monaco-editor/esm/vs/base/browser/ui/codicons/codicon/codicon.css'

globalThis.MonacoEnvironment = { getWorker: () => new EditorWorker() }

// 只注册 MySQL 语法，避免默认入口同时引入无关的编辑器扩展。
languages.register({ id: 'mysql', aliases: ['MySQL'] })
languages.setLanguageConfiguration('mysql', conf)
languages.setMonarchTokensProvider('mysql', language)

editor.defineTheme('archery-light', {
  base: 'vs',
  inherit: true,
  rules: [
    { token: 'keyword', foreground: '205BCA', fontStyle: 'bold' },
    { token: 'predefined', foreground: '7543B6' },
    { token: 'comment', foreground: '76869C' },
    { token: 'string', foreground: '04755F' },
    { token: 'number', foreground: 'AC4F17' },
    { token: 'identifier', foreground: '1D334F' },
  ],
  colors: {
    'editor.background': '#FFFFFF',
    'editor.foreground': '#20334D',
    'editorLineNumber.foreground': '#9AAAC0',
    'editorLineNumber.activeForeground': '#235CCE',
    'editorCursor.foreground': '#235CCE',
    'editor.lineHighlightBackground': '#F4F8FF',
    'editor.lineHighlightBorder': '#00000000',
    'editor.selectionBackground': '#D5E6FF',
  },
})

export function createModel(text: string) {
  const model = editor.createModel(text, 'mysql')
  model.updateOptions({ tabSize: 2, insertSpaces: true })
  return model
}

export function createEditor(host: HTMLElement, run: () => void, format: () => void) {
  const pane = editor.create(host, {
    model: null,
    theme: 'archery-light',
    ariaLabel: 'SQL 查询编辑器',
    placeholder: '输入 SQL，或从左侧选择数据表',
    automaticLayout: true,
    scrollBeyondLastLine: false,
    minimap: { enabled: false },
    stickyScroll: { enabled: false },
    folding: false,
    links: false,
    lineNumbersMinChars: 3,
    lineDecorationsWidth: 14,
    renderLineHighlight: 'all',
    overviewRulerLanes: 0,
    hideCursorInOverviewRuler: true,
    quickSuggestions: { other: true, comments: false, strings: false },
    quickSuggestionsDelay: 130,
    suggestOnTriggerCharacters: true,
    wordBasedSuggestions: 'off',
    suggest: { showWords: false, preview: false, localityBonus: false },
    scrollbar: { verticalScrollbarSize: 9, horizontalScrollbarSize: 9 },
    fontFamily: '"Cascadia Mono", Consolas, "SFMono-Regular", Menlo, monospace',
    fontSize: 14,
    lineHeight: 23,
    padding: { top: 12, bottom: 12 },
  })
  const runAction = pane.addAction({
    id: 'archery.run',
    label: '运行查询或发起变更',
    keybindings: [KeyMod.CtrlCmd | KeyCode.Enter],
    contextMenuGroupId: '1_modification',
    run,
  })
  const formatAction = pane.addAction({
    id: 'archery.format',
    label: '格式化 SQL',
    keybindings: [KeyMod.Alt | KeyMod.Shift | KeyCode.KeyF],
    contextMenuGroupId: '1_modification',
    run: format,
  })
  pane.onDidDispose(() => {
    runAction.dispose()
    formatAction.dispose()
  })
  return pane
}

export function markSyntax(model: editor.ITextModel, issue?: SQLCheck) {
  if (!issue?.message) {
    editor.setModelMarkers(model, 'mysql', [])
    return
  }
  const lineNumber = Math.min(issue.line, model.getLineCount())
  const column = Math.min(issue.column, model.getLineMaxColumn(lineNumber))
  const word = model.getWordAtPosition({ lineNumber, column })
  editor.setModelMarkers(model, 'mysql', [
    {
      severity: MarkerSeverity.Error,
      message: issue.message,
      startLineNumber: lineNumber,
      endLineNumber: lineNumber,
      startColumn: word?.startColumn ?? column,
      endColumn: word?.endColumn ?? column + 1,
    },
  ])
}

const keywords = [
  'INSERT INTO',
  'VALUES',
  'UPDATE',
  'SET',
  'DELETE FROM',
  'REPLACE INTO',
  'ON DUPLICATE KEY UPDATE',
  'CREATE TABLE',
  'ALTER TABLE',
  'DROP TABLE',
  'CREATE INDEX',
  'DROP INDEX',
  'ADD COLUMN',
  'MODIFY COLUMN',
  'PRIMARY KEY',
  'NOT NULL',
  'DEFAULT',
  'CURRENT_TIMESTAMP',
  'WITH',
  'EXISTS',
  'IS NOT NULL',
  'SELECT',
  'FROM',
  'WHERE',
  'AND',
  'OR',
  'NOT',
  'NULL',
  'IS NULL',
  'AS',
  'DISTINCT',
  'IN',
  'LIKE',
  'BETWEEN',
  'LEFT JOIN',
  'INNER JOIN',
  'RIGHT JOIN',
  'JOIN',
  'ON',
  'UNION ALL',
  'GROUP BY',
  'ORDER BY',
  'ASC',
  'DESC',
  'LIMIT',
  'OFFSET',
  'HAVING',
  'SHOW',
  'EXPLAIN',
  'COUNT',
  'SUM',
  'AVG',
  'MAX',
  'MIN',
  'IFNULL',
  'CASE',
  'WHEN',
  'THEN',
  'ELSE',
  'END',
]

interface Catalog {
  databases: string[]
  tables: string[]
  columns: () => string[]
  loadColumns: (table: string) => Promise<string[]>
  activeDatabase: string
}

export function complete(pane: editor.IStandaloneCodeEditor, catalog: Catalog) {
  const kinds = languages.CompletionItemKind
  return languages.registerCompletionItemProvider('mysql', {
    triggerCharacters: ['.', ' '],
    async provideCompletionItems(model, position, context, token) {
      if (model !== pane.getModel()) return
      const { lineNumber, column } = position
      const { startColumn, word } = model.getWordUntilPosition(position)
      const line = model.getLineContent(lineNumber)
      const quoted = line[startColumn - 2] === '`'
      const start = quoted ? startColumn - 1 : startColumn
      const end = quoted && line[column - 1] === '`' ? column + 1 : column
      const range = new Range(lineNumber, start, lineNumber, end)
      const before = line.slice(0, start - 1)
      const qualifier = before.match(/(?:`([^`]+)`|([\p{L}\d_$]+))\.$/u)
      const name = qualifier?.[1] ?? qualifier?.[2]
      const inFrom = /\b(?:from|join|update|into|table)\s+$/i.test(before)
      if (
        context.triggerCharacter === ' ' &&
        !inFrom &&
        !/\b(?:select|set|where|on|by)\s+$/i.test(before)
      )
        return
      const suggestions: languages.CompletionItem[] = []
      const term = word.toLowerCase()
      let incomplete = false
      function add(values: string[], kind: languages.CompletionItemKind, detail: string, rank: number) {
        let count = 0
        for (const label of values) {
          if (!label || !label.toLowerCase().includes(term)) continue
          if (++count > 200) {
            incomplete = true
            break
          }
          const insertText = kind === kinds.Keyword ? label : '`' + label.replaceAll('`', '``') + '`'
          suggestions.push({ label, insertText, kind, range, detail, sortText: rank + label })
        }
      }
      if (!qualifier) {
        if (!quoted) add(keywords, kinds.Keyword, 'MySQL', inFrom ? 4 : 2)
        add(catalog.databases, kinds.Module, '数据库', 3)
      }
      const version = model.getVersionId()
      const refs = inFrom
        ? []
        : referencedTables(
            model.getValue(),
            model.getOffsetAt(position),
            catalog.activeDatabase,
            catalog.tables,
            name,
          )
      if (!qualifier || (name === catalog.activeDatabase && !refs.length)) {
        add(catalog.tables, kinds.Class, '表', inFrom || qualifier ? 0 : 1)
      }
      if (refs.length) {
        const fields = await Promise.all(refs.map((table) => catalog.loadColumns(table)))
        if (
          token.isCancellationRequested ||
          model !== pane.getModel() ||
          model.getVersionId() !== version
        )
          return
        fields.forEach((values, i) => add(values, kinds.Field, refs[i] + ' · 字段', 0))
      } else if (!qualifier && !inFrom) add(catalog.columns(), kinds.Field, '字段', 0)
      return { suggestions, incomplete }
    },
  })
}
