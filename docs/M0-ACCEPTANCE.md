# DSDB M0 验收记录

> 里程碑：M0 语义与测试基座（[DESIGN §5](DESIGN.md)）。
>
> 日期：2026-12-31 · 平台：macOS arm64（darwin）· Go 1.26.4 · SQLite oracle 3.54.0（仓库固定版本）。
>
> 结论：**M0 交付物已完成，可在本机复现全部测试；已知缺口集中在“M1 起才有引擎可执行的用例”，见 §6。未在 Linux/GitHub Actions 上实测。**

## 1. 交付物清单

| DESIGN M0 要求 | 交付物 | 状态 |
| --- | --- | --- |
| `docs/sql.md`：文法、类型、NULL、排序、报错、事务规则、已知与 SQLite 的差异 | [docs/sql.md](sql.md)（M0 冻结，13 节 + 与 SQLite 差异清单 20 条） | 完成 |
| `docs/api.md`：Go API 与并发安全边界 | [docs/api.md](api.md)（M0 冻结，公开 API 全集、句柄状态机、错误类别、案例） | 完成 |
| 需求到测试用例的追踪矩阵（含负向用例） | [docs/TRACEABILITY.md](TRACEABILITY.md) + `internal/sqltest/traceability_test.go`（自动校验夹具标签 ↔ 矩阵双向一致、17 类错误全登记） | 完成 |
| Go 模块与 `go test` 骨架 | `go.mod`（Go 1.26.4，无第三方依赖）；`internal/sqltest`、`internal/fault`、`internal/hook` | 完成 |
| SQLite oracle 运行器（固定版本 CLI，缺失时明确 skip） | `internal/sqltest/oracle.go`；`DSDB_REQUIRE_SQLITE=1` 时缺失/版本不符直接失败，否则 skip 并说明原因 | 完成 |
| 测试夹具格式 | [docs/TESTING.md](TESTING.md)；`testdata/spec/{oracle,dsdb}` 共 14 个夹具、438 个用例 | 完成 |
| 确定性故障注入与事务交错 hook 的接口 | `internal/fault` + `internal/hook`，[docs/FAULT.md](FAULT.md)，各有实际运行测试与示例（`Example()`/`ExampleHooks()`） | 完成 |
| CI 在 macOS 与 Linux 上运行并固定 Go/SQLite 版本 | [.github/workflows/ci.yml](../.github/workflows/ci.yml)、[scripts/install-sqlite.sh](../scripts/install-sqlite.sh)、[docs/CI.md](CI.md) | 配置完成，本机验证（见 §6） |
| 文件格式规格的提纲 | [docs/FORMAT.md](FORMAT.md)（M1 冻结；已定决定 F-01..F-25、待决 D-01..D-20、验收清单） | 完成 |

## 2. 复核命令与完整结果

复核环境：Go 1.26.4；Bash 环境设置 `GOCACHE=/tmp/dsdb-go-cache`（本机默认 Go cache 目录不可写）；`DSDB_SQLITE3` 指向仓库内固定版本 SQLite 3.54.0。

```sh
BIN=$(sh scripts/install-sqlite.sh)   # 实测输出 .../.tools/sqlite/3.54.0/bin/sqlite3
export DSDB_SQLITE3="$BIN"
export DSDB_REQUIRE_SQLITE=1

go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -cover -count=1 ./...
```

本机实际输出：

```
$ go vet ./...
（无输出，退出 0）

$ go test -count=1 ./...
ok  	github.com/cqcpcqp/dsdb/internal/fault	0.246s
ok  	github.com/cqcpcqp/dsdb/internal/hook	0.366s
ok  	github.com/cqcpcqp/dsdb/internal/sqltest	0.276s

$ go test -race -count=1 ./...
ok  	github.com/cqcpcqp/dsdb/internal/fault	1.506s
ok  	github.com/cqcpcqp/dsdb/internal/hook	1.610s
ok  	github.com/cqcpcqp/dsdb/internal/sqltest	1.535s

$ go test -cover -count=1 ./...
ok  	github.com/cqcpcqp/dsdb/internal/fault	0.485s	coverage: 87.6% of statements
ok  	github.com/cqcpcqp/dsdb/internal/hook	0.588s	coverage: 91.5% of statements
ok  	github.com/cqcpcqp/dsdb/internal/sqltest	0.492s	coverage: 75.2% of statements
```

`go test -v ./internal/sqltest -run TestTraceability` 的输出：`matrix tags=56 fixture tags=51 api-only=5 fixtures=75`，通过。

测试所覆盖的包与用例数：

- `internal/fault`：27 个测试函数（含 `Example`），覆盖第 N 次操作、Before/After、短写/撕裂/ENOSPC、崩溃后停止、并发、真实临时文件、Plan 校验与不可变性。
- `internal/hook`：20 个测试函数（含 `ExampleHooks`）。覆盖 `At`/`Every`、按序释放、超时、`Reset`、并发注册/触发、写者暂停时读者/回收按序继续（`TestWriterPausedReaderAndReclaimProceedInOrder`）。
- `internal/sqltest`：`TestOraclePinnedVersion`、5 个 oracle 夹具真实执行（`TestOracleFixtures`）、`TestAllFixturesParse`、`TestCompareRows`、`TestExpandParams`、`TestMarkerNonceAvoidsCollision`、`TestCompareCase`、`TestTraceability`。

## 3. 夹具覆盖

| 类别 | 夹具数 | 用例数 | 说明 |
| --- | --- | --- | --- |
| oracle 共享语义 | 5 | 143 | 由 SQLite 3.54.0 真实执行并比较行与行数 |
| DSDB 专属规则 | 9 | 295 | M0 只解析/结构校验；M3 起由 DSDB 适配器执行 |
| 合计 | 14 | 438 | `TestAllFixturesParse` 与 `TestTraceability` 通过 |

DSDB 夹具的错误用例分布（负向用例）：`ErrUnsupported` 49、`ErrBind` 33、`ErrType` 27、`ErrSyntax` 20、`ErrNumeric` 14、`ErrInvalid` 9、`ErrExists` 7、`ErrConstraint` 13（PrimaryKey 5 / Unique 4 / NotNull 4）、`ErrTxAborted` 4、`ErrSize` 4、`ErrResource` 2、`ErrReadOnly` 1。另有多条 `state:` 断言（`idle`/`in-tx`/`aborted`）以及 `columns:`/`affected:` 断言。

能力标签：56 个矩阵标签（51 个有夹具，5 个为 API 级、无单会话夹具，见 §6）。

## 4. 本轮（M0 收尾）改动摘要

1. **新增追踪矩阵与自动校验**：`docs/TRACEABILITY.md`；`internal/sqltest/traceability_test.go` 强制夹具 `covers:` 标签与矩阵双向一致、每个公开错误类别有登记、API 级例外显式列出。
2. **修正夹具与规格的冲突**：
   - 不带 `FROM` 的 `SELECT` 在 DESIGN/`sql.md` 中是 `ErrUnsupported`，但 oracle/DSDB 夹具此前用它们做表达式与数值测试。已将表达式用例改为 `FROM one`（夹具内建单行表）；`50` 保留 `SELECT 1 → ErrUnsupported` 作为负例；`51` 的布尔/十六进制字面量也补 `FROM t`，避免先触发“无 FROM”而测不到目标构造。
   - `52`：`DROP TABLE other` 移到 `CREATE INDEX other` 用例之后，否则“索引名与已有表冲突”的 `ErrExists` 无法成立。
   - `53`：NaN 用例原先写 `9e999 - 9e999`，在 `sql.md` 下会先因实数字面量溢出报错，测不到“算术产生 NaN”；改为 `(1e308 * 10) - (1e308 * 10)` 等运行时产生 ±Inf 的表达式。
   - `docs/api.md` 中两处单语句/多语句示例改用 `SELECT id FROM t`，避免出现规格不支持的 `SELECT 1` 示例。
3. **补齐缺失的夹具**：新增 `57-index-explain.spec`（单列/UNIQUE 索引、索引命名冲突、`EXPLAIN` 形状、`DROP TABLE` 删索引）与 `58-resource-budget.spec`（`budget: 1` 触发 `ErrResource`、自动提交与显式事务状态）；夹具解析器新增 `budget:` 字段（仅 DSDB，oracle 禁止）。
4. **文档**：新增 [docs/TESTING.md](TESTING.md)（夹具格式、oracle、适配器约定、已知限制）；`docs/sql.md` 的失效链接已补全；README 已更新 M0 状态与下一步。

## 5. 验收对照（DESIGN M0 验收条款）

| 验收条款 | 证据 | 结果 |
| --- | --- | --- |
| v1 的每条 SQL 能力至少有一个明确用例 | 追踪矩阵 §2 的 36 个 `SQL-*` 标签全部有夹具；oracle 覆盖共享子集，DSDB 夹具覆盖错误/状态/元数据/只读/索引/`EXPLAIN` | 满足（正例） |
| 每类错误至少有一个明确用例 | 17 类错误：12 类有 `dsdb/` 夹具负例；5 类（`ErrBusy`/`ErrTxDone`/`ErrClosed`/`ErrIO`/`ErrCorrupt`）为 API 级，已冻结触发条件并登记在矩阵 §3，`ErrIO` 的注入底座由 `internal/fault` 测试覆盖，引擎映射待 M1/M2 | **部分满足**：12/17 有可执行 SQL 用例；5 类待引擎 |
| 双方语义一致的部分能在 SQLite 上跑通并固定 | 5 个 oracle 夹具、143 个用例在 SQLite 3.54.0 上真实执行通过；不含预期错误（错误类别由 DSDB 夹具固定） | 满足 |
| DSDB 特有的规则单独写清 | `docs/sql.md` §10–§12 + `dsdb/` 夹具（错误类别、事务状态、列名/`exprN`、`RowsAffected`、只读事务、`EXPLAIN`、`ErrResource`） | 满足 |
| 所有含糊点写成明确决定 | `sql.md`、`api.md`、`FORMAT.md`（待决项显式标注 M1）、`FAULT.md`；本轮发现并修正的 4 处夹具/规格不一致见 §4 | 满足（仍有 M1 待决格式项，属计划内） |
| oracle 运行器与故障注入接口各有可运行示例证明有效 | `TestOracleFixtures` 真实调用 sqlite3 3.54.0；`internal/fault` 的 `Example()` 与 27 个测试；`internal/hook` 的 `ExampleHooks()` 与 20 个测试 | 满足 |
| CI 在 macOS 与 Linux 上运行并固定 Go/SQLite 版本 | workflow 声明两个 OS、`go-version-file: go.mod`、SQLite 3.54.0 安装与 SHA-256 校验；本机 macOS arm64 实测脚本与全部命令通过；YAML 经 PyYAML/actionlint 校验 | **本机满足；Linux 与 GitHub Actions 未实测**（仓库无提交/推送，无 Linux runner） |

## 6. 未覆盖、未验证与已知限制（如实记录）

1. **没有 DSDB 引擎**：`dsdb/` 夹具只被解析，尚未被执行；`ErrBusy`、`ErrTxDone`、`ErrClosed`、`ErrIO`、`ErrCorrupt` 没有引擎可执行用例，`dsdb/` 夹具中的 `ErrResource`/`EXPLAIN`/索引用例也尚未被真实引擎验证。引擎可执行测试的落地计划：M1（损坏/IO/恢复）、M2（事务/锁/句柄）、M3（全部 SQL 夹具）、M4（`EXPLAIN` 算子与访问计数）。
2. **未在 Linux 上实测**：本机是 macOS arm64；`.github/workflows/ci.yml` 的 Ubuntu 分支（`-ldl`、`cc`/`unzip` 行为）只做静态检查；GitHub Actions 尚未运行过（仓库无提交、无远程推送）。
3. **`docs/sql.md` 与夹具的既有冲突**：本轮修正了“无 FROM 的 SELECT”在共享/DSDB 夹具中的 40 余处使用、`52` 的顺序矛盾、`53` 的 NaN 触发路径；`sql.md` 本身未改语义（仍不支持不带 FROM 的 SELECT），因此修正方向是让夹具回到规格。后续新增夹具须通过 `TestTraceability` 与 oracle 测试。
4. **`budget:` 夹具机制仅定义格式**：`ErrResource` 的精确会计公式按 `sql.md` §11 留待 M3/M4/M5 冻结；当前只有 `budget: 1` 对 `ORDER BY` 的确定性期望。
5. **`docs/FORMAT.md` 仍是提纲**：页布局、CRC 覆盖范围、行/键编码、最小占用、最大尺寸等 D-01..D-20 待 M1 冻结，未开始实现。
6. **CI 的 Go 版本假设**：`go.mod` 声明 `go 1.26.4`；若 GitHub Actions 的 `setup-go` 尚不能取得该版本，CI 会在版本校验步骤失败（需到 M1 开工时确认 runner 可用版本）。
7. **oracle 的边界**：SQLite 只验证共享子集的取值与 DML 行数；错误文本、DSDB 错误类别、状态机、列名、`EXPLAIN` 计划文本均不作为 oracle 期望。
8. **`fault`/`hook` 不替代引擎级验证**：`KindCrash` 只是拒绝后续 I/O，不是进程崩溃；物理断电、位翻转、介质损坏需 M1/M6 的额外测试（`docs/FAULT.md` §2.5、§5）。

## 7. 下一里程碑（M1）开始前要做的事

按 [DESIGN §5](DESIGN.md) 与 [FORMAT.md](FORMAT.md) §8：

1. 逐条回答 FORMAT §8 的 15 个未决问题，冻结页布局、meta 字段偏移、CRC 算法与覆盖范围、行/索引键编码、最小占用与最大尺寸。
2. 实现页文件与有界页缓存、COW B+Tree、双 meta 提交/恢复、内存空闲集与延迟回收，以及 `dsdb check`。
3. 把 `internal/fault`/`internal/hook` 接入引擎文件层与关键同步点，补故障矩阵与“提交前不得复用旧已提交页”的测试。
4. 保持 `TestTraceability` 通过；M1 起为 `ErrIO`/`ErrCorrupt`/`ErrBusy` 等 API 级类别补可执行测试，并在 `TRACEABILITY.md` 更新状态。
