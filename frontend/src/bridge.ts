export type LoginProfile = { server: string; user: string }
export type Session = {
  loginWarning?: string
  user: string
  displayName?: string
  watermarkUser?: string
  needOTP: boolean
  setupTOTP?: boolean
  canTOTP?: boolean
  canSMS?: boolean
  watermark: boolean
  watermarkError?: string
}
export type Connection = Session & { demo: boolean; server: string }
export type TableCounts = { tables: number; views: number }
export type Query = { instance: string; database: string; sql: string; limit: number }
export type Result = {
  columns: string[]
  rows: (string | null)[][]
  duration: string
  delay: string
  masked: boolean
  ruleHit: boolean
}
export type Reply = {
  id: string
  exportReason: string
  data: Result
  denied?: { database: string; table: string }
  queried?: { instance: string; database: string; table: string; columns?: string[] }
}
export type SQLRisk = {
  id: string
  level: 'high' | 'medium'
  statement: number
  title: string
  detail: string
}
export type SQLAudit = {
  valid: boolean
  line?: number
  column?: number
  error?: string
  statementCount: number
  dmlCount: number
  ddlCount: number
  sqlType?: string
  tables?: string[]
  operations?: string[]
  highRisk: boolean
  risks?: SQLRisk[]
}
export type SQLCheck = {
  line: number
  column: number
  message: string
  change: boolean
  risk: string
  highRisk?: boolean
  statementCount?: number
  sqlType?: string
  risks?: SQLRisk[]
}
export type Change = Omit<Query, 'limit'> & {
  group: string
  title: string
  demandURL: string
  noBackup?: boolean
}
export type ChangeReview = {
  flow: string
  warnings: number
  errors: number
  affected: number
  advice: string
  advices?: string[]
  audit: SQLAudit
}
export type WorkKind = 'sql' | 'access' | 'changes'
export type WorkAction = 'approve' | 'reject' | 'execute'
export type WorkItem = {
  key: string
  title: string
  group: string
  owner: string
  created: string
  status: string
  stage: string
  sqlType?: string
  instance?: string
  database?: string
  backup?: string
}
export type WorkPage = { total: number; rows: WorkItem[] }
export type WorkFilterPreset = {
  id: string
  name: string
  users: string[]
}
export type WorkTabFilters = {
  activeId: string
  presets: WorkFilterPreset[]
}
export type WorkUserCount = {
  user: string
  count: number
}
export type WorkFilteredPage = {
  total: number
  rawTotal: number
  scanned: number
  truncated: boolean
  rows: WorkItem[]
  sourcePages: number[]
  users: WorkUserCount[]
}
export type WorkDetail = {
  item: WorkItem
  id: string
  instance: string
  database: string
  sql: string
  sqlType?: string
  tables: string
  limit: number
  expires: string
  flow: string
  lastOperation: string
  backup: string
  canReview: boolean
  canExecute: boolean
  audit?: SQLAudit
  confirmedRisks?: string[]
}
export type WorkBatchTarget = {
  key: string
  sourcePage: number
}
export type WorkBatchEntry = {
  key: string
  sourcePage: number
  detail: WorkDetail
  error?: string
}
export type WorkBatchActionItem = {
  sourcePage: number
  shown: WorkDetail
}
export type WorkBatchItemOutcome = {
  key: string
  id: string
  title: string
  owner: string
  success: boolean
  error?: string
}
export type WorkBatchResult = {
  succeeded: number
  failed: number
  outcomes: WorkBatchItemOutcome[]
}
export type Favorite = Omit<Query, 'limit'> & { alias: string }
export type Application = Omit<Query, 'sql'> & {
  title: string
  table: string
  group: string
  expires: string
}
export type ApplicationReceipt = { detailURL: string; listURL: string }
export type ApplicationContext = {
  groups: string[]
  matching: string[]
  incomplete: boolean
  database: string
  table: string
}
export type Grant = Application & { status: string; owner: string; detailURL: string; applyID?: string }
export type ApplicationProgress = { status: string; flow: string; lastOperation: string }
export type AccessGrant = Pick<Application, 'instance' | 'database' | 'table' | 'expires' | 'limit'>
export type AccessSnapshot = { grants: AccessGrant[]; complete: boolean }
export type ExportRequest = {
  name: string
  format: 'csv' | 'xlsx'
  scope: 'all' | 'selected' | 'filtered'
  rowIds: number[] | null
  columnIds: number[]
  noHeader: boolean
  partSize: number
}
export type ExportTask = {
  id: string
  path: string
  format: string
  parts: number
  done: number
  total: number
  direct: boolean
  capped: boolean
  batches: number
  masked: boolean
  started: number
  watermarked?: boolean
  watermarkNote?: string
  ended: number
  status: 'queued' | 'running' | 'canceling' | 'canceled' | 'failed' | 'denied' | 'completed'
  error: string
}
export type UpdateSettings = { version: string; repository: string }
export type UpdateResult = { tag: string; ready: boolean; file: string; size: number }
export type UpdateProgress = {
  phase: 'checksum' | 'downloading' | 'retrying' | 'verifying'
  downloaded: number
  speed: number
}
export type MCPScope = {
  instance: string
  database: string
  environment: string
  tables: string[]
  note: string
}
export type MCPSettings = {
  scopes: MCPScope[]
  pairMinutes: number
  idleMinutes: number
  maxClients: number
  maxRows: number
  allowDetails: boolean
  rules: string
}
export type MCPState = {
  enabled: boolean
  settings: MCPSettings
  config: string
  clients: { id: string; code: string; fingerprint: string; paired: boolean; expires: string }[]
  logs: { time: string; tool: string; status: string; instance: string; database: string }[]
}
export type MCPAction = 'allow' | 'trust' | 'deny' | 'disconnect'
type API = {
  MCPStatus(): Promise<MCPState>
  SaveMCPSettings(settings: MCPSettings): Promise<MCPState>
  SetMCPEnabled(enabled: boolean): Promise<MCPState>
  DecideMCPClient(id: string, action: MCPAction): Promise<MCPState>
  UpdateSettings(): Promise<UpdateSettings>
  CheckUpdate(repository: string): Promise<UpdateResult>
  DownloadUpdate(tag: string): Promise<string>
  CancelUpdate(): Promise<void>
  OpenUpdateFolder(): Promise<void>
  SavedLogin(): Promise<LoginProfile>
  ForgetLogin(): Promise<void>
  LoginAndRemember(server: string, user: string, password: string, confirmed: boolean): Promise<Session>
  Login(server: string, user: string, password: string, confirmed: boolean): Promise<Session>
  Demo(): Promise<Session>
  Verify(code: string): Promise<Session>
  PrepareTOTP(): Promise<string>
  SendLoginSMS(): Promise<void>
  VerifyOTP(method: 'totp' | 'sms', code: string, confirmBinding: boolean): Promise<Session>
  Logout(): Promise<void>
  SetWatermark(enabled: boolean): Promise<void>
  Refresh(): Promise<Session>
  DatabasePreferences(instance: string): Promise<string[] | null>
  SaveDatabasePreferences(instance: string, names: string[] | null): Promise<void>
  Instances(): Promise<string[]>
  Resources(instance: string, database: string, table: string): Promise<string[]>
  TableCounts(instance: string, database: string): Promise<TableCounts>
  Describe(instance: string, database: string, table: string): Promise<string>
  CheckSQL(text: string): Promise<SQLCheck>
  InspectChangeSQL(text: string, database: string, instance: string, noBackup: boolean): Promise<SQLAudit>
  ChangeGroups(): Promise<string[]>
  ChangeInstances(group: string): Promise<string[]>
  ChangeDatabases(group: string, instance: string): Promise<string[]>
  ReviewChange(req: Change): Promise<ChangeReview>
  SubmitChange(req: Change, confirmed: boolean): Promise<string>
  WorkPage(kind: WorkKind, page: number, countsOnly: boolean): Promise<WorkPage>
  FilteredWorkPage(kind: WorkKind, page: number, users: string[]): Promise<WorkFilteredPage>
  WorkUsers(kind: WorkKind): Promise<WorkUserCount[]>
  WorkFilters(): Promise<Record<WorkKind, WorkTabFilters>>
  SaveWorkFilters(kind: WorkKind, tab: WorkTabFilters): Promise<void>
  WorkDetail(kind: WorkKind, page: number, key: string): Promise<WorkDetail>
  ActOnWork(
    kind: WorkKind,
    page: number,
    shown: WorkDetail,
    action: WorkAction,
    remark: string,
    confirmed: boolean,
  ): Promise<void>
  InspectWorkBatch(kind: WorkKind, targets: WorkBatchTarget[]): Promise<WorkBatchEntry[]>
  BatchActOnWork(
    kind: WorkKind,
    items: WorkBatchActionItem[],
    action: 'approve' | 'reject',
    remark: string,
    confirmed: boolean,
  ): Promise<WorkBatchResult>
  Query(tab: string, req: Query): Promise<Reply>
  Release(tab: string): Promise<void>
  StartExport(tab: string, id: string, req: ExportRequest): Promise<string>
  StartCSVExport(req: Query, name: string, batchSize: number, maxRows: number): Promise<string>
  ExportTasks(): Promise<ExportTask[]>
  CancelExport(id: string): Promise<void>
  OpenExportFolder(id: string): Promise<void>
  Favorites(): Promise<Favorite[] | null>
  SaveFavorites(items: Favorite[]): Promise<void>
  ApplicationContext(
    instance: string,
    database: string,
    table: string,
    sql: string,
  ): Promise<ApplicationContext>
  GroupInstances(group: string): Promise<string[]>
  Applications(): Promise<Grant[]>
  ApplicationProgress(applyID: string): Promise<ApplicationProgress>
  Privileges(): Promise<Grant[]>
  QueryAccess(): Promise<AccessSnapshot>
  Apply(req: Application, confirmed: boolean): Promise<ApplicationReceipt>
}
declare global {
  interface Window {
    go?: { desktop: { App: API } }
    runtime?: {
      ClipboardSetText?: (text: string) => Promise<boolean>
      EventsOn?: (event: 'update:progress', receive: (progress: UpdateProgress) => void) => () => void
    }
  }
}

// 原生剪贴板异步失败时，仅当要复制的内容仍在当前视图中才尝试浏览器接口。
export async function copyText(text: string, current: () => boolean): Promise<boolean> {
  if (!text || !current()) return false
  try {
    if (window.runtime?.ClipboardSetText && (await window.runtime.ClipboardSetText(text))) return true
  } catch {
    // 原生剪贴板不可用，继续尝试 WebView 提供的接口。
  }
  if (!current()) return false
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}

export function message(e: unknown) {
  return e instanceof Error ? e.message : String(e)
}
// 每轮登录使用独立的代理。旧窗口返回的过期响应不能注销新会话。
let generation = 0
export function resetBridge() {
  generation++
}
export function api(): API {
  const target = window.go?.desktop?.App
  if (!target) throw new Error('请使用 Archery Desktop 桌面程序打开')
  const at = generation
  return new Proxy(target, {
    get(obj, name: keyof API) {
      return async (...args: unknown[]) => {
        try {
          return await Reflect.apply(obj[name], obj, args)
        } catch (e) {
          if (at === generation && message(e).includes('会话已过期'))
            window.dispatchEvent(new Event('session-expired'))
          throw e
        }
      }
    },
  })
}
