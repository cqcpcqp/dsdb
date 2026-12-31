# 测试夹具格式与测试基座

> 状态：M0 已实现并通过测试。适用代码：`internal/sqltest`、`internal/fault`、`internal/hook`、`testdata/spec`。
>
> 相关文档：[SQL 语义](sql.md)、[Go API 契约](api.md)、[故障注入与 hook](FAULT.md)、[追踪矩阵](TRACEABILITY.md)、[M0 验收记录](M0-ACCEPTANCE.md)、[CI](CI.md)。

## 1. 测试分层

| 层 | 位置 | 在 M0 的职责 |
| --- | --- | --- |
| SQL 规格夹具 | `testdata/spec/{oracle,dsdb}/*.spec` | 把 `docs/sql.md` 的能力、错误类别、事务状态、列名与行数规则写成可执行期望 |
| oracle 运行器 | `internal/sqltest/oracle.go` | 调用固定版本 `sqlite3` CLI 运行 `oracle/` 夹具并比较共享语义 |
| 夹具解析/期望比较 | `internal/sqltest/spec.go`、`value.go`、`runner.go` | 解析 `.spec`、校验语法、比较值/列/错误/状态/影响行数 |
| 追踪矩阵校验 | `internal/sqltest/traceability_test.go` | 保证矩阵中的每个标签都有夹具、每个夹具标签都在矩阵中、每个错误类别有归属 |
| 故障注入 | `internal/fault` + `fault_test.go` | 按第 N 次 I/O 注入失败/短写/撕裂/磁盘满/崩溃，M1 起供引擎接入 |
| 确定性交错 | `internal/hook` + `hook_test.go` | 命名 hook 点阻塞/放行，M2 起供快照与页回收使用 |
| CI | `.github/workflows/ci.yml` | 固定 Go 1.26.4 / SQLite 3.54.0，在 macOS 与 Linux 上运行 `vet`/`test`/`-race`/`-cover` |

M0 还没有存储引擎与公开 `dsdb` 包，因此 `dsdb/` 夹具只做**解析与结构校验**，并由追踪矩阵固定“将来引擎必须满足的期望”；oracle 夹具则已经真实执行。这一点在 [M0 验收记录](M0-ACCEPTANCE.md) 中明确列出，不把“夹具已写”说成“引擎已通过”。

## 2. 夹具文件格式

一个 `.spec` 文件是一个独立数据库会话从头开始执行的一串**单语句**用例。文件使用 UTF-8、LF 或 CRLF 换行。

### 2.1 文件头

文件第一个 `=== name:` 之前是元数据行，每行以 `#` 开头：

```
# name: oracle-types-expressions
# description: Shared-subset literals, typed expressions, NULL logic and ordering.
# backend: oracle
# covers: SQL-TYPES, SQL-LITERAL, SQL-ARITH, SQL-NULL, SQL-ORDER
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `name` | 是 | 夹具名，同一目录内唯一；oracle 运行器的输出标记由它派生 |
| `description` | 建议 | 一句话说明夹具目的 |
| `backend` | 是 | `oracle`（SQLite 共享语义）或 `dsdb`（DSDB 专属规则） |
| `covers` | 是 | 需求/能力标签，逗号分隔。每个标签必须出现在 [TRACEABILITY.md](TRACEABILITY.md) 中，由 `TestTraceability` 检查 |

普通 `#` 注释可以出现在文件头中但不解析。`covers` 是矩阵与夹具之间的唯一连接，新增夹具时必须同时更新矩阵。

### 2.2 用例结构

每个用例以 `=== name: <用例名>` 开始，随后是：

```
=== name: integer-arithmetic
query
SELECT 1 + 2 AS a, 7 - 10 AS b FROM one
rows:
i:3 | i:-3
```

- 第一行种类：`exec`（执行语句，期待 `affected:` 或 `error:`）或 `query`（期待 `rows:` 或 `error:`）。
- 其后到第一个期望字段之前是 SQL。SQL 可以多行；`<empty>` 表示空字符串（仅 `exec` 用例，用来测空语句错误）。SQL 中不能有以期望字段名开头的行（如 `args:`），因为解析器会把它当作字段；把字面量或注释放在别处。
- `query` 用例必须且只能有 `rows:`（或 `rows: any`）与 `error:` 之一；`exec` 必须有 `affected:` 或 `error:` 之一。`Query` 非行语句（INSERT/UPDATE/DELETE/DDL/BEGIN/COMMIT/ROLLBACK）应写 `query` + `error: ErrInvalid`，用来固定 API 分工。
- 一个用例失败后，后续用例仍按夹具中的顺序继续执行（例如显式事务中的错误会导致 `aborted`，下一用例的期望必须按 `state:` 写对）。

### 2.3 期望字段

字段顺序自由（`rows:` 必须是最后一个字段），每行一个：

| 字段 | 适用 | 语义 |
| --- | --- | --- |
| `args: <row>` | query/exec | 位置参数 `?` 的绑定值，格式同 `rows:` 的一行。个数必须与 SQL 中 `?` 一致，否则引擎应报 `ErrBind`（夹具可以故意制造不匹配） |
| `order: sorted\|multiset` | query | `sorted` 是默认值，要求按行序完全一致；`multiset` 忽略行序。`rows: any` 不能与 `order:` 同用 |
| `columns: name:TYPE \| ...` | query（仅 dsdb） | 结果列名与静态类型（`INTEGER`/`REAL`/`TEXT`/`BLOB`/`NULL`）。oracle 夹具禁止写：SQLite 的列名/类型不同 |
| `rows:` 后逐行写值 | query | 期望行；空 `rows:` 表示零行。无 `ORDER BY` 且多行时必须写 `order: multiset`（解析器会拒绝有歧义的夹具） |
| `rows: any` | query | 只要求至少一行，不比较内容（M0 用于 `EXPLAIN` 计划形状） |
| `affected: <非负整数>` | exec | `RowsAffected`：INSERT 实际插入行数；UPDATE 命中 `WHERE` 的行数（值未变也计）；DELETE 删除行数；DDL/事务控制/经 `Exec` 的查询为 0 |
| `error: <类别>` | query/exec | 期望错误类别；`ErrConstraint` 必须带约束种类，如 `error: ErrConstraint(ConstraintUnique)` |
| `state: idle\|in-tx\|aborted` | exec/query（仅 dsdb） | 语句执行后的会话状态。oracle 夹具禁止写 |
| `budget: <正整数>` | dsdb | 该用例的 `Options.MemoryBudget`（字节），仅 DSDB；oracle 夹具禁止写。M0 定义在夹具层，未来 DSDB 适配器必须在执行该语句前生效 |

`error:` 的合法类别是 `internal/sqltest.KnownErrorCategories` 的 17 个公开哨兵：`ErrSyntax`、`ErrUnsupported`、`ErrBind`、`ErrExists`、`ErrType`、`ErrNumeric`、`ErrConstraint`、`ErrReadOnly`、`ErrBusy`、`ErrTxAborted`、`ErrTxDone`、`ErrClosed`、`ErrInvalid`、`ErrResource`、`ErrSize`、`ErrIO`、`ErrCorrupt`。`ErrConstraint` 可带 `ConstraintNotNull`、`ConstraintUnique`、`ConstraintPrimaryKey`。

### 2.4 值的文本编码

`args:` 和 `rows:` 的每个值用 `|` 分隔（`|` 两侧空白可选），类型前缀区分 SQL 值：

| 写法 | 值 | 例子 |
| --- | --- | --- |
| `null` | NULL | `null` |
| `i:<十进制>` | INTEGER（int64） | `i:-9223372036854775808` |
| `r:<十进制/科学记数>` | REAL；`r:+inf`、`r:-inf` 表示无穷；NaN 不允许写入夹具 | `r:1.5`、`r:+inf` |
| `t:"<Go 字符串>"` | TEXT；使用 Go 引号转义，可以包含 `|`、空格、换行 | `t:"a|b"`、`t:"line1\nline2"` |
| `b:<十六进制>` | BLOB；空 BLOB 写 `b:` | `b:00ff` |

`Value` 的相等按类型严格比较：`i:1` 与 `r:1.0` 不相等，`-0.0` 在构造 `RealValue` 时规范化为 `0`。`rows:` 行的列数必须与期望列数一致（由比较器报告差异）。

### 2.5 解析器强制规则（`spec.go`）

- 用例名在同一夹具内唯一；必须有 `exec`/`query`、SQL（`<empty>` 除外）和至少一个期望。
- `query` 不能有 `affected:`；`exec` 不能有 `rows:`；不能同时有 `rows:` 和 `error:`；`exec` 不能同时有 `affected:` 和 `error:`。
- `order:` 只能是 `sorted`/`multiset`；`state:` 只能是 `idle`/`in-tx`/`aborted`；`budget:` 必须是正整数。
- oracle 夹具禁止 `columns:`、`error:`、`state:`、`budget:`，并运行轻量事务平衡检查（BEGIN/COMMIT/ROLLBACK 不嵌套、不悬挂；禁止 `BEGIN READ ONLY`）。
- oracle 夹具多行结果若无 `ORDER BY` 必须写 `order: multiset`，避免把 SQLite 的未定义顺序固化成契约。
- 未知错误类别、未知约束种类、字段拼写错误都会解析失败（`go test` 直接报出文件与行号）。

## 3. oracle 运行器

`internal/sqltest/oracle.go` 实现 `Runner` 的 oracle 侧：

- 通过 `DSDB_SQLITE3` 或仓库内 `.tools/sqlite/3.54.0/bin/sqlite3` 定位二进制，并校验版本恰为 **3.54.0**；不匹配返回 `OracleVersionError`。`DSDB_REQUIRE_SQLITE=1` 时测试失败，否则 skip 并说明原因。
- 每个夹具在**全新的内存数据库**中一次执行全部用例（保持事务/表状态），用 `.print` 非随机标记切分每个用例的输出；SQL 中不能出现该标记（运行器会检查）。
- 以 `-batch -noinit -quote -escape off` 的 `quote()` 风格解析输出，保真 INTEGER/REAL/TEXT/BLOB/NULL 类型；`Inf` 由 SQLite 输出为 `Inf`/`-Inf`，解析器映射为 `±inf`。
- `args:` 被展开为带类型的 SQL 字面量（不是 SQLite 参数绑定，因为 CLI 不传参数）；DSDB 适配器将真正走 `Session.Query/Exec` 绑定路径。测试这一展开逻辑可防止夹具写了 oracle 能跑而 DSDB 参数路径不同的假象。
- 对 DML 的 `affected:` 还额外执行 `SELECT changes()` 对照 SQLite 的行数规则（INSERT/UPDATE/DELETE）；DDL 与事务控制不比较（SQLite 的 `changes()` 对它们无定义）。
- oracle 夹具不包含预期错误；错误分类、会话状态、列元数据与 `EXPLAIN` 由 DSDB 夹具固定。

### 3.1 共享语义的编写规则

只用 `docs/sql.md` §12 “可对照的共享子集”：四类类型与 NULL、字面量与参数、算术/比较/三值逻辑、`IS [NOT] NULL`、单表与 `INNER JOIN ... ON`、`WHERE`/`GROUP BY`/`HAVING`/聚合、有唯一 tie-break 的 `ORDER BY`/`LIMIT`/`OFFSET`、DDL/DML、`NOT NULL`/`UNIQUE`、显式 `BEGIN`/`COMMIT`/`ROLLBACK`、DDL 回滚、`AS` 别名、`SELECT *`、BLOB `X'...'`、`ORDER BY` 别名/序号。

**不要**在 oracle 夹具中写：`TRUE`/`FALSE`、除零、整数溢出、跨类型比较、`INTEGER PRIMARY KEY` 作为 rowid、`BEGIN READ ONLY`、`DISTINCT`/`LIKE`/`CROSS JOIN`、不带 `FROM` 的 `SELECT`、`LIMIT x, y`、`SELECT` 无 `FROM`、依赖实现求和顺序的 REAL 聚合、含 NUL 的 TEXT、`[`/`]` 等 SQLite 专有语法。oracle 只验证共享子集，DSDB 为准。

## 4. DSDB 适配器（M3 起实现）

`Runner` 接口是：

```go
type Runner interface {
	RunFixture(f *Fixture) ([]CaseObservation, error)
}
```

`CaseObservation` 包含 `Rows`、`Columns`、`Affected`/`HasAffected`、`ErrCategory`/`ConstraintKind`、`State`。未来 DSDB 适配器应：

1. 为每个夹具打开一个临时文件数据库，创建 `Session`；
2. 对每个用例按其种类调用 `Session.Exec` 或 `Session.Query`，有 `budget:` 时先以该值构造/重建 `Options`（或按 API 允许的方式设置），绑定 `args`；
3. 观察错误类别（`errors.Is`）、约束种类（`errors.As`）、`RowsAffected`、列名/静态类型、会话状态（`Session.State()`）；
4. 把观察填进 `CaseObservation`，由 `CompareCase` 统一比较——与 `runner_test.go` 中已测试的比较规则完全一致。

`CompareCase` 的规则（已有单元测试 `TestCompareCase`）：

- 期望错误：先比较错误类别，再比较约束种类（若夹具指定），再比较 `state`（若观察值非空）；不比较行或 `affected`。
- 期望成功：观察有错误、`state` 不符、列不符、行不符、`RowsAffected` 不符都返回可读差异。
- `rows: any` 只要求至少一行；`AnyRows` 不能与 `order:` 或非 `query` 同用。
- `Columns` 为 nil 且夹具要求列时报告“未观察”，防止适配器漏填。

## 5. 如何运行

```sh
BIN=$(sh scripts/install-sqlite.sh)
export DSDB_SQLITE3="$BIN"
export DSDB_REQUIRE_SQLITE=1

go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -cover -count=1 ./...
```

本机（macOS arm64，Go 1.26.4，SQLite 3.54.0）的实测结果与已知限制见 [M0 验收记录](M0-ACCEPTANCE.md)。CI 在 `ubuntu-latest` 与 `macos-latest` 上执行相同步骤，详见 [CI.md](CI.md)。

## 6. 增加或修改夹具的检查清单

1. 明确测的是共享子集（放 `oracle/`）还是 DSDB 专属规则（放 `dsdb/`）；不确定时先看 `sql.md` §12。
2. 文件头写全 `name`/`description`/`backend`/`covers`；新标签先加入 [TRACEABILITY.md](TRACEABILITY.md)，或复用现有标签。
3. 共享夹具避免依赖未定义顺序：有 `ORDER BY` 的并列时补唯一 tie-break，或用 `order: multiset`。
4. 错误夹具写 `error:` + `state:`；若事务内语句错误，后续状态必须按 `sql.md` §9/§10 写成 `aborted` 直到 `ROLLBACK`。
5. `query` 非行语句写 `error: ErrInvalid`；不要用 `exec` 期待 DML 的 `rows:`。
6. 跑 `go test -count=1 ./internal/sqltest`，并确认 `TestTraceability` 通过（标签双向一致）。
7. M3 起，同一批 `dsdb/` 夹具会由 DSDB 适配器真实执行；新增夹具时同时确认 `CompareCase` 能表达其期望。M0 只做解析/结构校验。

## 7. 已知边界（M0）

- **没有 DSDB 引擎**：`dsdb/` 夹具只被解析，没有被执行；`ErrIO`、`ErrCorrupt`、`ErrBusy`、`ErrTxDone`、`ErrClosed` 等实例/API 级类别由 API 契约与故障注入包覆盖，M1/M2 起由引擎测试执行。
- **oracle 不是完整语义判官**：SQLite 的类型亲和性、错误文本与若干语法/状态行为与 DSDB 不同；只对 `sql.md` §12 的共享子集做值/行数对照，错误类别以 DSDB 为准。
- **`EXPLAIN` 只固定形状**：`columns: plan:TEXT` 与 `rows: any`，具体算子/缩进在 M4 冻结；M0 不依赖计划文本。
- **`budget:` 是夹具层约定**：由未来 DSDB 适配器落实；当前解析器只校验正整数并禁止用于 oracle 夹具。`ErrResource` 的具体会计公式在 M3/M4/M5 冻结。
- **`columns:` 静态类型**在 M0 只由夹具约定；DSDB 引擎尚未产生元数据，因此这些断言在 M3 前是“契约用例”而不是执行结果。
- **CI 未在 GitHub 上实际运行**：仓库当前没有提交/推送；本机只验证了 macOS arm64 与脚本/配置静态检查，Linux 分支未实测（详见 [CI.md](CI.md)）。
