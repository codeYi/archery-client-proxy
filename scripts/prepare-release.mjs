import { readFileSync, writeFileSync } from 'node:fs'

// 仅在每个发布任务的临时检出目录中执行。
const [tag, repository, repositoryId] = process.argv.slice(2)
const version = tag?.slice(1)
if (!/^v(?:0|[1-9]\d{0,4})(?:\.(?:0|[1-9]\d{0,4})){2}$/.test(tag) ||
    version.split('.').some(part => Number(part) > 65535)) {
  throw new Error('正式标签须为 vX.Y.Z，每段 0–65535 且无前导零。')
}
if (!/^[a-z\d](?:[a-z\d-]{0,37}[a-z\d])?\/[a-z\d_.-]{1,100}$/i.test(repository) ||
    /^\.{1,2}$/.test(repository.split('/')[1])) {
  throw new Error('需要 GitHub 仓库名 OWNER/REPO。')
}

const paths = ['wails.json', 'frontend/package.json', 'frontend/package-lock.json']
const files = paths.map(path => new URL('../' + path, import.meta.url))
const documents = files.map(file => JSON.parse(readFileSync(file, 'utf8')))
const [wails, frontend, lock] = documents
if (!/^[1-9]\d*$/.test(repositoryId) || !Number.isSafeInteger(Number(repositoryId))) {
  throw new Error('需要有效的 GitHub 仓库 ID。')
}
wails.info.productVersion = version
wails.updateRepository = repository
wails.updateRepositoryId = Number(repositoryId)
frontend.version = version
lock.version = version
lock.packages[''].version = version
files.forEach((file, index) => {
  writeFileSync(file, JSON.stringify(documents[index], null, 2) + '\n')
})
console.log('已注入正式版本', tag, repository)
