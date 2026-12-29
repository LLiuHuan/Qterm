package update

import (
	"path/filepath"
	"strings"
)

func darwinBundleFromExecutable(executable string) (string, bool) {
	clean := filepath.Clean(executable)
	macOS := filepath.Dir(clean)
	contents := filepath.Dir(macOS)
	bundle := filepath.Dir(contents)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" {
		return "", false
	}
	if !strings.HasSuffix(bundle, ".app") {
		return "", false
	}
	return bundle, true
}

func darwinReplacerScript() string {
	return `#!/bin/sh
set -u
pid="$1"
bundle="$2"
archive="$3"
expected="$4"
archive_dir=$(dirname "$archive")
app=$(basename "$bundle")
while kill -0 "$pid" 2>/dev/null; do
  sleep 0.2
done
# 退出后再次校验，不信任下载校验与实际解压之间的文件状态。
if ! actual=$(/usr/bin/shasum -a 256 < "$archive") || [ "${actual%% *}" != "$expected" ]; then
  open "$bundle" 2>/dev/null || true
  exit 1
fi
parent=$(dirname "$bundle")
backup="$bundle.old"
rm -rf "$backup"
if ! mv "$bundle" "$backup"; then
  # 连备份都做不到（例如 /Applications 需要管理员权限）：别再动现场，直接拉起旧版本。
  open "$bundle" 2>/dev/null || true
  exit 1
fi
if unzip -q -o "$archive" "$app/*" -d "$parent" >/dev/null 2>&1; then
  xattr -dr com.apple.quarantine "$bundle" >/dev/null 2>&1 || true
  open "$bundle" 2>/dev/null || true
  rm -rf "$backup"
  # 只回收本轮独占的随机暂存目录。
  case "$(basename "$archive_dir")" in qterm-update-*) rm -rf "$archive_dir";; esac
else
  rm -rf "$bundle"
  mv "$backup" "$bundle"
  open "$bundle" 2>/dev/null || true
  exit 1
fi
`
}

func linuxReplacerScript() string {
	return `#!/bin/sh
set -u
pid="$1"
target="$2"
archive="$3"
expected="$4"
archive_dir=$(dirname "$archive")
while kill -0 "$pid" 2>/dev/null; do
  sleep 0.2
done
# 退出后再次校验，不信任下载校验与实际解压之间的文件状态。
if ! actual=$(sha256sum < "$archive") || [ "${actual%% *}" != "$expected" ]; then
  exec "$target" >/dev/null 2>&1 || true
  exit 1
fi
workdir=$(dirname "$archive")
extract="$workdir/extract"
rm -rf "$extract"
mkdir -p "$extract"
if ! tar -xzf "$archive" -C "$extract" >/dev/null 2>&1; then
  exec "$target" >/dev/null 2>&1 || true
  exit 1
fi
binary=$(find "$extract" -type f -name qterm 2>/dev/null | head -n 1)
if [ -z "$binary" ]; then
  rm -rf "$extract"
  exec "$target" >/dev/null 2>&1 || true
  exit 1
fi
staged="$target.new"
if ! cp "$binary" "$staged" || ! chmod +x "$staged" || ! mv "$staged" "$target"; then
  rm -f "$staged"
  rm -rf "$extract"
  exec "$target" >/dev/null 2>&1 || true
  exit 1
fi
rm -rf "$extract"
# 用 setsid 脱离当前会话，父进程退出后仍能留在用户桌面会话里。
setsid "$target" >/dev/null 2>&1 &
# 只回收本轮独占的随机暂存目录。
case "$(basename "$archive_dir")" in qterm-update-*) rm -rf "$archive_dir";; esac
`
}

func (s *Service) verifiedUnixUpdateHash(archive string) (string, error) {
	s.mu.Lock()
	expected := s.stagedSHA256
	s.mu.Unlock()
	if !isSHA256Hex(expected) {
		return "", installFailed("checksum")
	}
	actual, err := fileSHA256(archive)
	if err != nil || !strings.EqualFold(actual, expected) {
		return "", checksumMismatch()
	}
	return strings.ToLower(expected), nil
}
