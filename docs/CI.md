# CI 与固定版本 SQLite

DSDB 运行时和库只依赖 Go 标准库；SQLite **只在测试中作为 oracle**，通过固定版本的 `sqlite3` 命令行程序对照。CI 在 macOS 和 Linux 上安装同一个固定版本，并通过环境变量把路径交给测试。

当前固定版本：**SQLite 3.54.0**（官方 amalgamation），**Go 1.26.4**（`go.mod` 的 `go 1.26.4` 是唯一版本来源）。

## 本地安装固定版本 SQLite

```sh
scripts/install-sqlite.sh
```

- 下载 `https://www.sqlite.org/2026/sqlite-amalgamation-3540000.zip`，校验 SHA-256（写死在脚本里，实际下载后计算），解压后用系统 `cc` 编译 `shell.c` + `sqlite3.c`。
- 默认安装到仓库根下的 `.tools/sqlite/3.54.0/bin/sqlite3`；成功时 **stdout 只打印该二进制的绝对路径**，进度/诊断信息走 stderr。
- 重复执行是幂等的：已安装且能运行时直接跳过并打印同一路径；加 `--force` 可强制重装。`--root DIR`（或位置参数 `DIR`）可改安装根目录。
- 脚本不调用 `sudo`、不修改 `PATH`、不安装到系统目录；构建缓存（下载的 zip、解压源码、二进制）都留在 `<root>/3.54.0/` 下。
- 依赖：`cc`（或 `$CC`）、`curl`（或 `$CURL_BIN`）、`unzip`、`shasum` 或 `sha256sum`。任一失败（下载、SHA-256 不符、编译、版本不符）都会以非零退出。
- macOS 用 `-lm -lpthread` 链接；Linux 额外加 `-ldl`。macOS 系统 bash 3.2 下可运行（脚本只用 POSIX `sh` 语法）。
- 需要本地 direct TLS 下载；离线时可先手工把 zip 放到 `<root>/3.54.0/src/sqlite-amalgamation-3540000.zip`（SHA-256 正确），脚本会复用缓存并校验。

验证安装：

```sh
BIN=$(scripts/install-sqlite.sh)
"$BIN" -version        # 期望: 3.54.0 2026-10-09 15:46:58 ...
"$BIN" :memory: "SELECT sqlite_version();"
```

压缩包 SHA-256（实际下载 `sqlite-amalgamation-3540000.zip` 后计算）：

```
68e913b0fe8ec6b4e5f391c594a28872884e80d6cd042a1e50c957be46b5aa4d
```

## 本地运行测试

测试通过环境变量 `DSDB_SQLITE3` 找到 oracle 二进制（用安装脚本打印的绝对路径），`DSDB_REQUIRE_SQLITE=1` 表示 SQLite 缺失或版本不符时必须失败，而不是 skip。

```sh
BIN=$(scripts/install-sqlite.sh)
export DSDB_SQLITE3="$BIN"
export DSDB_REQUIRE_SQLITE=1

go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -cover -count=1 ./...
```

说明：oracle 测试代码约定由 lead 负责落地。约定 `DSDB_SQLITE3` 为 `sqlite3` 可执行文件路径、`DSDB_REQUIRE_SQLITE=1` 时缺失必须 `t.Fatal` 而非 `t.Skip`；未设置 `DSDB_REQUIRE_SQLITE` 时，环境没有 SQLite 可明确 skip 并打印原因。若 oracle 代码使用别的变量名或版本查询方式，需要同步调整本 workflow。

## CI 做什么

`.github/workflows/ci.yml` 在 `push` 和 `pull_request` 时触发，矩阵为 `ubuntu-latest`、`macos-latest`，`fail-fast: false`，权限只读：

1. 检出代码；用 `actions/setup-go@v5` 按 `go.mod` 安装 Go，并校验 `go version` 恰好是 `go1.26.4`。
2. `actions/cache@v4` 缓存 Go 构建/模块缓存（键含 OS、架构、`go.mod`/`go.sum` 哈希）；再缓存 `.tools/sqlite`（键含 OS、架构、SQLite 版本、`install-sqlite.sh` 内容哈希）。
3. 运行 `sh scripts/install-sqlite.sh`，把打印的绝对路径写入 `DSDB_SQLITE3`，并全局设置 `DSDB_REQUIRE_SQLITE=1`；随后冒烟检查路径可执行、`-version` 首个字段为 `3.54.0`、可执行一条内存 SQL。
4. 依次运行 `go vet ./...`、`go test -count=1 ./...`、`go test -race -count=1 ./...`、`go test -cover -count=1 ./...`（加 `-count=1` 禁用 Go 测试结果缓存，确保每次 CI 都真正运行 oracle 测试）。
5. 不构建、不发布 CLI；不使用第三方 action，只用 `actions/checkout@v4`、`actions/setup-go@v5`、`actions/cache@v4` 稳定标签。

注：SQLite 缓存命中时脚本仍会校验版本并跳过编译；缓存损坏/版本不符会自动重新编译（见脚本逻辑）。

## 调试 skip / fail

- **测试被 skip**：检查是否导出了 `DSDB_SQLITE3` 且指向真实可执行文件。设置 `DSDB_REQUIRE_SQLITE=1` 后，缺失或版本不符应失败而不是 skip；如果仍看到 skip，说明测试代码还没有落实这个约定，需要反馈给 lead。
- **`go test` 找不到包**：当前仓库在无 `_test.go`/`.go` 文件时 `go vet ./...`、`go test ./...` 会报 `matched no packages` 并退出 1（真实 `go 1.26.4` 实测）。这是 Go 自身行为，不是 CI 配置错误；等 lead 提交 Go 骨架和测试后自然消失（或由 lead 决定是否加占位包）。
- **SQLite 版本不符**：运行 `scripts/install-sqlite.sh --force` 重装；确认 `DSDB_SQLITE3` 指向 `.tools/sqlite/3.54.0/bin/sqlite3` 而不是系统 `sqlite3`（macOS 自带版本不是 3.54.0）。
- **下载或 SHA-256 失败**：确认能访问 `www.sqlite.org`；若上游文件被替换，需要重新下载、重新核对哈希并更新脚本与本文档——不能跳过校验。
- **Linux 专属编译问题**：脚本仅在 Linux 加 `-ldl`；本地 macOS 无法复现 Linux 的 libc/glibc 差异，需看 Ubuntu runner 日志。

## 验证边界（如实记录）

- **YAML 校验**：`.github/workflows/ci.yml` 已用 PyYAML 解析，并用 `actionlint v1.7.12` 检查通过（`go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/ci.yml` 退出 0）。
- **已在本机 macOS arm64（Apple clang 16，bash 3.2）实际验证**：`scripts/install-sqlite.sh` 从官方地址下载、SHA-256 校验通过、编译出 SQLite 3.54.0 CLI；`-version` 输出 `3.54.0 2026-10-09 15:46:58 ...`；`SELECT sqlite_version()` 返回 `3.54.0`；重复执行跳过、`--root`/位置参数、`--force`、错误参数非零退出均已验证。
- **未在 Linux 上实测**：本机是 macOS，没有 Linux runner，也没有 `act` 等本地 GitHub Actions 运行器。Linux 分支（`-ldl` 链接、Ubuntu runner 上的 `cc`/`unzip`、`actions/cache` 行为）只做了静态检查，**没有在 Linux 上运行过**；首次 `ubuntu-latest` CI 运行需要实际确认。CI 配置本身也尚未在 GitHub 上运行过（仓库无提交、无远程 push）。
- **未验证的部分不应视为通过**：文档不声称 Linux 已通过；如果后续 Ubuntu job 失败，按上面“调试”条目看日志并修脚本/CI。
