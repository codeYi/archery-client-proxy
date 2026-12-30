#!/bin/bash
# 在 macOS 上构建适用于 Apple 芯片和 Intel 的通用应用与磁盘镜像。
# 默认仅在本机临时签名，不访问 Apple 公证服务，也不发布产物。
# --sign 使用 MACOS_SIGN_IDENTITY 指定的 Developer ID Application 证书。
# --notarize 在签名后向 Apple 提交镜像，MACOS_NOTARY_PROFILE 是钥匙串中的配置名。
set -euo pipefail

die() { printf '构建停止：%s\n' "$*" >&2; exit 1; }
[[ "$(uname -s)" == Darwin ]] || die "请在 macOS 上运行此脚本。"
cd "$(dirname "$0")/.."
root="$(pwd -P)"
mode="${1:-local}"
[[ $# -le 1 ]] || die "用法：bash scripts/package-macos.sh [--sign|--notarize]"
case "$mode" in
  local) ;;
  --sign|--notarize)
    [[ -n "${MACOS_SIGN_IDENTITY:-}" && "$MACOS_SIGN_IDENTITY" != "-" ]] ||
      die "请将 MACOS_SIGN_IDENTITY 设置为钥匙串中开发者证书的名称或指纹。"
    if [[ "$mode" == --notarize ]]; then
      [[ -n "${MACOS_NOTARY_PROFILE:-}" ]] || die "请指定 MACOS_NOTARY_PROFILE。"
      xcrun --find notarytool >/dev/null
      xcrun --find stapler >/dev/null
    fi ;;
  *) die "用法：bash scripts/package-macos.sh [--sign|--notarize]" ;;
esac

for tool in go node npm xcrun ditto hdiutil codesign; do
  command -v "$tool" >/dev/null || die "未找到 ${tool}。"
done
xcrun --find clang >/dev/null
name="$(node -p 'require("./wails.json").name')"
exe="$(node -p 'require("./wails.json").outputfilename')"
[[ "$name" =~ ^[[:alnum:]][[:alnum:]_.-]*$ && "$exe" =~ ^[[:alnum:]][[:alnum:]_.-]*$ ]] ||
  die "请检查 wails.json 中的应用名和可执行文件名。"
bin="$root/build/bin"
app="$bin/$name.app"
dmg="$bin/$name.dmg"
mkdir -p "$bin"
[[ ! -L "$app" && ! -L "$dmg" && ! -d "$dmg" ]] || die "请检查产物路径，避免写入链接或目录。"

# -f 强制执行 wails.json 中的 npm ci，防止复用锁文件变更前的依赖。
# 不使用 -clean，以免清除 build/bin 里的其他平台产物。
go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.4 build \
  -platform darwin/universal -f -trimpath -nosyncgomod
[[ -x "$app/Contents/MacOS/$exe" ]] || die "未生成预期的应用包。"
tmp="$(mktemp -d "$bin/.dmg-build.XXXXXXXX")"
cleanup() {
  if [[ "$tmp" == "$bin"/.dmg-build.* && -d "$tmp" ]]; then
    rm -rf -- "$tmp"
  fi
}
trap cleanup EXIT

# 助手只处理本机 stdio / IPC，不链接桌面 UI。先合并并签名内层，再签整个应用。
version="$(node -p 'require("./wails.json").info.productVersion')"
helper="$app/Contents/MacOS/archery-mcp"
for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.version=$version" \
    -o "$tmp/mcp-$arch" ./cmd/archery-mcp
done
xcrun lipo -create "$tmp/mcp-arm64" "$tmp/mcp-amd64" -output "$helper"
xcrun lipo "$helper" -verify_arch arm64
xcrun lipo "$helper" -verify_arch x86_64
# 分别校验两种架构，兼容只接受一个架构参数的 lipo。
xcrun lipo "$app/Contents/MacOS/$exe" -verify_arch arm64
xcrun lipo "$app/Contents/MacOS/$exe" -verify_arch x86_64
if [[ "$mode" == local ]]; then
  codesign --force --sign - --timestamp=none "$helper"
  codesign --force --sign - --timestamp=none "$app"
else
  codesign --force --sign "$MACOS_SIGN_IDENTITY" --options runtime --timestamp "$helper"
  codesign --force --sign "$MACOS_SIGN_IDENTITY" --options runtime --timestamp "$app"
fi
codesign --verify --strict --verbose=2 "$helper"
codesign --verify --strict --verbose=2 "$app"

# 在独立目录装配镜像，避免将其他构建结果或本地配置一并分发。
mkdir "$tmp/volume"
ditto "$app" "$tmp/volume/$name.app"
ln -s /Applications "$tmp/volume/Applications"
image="$tmp/$name.dmg"
hdiutil create -volname "$name" -srcfolder "$tmp/volume" -format UDZO -fs HFS+ "$image"
if [[ "$mode" != local ]]; then
  codesign --sign "$MACOS_SIGN_IDENTITY" --timestamp "$image"
  codesign --verify --verbose=2 "$image"
fi
hdiutil verify "$image"

# 只有明确传入 --notarize 才上传。密钥不进入脚本、配置文件或命令参数。
if [[ "$mode" == --notarize ]]; then
  xcrun notarytool submit "$image" --keychain-profile "$MACOS_NOTARY_PROFILE" \
    --wait --output-format json > "$tmp/notary.json"
  node -e '
    const {id, status} = require(process.argv[1])
    console.log("Apple 公证任务", id, status)
    if (status !== "Accepted") process.exit(1)
  ' "$tmp/notary.json"
  for artifact in "$image" "$app"; do
    xcrun stapler staple "$artifact"
    xcrun stapler validate "$artifact"
  done
fi
mv -f "$image" "$dmg"
printf '构建完成\n%s\n%s\n' "$app" "$dmg"
