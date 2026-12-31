# DSDB v1 Go API 契约

> 状态：**M0 已冻结**。本文定义 DSDB v1 的公开 Go API 形状、句柄生命周期、并发安全边界与错误契约。
>
> 这是**契约，不是实现说明**：截至 M0，仓库尚未实现存储引擎；本文列出的标识符是按里程碑落地的目标 API，不代表已经可用。
>
> 相关文档：[README](../README.md)、[设计文档](DESIGN.md)、[SQL 语义](sql.md)（并行编写）、[文件格式](FORMAT.md)、[故障注入](FAULT.md)。**SQL 语义（文法、类型、NULL、排序、列名、访问计数会计等）以 `docs/sql.md` 为准**；本文只定义 API 如何承载这些语义。两份文档必须一致，冲突处在 M0 修正。

## 1. 包与产品形态

- 模块路径 `github.com/cqcpcqp/dsdb`；唯一公开包是模块根的 `package dsdb`。
- `cmd/dsdb` 是 CLI 命令，不属于本文契约；CLI 通过本文的 `Session` 承载 SQL 文本事务与自动提交。
- 纯 Go 标准库实现，无第三方依赖、无 CGO；v1 验收平台为 macOS 和 Linux。
- 除本文列出的标识符外，其余包/符号（如 `internal/...`）均不构成公开 API。`Options`、`DB`、`Tx`、`Session`、`Rows`、`Result` 等结构体的字段不导出，调用方不得依赖其布局。
- v1 没有后台提交、后台回收或定时任务：提交只发生在 `Commit` 或自动提交语句返回之前；访问计数因此不包含调用方未知的后台活动。
- 公开 API 全集如下（`errors.New` 的文本不构成契约，见 §6）：

```go
// import "github.com/cqcpcqp/dsdb"
package dsdb

// ---------- 打开、选项与 DB ----------

type Options struct {
	MemoryBudget   int64 // 每条 SQL 语句的执行内存上限（字节）；0 表示默认值
	PageCachePages int   // 页缓存容量（4 KiB 页数）；0 表示默认值
}

const (
	DefaultMemoryBudget   int64 = 64 << 20 // 64 MiB
	DefaultPageCachePages       = 1024     // 1024 页 = 4 MiB
)

type RecoveryInfo struct {
	Recovered        bool // 本次打开执行了崩溃/未完成关闭后的恢复
	OtherMetaInvalid bool // 另一份 meta 无效，但本次打开成功
}

func Open(path string, opts *Options) (*DB, error)

type DB struct{ /* 不导出字段 */ }

func (db *DB) Begin() (*Tx, error)         // 显式读写事务；写锁忙时 ErrBusy
func (db *DB) BeginReadOnly() (*Tx, error) // 显式只读事务；不因写锁返回 ErrBusy
func (db *DB) NewSession() (*Session, error)
func (db *DB) RecoveryInfo() RecoveryInfo
func (db *DB) Close() error

// ---------- 显式事务 ----------

type Tx struct{ /* 不导出字段 */ }

func (tx *Tx) Exec(query string, args ...any) (Result, error)
func (tx *Tx) Query(query string, args ...any) (*Rows, error)
func (tx *Tx) Commit() error
func (tx *Tx) Rollback() error

// ---------- SQL 会话 ----------

type SessionState int

const (
	SessionIdle    SessionState = iota // 无显式事务（可能仍有打开的 Rows）
	SessionInTx                        // 显式事务进行中（读写或只读）
	SessionAborted                     // 显式事务已 aborted，只能 ROLLBACK
	SessionClosed                      // Session 已关闭
)

type Session struct{ /* 不导出字段 */ }

func (s *Session) Exec(query string, args ...any) (Result, error)
func (s *Session) Query(query string, args ...any) (*Rows, error)
func (s *Session) State() SessionState
func (s *Session) Close() error

// ---------- 结果与元数据 ----------

type Result struct{ /* 不导出字段 */ }

func (r Result) RowsAffected() int64

type Type int

const (
	TypeNull Type = iota
	TypeInteger
	TypeReal
	TypeText
	TypeBlob
)

func (t Type) String() string // "NULL" / "INTEGER" / "REAL" / "TEXT" / "BLOB"

type Column struct {
	Name string
	Type Type
}

type Rows struct{ /* 不导出字段 */ }

func (r *Rows) Next() bool
func (r *Rows) Scan(dest ...any) error
func (r *Rows) Columns() []Column
func (r *Rows) Err() error
func (r *Rows) Close() error
func (r *Rows) Stats() Stats

type Stats struct {
	PagesRead    uint64
	IndexLookups uint64
	TableScans   uint64
	RowsScanned  uint64
	RowsReturned uint64
}

// ---------- 错误 ----------

type ConstraintKind int

const (
	ConstraintUnknown    ConstraintKind = iota
	ConstraintNotNull
	ConstraintUnique
	ConstraintPrimaryKey
)

func (k ConstraintKind) String() string

type Error struct {
	Category   error          // 下列 Err* 哨兵之一
	Message    string         // 供人阅读的详情；文本不稳定
	Constraint ConstraintKind // 仅 Category == ErrConstraint 时有意义
	Table      string         // 约束错误保证填充；其余错误可能为空
	Column     string
}

func (e *Error) Error() string
func (e *Error) Unwrap() error // 返回 e.Category

var (
	ErrSyntax      = errors.New("dsdb: syntax error")
	ErrUnsupported = errors.New("dsdb: unsupported")
	ErrBind        = errors.New("dsdb: bind error")
	ErrExists      = errors.New("dsdb: object already exists")
	ErrType        = errors.New("dsdb: type error")
	ErrNumeric     = errors.New("dsdb: numeric error")
	ErrConstraint  = errors.New("dsdb: constraint violation")
	ErrBusy        = errors.New("dsdb: busy")
	ErrReadOnly    = errors.New("dsdb: read-only transaction")
	ErrTxAborted   = errors.New("dsdb: transaction aborted")
	ErrTxDone      = errors.New("dsdb: transaction already finished")
	ErrResource    = errors.New("dsdb: resource limit exceeded")
	ErrSize        = errors.New("dsdb: size limit exceeded")
	ErrIO          = errors.New("dsdb: I/O error")
	ErrCorrupt     = errors.New("dsdb: corrupt database")
	ErrClosed      = errors.New("dsdb: closed")
	ErrInvalid     = errors.New("dsdb: invalid use")
)
```

## 2. 句柄模型与并发安全

### 2.1 句柄

| 句柄 | 角色 | 创建 | 结束 |
| --- | --- | --- | --- |
| `DB` | 一个 `.dsdb` 文件的拥有者：文件锁、写锁、页缓存、唯一写者串行化 | `Open` | `DB.Close` |
| `Tx` | 显式事务对象，固定读写或只读；承载显式事务内的语句 | `DB.Begin` / `DB.BeginReadOnly` | `Commit` / `Rollback`（正常路径）；或实例 failed 后 `DB.Close` 强制释放 |
| `Session` | SQL 会话：承载 SQL 文本事务控制（`BEGIN`/`COMMIT`/`ROLLBACK`）与自动提交；CLI 使用 | `DB.NewSession` | `Session.Close`（要求无显式事务与未关闭 `Rows`）；或实例 failed 后 `DB.Close` 强制释放 |
| `Rows` | 单条查询的结果集，前向只读；属于创建它的 `Tx` 或 `Session` | `Query` | 耗尽、`Rows.Close`，或实例 failed 后 `DB.Close`（正常路径下 `Session.Close`/`DB.Close` 遇到未关闭 `Rows` 返回 `ErrBusy`） |

- **SQL 文本事务控制只属于 `Session`，且只经 `Session.Exec` 生效**（`Query` 从不执行事务控制）。`Tx.Exec`/`Tx.Query` 遇到 `BEGIN`/`COMMIT`/`ROLLBACK`（含 `BEGIN READ ONLY`）不是合法用法，见 §4.2。
- **`DB` 上不存在共享隐式事务**：没有 `DB.Exec`/`DB.Query`，也没有 DB 级“当前事务”。需要一次性的自动提交语句用 `Session`；需要显式事务用 `Tx`。每个 `Session` 的状态彼此独立。
- `Rows` 依附于创建它的句柄；`Tx` 没有 `Close`，正常结束只能 `Commit`/`Rollback`。**正常路径下 `DB.Close` 不会替你回滚或关闭任何东西**：存在活跃 `Tx`、未关闭 `Session` 或未关闭 `Rows` 时 `DB.Close` 返回 `ErrBusy` 并保持打开（§4.7）；只有实例已 failed 时 `DB.Close` 才强制释放所有句柄。不存在 GC finalizer 或超时自动结束。
- 同一 `Tx`/`Session` 同一时刻至多一个未关闭的 `Rows`；`Rows` 必须先耗尽或 `Close`，才能对该 `Tx`/`Session` 再调用 `Exec`/`Query`/`Commit`/`Rollback`（否则 `ErrInvalid`，见 §4.6）。

### 2.2 并发安全矩阵

| 对象 / 操作 | 可并发使用 | 说明 |
| 能力 | 里程碑 | 说明 |
| --- | --- | --- |
| `DB` 的方法（含 `NewSession`、`RecoveryInfo`、`Close`） | **是** | `DB` 内部同步；`Close` 与其它调用并发时若观察到活跃句柄/进行中调用则返回 `ErrBusy`，见 §4.7 |
| 不同 `Tx`、不同 `Session` | **是** | 各自持有自己的快照；写者由 `DB` 串行化 |
| 同一 `Tx` 的方法及其 `Rows` | **否** | 调用方必须自行串行化；库不把并发误用变成确定性错误 |
| 同一 `Session` 的方法及其 `Rows` | **否** | 同上 |
| 同一 `Rows` 的方法 | **否** | 同上 |
| 同一 `Tx` 与其 `Rows` 之间同时调用 | **否** | 顺序使用可以：先耗尽/`Close` Rows，再操作 Tx |
| 不同句柄下的 `Rows` | **是** | 各自属于不同的 `Tx`/`Session` |
| `Result`、`Column`、`Columns()` 返回值、`Stats` 值 | **是** | 均为值拷贝，只读 |
| `Options` | 仅 `Open` 期间 | `Open` 只读取它；之后修改调用方的 `Options` 不影响 DB |
| 同一文件的第二个 `Open`（同进程或另一进程） | **否** | 返回 `ErrBusy`；第一个句柄关闭后可以打开 |
| 不同文件的多个 `DB` | **是** | 互相独立；不提供跨 DB 事务 |

说明：

- “不可并发使用”是**调用方责任**：库不保证检测这类并发，数据竞争下行为不做定义；`DB` 的同步只保护 `DB` 自身状态。不同 `Tx`/`Session` 的并发是设计用法，必须在 `go test -race` 下无竞争。
- **多读者**：每个显式只读事务（或每次自动提交查询）在开始时固定一个已提交快照，互不阻塞；写事务提交不会改变已有读者的快照，新读者看到新提交。读者看到的是“旧快照或新快照”，绝不是中间状态（DESIGN 4.4、4.6）。
- **单写者**：同一时刻至多一个读写事务；由 `DB` 的写锁串行化，新的写事务立即 `ErrBusy`，不排队（§4）。
- 显式读写事务内“读后写”不会丢失更新。**自动提交下“先查询、再另发一条 UPDATE”是两条独立事务，不提供丢失更新保护**（DESIGN 4.6）。
- 长读事务会使文件暂时增长（旧页在读者结束后才可复用）；这是快照语义的直接结果，API 不暴露页、txid 或回收细节。

## 3. 打开、选项与恢复报告

### 3.1 选项

| 字段 | 含义 | 默认值（0 时） | 合法值 |
| --- | --- | --- | --- |
| `MemoryBudget` | **每条 SQL 语句**的执行内存预算（字节）；不是进程总内存上限，作用域见 §7 | `DefaultMemoryBudget` = 64 MiB | 任意 `>= 0` 的 `int64`；`< 0` → `ErrInvalid` |
| `PageCachePages` | 页缓存容量（4 KiB 页数），仅影响性能与内存占用 | `DefaultPageCachePages` = 1024（4 MiB） | 任意 `>= 0`；`< 0` → `ErrInvalid` |

- `Open(path, nil)` 等价于使用全部默认值。`Options` 只读取一次；调用方之后修改它不影响已打开的 `DB`。
- 选项非法时返回 `ErrInvalid`，不创建、不修改文件，不产生 `DB`。
- `MemoryBudget` 只要求非负：极低（正数）预算合法，用于验证 `ErrResource`，不要求能执行任何特定语句。
- 没有上限截断（`int64` 范围内均可）；预算高于可用内存时库不承诺进程不会 OOM——预算只是库内计数规则的上限。

### 3.2 `Open` 行为

`Open(path, opts)` 是唯一创建 `DB` 的入口。`path` 是普通文件系统路径（相对路径由操作系统按当前工作目录解析）；没有 URI/DSN 语法，也没有内存数据库模式（`:memory:` 只是普通文件名）。

| 打开时的情况 | 结果 |
| --- | --- |
| `path == ""` | `ErrInvalid`；不触碰文件 |
| 文件不存在、或存在且长度为 0 | 按 DESIGN 4.3 初始化新库（空目录树、两份相同 meta、txid 0、clean=1，同步文件与父目录）；成功后返回 `DB` |
| 非空、格式有效、上次正常关闭（两份 meta 一致且 clean=1） | 返回 `DB`；`RecoveryInfo{Recovered:false, OtherMetaInvalid:false}` |
| 上次未正常关闭，或提交/正常关闭中断（DESIGN 4.3 的恢复路径） | 返回 `DB` 并已完成恢复；`Recovered` 等见 §3.3 |
| 只有一份 meta 有效、另一份无效，但当前有效 meta 可用 | 返回 `DB`；`OtherMetaInvalid=true` |
| 两份 meta 都无效，或两份都有效但 txid 相同、内容不一致 | `ErrCorrupt`；不返回 `DB`，**绝不覆盖重建** |
| magic 不匹配、长度/结构非法（不是“能识别出是 DSDB 但版本不支持”） | `ErrCorrupt`；不返回 `DB`，**绝不覆盖重建** |
| 能识别出是 DSDB 库，但格式版本不被当前构建支持（DESIGN 4.8） | `ErrUnsupported`；不返回 `DB`，**绝不覆盖重建**。与 `ErrCorrupt` 的区别：结构本身没有损坏，只是版本不认识 |
| 父目录不存在、无权限、只读文件系统、路径是目录、文件已损坏到无法读写 | `ErrIO` |
| 文件已被另一个进程锁住 | `ErrBusy`（可重试；另一个进程关闭后可打开） |
| 同一进程已持有该文件的 `DB` 句柄（按底层文件身份判断，含符号链接/硬链接） | `ErrBusy`；先 `Close` 旧句柄 |
| 新库初始化过程中写入/同步失败 | `ErrIO`；不返回 `DB`。残留文件不会被当作有效库静默覆盖；之后 `Open` 必须严格校验并成功或报 `ErrCorrupt`/`ErrUnsupported` |

- `Open` 成功返回时，文件锁已持有、恢复已完成、`DB` 立即可用。任何 `Open` 错误都不返回 `DB`，并释放已取得的文件句柄与锁。
- 新库在 M1 之前不存在；`ErrUnsupported` 也可能来自“当前构建还没有实现可打开的文件版本”，与格式版本不识别同类。
- **版本与损坏的分界**：magic/结构/校验损坏 → `ErrCorrupt`；magic 可识别、只是格式版本号不被支持 → `ErrUnsupported`。两者都拒绝打开且**绝不改写原文件**（不重建、不“升级”、不静默回退）。
- **不支持只读打开**：`Open` 总是以读写方式打开并可能写入（初始化、恢复、正常关闭）。只读语义只在事务层提供：`BeginReadOnly` / SQL `BEGIN READ ONLY`；即使只做只读事务，文件也必须可写。理由：v1 没有独立的只读存储模式，打开时可能需要恢复和正常关闭写 meta，也没有“只读模式文件权限”这一层保证。v1.x 再考虑。
- **同一进程的多个 `DB` 句柄**：同一文件禁止（`ErrBusy`，不归并）；不同文件允许且互相独立。因此单写者不变量不会被第二个同进程句柄破坏。不提供跨 DB 事务或跨 DB 查询。

### 3.3 恢复报告 `RecoveryInfo`

`Open` 仍返回 `(*DB, nil)`，恢复/另一份 meta 的情况通过 `DB.RecoveryInfo()` 报告（DESIGN 4.3 要求“报告恢复/另一份 meta 损坏/写入未完成”）。字段在 `Open` 时确定，之后不变；可随时调用（包括并发、`DB` 已失败或已关闭之后），返回快照值，不返回错误。**两者都非致命**，不表示已确认提交丢失。

| 字段 | 语义 |
| --- | --- |
| `Recovered` | 本次打开没有直接进入“正常关闭后的最新状态”：选中的最新有效 meta `clean=0`（上次未正常关闭），或另一份有效 meta 的 txid 更低（崩溃发生在提交或正常关闭过程中；按 DESIGN 4.3 报告发生了恢复） |
| `OtherMetaInvalid` | 另一份 meta 无效（校验/结构失败），但当前打开成功；`clean=0` 时这是正常崩溃恢复路径的一部分，`clean=1` 时表示另一份是之后损坏的 |

| 典型情形 | `Recovered` | `OtherMetaInvalid` |
| --- | --- | --- |
| 正常关闭后打开 | false | false |
| 上次崩溃，选中的最新 meta `clean=0`，另一份有效且 txid 更低 | true | false |
| 提交/正常关闭中断，两份都有效但 txid 不同 | true | false |
| 另一份 meta 无效，当前选中 `clean=1` | false | true |
| 另一份 meta 无效，当前选中 `clean=0` | true | true |

- 两份都无效、txid 相同但内容不一致、无法归入 DESIGN 4.3 恢复路径的情况 → `Open` 直接 `ErrCorrupt`，不返回 `DB`。
- 具体判定依据（meta 校验、txid、clean 的字节级规则）由 DESIGN 4.3 与 M1 的 `docs/FORMAT.md` 定义；M0 冻结上述字段与语义。M1 可以向 `RecoveryInfo` **只增字段**，不改已有字段的含义。
- 恢复幂等、不修改数据页；报告不替代 `dsdb check`。

## 4. 事务

### 4.1 基本模型

- 显式事务由 `DB.Begin`（读写）或 `DB.BeginReadOnly`（只读）创建，也可由 `Session.Exec("BEGIN")` / `Session.Exec("BEGIN READ ONLY")` 在会话内创建。
- **读写事务在开始时取得唯一写锁**；写锁已被占用时 `Begin`/`BEGIN` 立即返回 `ErrBusy`，不等待、不排队。**只读事务从不因写锁返回 `ErrBusy`**，开始时固定一个已提交快照。
- 读写事务的写锁一直持有到 `Commit` 成功或 `Rollback` 成功（failed 时由 `DB.Close` 强制释放）；期间没有其他写者可以提交。只读事务不阻塞写者。
- 显式事务内，后续语句看到本事务先前的修改，以及本事务开始时的已提交快照；约束与索引在同一事务视图内检查（DESIGN 4.5、4.6）。语句之间不会看到其他写事务的提交。
- 不支持嵌套事务、保存点、`BEGIN` 嵌套；**不支持只读事务升级为写事务**——写语句直接 `ErrReadOnly`（§4.5）。
- DDL 与 DML 使用同一事务机制；同一事务内建表、增删改、删表要么一起生效，要么一起消失。
- 只读事务的语句也可能失败（语法、绑定、类型、数值、资源、尺寸等），失败后同样进入 aborted（§4.5）。
- **显式事务内的第一条写语句不会自动提交；“自动提交”只属于 `Session` 的空闲状态（§4.3）。**

### 4.2 `Tx` 状态规则

`Tx` 状态：Active（读写或只读）、Aborted、Done（已成功结束）。`Tx` 没有 `State()` 方法；下表即其全部可观察行为；`DB failed`/`DB closed` 优先于表内状态（见 §6.4）。

| 当前状态 | `Commit` | `Rollback` | `Exec` / `Query` |
| --- | --- | --- | --- |
| Active：读写 | 提交成功 → Done；**空写事务也正常成功**；写/同步失败 → `ErrIO`，DB failed | 丢弃全部修改与分配，释放写锁 → Done；正常不写盘，不因 I/O 失败 | 在事务内执行；控制语句 → `ErrInvalid` 且不 abort；语句错误 → Aborted；I/O/损坏 → failed |
| Active：只读 | 成功 → Done，不写盘 | 释放快照 → Done | 查询语句正常；`Exec` 写语句 → `ErrReadOnly` → Aborted；`Query` 非查询语句 → `ErrInvalid`（不执行、不 abort）；控制语句 → `ErrInvalid` 且不 abort；其它语句错误 → Aborted |
| Aborted | `ErrTxAborted`，仍 Aborted；**不得提交** | 成功 → Done（读写/只读相同） | 一律 `ErrTxAborted`（状态检查先于控制语句误用检查，包括 `BEGIN`/`COMMIT`/`ROLLBACK` 文本） |
| Done | `ErrTxDone` | `ErrTxDone` | `ErrTxDone` |
| 有未关闭的 `Rows`（任一活动状态） | `ErrInvalid`，状态不变 | `ErrInvalid`，状态不变 | `ErrInvalid`，状态不变 |
| DB failed（尚未 `Close`） | `ErrIO` | `ErrIO` | `ErrIO` |
| DB 已 `Close` | `ErrClosed` | `ErrClosed` | `ErrClosed` |

补充：

- `Tx.Exec`/`Tx.Query` 遇到 SQL 文本事务控制（`BEGIN`、`BEGIN READ ONLY`、`COMMIT`、`ROLLBACK`）在 Active 状态下返回 `ErrInvalid`，**不执行、不改变事务状态、不 abort**；在 Aborted 状态下统一返回 `ErrTxAborted`。控制事务只能用 `Tx.Commit`/`Tx.Rollback`。
- `Tx.Exec` 与 `Tx.Query` 的语句分工、单语句限制与参数规则同 §5.1；`Tx.Commit`/`Tx.Rollback` 与 `Rows` 的关系见 §4.6。
- `Commit` 的非 `nil` 错误只有：`ErrTxAborted`（事务已中止，事务仍在）、`ErrInvalid`（有未关闭 `Rows`，事务不变）、`ErrTxDone`、`ErrIO`（实例进入 failed）、`ErrClosed`。`ErrBusy` 不会从 `Commit` 返回；`ErrIO` 之外的提交失败类型不存在。
- `Rollback` 在正常活动状态/Aborted 状态下返回 `nil`（丢弃内存中的修改与分配，不写盘）；不应用它来处理提交失败：提交 I/O/同步失败后实例已 failed，`Rollback` 返回 `ErrIO`，必须关闭并重新打开。
- 已 `Commit` 成功后再 `Rollback` → `ErrTxDone`，不会“撤销提交”。已 `Rollback` 后再 `Commit` → `ErrTxDone`。
- **被放弃的 `Tx`**：没有 `Close`；既不 `Commit` 也不 `Rollback` 时，写锁和快照一直保持，且 `DB.Close` 会因此返回 `ErrBusy`（必须先结束事务）。没有 GC 兜底。

`Begin` / `BeginReadOnly` 的错误：`ErrBusy`（仅 `Begin` 写锁忙）、`ErrClosed`（DB 已关闭）、`ErrIO`（DB failed）。成功返回的 `Tx` 在 `BeginReadOnly` 时已注册读者并固定快照（DESIGN 4.4、4.6）。

### 4.3 `Session` 事务规则

`Session` 在两种模式间切换：**空闲（自动提交）** 与 **显式事务**。`State()` 返回 `SessionIdle` / `SessionInTx` / `SessionAborted` / `SessionClosed`（不区分读写与只读；关闭后为 `SessionClosed`；DB failed 后、`Close` 前仅供观察，不代表可用）。`Session` 是 SQL 会话，事务控制只能通过 SQL 文本经 `Exec` 发出：

| 当前状态 | `Exec`（非控制语句） | `Exec`（事务控制文本） | `Query`（SELECT/EXPLAIN） | `Query`（其它） |
| --- | --- | --- | --- | --- |
| Idle | 自动提交：DML/DDL 取写锁，忙 → `ErrBusy`；成功即提交；语句错误 → 整条语句回滚，会话保持 Idle；I/O/损坏 → failed。SELECT/EXPLAIN 允许执行但丢弃行 | `BEGIN` → 读写事务；`BEGIN READ ONLY` → 只读事务（`BEGIN` 若写锁忙 → `ErrBusy`，仍 Idle）；`COMMIT`/`ROLLBACK` → `ErrInvalid`，不执行 | 自动提交只读快照，返回 `Rows`；`Rows` 结束或 `Close` 后释放快照；会话状态仍为 Idle | `ErrInvalid`，不执行，状态不变 |
| InTx（读写或只读） | 在显式事务内执行；只读事务写 → `ErrReadOnly`；语句错误 → Aborted；I/O/损坏 → failed；成功保持 InTx | `BEGIN` → `ErrInvalid`（当前事务不变、不 abort）；`COMMIT` → 成功则 Idle（只读事务同样释放快照）；`ROLLBACK` → Idle；`COMMIT` 在 Aborted 时由状态行优先；有未关闭 `Rows` → `ErrInvalid` | 在事务视图内执行，返回 `Rows`；迭代错误 → Aborted；I/O/损坏 → failed | `ErrInvalid`，不执行，状态不变 |
| Aborted | `ErrTxAborted` | `ROLLBACK` → 回滚并恢复为 Idle；`BEGIN`/`COMMIT` → `ErrTxAborted` | `ErrTxAborted` | `ErrTxAborted` |
| Closed | `ErrClosed` | `ErrClosed` | `ErrClosed` | `ErrClosed` |
| 有未关闭的 `Rows`（Idle/InTx/Aborted） | `ErrInvalid`，状态不变 | `ErrInvalid`，状态不变 | `ErrInvalid`，状态不变 | `ErrInvalid`，状态不变 |
| DB failed（尚未 `Close`） | `ErrIO` | `ErrIO` | `ErrIO` | `ErrIO` |

补充：

- 识别的控制文本为 `BEGIN`、`BEGIN READ ONLY`、`COMMIT`、`ROLLBACK`（大小写、注释、末尾分号等按 `sql.md` 的词法规则；其它方言拼写不支持）。控制语句只经 `Exec` 生效；`Query("BEGIN")`、`Query("COMMIT")` 等返回 `ErrInvalid`，不执行、不改变状态。
- **自动提交写语句**：取写锁失败 → `ErrBusy`，**语句不执行**，会话仍为 Idle，可原样重试；成功 → 相当于单语句写事务，`Exec` 返回前已提交；语句级错误 → 整条语句（含 DDL 与该语句的半成品）回滚，会话仍 Idle，不进入 aborted（DESIGN 4.6）。
- **自动提交查询**：`Query` 开始时取只读快照；读事务从不需要写锁，因此从不因写锁 `ErrBusy`。快照保持到 `Rows` 耗尽/`Close`；在此期间该会话不能发起其它 `Exec`/`Query`（`ErrInvalid`）。
- **显式事务中的语句失败**：任何语句级错误（§6.3）都把会话置为 Aborted；`COMMIT` 在 Aborted 状态下必须失败（`ErrTxAborted`），只能 `ROLLBACK`。见 §4.5。
- 重复 `BEGIN`、空闲时 `COMMIT`/`ROLLBACK` 是 API 用法错误（`ErrInvalid`），不改变当前事务状态、不 abort；但处于 Aborted 时由状态优先，返回 `ErrTxAborted`。
- `Session.Close` 要求会话空闲且无未关闭 `Rows`：存在显式事务（含 Aborted）或未关闭 `Rows` 时返回 `ErrBusy`，会话保持打开、事务/`Rows` 原样保留；不会隐式提交或隐式回滚。见 §4.7。
- `Session.State()` 只反映 SQL 事务状态：`Rows` 未关闭时仍可能是 `Idle`（自动提交查询）或 `InTx`；是否可用以操作返回的错误为准。

### 4.4 `Commit` / `Rollback` 的精确规则

**`Commit`（读写）**：

1. 前置：DB 未关闭/未 failed；事务 Active；无未关闭 `Rows`；未 Aborted（否则按 §4.2 报错）。
2. **空写事务**（`Begin` 后没有修改，或被回滚到无可提交内容）也正常提交：返回 `nil`、释放写锁、不报错。v1 不要求它写盘或推进 txid；是否推进 txid 是 M1 的实现细节，调用方不得依赖（重新打开后的可见数据相同）。
3. 有修改时按 DESIGN 4.3：先把全部修改页写入并同步，再写另一个 meta 页并同步；**第二次同步成功后** `Commit` 才返回 `nil`。
4. 任意写入/同步失败 → `Commit` 返回 `ErrIO`，实例立即进入 **failed**，后续操作全部 `ErrIO`，直到 `Close` 后重新 `Open`。提交结果可能已生效也可能没有；**调用方不得把它当作“已回滚”**，也不得在同一实例上重试 `Commit`；必须重新打开确认。
5. 成功返回后写锁释放、事务进入 Done；此后 `Commit`/`Rollback`/`Exec`/`Query` → `ErrTxDone`。有未关闭 `Rows` 时 `Commit` 返回 `ErrInvalid`，事务仍 Active，关闭 `Rows` 后可以再提交。

**`Commit`（只读）**：成功返回 `nil` 并释放快照；不写盘、不产生提交点。没有“空/非空”区别。

**`Rollback`**：

- 读写：丢弃本事务的所有修改和页分配，旧已提交树原封不动，重新打开后未提交数据不可见；释放写锁；不写盘，正常不返回 I/O 错误。只读：释放快照。
- Aborted 状态下 `Rollback` 成功（`nil`）并丢弃整个事务（包括中止前已成功的语句）。
- 有未关闭 `Rows` → `ErrInvalid`，事务不变，先 `Close` Rows。
- 成功/已结束后的调用见 §4.2；DB failed 时返回 `ErrIO`，DB 已关闭时返回 `ErrClosed`。

**写锁的释放**：`Commit` 成功或 `Rollback` 成功。`Commit` 失败进入 failed 时写锁仍被该实例持有，直到 failed 状态下的 `DB.Close` 强制释放；必须 `Close` 后才能重新 `Open` 同一文件（否则 `ErrBusy`）。正常（未 failed）路径下 `DB.Close` 在存在活跃事务时返回 `ErrBusy`，不会替调用方释放写锁。

### 4.5 语句失败、aborted 与实例 failed

统一规则（与 DESIGN 4.6 一致）：

| 错误类别 | 显式事务（`Tx` 或 `Session` 显式事务）内 | 自动提交（`Session` 空闲） | 实例 |
| --- | --- | --- | --- |
| 语句级：`ErrSyntax`、`ErrUnsupported`、`ErrBind`、`ErrExists`、`ErrType`、`ErrNumeric`、`ErrConstraint`、`ErrReadOnly`、`ErrResource`、`ErrSize` | 事务 → **Aborted**；此后只能 `ROLLBACK`，`COMMIT` 必须失败（`ErrTxAborted`）；中止前已成功的语句也将在 `ROLLBACK` 时全部丢弃 | 整条语句回滚（含 DDL/半成品）；会话保持 Idle，不进入 aborted；可继续下一条语句 | 不受影响，继续可用 |
| API / 句柄误用：`ErrInvalid`、`ErrTxDone`、`ErrBusy`、`ErrTxAborted`、`ErrClosed` | 状态不变（不 abort）；`ErrTxAborted` 表示本已中止 | 状态不变（`ErrBusy` 时语句不执行；`ErrClosed` 等见 §6） | 不受影响 |
| 实例级：`ErrIO`、`ErrCorrupt` | 实例 → **failed**（优先于 aborted）；后续操作 `ErrIO` | 实例 → failed | 必须 `Close` 后重新 `Open` 恢复 |
| `Commit` 的 I/O/同步失败 | 特例：**不是** aborted，而是实例 failed（`ErrIO`） | 同左（自动提交在返回前提交失败） | failed；不能以 `ROLLBACK` 当作提交失败的回退 |

- **Aborted 的含义**：事务内不能再执行任何 SQL（`Exec`/`Query` 一律 `ErrTxAborted`），不能提交；只能 `Tx.Rollback` 或 `Session.Exec("ROLLBACK")`。`ROLLBACK` 后事务的全部修改消失，数据库回到事务开始前的已提交状态（其它事务已提交的数据不受影响）。没有自动回滚，也没有隐式提交；正常路径下 `DB.Close`/`Session.Close` 也不会替你回滚（`ErrBusy`）。
- **只读事务也会 abort**：查询期间的语法、绑定、类型、数值、资源、尺寸等错误同样使显式只读事务进入 Aborted；往只读事务写（`Exec` DML/DDL）返回 `ErrReadOnly` 并使其 Aborted。
- **约束是语句级、立即检查的**（DESIGN 4.5、4.6）：在语句执行中按本事务视图检查 `NOT NULL`/`UNIQUE`/`PRIMARY KEY`（包括本事务先前未提交的修改和索引维护）；失败语句不留下可见的半成品。自动提交下整条语句回滚；显式事务下事务 Aborted，`ROLLBACK` 丢弃整个事务，`COMMIT` 不可能成功。约束检查不延迟到提交。
- **`Rows` 迭代中的错误**：`Next` 返回 `false`、`Err()` 报错；对该语句同样适用上表（显式事务 → Aborted；自动提交 → 语句回滚，Session Idle；实例级 → failed）。`Scan` 的目标类型/数量错误只是 API 误用（`ErrInvalid`），不中止语句、不 abort，见 §5.4。
- **`ErrBusy`** 只发生在“尚未进入事务”的时刻：`Begin`/`BEGIN` 取写锁、自动提交写语句取写锁、`Open` 取文件锁。没有“事务中途遇到 busy”的路径；`ErrBusy` 不改变事务/会话状态。它是唯一允许“原样重试”的类别（§6.5）。
- 中止后 `Session.State() == SessionAborted`（`Tx` 无状态查询方法，按 §4.2 行为判断）；任何成功语句都不能把 Aborted 恢复为 Active，只有 `ROLLBACK` 能结束（实例 failed 后由 `DB.Close` 强制释放）。

### 4.6 `Rows` 与事务边界

- **`Commit`/`Rollback` 要求所属句柄没有未关闭的 `Rows`**：否则 `ErrInvalid`，事务状态不变（不是 abort）。先 `Rows.Close()`（或把 Rows 迭代到结束，自动关闭）再结束事务。
- 有未关闭 `Rows` 时，同一 `Tx`/`Session` 上的 `Exec`/`Query` 也返回 `ErrInvalid`，状态不变。
- `Rows.Close()` **提前关闭**只是结束结果集、释放语句资源与（自动提交场景的）只读快照；不是语句错误，不 abort 显式事务；该 `Tx`/`Session` 随后可继续使用。自动提交查询提前关闭后会话回到可执行状态。
- `Rows` 耗尽或迭代出错时自动关闭；之后 `Rows.Close()` 为幂等 `nil`。错误通过 `Rows.Err()` 报告（§5.4）。
- 对显式事务的 `Rows`（`Tx.Query` 或 `Session` 显式事务内 `Query`）：`Rows` 打开期间事务保持 Active/InTx；结束 `Rows` 不提交、不回滚事务。只有 `Commit`/`Rollback` 才结束事务（正常路径；failed 时 `DB.Close` 强制释放）。
- `Rows` 的生命周期不能超过所属事务：`Commit`/`Rollback` 成功时不应再有未关闭 `Rows`。正常路径下 `DB.Close` 遇到未关闭 `Rows` 返回 `ErrBusy` 而不是强制关闭；只有 failed 后的 `DB.Close` 才强制关闭仍打开的 `Rows`（见 §4.7）。

### 4.7 关闭与句柄失效

| 调用 | 规则 |
| --- | --- |
| `Tx` | 没有 `Close`。正常结束：`Commit` 或 `Rollback`；实例 failed 后由 `DB.Close` 强制释放。 |
| `Rows.Close()` | 幂等，恒返回 `nil`；释放结果集资源。耗尽/出错后的 `Close` 也是 `nil`。不影响所属事务的提交/回滚；自动提交查询会释放只读快照。`Rows.Err()` 保留迭代错误。 |
| `Session.Close()` | 正常状态（DB 未 failed）：若会话有显式事务（`InTx`/`Aborted`）或未关闭的 `Rows` → `ErrBusy`，**会话保持打开、事务/`Rows` 原样保留**（不隐式提交、不隐式回滚）。否则关闭并返回 `nil`：之后该 Session 的操作返回 `ErrClosed`，`State()` 为 `SessionClosed`。实例已 failed：强制关闭该会话及其 `Rows` 并返回 `nil`（不再 `ErrBusy`；未提交状态随 failed 丢弃）。幂等（已关闭再 `Close` → `nil`）。已提交事务不受影响。 |
| `DB.Close()` | 见下。 |

**`DB.Close()` 的确定性规则**（`DB` 可并发，`Close` 可与其它调用并发）。核心原则：**不静默丢弃未提交数据，也不隐式提交**；调用方必须自己结束事务和 `Rows`。

1. **正常状态（未 failed）**：若存在任何活跃 `Tx`、未关闭的 `Session` 或未关闭的 `Rows`，或仍有进行中的 `DB`/`Tx`/`Session`/`Rows` 操作（含正在进行的 `Commit`、自动提交语句）→ `DB.Close` 返回 `ErrBusy`，**DB 保持打开**，所有句柄原样可用。调用方应先 `Rows.Close`、`Session.Close`/`Tx.Commit`/`Tx.Rollback`，然后重试 `Close`。`Close` 不排队等待、不超时、不隐式回滚或提交任何东西。`ErrBusy` 可重试（§6.5）。
2. 当无活跃 `Tx`、无未关闭 `Session`/`Rows`、无进行中操作时，执行 DESIGN 4.3 的正常关闭：把当前状态以相同 txid、`clean=1` 写入两个 meta 并各自同步，然后释放文件锁、关闭文件。成功返回 `nil`。**`Close` 成功意味着正常关闭完成。**
3. 正常关闭的写/同步失败 → 返回 `ErrIO`；`DB` 已关闭并释放资源（不是可继续使用的 failed 实例）。重新 `Open` 会按 DESIGN 4.3 恢复；此前已成功提交的数据仍受持久性保证。重开后的 `RecoveryInfo` 反映恢复情况。
4. **实例已 failed 时**：`DB.Close` 不再返回 `ErrBusy`，也不再尝试正常关闭写入；强制关闭该实例上所有仍打开的 `Rows`、释放所有 `Tx`/`Session` 句柄（未提交的修改随失败一起丢弃，不回滚也不提交），释放写锁和文件锁，关闭文件，返回 `nil`（失败本身已在触发操作中报告）。之后所有旧句柄的操作返回 `ErrClosed`（`Rows.Next`→`false`，`Err()`→`ErrClosed`，`Scan`→`ErrInvalid`）。重新 `Open` 走恢复。`failed` 状态下不能通过 `Rollback` 恢复，只能 `Close` + `Open`。
5. 幂等：已关闭的 `DB` 再 `Close` → `nil`。并发 `Close` 安全：只有一个调用实际执行关闭；在正常状态下若并行调用观察到活跃句柄/操作，各自可能返回 `ErrBusy`；完成后其余调用返回 `nil`。
6. `DB.Close` 之后不能再用该 `DB` 发起任何操作；重新打开同一文件必须 `Open` 一个新 `DB`。
7. 若 `Close` 返回 `ErrBusy`，调用方可重新决断：回滚（丢未提交数据）或提交（`ErrBusy` 时还没提交）后再次 `Close`。不存在“`Close` 成功但静默丢弃未提交事务”的路径，也不存在“`Close` 成功但静默提交未提交事务”的路径。
8. `Session.Close` 与 `DB.Close` 的关系：正常状态下建议先关闭所有 `Rows` 与 `Session`（或结束显式事务）再 `DB.Close`；未关闭的 `Session` 本身也会使 `DB.Close` 返回 `ErrBusy`。failed 状态下二者都会成功释放（`Session.Close`→`nil`，`DB.Close`→`nil`）。

## 5. 执行与结果

### 5.1 `Exec` / `Query` 的通用规则

- **每次 `Exec`/`Query` 只允许一条 SQL 语句**。末尾分号可选；分号在字符串/注释中不结束语句；空输入、只有空白/注释、或包含多条语句（含 `SELECT id FROM t; SELECT id FROM t`、`SELECT id FROM t;;`）→ `ErrSyntax`。在显式事务中这属于语句错误 → Aborted；Idle 下不启动事务。
- SQL 文本必须是合法 UTF-8，否则 `ErrSyntax`。语句之间不共享预处理结果；**没有 prepared statement / `Stmt` 句柄**，每次都解析、绑定、执行。
- 事务控制文本只由 `Session.Exec` 处理（§4.3）；`Tx` 的控制语句见 §4.2。`Query` 永远不执行事务控制。
- **`Exec`**：适用于任意单条语句。
  - DML/DDL：执行并返回 `Result`（§5.2）。
  - 查询语句（`SELECT`、`EXPLAIN`）：**允许执行，但结果行被消费并丢弃**；执行期间的错误照常返回；`Result.RowsAffected()` 为 0；不提供访问计数。
  - 事务控制（仅 `Session`）：按 §4.3 改变会话状态，`RowsAffected` 为 0。
- **`Query`**：只接受返回行集的语句——`SELECT` 与 `EXPLAIN`。对 DML、DDL、事务控制等不返回行的语句返回 `ErrInvalid`，**不执行语句、不改变事务/会话状态**（不 abort；Idle 时仍 Idle）。
  - 空闲会话上：查询为自动提交只读快照；显式事务内：使用该事务视图。
  - `Query` 永不返回多结果集；只返回一个 `*Rows`。
- **错误出现位置**：`Query` 返回 `nil, err` 表示未得到结果集；否则调用方必须在使用期间持续检查 `Rows.Err()`。计划期/执行期错误**可以**由 `Query` 直接返回，**也可以**在 `Next` 迭代时才出现（例如运行时数值/资源/读页错误）；实现可以按执行方式选择。调用方必须同时检查二者；同一错误不会在两处重复报告。无论在哪出现，事务/实例效果按 §4.5。
- 输出行顺序完全由 SQL 语义决定（`ORDER BY`）；没有 `ORDER BY` 时 API 不添加任何排序，也不会重排结果。并列与 `LIMIT` 的取舍按 `sql.md`，API 不承诺稳定。API 不做后台物化/预取的可观察承诺（见 §9）。
- `Exec`/`Query` 是同步调用；没有 `Context` 参数或取消/超时（§3.2、§9）。

### 5.2 `Result` 与 `RowsAffected`

```go
type Result struct{ /* 不导出字段 */ }
func (r Result) RowsAffected() int64
```

- `Result` 是不可变值，可安全复制/跨 goroutine 读取；没有 `LastInsertId`，SQL 不暴露 rowid。
- 返回 `nil` 错误时 `RowsAffected` 的确定定义：

| 语句 | `RowsAffected` |
| --- | --- |
| `INSERT` | 实际插入的行数（多行 INSERT 计成功插入的行数） |
| `UPDATE` | 命中 `WHERE` 的行数，**即使新值与原值相同也计入** |
| `DELETE` | 实际删除的行数 |
| DDL（`CREATE/DROP TABLE`、`CREATE/DROP INDEX`） | 0 |
| 事务控制（`BEGIN`、`COMMIT`、`ROLLBACK`） | 0 |
| 经 `Exec` 执行的 `SELECT`/`EXPLAIN` | 0（结果行被丢弃） |

- 返回非 `nil` 错误时 `Result` 的值不定义，调用方不得使用。

### 5.3 参数绑定

- 占位符是**位置 `?`**，按出现顺序绑定 `args[0], args[1], ...`；不支持命名参数、编号参数或复用同一个参数。`?` 可出现的位置（INSERT 值、UPDATE SET/WHERE、JOIN ON、HAVING、LIMIT/OFFSET 等）以 `sql.md` 为准。
- `?` 的个数必须与 `len(args)` 完全相等；少传或多传都是 `ErrBind`。绑定发生在执行前；在显式事务内绑定失败 → Aborted。
- 支持的值类型是**恰好下列 Go 类型**（类型别名按底层类型相同处理；命名类型如 `type MyInt int` 不接受）：

| Go 实参 | 参数值 | 规则 |
| --- | --- | --- |
| `nil`（未类型化的 nil 接口） | `NULL` | |
| `int`, `int8`, `int16`, `int32`, `int64` | `INTEGER` | 精确转换到 `int64` |
| `uint`, `uint8`, `uint16`, `uint32`, `uint64` | `INTEGER` | 必须 `<= math.MaxInt64`；超出 → `ErrBind` |
| `float32` | `REAL` | 转成 `float64`；NaN → `ErrNumeric` |
| `float64` | `REAL` | NaN → `ErrNumeric`；`±Inf` 作为 REAL 值接受 |
| `string` | `TEXT` | 必须是合法 UTF-8，否则 `ErrBind`；空串合法 |
| `[]byte` | `BLOB` | `nil` 切片 → `NULL`；非 nil 的空切片 → 长度 0 的 BLOB |
| `bool`、指针、结构体、数组、map、`func`、`chan`、`complex`、`time.Time`、`sql.NullString` 等其它类型 | — | `ErrBind`；类型化 nil 指针也是 `ErrBind` |

- `NAN` 参数是 `ErrNumeric`；`±Inf` 参数被接受并作为 REAL 存储/计算（不因是 Inf 而报错）。SQL 层算术**产生** NaN、除零、整数溢出都是 `ErrNumeric`（由 `sql.md` 定义具体规则；例如 `Inf - Inf` 产生 NaN → `ErrNumeric`），不是 NULL、不是静默截断。
- 参数值在绑定后按 SQL 规则参与静态类型检查与执行：Go→参数值的转换错误是 `ErrBind`/`ErrNumeric`；值类型与列/表达式不匹配等 SQL 类型错误是 `ErrType`（见 `sql.md`）；尺寸超限是 `ErrSize`（§6）。
- `?` 只按 SQL 词法识别（字符串字面量、注释中的 `?` 不是占位符）；引号/注释规则见 `sql.md`。
- **参数所有权**：`Exec`/`Query` 在返回前已经接管/复制所有参数值；返回后调用方可以复用或修改自己的 `[]byte`，不会影响已执行的语句或尚未消费的 `Rows`。调用进行期间调用方不得并发修改传入的切片。库不得在返回后保留调用方的切片引用。
- 没有 `database/sql` 风格的 `driver.Value` 约束；参数直接传 Go 值。

### 5.4 `Rows`、`Scan` 与所有权

```go
rows, err := tx.Query(`SELECT id, name FROM t WHERE id >= ? ORDER BY id`, int64(10))
if err != nil { /* 未得到结果集：按 §4.5 处理事务 */ }
defer rows.Close()

for rows.Next() {
	var id int64
	var name string
	if err := rows.Scan(&id, &name); err != nil { /* 用法错误，不 abort：可修正后重试或跳过该行 */ }
}
if err := rows.Err(); err != nil { /* 语句/实例错误：按 §4.5 处理事务 */ }
```

**生命周期与语义**：

- `Query` 成功返回一个 `*Rows`，初始位置在第一行之前。`Rows` 是**前向只读、一次性**的：只能 `Next` 向前，不能回退、随机访问或重放。
- `Next()`：首次调用推进到第一行；有行返回 `true`，否则返回 `false`。返回 `false` 后 Rows 已结束并自动关闭；此时 `Err()` 报告是否有错误（`nil` = 正常耗尽）。**正常耗尽后继续 `Next` 仍返回 `false`**。
- 每行数据通过 `Scan` 读取；可以在同一当前行上**重复 `Scan`**（每次返回相同值），也可以不 `Scan` 直接 `Next` 跳过该行。
- `Rows.Close()`：幂等，恒返回 `nil`；可在迭代中途提前调用，释放语句资源（以及自动提交查询的只读快照），不 abort 显式事务。提前关闭后 `Next()` 返回 `false`、`Err()` 保持 `nil`（除非之前已有迭代错误）。
- `Rows.Err()`：**保证在 `Next` 返回 `false` 或 `Close` 之后有效**；迭代出错时返回该错误（实例级错误为 `ErrIO`/`ErrCorrupt`；打开中的 Rows 在 DB failed 后为 `ErrIO`，仍打开而 DB 被 `Close` 时为 `ErrClosed`），正常耗尽/提前关闭为 `nil`。在 Rows 仍打开期间不得依赖其返回值（可能为 `nil`、也可能已反映失败）。一旦 Rows 关闭，`Err()` 的值固定；已正常关闭的 Rows 不受之后 `DB.Close` 影响。
- **提前关闭不影响事务**：显式事务仍 Active/InTx，`Rows` 只是结束了；自动提交查询的会话恢复可执行状态。迭代错误则会影响事务（§4.5）。
- `Rows.Columns()`：`Query` 返回后即可调用，任何时候都返回结果列元数据的**副本**（见 §5.5）；修改返回的切片不影响 Rows。列名不要求唯一，按位置对应 `Scan`。
- `Rows.Stats()`：见 §5.7。
- Rows 未关闭时，同一 `Tx`/`Session` 不能执行其它操作（`ErrInvalid`）；必须先耗尽/关闭（§4.6）。不同句柄的 Rows 可并发。

**`Scan` 规则**：

| `dest` 元素类型 | 接受的值类型 | 该行为 NULL 时 | 其它类型 |
| --- | --- | --- | --- |
| `*any` | 任意 | 写入 `nil` | 不适用 |
| `*int64` | `INTEGER` | `ErrInvalid` | `ErrInvalid` |
| `*float64` | `REAL` | `ErrInvalid` | `ErrInvalid`（`INTEGER` **不会**自动转成 `float64`） |
| `*string` | `TEXT` | `ErrInvalid` | `ErrInvalid` |
| `*[]byte` | `BLOB` | `ErrInvalid` | `ErrInvalid` |

- `len(dest)` 必须等于 `len(Rows.Columns())`，否则 `ErrInvalid`。`dest` 的每个元素必须是非 nil 的、指向上述类型之一的指针；`nil` 接口、类型化 nil 指针、其它指针类型（如 `*int32`、`*bool`、`*sql.NullString`）→ `ErrInvalid`。
- **没有隐式数值转换**（`INTEGER` 不能 `Scan` 到 `*float64`，`REAL` 不能到 `*int64`）；需要动态取值时用 `*any` 再自行断言。`BOOL` 不是值类型；比较/逻辑表达式的结果是 `INTEGER` 0/1 或 NULL（§5.5），`Scan` 到 `*int64` 或 `*any`。
- `Scan` 错误**全部是 `ErrInvalid`**，语义是“调用方用法错误”：不改变语句/事务状态，不 abort，不推进行位置；当前行仍为当前行，调用方可换正确的目标重试。若想跳过该行直接 `Next` 即可。**`Scan` 不是取数错误通道；取数错误看 `Err()`。**
- 在 `Next()` 返回 `true` 之前、或 `Next()` 返回 `false`/`Close` 之后调用 `Scan` → `ErrInvalid`。
- 结果值的 Go 类型（经 `*any`）：`NULL` → `nil`；`INTEGER` → `int64`；`REAL` → `float64`；`TEXT` → `string`；`BLOB` → `[]byte`（非 nil 的长度 0 切片表示空 BLOB，`nil` 只表示 NULL）。
- **结果所有权**：`*string` 与 `*[]byte` 得到的是调用方拥有的副本（或不可变字符串），`Rows` 关闭/`Next` 之后仍然有效；修改 `*[]byte` 不影响 Rows 或数据库；`*any` 中的 `string`/`[]byte` 同理。TEXT 值按 UTF-8 字节复制；BLOB 不经字符串转换。

**`Rows` 各调用在关闭后的行为**：

| 调用 | 迭代中 | 正常耗尽 / 已 `Close` | 迭代出错后 |
| --- | --- | --- | --- |
| `Next()` | 推进，可能返回 `true`/`false` | `false` | `false` |
| `Scan()` | 当前行可读（可重复） | `ErrInvalid` | `ErrInvalid` |
| `Err()` | 不保证（见上） | `nil`（或 DB 被关闭时 `ErrClosed`，若 Rows 仍打开） | 该错误（或 `ErrClosed`，若之后 DB 被关闭） |
| `Close()` | 关闭，`nil` | `nil` | `nil` |
| `Columns()` | 返回副本 | 返回副本 | 返回副本 |
| `Stats()` | 不保证 | 最终值（M4 起有效） | 最终值（M4 起有效） |

### 5.5 列元数据、类型与列名

```go
type Type int
const (
	TypeNull Type = iota
	TypeInteger
	TypeReal
	TypeText
	TypeBlob
)
type Column struct {
	Name string
	Type Type
}
```

| `Type` | `String()` | Scan 到 `*any` 的 Go 值 | 说明 |
| --- | --- | --- | --- |
| `TypeNull` | `"NULL"` | `nil` | **静态**无类型 NULL（如 NULL 字面量等）；不表示“某行的值为 NULL” |
| `TypeInteger` | `"INTEGER"` | `int64` | 64 位有符号；`BOOL` 不作为值类型，比较/逻辑表达式的结果是 `INTEGER` 0/1 或 NULL |
| `TypeReal` | `"REAL"` | `float64` | NaN 不作为值存在（运行时产生 → `ErrNumeric`）；`-0.0` 与 `0.0` 相等 |
| `TypeText` | `"TEXT"` | `string` | UTF-8 |
| `TypeBlob` | `"BLOB"` | `[]byte` | 二进制；返回副本 |

- `Column.Type` 是**静态类型**（由 `sql.md` 的类型规则决定），不是逐行的值类型。任何有类型的列在某些行都可能是 NULL；NULL 通过 `Scan` 到 `*any` 得到 `nil` 来观察。SQL 没有布尔值类型：比较/逻辑运算的静态类型是 `INTEGER`，值只能是 `int64(0)`、`int64(1)` 或 NULL。
- 聚合/表达式的结果类型（如 `COUNT`→INTEGER、`SUM`/`AVG` 的类型规则）以 `sql.md` 为准；`TypeNull` 只用于无类型 NULL 表达式。`Column` 不携带可空性/长度/精度信息；v1 没有 `DECIMAL`、`BOOL`、`DATE` 等类型。
- **列名规则**（与 `sql.md` 对齐）：
  1. `AS` 别名**原样**保留（包括大小写）。
  2. 裸列引用使用 `CREATE TABLE` 时声明的列名（不是 `SELECT` 中重写的拼写）。
  3. `*` / `t.*` 展开出的列使用各列的原名。
  4. 其它无别名表达式列命名为 `exprN`，`N` 是该列在**最终结果列**（`*` 展开后）中的 1-based 位置。
  5. `EXPLAIN` 的列固定为 `plan`（小写）；其它内部/诊断列名不在 M0 承诺内（M4 冻结后只有 `plan`）。
- 结果列名**不保证唯一**（如 `SELECT id, id FROM t` 有两列都叫 `id`），也不要求与 SQLite 一致；`Scan` 按位置绑定。

```sql
CREATE TABLE t (id INTEGER, name TEXT);
SELECT id, name AS n, id + 1 FROM t; -- 列名/类型: "id"/INTEGER, "n"/INTEGER, "expr3"/INTEGER
SELECT * FROM t;                     -- 列名: "id", "name"
SELECT *, id + 1 FROM t;             -- 列名: "id", "name", "expr3"（N 按最终结果列位置）
SELECT id = 1, name IS NULL FROM t;  -- 两列类型均为 INTEGER；值为 int64(0/1) 或 nil
```

### 5.6 `EXPLAIN`

- `EXPLAIN <SELECT 查询>` 返回一个 `*Rows`，**只有一列**：`Column{Name: "plan", Type: TypeText}`，类型 `TEXT`。每行一个计划节点，以文本表达计划树的节点。
- 节点文本、算子名、缩进/树形表达、节点数量属于 **M4 冻结**的计划格式（见 `sql.md`/M4 计划规格），M0 不冻结；M0 只承诺：单列 `plan`、`TEXT`、每行一个节点、**不执行被解释的查询**。M4 起测试可断言列名、若干计划关键字与整体计划形状，不应依赖 M0 时未冻结的具体文本。计划器是规则式的，不提供成本数字或统计信息。
- **`EXPLAIN` 不执行查询**：不读取用户表行（只读取目录/表定义以完成绑定和计划）、不修改数据、不返回查询结果、不触发运行期的约束/除零/溢出/执行内存错误，也不推进任何约束或“访问计数”中的执行访问。它仍会解析、绑定、类型检查并解析表/列/索引名，因此语法、绑定、类型错误照常返回；如果计划阶段本身失败，错误类别按 §6。`EXPLAIN` 是只读语句。
- `EXPLAIN` 使用当前事务视图（含本事务未提交的 DDL）；在自动提交下取只读快照。可在显式读写或只读事务内使用；Aborted 时 `Query`/`Exec` 返回 `ErrTxAborted`。
- 只支持查询语句；`EXPLAIN` 后面跟非查询（INSERT/UPDATE/DELETE/DDL/事务控制）在 v1 不支持，返回 `ErrUnsupported`（与 `sql.md` 对齐；M4 之前 `EXPLAIN` 整体也是 `ErrUnsupported`）。
- 经 `Query` 得到计划行；经 `Exec` 执行则计划行被丢弃、`RowsAffected` 为 0。`EXPLAIN` 的计划行会体现在 `RowsReturned` 中（§5.7）；被解释查询本身的访问不产生计数。
- 可用性：M4 起。测试要求：列名/类型、不执行（例如计划中带索引的查询在 `EXPLAIN` 后不产生任何数据/锁/写入效果），以及 M4 后的 `EXPLAIN` + 访问计数共同证明索引被真实使用。

```go
rows, err := s.Query(`EXPLAIN SELECT name FROM users WHERE id = ?`, int64(1))
// rows.Columns() == []dsdb.Column{{Name: "plan", Type: dsdb.TypeText}}
```

### 5.7 访问计数 `Stats`

```go
type Stats struct {
	PagesRead    uint64
	IndexLookups uint64
	TableScans   uint64
	RowsScanned  uint64
	RowsReturned uint64
}
func (r *Rows) Stats() Stats
```

- **接口与字段语义 M0 冻结；数值从 M4 起有意义。** M2–M3 中 `Stats` 字段为 0；M4 起每条查询的结果必须可按下列语义测试。统计属于**单条语句**（该 `Rows` 对应的语句），不是事务或 DB 累计；`Exec` 不暴露计数（经 `Exec` 执行的查询无 `Stats` 可读）。无后台任务，同计划、同数据、同预算下计数是确定的。
- 字段定义：
  - `PagesRead`：该语句经页缓存读取逻辑页的次数，**缓存命中与未命中都计**；读取数据页、索引页、目录页等每取一页计 1，同一页重复读取重复计；**不等于物理磁盘读次数**。
  - `IndexLookups`：执行器发起的索引查找/索引范围扫描次数（每次发起计 1，无论扫到多少条目）。包括为唯一性/主键检查而发起的索引查找。
  - `TableScans`：全表扫描次数（每次开始扫描一张表计 1）。
  - `RowsScanned`：执行器从表 B+Tree 读取的完整行数，**包括被 WHERE/HAVING 过滤掉的行、连接内表读取的行、回表读取的行，以及为约束检查读取的行**；索引条目本身不计。
  - `RowsReturned`：通过 `Next()` 实际交付给调用方的行数。`EXPLAIN` 的计划节点行计入；`Exec` 丢弃的查询行不计；调用方提前 `Close` 时只计已交付的行。
- 读取时机：`Rows` 正常耗尽或 `Close` 后 `Stats()` 为最终值；迭代仍进行时值不保证，调用方不得依赖。提前 `Close` 时 `PagesRead`/`RowsScanned` 等可能包含已发生但未交付的读取（是执行器的真实工作量），`RowsReturned` 只计已交付行。
- `EXPLAIN` 的 `Stats`：被解释查询不执行，故不产生其执行访问；计划行计入 `RowsReturned`；读取目录页计入 `PagesRead`。M4 的具体计数以 `sql.md` 与访问计数测试为准。
- 统计不保证与 SQLite 的计数可比；它们用于 DSDB 自己的“计划 + 真实访问”验证（DESIGN M4、§6）。

## 6. 错误

### 6.1 统一形状与判断方式

- 所有公开 API 返回的非 `nil` error 都是 `*dsdb.Error`（或可 `errors.As` 到它），且 `errors.Is(err, <哨兵>)` 对**恰好一个**类别哨兵为真；`Category` 就是该哨兵。`Unwrap()` 返回 `Category`。错误链中可能再包装内部原因（用于调试），但类别判断以 `errors.Is` 为准。
- **`Message` 与 `Error()` 的文本不构成契约**，可能随版本改变；调用方不得解析字符串（包括表名/列名）。约束的表/列用结构化字段。
- 判断类别用 `errors.Is`；需要详情（约束种类、表、列）用 `errors.As`：

```go
var e *dsdb.Error
if errors.As(err, &e) && errors.Is(err, dsdb.ErrConstraint) {
	switch e.Constraint {
	case dsdb.ConstraintNotNull:    // NOT NULL
	case dsdb.ConstraintUnique:     // UNIQUE 约束或唯一索引
	case dsdb.ConstraintPrimaryKey: // PRIMARY KEY（主键隐含 NOT NULL 的违反也归此）
	}
	// e.Table、e.Column 在约束错误上保证非空
}
```

- `ConstraintKind`：`ConstraintNotNull`、`ConstraintUnique`、`ConstraintPrimaryKey`；主键违反（重复或主键列为 NULL）报 `ConstraintPrimaryKey`，不报 `ConstraintNotNull`；唯一索引冲突报 `ConstraintUnique`；非主键列的 NOT NULL 报 `ConstraintNotNull`。`ConstraintUnknown` 只出现在非约束错误中（此类错误的 `Constraint` 字段无意义）。约束错误的 `Table`、`Column` 保证填充（索引冲突时为索引所属表与列）；其它类别的 `Table`/`Column` 可能为空，不得依赖。
- 约束检查立即发生在语句内，依据当前事务视图；失败的语句不留下可见半成品（§4.5）。约束错误分类永远是 `ErrConstraint`，具体种类看 `Constraint`。

### 6.2 错误类别表

类别标记：**S** = 语句级（显式事务 → Aborted；自动提交 → 整条语句回滚，会话仍 Idle；实例不受影响）；**I** = 实例级（实例 → failed）；**A** = API 误用（不执行/不 abort）；**H** = 句柄/锁/状态。可重试：只有 `ErrBusy` 允许原样重试（条件解除后）。

| 哨兵 | 类别 | 含义与典型触发 | 显式事务影响 | 实例影响 | 可重试 |
| --- | --- | --- | --- | --- | --- |
| `ErrSyntax` | S | 词法/文法错误；空语句；一次多条语句；SQL 文本非法 UTF-8 | Aborted | 不变 | 否（修正语句） |
| `ErrUnsupported` | S（`Open` 时为 I 类错误但不产生实例） | 能识别但 v1 不做、或当前构建/里程碑尚未实现的功能；以及能识别为 DSDB 但不被支持的格式版本 | Aborted | 不变（`Open` 时报错，无实例） | 否 |
| `ErrBind` | S | 绑定（语句执行前）：未知表/列、歧义列、参数个数不匹配、不支持的 Go 参数类型、非法 UTF-8 参数、`uint64` 超 `MaxInt64`；以及 `DROP` 不存在的对象（按 `sql.md`） | Aborted | 不变 | 否 |
| `ErrExists` | S | 对象已存在：`CREATE TABLE` 重名、`CREATE INDEX` 重名、表与索引共享命名空间冲突（`IF NOT EXISTS` 按 `sql.md` 规则 no-op） | Aborted | 不变 | 否 |
| `ErrType` | S | SQL 静态类型/语义类型不匹配（跨类型比较、运算符/函数参数类型不合法、列值类型不符等，按 `sql.md`） | Aborted | 不变 | 否 |
| `ErrNumeric` | S | 除零、整数溢出、算术产生 NaN（如 `Inf-Inf`）、`NaN` 参数 | Aborted | 不变 | 否 |
| `ErrConstraint` | S | `NOT NULL` / `UNIQUE` / `PRIMARY KEY` 违反；用 `Constraint` 区分 | Aborted | 不变 | 否 |
| `ErrReadOnly` | S | 在只读事务（`BeginReadOnly` 或 `BEGIN READ ONLY`）中执行写语句（DML/DDL） | Aborted | 不变 | 否 |
| `ErrResource` | S | 语句执行内存预算超限（排序、聚合、连接、建索引等；按 `sql.md` 的会计规则）；以及 `sql.md` 定义的其它执行资源上限 | Aborted | 不变 | 否（调大预算/缩小语句） |
| `ErrSize` | S | 单行、索引键、内部节点分隔键超过格式尺寸上限；`sql.md` 规定的其它尺寸上限（如标识符/列数，若适用） | Aborted | 不变 | 否 |
| `ErrBusy` | H | 写锁被占用（`Begin`、自动提交写语句、`BEGIN`）；文件被另一进程或同进程另一句柄占用（`Open`）；正常状态下 `DB.Close`/`Session.Close` 遇到活跃句柄或进行中操作 | 未进入事务，无 Aborted；状态不变 | 不变 | **是** |
| `ErrIO` | I | 读/写/同步失败、短写、磁盘满、权限/目录/路径错误、新库初始化失败；**`Commit` 的写/同步失败**；正常关闭同步失败（`Close` 返回后已关闭） | 实例 failed（优先于 Aborted） | **failed** | 否（同实例）；`Close`+`Open` 后新调用可重试 |
| `ErrCorrupt` | I | magic/CRC/结构损坏、两份 meta 都无效、同 txid 内容不一致、读取到损坏页/无法恢复的损坏 | 实例 failed | **failed** | 否 |
| `ErrTxAborted` | H | 在 Aborted 事务上调用 `Exec`/`Query`/`Commit`（除 `Rollback`/`ROLLBACK` 外的操作） | 保持 Aborted | 不变 | 否（应 `ROLLBACK`） |
| `ErrTxDone` | H | `Tx` 已成功 `Commit`/`Rollback` 后再次调用 | 无事务 | 不变 | 否 |
| `ErrClosed` | H | 对已关闭 `DB` 或其派生 `Tx`/`Session`/`Rows` 的操作；`Open` 之后句柄失效由 `Close` 造成 | 不适用 | 已关闭 | 否 |
| `ErrInvalid` | A | API/事务状态误用：`Options` 非法、空路径；`Query` 用于非行语句；`Tx` 中控制语句（Active 时）；空闲 `COMMIT`/`ROLLBACK`；嵌套 `BEGIN`；有未关闭 `Rows` 时执行/提交/回滚；`Scan` 目标/时机错误 | **不变，不 abort** | 不变 | 否（修正调用） |

- **`ErrUnsupported` 与 `ErrSyntax` 的分工**：不符合文法/词法、无法识别的输入 → `ErrSyntax`；**语法合法或能被解析器识别、但 v1 明确不做或当前构建/里程碑尚未实现** → `ErrUnsupported`。必须覆盖两类：① 当前里程碑未实现的功能——例如 M3 中的 `PRIMARY KEY`/`UNIQUE` 约束（M4 才支持，M3 必须明确报 `ErrUnsupported`，不能静默忽略）、M4 前的索引/`EXPLAIN`、M5 前的 JOIN/GROUP BY/聚合；② v1 明确不做但能被识别的功能——`IN`、`BETWEEN`、`CASE`、`EXISTS`、`CAST`、标量函数、`DISTINCT`、`LIKE`、子查询、CTE、`UNION`、窗口函数、视图、触发器、`ALTER`、外键、`CHECK`、保存点、复合主键/索引、`LEFT`/`RIGHT`/`FULL JOIN`、不带 `FROM` 的 `SELECT` 等（具体哪些能识别、归哪类以 `sql.md` 为准）。`ErrUnsupported` 不是 `ErrSyntax` 的同义词。
- **`ErrBind`、`ErrExists` 与 `ErrType` 的分工**：名称不存在/歧义、参数个数与 Go 参数转换 → `ErrBind`；**对象已存在**（表/索引重名、共享命名空间冲突）→ `ErrExists`；值的 SQL 类型与运算符/表达式/列要求不符 → `ErrType`。DESIGN 3.1 要求区分的“未知表/列”归 `ErrBind`。`IF NOT EXISTS`/`IF EXISTS` 命中时按 `sql.md` 不再报错。
- **参数错误的唯一映射**（写死，须测试）：`NaN`（`float32` 或 `float64`）→ `ErrNumeric`；`bool`、指针（含类型化 nil 指针）、命名类型、非法 UTF-8 `string`、`uint64 > MaxInt64`、参数个数不匹配 → `ErrBind`；`±Inf` 接受为 REAL。
- **`ErrReadOnly` 只来自只读事务中的写**（事务级）；自动提交写总是读写事务，不会返回它。只读事务中 `Query` 一个写语句按“非行语句”报 `ErrInvalid`，不执行。
- **`ErrExists` 用于对象已存在**：`CREATE TABLE`/`CREATE INDEX` 的名字与已有表或索引冲突（表与索引共享命名空间）；`IF NOT EXISTS` 命中时按 `sql.md` 为 no-op，不报错。`DROP` 不存在的对象归 `ErrBind`（除非 `IF EXISTS` no-op）。所有类别在显式事务内都是语句错误 → Aborted。
- 错误消息中的 SQL 实体（表名/列名）仅用于展示；稳定信息是 `Category`、`Constraint`、`Table`、`Column`。

### 6.3 哪些错误使事务 Aborted、哪些使实例 failed

- **使显式事务 Aborted**：`ErrSyntax`、`ErrUnsupported`、`ErrBind`、`ErrExists`、`ErrType`、`ErrNumeric`、`ErrConstraint`、`ErrReadOnly`、`ErrResource`、`ErrSize`——即所有来自 SQL 执行的语句级错误（含发生在执行前/绑定阶段的 `ErrBind`、`ErrSyntax`），无论发生在 `Query` 返回时还是 `Rows` 迭代中，也无论读写/只读事务。纯 API 误用（`ErrInvalid`、`ErrTxDone`、`ErrClosed`、`ErrBusy`）不改变状态。
- **使实例 failed**：`ErrIO`、`ErrCorrupt`——任何语句的读写/同步/校验失败，以及 `Commit` 的写/同步失败（`Commit` 特例：不是 Aborted，而是 failed）。failed 后除 `Close` 外的操作都返回 `ErrIO`（§6.4），直到 `Close` 并重新 `Open`。
- **不改变事务状态**：`ErrInvalid`、`ErrTxDone`、`ErrTxAborted`（事务本来就是 Aborted）、`ErrBusy`（未进入事务）、`ErrClosed`（句柄已关闭）。
- **`ErrUnsupported` 在 `Open`**：不是实例 failed（没有实例）；只是拒绝打开。
- **`Commit` 失败的两类**：`ErrTxAborted`（事务已被中止，仍 Aborted，可 `ROLLBACK`）与 `ErrIO`（实例 failed，不能当回滚，必须 `Close`+`Open`）。见 §4.4。
- 语句错误不会自动回滚整个显式事务：事务停在 Aborted，必须显式 `ROLLBACK`；在 `ROLLBACK` 之前不会提交，也不会被其他事务看到。自动提交的语句错误自动回滚该语句。

### 6.4 错误判定优先顺序

对 `Exec`/`Query`/`Commit`/`Rollback`/`Begin`/`NewSession` 等操作，当多个条件同时成立时按下列顺序取第一个（`Close`、`RecoveryInfo`、`Columns`、`Stats`、`State` 是例外，见各节）：

1. `DB` 已关闭 → `ErrClosed`（对所有派生句柄）。
2. `DB` 已 failed → `ErrIO`。
3. `Tx` 已结束（Done）→ `ErrTxDone`（仅 `Tx` 方法）。
4. 所属 `Tx`/`Session` 有未关闭的 `Rows` → `ErrInvalid`（状态不变）。
5. 事务 Aborted → `ErrTxAborted`（`Exec`/`Query`/`Commit`；`Rollback`、`ROLLBACK` 可执行）；`Session.State()` 此时为 `SessionAborted`。
6. API 误用 → `ErrInvalid`（如 `Query` 非行语句、`Tx` 中控制语句、空闲 `COMMIT`/`ROLLBACK`、嵌套 `BEGIN`）。
7. 解析/绑定/执行 → 对应语句级或实例级类别。

说明：

- **Aborted 与“有未关闭 `Rows`”同时成立时按第 4 条**：`Rollback` 也返回 `ErrInvalid`，先 `Rows.Close`。Rows 迭代出错导致 Aborted 时，Rows 已自动关闭，因此 `Rollback` 可直接执行。
- `Rows` 相关：`Next`/`Err` 不返回 error 而按 §5.4；`Scan` 只做本地检查——不在可扫描的当前行上就返回 `ErrInvalid`（即使 DB 已 failed/closed 或 Rows 已关闭），能扫描则复制当前行值，不访问数据库；Rows 在 DB failed/关闭后不可再推进。
- `DB.Close`/`Session.Close`/`Rows.Close` 始终可调用，按 §4.7 返回（正常状态下有活跃事务/`Rows` 时 `DB.Close`/`Session.Close` 返回 `ErrBusy`；`Rows.Close` 恒 `nil`）。`Begin`/`BeginReadOnly`/`NewSession` 在 DB 已关闭/已 failed 时分别返回 `ErrClosed`/`ErrIO`；写锁导致的 `ErrBusy` 只出现在进入事务之前（`Begin`、自动提交写语句、`BEGIN`），不会出现在 `Commit` 或事务中途。
- `DB.RecoveryInfo`、`Columns`、`Stats`、`State` 是不返回错误的只读快照（`State` 在关闭后为 `SessionClosed`）。

### 6.5 可重试性

- **只有 `ErrBusy` 定义一个“可重试”契约**：原样重试同一操作在导致忙的条件解除后可以成功（写锁由当前写者提交/回滚/关闭释放；文件锁由另一句柄/进程关闭释放；`DB.Close`/`Session.Close` 的忙由调用方先结束/关闭活跃句柄解除）。`Begin`/`BEGIN`/自动提交写遇到 `ErrBusy` 时尚未进入事务、未执行语句；可直接重试。库不内置等待、退避或超时，调用方自行决定重试节奏。`Commit` 不会返回 `ErrBusy`。
- 其它错误**不允许原样重试**：`ErrIO`/`ErrCorrupt` 必须 `Close` 后重新 `Open`（这是新实例）；`ErrTxAborted` 必须先 `ROLLBACK`；`ErrInvalid` 要先修正调用；`ErrTxDone`/`ErrClosed` 不可重试；语句级错误要先修正语句或预算。`ErrIO` 后的重新打开可能得到“提交已生效”或“未生效”之一，需以重开后的数据为准（§4.4）。
- 不要用 `Rollback` 来“重试”一个 `ErrIO` 的 `Commit`；也不要把 `ErrIO` 当成 `ErrBusy` 轮询。

## 7. 资源限制

### 7.1 内存预算 `MemoryBudget`

- 默认 64 MiB（`DefaultMemoryBudget`），由 `Options.MemoryBudget` 配置；作用域是**每条 SQL 语句的执行**，逐语句重新计量。不是事务累计、不是 DB/进程总内存上限。
- 计入：SQL 执行的工作内存（排序、哈希聚合、连接中间结果、结果物化/表达式中间值、`CREATE INDEX` 建索引等）；**不计入**：页缓存（单独由 `PageCachePages` 限制）、未提交脏页的溢写/事务簿记、目录元数据、先前语句已释放的内存、Go 运行时自身开销。具体哪些算子计入、按什么字节规则计数，以 `docs/sql.md` 的 SQL 语义规则为准（DESIGN 4.7 要求“按确定的字节规则计数”）。
- 超限时**确定性**返回 `ErrResource`：不 panic、不静默截断、不返回不完整/错误结果。自动提交语句整条回滚、会话仍 Idle；显式事务 → Aborted，`ROLLBACK` 丢弃；实例保持可用。默认值、预算作用域与超限分类在 M0 冻结；精确会计公式不在本文。
- 极低预算合法，用于测试（DESIGN M3/M4/M5 的低内存用例）；不保证某条具体语句在极低预算下能成功。调大预算后可重试同一条语句（新事务/新语句，不是同一已 aborted 事务）。
- 预算是执行器计数上限，不保证进程整体不会被操作系统 OOM：页缓存、运行时开销、调用方自己的数据在预算之外。

### 7.2 页缓存 `PageCachePages`

- 页大小固定 4 KiB（DESIGN 4.3）；默认 1024 页（4 MiB）；`Options.PageCachePages` 配置容量（页数）。
- 页缓存是**性能与内存占用旋钮**：容量满时按 M1 定义的策略淘汰/溢写未提交脏页；**不能限制事务大小**（DESIGN 4.6：未提交脏页超过缓存时写到可分配空闲槽位，回滚时丢弃；绝不覆盖已提交页或快照页）。缓存容量不会改变查询结果、事务可见性或错误分类；缓存未命中只是读盘更慢，不返回 `ErrResource`。
- 缓存容量非法（负）→ `ErrInvalid`（`Open` 时）。缓存淘汰、脏页溢写、缓存命中的具体策略与统计属于 M1 文件/缓存实现细节，不在本文冻结；`PagesRead` 计的是经页缓存的逻辑页读取（含命中），不是物理读。
- 资源超限是确定性错误而非崩溃：由 `MemoryBudget` 触发的 `ErrResource`、由尺寸上限触发的 `ErrSize` 都有明确类别；遇到 I/O 失败是 `ErrIO`，损坏是 `ErrCorrupt`，都不会以 panic/静默错误数据的形式出现（前提是库实现遵守契约；M1–M5 用低预算与故障注入测试验证）。

## 8. 与 `docs/sql.md` 的关系及对齐点

- **分工**：`docs/sql.md` 定义 SQL 语义——文法、类型与类型规则、NULL/三值逻辑、排序与并列、列名与 `exprN`、`RowsAffected` 的 SQL 规则、访问计数会计、错误在 SQL 层的分类（如哪些构造是 `ErrSyntax`/`ErrUnsupported`/`ErrBind`/`ErrExists`/`ErrType`/`ErrNumeric`/`ErrSize`/`ErrResource`）、约束与语句状态、表名/索引名共享命名空间等。本文定义 Go API 的形状、句柄/事务生命周期、并发边界、参数/结果/所有权、错误类别与状态效果。两份文档必须一致；本文中属于 SQL 语义的条目以 `sql.md` 为准并对齐，API 形状/状态/生命周期以本文为准。
- **M0 对齐清单**（`sql.md` 须与本文一致；这些点已由 lead 确认或需在 M0 对齐）：
  1. **单语句**：每次 `Exec`/`Query` 只允许一条语句；末尾分号可选；多条/空 → `ErrSyntax`；SQL 文本须为合法 UTF-8。
  2. **事务控制文本**只属于 `Session` 且只经 `Exec`；`BEGIN` 默认读写并取写锁，`BEGIN READ ONLY` 只读不取写锁；`BEGIN` 写锁忙 → `ErrBusy`；`Tx.Exec` 控制语句（Active）→ `ErrInvalid` 不 abort；Aborted 时仅 `ROLLBACK` 成功；重复 `BEGIN`、空闲 `COMMIT`/`ROLLBACK` → `ErrInvalid`。
  3. **只读事务写** → `ErrReadOnly` 且事务 Aborted。
  4. **`RowsAffected`**：INSERT=插入行数；UPDATE=命中 `WHERE` 的行数（值未变也计）；DELETE=删除行数；DDL/事务控制/`Exec` 查询=0。
  5. **列名**：`AS` 别名原样；裸列引用用建表列名；`*` 展开用原名；其余无别名表达式 `exprN`（N 为最终结果列、`*` 展开后的 1-based 位置）；`EXPLAIN` 列名小写 `plan`。
  6. **静态类型**：INTEGER/REAL/TEXT/BLOB/NULL；无 BOOL 值类型；比较/逻辑结果为 INTEGER 0/1 或 NULL；`TypeNull` 仅无类型 NULL 表达式。NULL 可出现在任意有类型列的行值中。
  7. **EXPLAIN**：单列 `plan`（TEXT），每行一个计划节点，节点文本/缩进 M4 冻结；不执行被解释查询；只支持 SELECT，其它 `ErrUnsupported`。
  8. **数值**：`NaN` 参数 → `ErrNumeric`；`±Inf` 接受；除零、整数溢出、算术产生 NaN → `ErrNumeric`（不是 NULL）。
  9. **命名空间**：索引名与表名共享同一数据库命名空间（`CREATE INDEX t` 与已有表 `t` 冲突；`DROP TABLE`/`DROP INDEX` 按名字解析）。对象已存在（重名、共享命名空间冲突）→ `ErrExists`；名称不存在/歧义 → `ErrBind`；`IF EXISTS`/`IF NOT EXISTS` 命中按 `sql.md` 规则 no-op。表、索引的具体存在性规则在 `sql.md`。
  10. **约束**：`NOT NULL`/`UNIQUE`/`PRIMARY KEY` 语句级立即检查、基于事务视图；主键违反（重复或 NULL）归 `ConstraintPrimaryKey`；唯一索引冲突归 `ConstraintUnique`；非主键 `NOT NULL` 归 `ConstraintNotNull`。失败语句无可见半成品；显式事务 Aborted。
  11. **访问计数**：§5.7 的字段与语义；具体计划/访问计数测试以 `sql.md` 与 M4 验收为准。
  12. **内存预算**：§7.1 的作用域与 `ErrResource` 行为；具体会计规则在 `sql.md`。
  13. **结果顺序**：无 `ORDER BY` 不保证顺序；并列/LIMIT 不保证；API 不排序、不补稳定 tie-break。
  14. 其余 SQL 语义（类型转换、NULL、聚合空集、HAVING、JOIN 语义、排序规则等）以 `sql.md` 为准，本文不重复。
- 如 `sql.md` 与本文在上述 M0 对齐点上有不同决定，必须在 M0 内统一并更新两份文档与测试，不允许实现/文档悄悄分叉（DESIGN §7）。

## 9. 冻结项、里程碑与推迟项

### 9.1 M0 已冻结（本文）

- 模块路径、公开包、`cmd/dsdb` 的定位；§1 的导出标识符全集与签名。
- 句柄模型（`DB`/`Tx`/`Session`/`Rows`）、无 `DB.Exec`/`DB.Query`、无共享隐式事务、SQL 文本事务控制只属于 `Session`。
- 并发安全矩阵：`DB` 可并发；`Tx`/`Session`/`Rows` 不可并发；多读者独立快照、单写者由 `DB` 串行化；同文件重复打开 `ErrBusy`。
- `Options` 字段、默认值（64 MiB/1024 页）、校验语义、作用域；`MemoryBudget` 的 `ErrResource` 与页缓存“仅性能”契约。
- `Open` 情况分类（新库/恢复/`ErrBusy`/`ErrCorrupt`/`ErrUnsupported`/`ErrIO`）与不覆盖规则；`RecoveryInfo` 字段及语义。
- `Tx` 与 `Session` 状态机、aborted、failed、空写事务提交、`Rows` 未关闭时的限制、`Close` 规则（正常状态下有活跃句柄/操作 → `ErrBusy` 且保持打开；failed 下 `DB.Close` 强制释放并返回 `nil`；正常关闭写 meta 失败 → `ErrIO` 且句柄已关闭）。
- `Exec`/`Query` 分工、单语句限制、`SELECT`/`EXPLAIN` 经 `Exec` 丢弃；参数绑定类型表与所有权；`Result`/`RowsAffected` 定义。
- `Rows` 生命周期、`Next`/`Scan`/`Columns`/`Err`/`Close` 规则、`Scan` 目标类型与无隐式转换、结果所有权、列名与静态类型、`EXPLAIN` 形状与“不执行”。
- `Stats` 字段与语义（数值 M4 起有意义）。
- 错误类别全集（含 `ErrUnsupported`、`ErrExists`）、`Error`/`ConstraintKind` 形状、错误效果与优先顺序、唯一可重试类别 `ErrBusy`、`errors.Is`/`errors.As` 判断方式。
- 明确不支持：`context` 取消/超时、`database/sql` 驱动、只读打开、内存数据库、prepared statements、多进程访问、跨 DB 事务、`LastInsertId`/rowid 暴露。
- §8 的 SQL 对齐点。

### 9.2 故意推迟（M1/M2/M3/M4/M5 冻结，不构成 M0 承诺）

| 项目 | 何时决定 | 说明 / 不得依赖的内容 |
| --- | --- | --- |
| 文件格式、页布局、CRC、meta 具体编码、空闲页规则实现 | M1（`FORMAT.md`） | 本文只引用 DESIGN 4.3/4.4；字节级细节不在本文 |
| 页缓存淘汰/脏页溢写/回收策略；`PagesRead` 的物理读映射 | M1/M2 | 缓存策略不影响 API 结果；`PagesRead` 是逻辑读取，不是物理读 |
| 空写事务是否推进 txid、是否写盘；提交/正常关闭的物理写次数 | M1/M2 | API 只保证空写事务 `Commit` 成功且无可见变化 |
| `RecoveryInfo`、`Error` 的额外字段（只增不改）；错误链内部原因 | M1 及以后 | 已有字段/类别稳定；`Message` 文本从不稳定 |
| 锁/快照注册/交错 hook 的内部实现；failed 判定实现；`DB.Close`/`Session.Close` 对“活跃句柄/进行中操作”的具体检测机制 | M2 | 只暴露本文行为（`ErrBusy` 且保持打开）；hook 不进入公开 API |
| CLI 命令、输出格式、退出码、参数传递方式 | M3 | 不在本文；CLI 使用 `Session` |
| `Rows` 是否流式/物化、预取与错误出现时机（`Query` 或 `Next`） | M3 起实现自定 | API 只承诺 §5.1/§5.4；调用方必须同时检查 `Query` 错误与 `Rows.Err()` |
| 计划器选择、算子实现细节、`Rows` 排序/预取实现 | M3–M5 | 只承诺 SQL 结果与预算/访问计数契约 |
| 内存预算精确会计规则（哪些字节计入） | `sql.md` / M1–M3 | 本文冻结作用域与超限分类；会计公式以 `sql.md` 为准 |
| `EXPLAIN` 的算子名、缩进、节点数、具体文本 | **M4** | M0 只冻结 `plan` 列名、TEXT、每行一节点、不执行查询；M4 前 `EXPLAIN` 为 `ErrUnsupported`；M4 后测试仍只断言列名、关键字与计划形状 |
| `Stats` 的数值与具体测量点 | **M4** | 字段/语义已冻结；M2–M3 为 0；M4 起可测试（含索引使用验证） |
| 索引名/表名命名空间在 SQL 层的完整规则 | `sql.md` | 本文只冻结错误归类（已存在→`ErrExists`、不存在/歧义→`ErrBind`）与 API 无额外名字空间 |
| JOIN/GROUP BY/HAVING/聚合及预算 | M5 | M5 前返回 `ErrUnsupported` |
| 只读打开、`context`、`database/sql` 驱动、保存点、prepared statements、`LastInsertId` 等 | v1.x（DESIGN §8） | v1 明确不做；见 §9.3 |

### 9.3 里程碑可用性

本文是 v1 目标 API；能力按 DESIGN 的里程碑上线，**里程碑之前不保证该标识符/语句已实现**（M0 尚无引擎代码）。SQL 功能在某里程碑之前经可执行的 `Session` 调用时应返回 `ErrUnsupported`（例如 M3 的 `PRIMARY KEY`/`UNIQUE` 必须明确报 “M4 才支持”，不静默忽略）。

| --- | --- | --- |
| 页文件、COW B+Tree、双 meta、提交/恢复、`Open`/`Close`/`RecoveryInfo`、页缓存与 `Options` 的页缓存项 | M1 | `dsdb check` 同 M1 |
| 快照与读者注册、读写/只读事务、写锁、回滚、`Begin`/`BeginReadOnly`/`Commit`/`Rollback`、`ErrBusy`/`ErrTxAborted` 等、失败的 failed 语义、Go 事务 API | M2 | `Tx` 的 SQL 执行在 M3 后有语句可用 |
| `Session`/`Exec`/`Query`/`Rows`/`Result`、DDL/DML、单表 SELECT、`NOT NULL`、BLOB 参数、`ORDER BY` 预算、`ErrResource` | M3 | `PRIMARY KEY`/`UNIQUE`、索引、`EXPLAIN`、`Stats` 数值不在 M3 |
| `PRIMARY KEY`/`UNIQUE`、二级索引、`CREATE/DROP INDEX`、`EXPLAIN`、访问计数 | M4 | M3 中这些约束明确 `ErrUnsupported`；`EXPLAIN` 格式/访问计数在 M4 冻结并测试 |
| `INNER JOIN`、`GROUP BY`、`HAVING`、`COUNT/SUM/AVG/MIN/MAX` 及预算 | M5 | M5 前 `ErrUnsupported` |
| 崩溃、并发、损坏、故障注入的系统性验证 | M6 | 覆盖 M1–M5 |
| fuzz、SQLite 随机对拍、benchmark、文档定稿 | M7 | v1.0 须 M0–M7 全部通过 |

### 9.4 已知限制与明确不在范围

- **无 `context` 取消/超时**：v1 不提供 `Context` 参数、`*Context` 变体或超时。理由：没有网络或排队等待（`ErrBusy` 立即返回、不等待）；语句执行受内存预算约束、是同步的；`Commit` 一旦开始写盘，取消不能给出正确的“已提交/已回滚”答案，结果可能不确定，API 不提供无法兑现的取消承诺。调用方若需放弃，只能在应用/进程边界处理（DESIGN 2.1、4.3 的持久性范围）。v1.x 再评估。
- **无 `database/sql` 驱动**：不实现 `driver.Driver`，不能与 `sql.DB`/`sql.Tx`/`database/sql` 的连接池、隐式事务、`Context` 模型混用。名字（`Begin`/`Commit`/`Rollback`/`Exec`/`Query`/`Next`/`Scan`/`Err`/`Close`/`RowsAffected`）是借用 Go 惯例，语义以本文为准。v1.x 再评估。
- 无只读打开、无内存数据库、无多进程写/读、无跨 DB 事务、无在线备份/PITR、无 prepared statements、无 `LastInsertId`/rowid、无嵌套事务/保存点/只读升级写。
- `Rows` 前向只读、不可重放、不可并发；是否流式/物化不承诺（受内存预算约束）；`Err()` 只在结束后有效；`Exec` 不暴露访问计数。
- 参数/`Scan` 类型严格：只接受 §5.3/§5.4 列出的 Go 类型，无隐式数值转换、无 `bool`/命名类型；需要动态类型用 `*any`。
- SQL 功能范围见 README 与 `sql.md`；不在范围但能识别的功能返回 `ErrUnsupported`，不符合文法的输入返回 `ErrSyntax`；DSDB 不保证与 SQLite 方言或错误消息兼容。
- `Message`/`Error()` 文本不稳定；`Rows` 列名不保证与 SQLite 一致；无 `ORDER BY` 时顺序不保证。
- 这是学习型项目/原型，不是生产数据库；v1 不替代 SQLite（README、DESIGN §2.1）。

## 10. 完整示例

以下示例使用 v1 最终形态（`PRIMARY KEY` 等需 M4；M3 阶段请去掉这些约束）。错误处理展示类别判断、Aborted 后只能 `ROLLBACK`、以及 `Commit` I/O 失败必须重新打开。

```go
package main

import (
	"errors"
	"fmt"
	"log"

	"github.com/cqcpcqp/dsdb"
)

func main() {
	db, err := dsdb.Open("demo.dsdb", &dsdb.Options{MemoryBudget: 8 << 20})
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			// ErrBusy：仍有 Session/Tx/Rows 未结束（本函数已 defer s.Close，顺序为先 s.Close 后 db.Close）。
			// ErrIO：正常关闭的同步失败；Close 已关闭句柄，重新 Open 会走恢复。
			log.Println("close:", err)
		}
	}()

	if err := createAndSeed(db); err != nil {
		log.Fatal(err)
	}

	s, err := db.NewSession()
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			// 正常使用下不会发生：上面查询的 Rows 已耗尽/关闭。若返回 ErrBusy，说明还有显式事务或 Rows 未结束。
			log.Println("session close:", err)
		}
	}()

	// 自动提交查询：只读快照；Rows 结束/Close 后释放。
	rows, err := s.Query(`SELECT id, name, score FROM users WHERE score >= ? ORDER BY id`, 9.0)
	if err != nil {
		log.Fatal(err)
	}
	for rows.Next() {
		var id int64
		var name string
		var score any // REAL 或 NULL
		if err := rows.Scan(&id, &name, &score); err != nil {
			log.Fatal(err) // Scan 用法错误：不 abort；此处按程序错误处理
		}
		fmt.Println(id, name, score)
	}
	if err := rows.Err(); err != nil {
		log.Fatal(err) // 取数/执行错误：按 §4.5 处理事务
	}
	fmt.Println("stats (M4 起有效):", rows.Stats())

	if err := textTransaction(s); err != nil {
		log.Fatal(err)
	}
}

func createAndSeed(db *dsdb.DB) error {
	tx, err := db.Begin() // 写锁忙立即 ErrBusy，不排队
	if err != nil {
		if errors.Is(err, dsdb.ErrBusy) {
			// 可重试：稍后重新 Begin；此时尚未进入事务。
		}
		return err
	}
	if _, err := tx.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, score REAL)`); err != nil {
		_ = tx.Rollback()
		return err
	}
	res, err := tx.Exec(
		`INSERT INTO users (id, name, score) VALUES (?, ?, ?), (?, ?, ?)`,
		int64(1), "alice", 9.5, int64(2), "bob", nil,
	)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	n, _ := res.RowsAffected()
	fmt.Println("inserted:", n) // 2

	// 对象已存在（与 RowsAffected 无关）：显式事务内属语句错误，事务进入 aborted。
	_, err = tx.Exec(`CREATE TABLE users (id INTEGER)`)
	if !errors.Is(err, dsdb.ErrExists) {
		return fmt.Errorf("expected ErrExists, got %v", err)
	}
	if err := tx.Commit(); !errors.Is(err, dsdb.ErrTxAborted) {
		return fmt.Errorf("COMMIT after aborted statement: %v", err)
	}
	if err := tx.Rollback(); err != nil { // 丢弃整个事务（含上面的 INSERT）
		return err
	}
	// 重新做一次，演示正常提交路径。
	tx, err = db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`INSERT INTO users (id, name, score) VALUES (?, ?, ?), (?, ?, ?)`,
		int64(1), "alice", 9.5, int64(2), "bob", nil,
	); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		// 若 errors.Is(err, dsdb.ErrIO)：提交结果不确定，实例已 failed；
		// 不得视为已回滚，不得重试 Commit；必须 Close 后重新 Open 确认。
		return err
	}
	return nil
}

func textTransaction(s *dsdb.Session) error {
	if _, err := s.Exec("BEGIN"); err != nil {
		return err
	}
	if _, err := s.Exec(`INSERT INTO users (id, name, score) VALUES (?, ?, ?)`,
		int64(3), "carol", 8.0); err != nil {
		return err
	}

	// 主键冲突：显式事务进入 aborted。
	_, err := s.Exec(`INSERT INTO users (id, name, score) VALUES (?, ?, ?)`,
		int64(1), "dup", 0.0)
	var e *dsdb.Error
	if !errors.Is(err, dsdb.ErrConstraint) || !errors.As(err, &e) ||
		e.Constraint != dsdb.ConstraintPrimaryKey {
		return fmt.Errorf("expected PRIMARY KEY error, got %v", err)
	}
	fmt.Println("constraint:", e.Table, e.Column) // users id

	if s.State() != dsdb.SessionAborted {
		return fmt.Errorf("want aborted, got %v", s.State())
	}
	if _, err := s.Exec("COMMIT"); !errors.Is(err, dsdb.ErrTxAborted) {
		return fmt.Errorf("COMMIT in aborted tx: %v", err)
	}
	if _, err := s.Exec("ROLLBACK"); err != nil {
		return err
	}
	if s.State() != dsdb.SessionIdle {
		return fmt.Errorf("want idle, got %v", s.State())
	}
	return nil
}
```

只读事务与 `Tx` 的用法：

```go
tx, err := db.BeginReadOnly() // 从不因写锁 ErrBusy；开始时固定已提交快照
if err != nil { /* ErrClosed / ErrIO */ }
defer tx.Rollback() // 只读 Rollback 只释放快照

rows, err := tx.Query(`SELECT name FROM users WHERE id = ?`, int64(1))
if err != nil { /* 未得到结果集 */ }
for rows.Next() { /* ... */ }
if err := rows.Err(); err != nil { /* ... */ }
if err := rows.Close(); err != nil { /* 恒为 nil */ }

	_, err = tx.Exec(`DELETE FROM users WHERE id = ?`, int64(1))
	// 只读事务写：errors.Is(err, dsdb.ErrReadOnly) 为真，且事务已 Aborted；
	// 只能 tx.Rollback()，不能再 Query/Commit。
	_ = tx.Rollback()

	// 切回写事务：
	tx2, err := db.Begin() // 若写锁被占：errors.Is(err, dsdb.ErrBusy)
	if err != nil { /* ... */ }
	if _, err := tx2.Exec(`BEGIN`); !errors.Is(err, dsdb.ErrInvalid) {
		// Tx.Exec 不接受事务控制文本：ErrInvalid，事务不变、不 abort。
	}
	_ = tx2.Rollback()
```

关闭顺序与 `ErrBusy`：

```go
// 正常路径：先结束 Rows、事务与 Session，再关闭 DB。
// 有活跃 Tx / 未关闭 Session / 未关闭 Rows 时：
err := db.Close() // errors.Is(err, dsdb.ErrBusy)；DB 仍打开，句柄仍可用（§4.7）
// 先 tx.Rollback()（丢弃未提交数据）或 tx.Commit()（提交），再重试 db.Close()。

// failed 路径（例如 Commit 返回 ErrIO 之后）：
// 不再需要也不能依赖 Rollback；db.Close() 返回 nil 并强制释放全部句柄；随后重新 Open。
```

`EXPLAIN` 与批量语句的边界：

```go
rows, err := s.Query(`EXPLAIN SELECT name FROM users WHERE id = ?`, int64(1))
// rows.Columns() == []dsdb.Column{{Name: "plan", Type: dsdb.TypeText}}；不执行查询。

_, err = s.Exec(`SELECT id FROM t; SELECT id FROM t`) // ErrSyntax：每次只允许一条语句
_, err = s.Exec(`SELECT id FROM t;`)                   // 合法：末尾分号可选
```

---

**变更规则**：本文属于 M0 契约。任何对已冻结标识符/行为/错误类别的修改，先改本文（以及 `sql.md`，若涉及 SQL 语义）与 DESIGN，再改实现与测试（DESIGN §7）；未实现的能力用 `ErrUnsupported` 明确报告，不用“暂不支持”的行为冒充已实现。
