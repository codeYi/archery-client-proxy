import { execFileSync } from 'node:child_process'
import { lstatSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../', import.meta.url))
const output = 'build/bin/ArcheryDesktop.exe'
const previous = lstatSync(new URL('../' + output, import.meta.url), { throwIfNoEntry: false })
if (previous && !previous.isFile()) {
  throw new Error('请检查 Windows 产物路径，避免写入链接或目录。')
}

// 保留其他平台产物。缺少 WebView2 时由引导程序提示用户安装。
execFileSync('go', [
  'run', 'github.com/wailsapp/wails/v2/cmd/wails@v2.17.4', 'build',
  '-platform', 'windows/amd64', '-o', 'ArcheryDesktop.exe',
  '-webview2', 'download', '-f', '-trimpath', '-nosyncgomod',
], { cwd: root, stdio: 'inherit' })

// 交叉编译时也能核实平台和架构，无需运行 Windows 程序。
const metadata = execFileSync('go', ['version', '-m', output], { cwd: root, encoding: 'utf8' })
if (!/\bGOOS=windows\b/.test(metadata) || !/\bGOARCH=amd64\b/.test(metadata)) {
  throw new Error('未生成预期的 Windows x64 便携版。')
}
console.log('构建完成', output)
