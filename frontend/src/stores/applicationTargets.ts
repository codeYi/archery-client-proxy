import { computed, ref, type Ref } from 'vue'
import { api, message, type Application } from '../bridge'
import type { ApplicationSource } from './tabs'

type Target = Pick<Application, 'instance' | 'database' | 'table'>
export type TargetChange = 'group' | 'instance' | 'database' | 'scope'

// 申请使用独立的资源组目录，工作台目标仅在首次选组时作为候选，逐级核实。
export function useApplicationTargets(
  req: Application,
  scope: Ref<'db' | 'table'>,
  initial: ApplicationSource,
) {
  const { instance, database, table, sql } = initial
  const groups = ref<string[]>([])
  const matching = ref<string[]>([])
  const incomplete = ref(false)
  const targetDB = ref('')
  const targetTable = ref('')
  const candidates = computed(() => (incomplete.value || matching.value.length > 1 ? matching.value : []))
  const instances = ref<string[]>([])
  const dbs = ref<string[]>([])
  const tables = ref<string[]>([])
  const phase = ref<'' | '资源组' | '实例' | '数据库' | '数据表'>('')
  const failed = ref('')
  const hasGroup = computed(() => !!req.group && groups.value.includes(req.group))
  const hasInstance = computed(
    () => hasGroup.value && !!req.instance && instances.value.includes(req.instance),
  )
  const hasDatabase = computed(
    () => hasInstance.value && !!req.database && dbs.value.includes(req.database),
  )
  const validTarget = computed(
    () =>
      !phase.value &&
      !failed.value &&
      hasDatabase.value &&
      (scope.value === 'db' || (!!req.table && tables.value.includes(req.table))),
  )
  const hint = computed(() => {
    if (phase.value) return '正在读取' + phase.value + '…'
    if (failed.value) return failed.value
    if (!groups.value.length) return '当前账号没有可申请的资源组，请刷新或联系管理员。'
    if (!hasGroup.value) {
      if (!instance) return '请先选择资源组，再选择该组下的实例、数据库和数据表。'
      if (incomplete.value)
        return '部分资源组未能核实，请手动选择资源组或刷新。当前实例为 ' + instance + '。'
      if (matching.value.length > 1)
        return '多个资源组包含实例 ' + instance + '，请选择标有“匹配当前实例”的资源组。'
      return '未找到与实例 ' + instance + ' 匹配的资源组，请手动选择或刷新。'
    }
    if (!instances.value.length) return '该资源组下没有可查询的只读 MySQL 实例，请切换资源组或刷新。'
    if (instance && !req.instance && !instances.value.includes(instance))
      return '该资源组不包含当前实例 ' + instance + '，请核对资源组或手动选择实例。'
    if (hasInstance.value && !dbs.value.length) return '该实例下没有可用数据库，请切换实例或刷新。'
    if (
      instance === req.instance &&
      !req.database &&
      targetDB.value &&
      !dbs.value.includes(targetDB.value)
    )
      return '当前实例的可见列表中没有数据库 ' + targetDB.value + '，请核对实例或手动选择数据库。'
    if (hasDatabase.value && scope.value === 'table' && !tables.value.length)
      return '该数据库下没有可用数据表，请切换数据库或刷新。'
    if (hasDatabase.value && scope.value === 'table' && !req.table && instance === req.instance) {
      if (
        req.database === targetDB.value &&
        targetTable.value &&
        !tables.value.includes(targetTable.value)
      )
        return '当前数据库的可见列表中没有表 ' + targetTable.value + '，请核对库表或刷新。'
      return '请核对申请范围并选择数据表。'
    }
    return ''
  })

  let version = 0
  let prefill: Target | undefined
  let manualGroup = ''

  function stop() {
    version++
    phase.value = ''
  }

  async function update(source: TargetChange | 'refresh' = 'refresh') {
    const seq = ++version
    const reloadInstances = source === 'refresh' || source === 'group'
    const reloadDBs = reloadInstances || source === 'instance'
    const oldGroup = req.group
    const previous = { instance: req.instance, database: req.database, table: req.table }
    let wanted = prefill
    if (source === 'group') manualGroup = req.group
    if (source === 'instance' || source === 'database') prefill = wanted = undefined
    failed.value = ''
    // 每一级先清空下级值和选项，再发起异步请求，避免旧选项仍可提交。
    if (source === 'refresh') {
      req.group = ''
      groups.value = []
      matching.value = []
      incomplete.value = false
    }
    if (reloadInstances) {
      req.instance = ''
      instances.value = []
    }
    if (reloadDBs) {
      req.database = ''
      dbs.value = []
    }
    req.table = ''
    tables.value = []
    try {
      if (source === 'refresh') {
        phase.value = '资源组'
        const context = await api().ApplicationContext(instance, database, table, sql)
        if (seq !== version) return
        groups.value = context.groups ?? []
        matching.value = groups.value.filter((name) => context.matching?.includes(name))
        incomplete.value = context.incomplete
        targetDB.value = context.database
        targetTable.value = context.table
        // 用户选过的组仍可见时保留其选择。自动匹配则必须在每次刷新时重新核实唯一性。
        if (!groups.value.includes(manualGroup)) manualGroup = ''
        const options = instance ? matching.value : groups.value
        req.group = manualGroup || (!incomplete.value && options.length === 1 ? options[0] : '')
        prefill = instance ? { instance, database: context.database, table: context.table } : undefined
        wanted = oldGroup === req.group && previous.instance ? previous : prefill
      }
      if (!hasGroup.value) return
      if (reloadInstances) {
        phase.value = '实例'
        const names = (await api().GroupInstances(req.group)) ?? []
        if (seq !== version) return
        instances.value = names
        if (wanted?.instance && names.includes(wanted.instance)) req.instance = wanted.instance
        else if (!instance && !wanted?.instance && names.length === 1) req.instance = names[0]
        if (req.instance) prefill = undefined
      }
      if (!hasInstance.value) return
      if (reloadDBs) {
        phase.value = '数据库'
        const names = (await api().Resources(req.instance, '', '')) ?? []
        if (seq !== version) return
        dbs.value = names
        if (wanted?.instance === req.instance && names.includes(wanted.database))
          req.database = wanted.database
      }
      if (scope.value === 'table' && hasDatabase.value) {
        phase.value = '数据表'
        const names = (await api().Resources(req.instance, req.database, '')) ?? []
        if (seq !== version) return
        tables.value = names
        if (
          wanted?.instance === req.instance &&
          wanted.database === req.database &&
          names.includes(wanted.table)
        )
          req.table = wanted.table
      }
    } catch (err) {
      if (seq === version) failed.value = phase.value + '读取失败，请点击右上角刷新。' + message(err)
    } finally {
      if (seq === version) phase.value = ''
    }
  }
  return { groups, candidates, instances, dbs, tables, validTarget, phase, hint, failed, update, stop }
}
