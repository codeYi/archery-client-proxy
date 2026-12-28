import { api } from '../bridge'

export const descriptionCacheSeconds = 60
// 只保留最近使用的表，DDL 正文合计最多约 8 MiB。超长定义仍完整返回。
const maxTables = 64
const maxLength = 64 * 1024

export function useDescriptions() {
  const cache = new Map<string, { ddl: string; expires: number }>()
  const pending = new Map<string, Promise<string>>()

  function describe(instance: string, database: string, table: string, force = false): Promise<string> {
    const key = JSON.stringify([instance, database, table])
    const running = pending.get(key)
    if (running) return running

    const hit = cache.get(key)
    if (hit) {
      cache.delete(key)
      if (!force && hit.expires > Date.now()) {
        cache.set(key, hit)
        return Promise.resolve(hit.ddl)
      }
    }

    const request: Promise<string> = api()
      .Describe(instance, database, table)
      .then((ddl) => {
        if (!ddl?.trim()) throw new Error('未返回表结构')
        // 清空目录后，迟到的响应既不能回填旧值，也不能移除同名的新请求。
        if (pending.get(key) === request && ddl.length <= maxLength) {
          if (cache.size >= maxTables) cache.delete(cache.keys().next().value!)
          cache.set(key, { ddl, expires: Date.now() + descriptionCacheSeconds * 1000 })
        }
        return ddl
      })
      .finally(() => {
        if (pending.get(key) === request) pending.delete(key)
      })
    pending.set(key, request)
    return request
  }

  function clear() {
    cache.clear()
    pending.clear()
  }

  return { describe, clear }
}
