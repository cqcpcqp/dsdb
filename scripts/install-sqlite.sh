#!/bin/sh
# install-sqlite.sh - 下载、校验并编译固定版本 SQLite CLI（仅测试用 oracle）。
#
# 用法:
#   scripts/install-sqlite.sh [--root DIR] [--force]
#   scripts/install-sqlite.sh [DIR]              # 位置参数等价于 --root DIR
#
# 默认安装根目录是仓库根下的 .tools/sqlite；二进制路径为
#   <root>/3.54.0/bin/sqlite3
# 脚本成功时只向 stdout 打印这个绝对路径（可直接用于 DSDB_SQLITE3）。
# 诊断信息走 stderr。已安装且可运行时会跳过下载与编译（幂等）。
# 不调用 sudo，不修改 PATH，不安装到系统目录。
#
# 依赖: 系统 cc、curl、unzip、shasum 或 sha256sum；编译需要 -lm、-lpthread，
# Linux 上额外需要 -ldl。可用 CURL_BIN 覆盖 curl 路径。

set -eu

SQLITE_VERSION="3.54.0"
SQLITE_YEAR="2026"
SQLITE_ARCHIVE="sqlite-amalgamation-3540000.zip"
SQLITE_URL="https://www.sqlite.org/${SQLITE_YEAR}/${SQLITE_ARCHIVE}"
# 实际下载 https://www.sqlite.org/2026/sqlite-amalgamation-3540000.zip 后计算：
#   shasum -a 256 sqlite-amalgamation-3540000.zip
SQLITE_SHA256="68e913b0fe8ec6b4e5f391c594a28872884e80d6cd042a1e50c957be46b5aa4d"
SQLITE_DIR="sqlite-amalgamation-3540000"

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "${SCRIPT_DIR}/.." && pwd)
DEFAULT_ROOT="${REPO_ROOT}/.tools/sqlite"

ROOT="${DEFAULT_ROOT}"
ROOT_FROM_ARG=0
FORCE=0
CURL_BIN="${CURL_BIN:-curl}"
CC_BIN="${CC:-cc}"

usage() {
	cat >&2 <<EOF
用法: $0 [--root DIR] [--force]
  --root DIR   安装根目录（默认 ${DEFAULT_ROOT}）
  --force      忽略已有安装，重新解压并编译
  -h, --help   显示本帮助
成功时 stdout 仅输出 sqlite3 可执行文件的绝对路径。
EOF
}

die() {
	printf 'install-sqlite: 错误: %s\n' "$*" >&2
	exit 1
}

while [ $# -gt 0 ]; do
	case "$1" in
	--root)
		[ $# -ge 2 ] || die "--root 需要一个目录参数"
		ROOT="$2"
		ROOT_FROM_ARG=1
		shift 2
		;;
	--root=*)
		ROOT=${1#--root=}
		ROOT_FROM_ARG=1
		shift
		;;
	--force)
		FORCE=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	--)
		shift
		break
		;;
	-*)
		die "未知选项: $1（见 --help）"
		;;
	*)
		[ "${ROOT_FROM_ARG}" -eq 0 ] || die "多余的参数: $1"
		ROOT="$1"
		ROOT_FROM_ARG=1
		shift
		;;
	esac
done

[ $# -eq 0 ] || die "多余的参数: $*"

[ -n "${ROOT}" ] || die "安装根目录不能为空"
mkdir -p -- "${ROOT}" || die "无法创建安装根目录: ${ROOT}"
# 转成规范化的绝对路径（路径中允许存在空格）。
ROOT=$(CDPATH= cd -- "${ROOT}" && pwd) || die "无法进入安装根目录: ${ROOT}"

VERSION_ROOT="${ROOT}/${SQLITE_VERSION}"
BIN_DIR="${VERSION_ROOT}/bin"
SQLITE_BIN="${BIN_DIR}/sqlite3"
WORK_DIR="${VERSION_ROOT}/src"
ARCHIVE_PATH="${WORK_DIR}/${SQLITE_ARCHIVE}"
EXTRACT_DIR="${WORK_DIR}/${SQLITE_DIR}"
STAMP_FILE="${VERSION_ROOT}/.installed"

# 已安装时跳过：要求戳文件、二进制存在，且实际能运行并报告固定版本。
if [ "${FORCE}" -eq 0 ] && [ -f "${STAMP_FILE}" ] && [ -x "${SQLITE_BIN}" ]; then
	installed_version=$("${SQLITE_BIN}" -version 2>/dev/null | awk 'NR == 1 { print $1 }' || true)
	if [ "${installed_version}" = "${SQLITE_VERSION}" ]; then
		printf 'install-sqlite: 已安装 SQLite %s，跳过（%s）\n' "${SQLITE_VERSION}" "${SQLITE_BIN}" >&2
		printf '%s\n' "${SQLITE_BIN}"
		exit 0
	fi
	printf 'install-sqlite: 已有二进制版本不符（%s），重新安装\n' "${installed_version:-无法运行}" >&2
fi

[ -x "$(command -v "${CC_BIN}" 2>/dev/null || true)" ] || die "找不到 C 编译器: ${CC_BIN}（可用 CC 指定）"
[ -x "$(command -v "${CURL_BIN}" 2>/dev/null || true)" ] || die "找不到 curl: ${CURL_BIN}（可用 CURL_BIN 指定）"
[ -x "$(command -v unzip 2>/dev/null || true)" ] || die "找不到 unzip"

if command -v shasum >/dev/null 2>&1; then
	sha256_file() { shasum -a 256 "$1" | awk 'NR == 1 { print $1 }'; }
elif command -v sha256sum >/dev/null 2>&1; then
	sha256_file() { sha256sum "$1" | awk 'NR == 1 { print $1 }'; }
else
	die "找不到 shasum 或 sha256sum，无法校验 SHA-256"
fi

mkdir -p "${WORK_DIR}" "${BIN_DIR}"

printf 'install-sqlite: 下载 %s\n' "${SQLITE_URL}" >&2
if [ "${FORCE}" -eq 0 ] && [ -f "${ARCHIVE_PATH}" ]; then
	existing_sha=$(sha256_file "${ARCHIVE_PATH}" 2>/dev/null || true)
	if [ "${existing_sha}" = "${SQLITE_SHA256}" ]; then
		printf 'install-sqlite: 复用已缓存的压缩包\n' >&2
	else
		rm -f "${ARCHIVE_PATH}"
	fi
fi
if [ ! -f "${ARCHIVE_PATH}" ]; then
	"${CURL_BIN}" -fL --retry 3 --connect-timeout 20 -o "${ARCHIVE_PATH}.part" "${SQLITE_URL}" ||
		die "下载失败: ${SQLITE_URL}"
	mv "${ARCHIVE_PATH}.part" "${ARCHIVE_PATH}"
fi

actual_sha=$(sha256_file "${ARCHIVE_PATH}")
if [ "${actual_sha}" != "${SQLITE_SHA256}" ]; then
	rm -f "${ARCHIVE_PATH}"
	die "SHA-256 校验失败：期望 ${SQLITE_SHA256}，实际 ${actual_sha}；已删除压缩包"
fi
printf 'install-sqlite: SHA-256 校验通过（%s）\n' "${actual_sha}" >&2

rm -rf "${EXTRACT_DIR}"
unzip -q -o "${ARCHIVE_PATH}" -d "${WORK_DIR}" || die "解压失败: ${ARCHIVE_PATH}"
[ -f "${EXTRACT_DIR}/sqlite3.c" ] && [ -f "${EXTRACT_DIR}/shell.c" ] ||
	die "解压结果缺少 sqlite3.c 或 shell.c: ${EXTRACT_DIR}"

# macOS: -lm -lpthread 即可（系统 libc 自带 dlopen）。
# Linux: 旧版 glibc 的 dlopen 在 libdl 中，需显式 -ldl。
LIBS="-lm -lpthread"
if [ "$(uname -s)" = "Linux" ]; then
	LIBS="${LIBS} -ldl"
fi

printf 'install-sqlite: 使用 %s 编译 sqlite3 %s\n' "${CC_BIN}" "${SQLITE_VERSION}" >&2
TMP_BIN="${SQLITE_BIN}.tmp.$$"
trap 'rm -f "${TMP_BIN}"' EXIT HUP INT TERM
# SQLITE_THREADSAFE=0: oracle 只在单线程测试中按顺序调用，不需要 SQLite 内部锁。
# shellcheck disable=SC2086
"${CC_BIN}" -O2 -DSQLITE_THREADSAFE=0 -I"${EXTRACT_DIR}" \
	"${EXTRACT_DIR}/shell.c" "${EXTRACT_DIR}/sqlite3.c" \
	-o "${TMP_BIN}" ${LIBS} || die "编译 sqlite3 失败"

built_version=$("${TMP_BIN}" -version 2>/dev/null | awk 'NR == 1 { print $1 }' || true)
if [ "${built_version}" != "${SQLITE_VERSION}" ]; then
	die "编译产物版本不符：期望 ${SQLITE_VERSION}，实际 ${built_version:-无法运行}"
fi
"${TMP_BIN}" :memory: "SELECT 1;" >/dev/null || die "编译产物无法执行 SQL"

mv -f "${TMP_BIN}" "${SQLITE_BIN}"
trap - EXIT HUP INT TERM
printf 'installed %s\n' "${SQLITE_VERSION}" >"${STAMP_FILE}"

printf 'install-sqlite: 已安装到 %s\n' "${SQLITE_BIN}" >&2
printf '%s\n' "${SQLITE_BIN}"
