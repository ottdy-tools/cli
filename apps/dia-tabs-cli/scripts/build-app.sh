#!/bin/sh
# DiaTabsCLI.app 을 만들고 ad-hoc 서명한다. 둘째 인자가 universal 이면 arm64·x86_64 를 합친 앱을 만든다.
set -eu

here=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
  printf '사용법: %s <만들 .app 경로> [universal]\n' "$0" >&2
  exit 2
fi
app=$1
if [ -e "$app" ]; then
  printf '이미 있습니다: %s\n' "$app" >&2
  exit 1
fi

mkdir -p "$app/Contents/MacOS"
cp "$here/bridge/Info.plist" "$app/Contents/Info.plist"
exe=$app/Contents/MacOS/DiaTabsCLI
case ${2:-} in
  universal)
    for arch in arm64 x86_64; do
      swiftc -O -target "$arch-apple-macos14" "$here/bridge/main.swift" -o "$exe.$arch"
    done
    lipo -create "$exe.arm64" "$exe.x86_64" -output "$exe"
    rm -f "$exe.arm64" "$exe.x86_64"
    ;;
  '') swiftc -O "$here/bridge/main.swift" -o "$exe" ;;
  *)
    printf '모르는 인자: %s\n' "$2" >&2
    exit 2
    ;;
esac
codesign --force --sign - "$app"
