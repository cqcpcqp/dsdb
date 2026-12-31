# DSDB 故障注入与确定性交错 hook

> 状态：M0 已实现并通过测试。适用代码：`internal/fault`、`internal/hook`。本文只描述这两个包当前真实具备的能力；它们是为后续存储引擎（M1/M2）准备的**测试基础设施**，不参与生产运行路径。
>
> 相关文档：[设计文档](DESIGN.md) 4.3（提交协议与失败语义）、4.4（页生命周期与同步边界）、4.6（事务与并发）、4.8（可注入 I/O 层）、M1/M2/M6 验收。

## 1. 为什么需要它

DSDB 的核心承诺是“已确认的提交不丢、未确认的提交不部分可见、未提交不可见”。要验证这些承诺，不能只靠正常关闭再打开：

- **同一段代码换个时序就可能出错。** 提交页写了一半、meta 写完但同步失败、旧页在读者还持有快照时被复用——这些都必须能在**指定的第 N 次写入/同步**处稳定重现，而不是靠随机碰运气。
- **`-race` 只能证明没有数据竞争，不能证明逻辑交错正确。** 需要一种办法让写者在“提交发布前”暂停，先让读者注册快照、页回收运行，再让写者继续。

所以有两个独立的小包：

| 包 | 作用 | 依赖 | 位置 |
| --- | --- | --- | --- |
| `internal/fault` | 包装文件 I/O，按“第 N 次操作 + 前/后”确定性地返回短写、撕裂、同步失败、磁盘满、崩溃停止 | 仅标准库 | 引擎的文件层（4.1 最底层） |
| `internal/hook` | 命名交错点，测试注册回调让引擎在指定点阻塞或执行，精确控制调度 | 仅标准库 | 事务/页管理（4.4 的同步边界） |

两者互相独立，可以单独使用，也可以组合（例如在 `commit.publish` 被暂停时，由测试用 `fault` 让后续的同步失败）。

## 2. `internal/fault`：确定性故障注入

### 2.1 设计

- **`Plan` 是不可变规则集**，用 `NewPlan(rules...)` 构造并校验；`MustNewPlan` 是测试里用的 panic 版本。`Rules()` 返回副本，修改它不会影响 Plan。一个 Plan 可以被多个 `Wrapper` 复用，每个 Wrapper 有独立的调用计数和崩溃状态。
- **`Wrapper` 包装一个 `File` 接口**（`ReadAt`/`WriteAt`/`Sync`/`Truncate`/`Close`，`*os.File` 天然满足），所有操作串行通过内部互斥锁。对顺序调用，“第 N 次”是精确的；对并发调用，“第 N 次”是第 N 个拿到锁的调用，**不保证**是哪个 goroutine 收到故障（计数和故障总数仍确定）。
- **`Rule` 字段**：`Op`（操作类型）、`Nth`（该 Op 的第几次调用，从 1 开始）、`Phase`（`PhaseBefore`/`PhaseAfter`）、`Kind`（故障种类）、`Bytes`（短写/撕裂写落盘的字节数）、`Err`（`KindFail` 的自定义错误，如 `syscall.ENOSPC`）。
- **不同类型操作各自计数**：`WriteAt` 第 3 次和 `Sync` 第 3 次是两条独立的计数线；同一 `(Op, Nth)` 只允许一条规则（`NewPlan` 拒绝重复），结果无歧义。
- **一次性**：每条规则只在第 N 次调用触发一次；第 N 次之后再调用该操作不受这条规则影响。要制造多次同类型故障，写多条不同 `Nth` 的规则。
- **没有随机性、没有时钟、没有 sleep**。触发完全由调用序号决定。
- 不依赖 `go.mod` 之外的任何东西；引擎本身不必 import 这个包。

### 2.2 触发语义

对每次被包装的操作，Wrapper 在持有内部锁时：

1. 如果已经处于崩溃停止状态（`Crashed()==true`），立即返回 `ErrCrashed`：不访问底层文件、不推进计数。
2. 对应 Op 的计数加 1，查找是否有 `(Op, 当前计数)` 的规则。
3. 无规则：直接执行底层操作并返回其结果，行为完全透明。
4. 有规则且 `PhaseBefore`：**不执行底层操作**（短写/撕裂写例外，见下），直接返回注入错误。
5. 有规则且 `PhaseAfter`：先完整执行底层操作，再返回注入错误。这模拟 4.3 所说的“字节/同步其实生效了，但调用方被告知失败”的不确定结果。如果底层操作本身也返回错误，注入错误会替换它。
6. `KindCrash` 触发后，该次调用按 Phase 返回 `ErrCrashed`（Before 不落盘，After 已落盘），并且此 Wrapper 后续所有调用都返回 `ErrCrashed`。

需要注意的细节：

- **短路规则与底层错误**：`PhaseBefore` 的 `KindFail` 不会调用底层操作，也不会返回底层错误；只有 `PhaseAfter` 会执行底层操作，而这时注入错误优先于底层错误。
- **短写/撕裂写总是 `PhaseBefore`，且只对 `WriteAt` 有效**；`NewPlan` 会拒绝其他组合。执行时只把缓冲区的前 `Bytes` 字节通过底层 `WriteAt` 写入，然后返回 `(实际写入数, 注入错误)`。`Bytes` 必须满足 `0 <= Bytes < len(p)`（撕裂写要求 `>= 1`）；如果实际传入的缓冲区不满足，该次调用返回包裹 `ErrPlan` 的错误并且不写文件（该规则已被消耗，之后的调用不受影响）。
- **`PhaseAfter` 与短写/撕裂写组合被拒绝**，因为“先完整写再报短写”自相矛盾；测试想模拟“落盘不完整但调用方不知道”时，应使用 `PhaseBefore` 并自行检查文件内容。
- **调用计数包括被故障拦截的调用**，`Wrapper.Calls(op)` 可随时查询；崩溃后的调用不再增加计数。
- 并发时一次 `WriteAt` 的“前缀写入 + 返回错误”与计数在同一把锁内完成；另一个 goroutine 不会插到前缀写入和计数之间。

### 2.3 故障类型与错误

| `Kind` | 允许的 Op / Phase | 效果 |
| --- | --- | --- |
| `KindFail` | 任意 Op，Before 或 After | 返回 `Rule.Err`；未设置时按 Op 返回 `ErrWrite`/`ErrSync`/`ErrIO`。用 `Err: syscall.ENOSPC` 模拟磁盘满 |
| `KindShortWrite` | 仅 `WriteAt` + Before | 写前 `Bytes` 字节，返回 `(Bytes, io.ErrShortWrite)`；`0 <= Bytes < len(p)` |
| `KindTornWrite` | 仅 `WriteAt` + Before | 写前 `Bytes` 字节，返回 `(Bytes, ErrTornWrite)`；`1 <= Bytes < len(p)`。文件里是“新页前缀 + 旧页后缀”的撕裂内容 |
| `KindCrash` | 任意 Op，Before 或 After | 返回 `ErrCrashed` 并可选择已落盘；之后该 Wrapper 的所有操作都返回 `ErrCrashed` |

返回的错误类型是 `*fault.Error`（字段 `Op/Phase/Kind/Nth/Off/Err`），实现了 `Error()` 和 `Unwrap()`。用 `errors.Is`/`errors.As` 判断：

| 哨兵错误 | 何时出现 | 同时可匹配 |
| --- | --- | --- |
| `fault.ErrWrite` | `KindFail` 于 `WriteAt` 且未指定 `Err` | `syscall.EIO` |
| `fault.ErrSync` | `KindFail` 于 `Sync` 且未指定 `Err` | `syscall.EIO` |
| `fault.ErrIO` | `KindFail` 于 `ReadAt`/`Truncate`/`Close` 且未指定 `Err` | `syscall.EIO` |
| `fault.ErrTornWrite` | `KindTornWrite` | `syscall.EIO` |
| `io.ErrShortWrite` | `KindShortWrite` | — |
| `fault.ErrCrashed` | `KindCrash` 触发的调用及之后的所有调用 | — |
| `fault.ErrPlan` | 规则无效、规则不适用于本次调用（如 `Bytes` 越界） | — |

指定的 `Rule.Err` 会被原样包在 `*fault.Error` 里，因此 `errors.Is(err, syscall.ENOSPC)` 成立。注意：使用自定义 `Err` 时不会同时匹配上表中的默认哨兵（例如 `ErrSync`），需要按 `*fault.Error` 或 `Err` 判断。

### 2.4 引擎应如何接入（范例）

引擎在自己的文件层定义一个窄接口（例如 `pageFile`：`ReadAt`/`WriteAt`/`Sync`/`Truncate`/`Close`），正常运行时持有 `*os.File`，测试时持有 `*fault.Wrapper`。引擎代码只调用这个接口，**不需要** import `internal/fault`；测试把 `fault.Wrap(f, plan)` 的结果传进去即可。

```go
// 测试中：第 2 次 WriteAt 造成撕裂（只落盘前 100 字节），第 1 次 Sync 返回 ENOSPC。
plan := fault.MustNewPlan(
	fault.Rule{Op: fault.OpWriteAt, Nth: 2, Kind: fault.KindTornWrite, Bytes: 100},
	fault.Rule{Op: fault.OpSync, Nth: 1, Kind: fault.KindFail, Err: syscall.ENOSPC},
)
f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
if err != nil {
	t.Fatal(err)
}
defer f.Close()
pf := fault.Wrap(f, plan)

// 引擎用 pf 代替 f 打开数据库：
db, err := dsdb.OpenFile(pf, ...) // 由 M1 的 API 决定具体形状
```

M1/M6 的典型用法：

- **提交每个写入/同步边界注入故障**：按 `OpWriteAt` 和 `OpSync` 的序号列规则，逐个边界模拟“操作前失败 / 落盘但报错 / 撕裂 / 磁盘满”，然后关闭并重新打开，检查 4.3 的恢复规则和 4.4 的页不变量。
- **撕裂 meta**：对 meta 写入用 `KindTornWrite` 且 `Bytes` 取一个小值，验证 CRC 校验能发现并回到另一个槽位。
- **进程崩溃**：`KindCrash` 让 Wrapper 立刻停止所有 I/O，用来在进程内模拟“执行到某边界后不再有文件动作”；真正的进程被杀需要在子进程里 `kill -9`（见第 5 节）。
- **操作前/后触发**：`PhaseBefore` 表示“这次没生效”，`PhaseAfter` 表示“生效了但调用方看到失败”。M1 验收要求两者都覆盖，因为提交失败时“结果不确定”正是 4.3 的核心。

### 2.5 已知边界

- `KindCrash` 只是 Wrapper 拒绝后续 I/O，**不**终止进程、不丢内存中的对象、不模拟操作系统崩溃或断电。它能验证“进程在此之后不再访问文件”的恢复逻辑，不能替代真实的进程崩溃或断电实验。
- 故障注入作用于被测进程的调用返回值，**不能**验证硬件的 `fsync`/`F_FULLFSYNC` 承诺、控制器缓存撒谎、介质损坏或位翻转。位翻转类损坏应在测试里直接修改文件字节，而不是靠本包。
- `PhaseAfter` 的 `KindFail` 在底层操作成功时报告失败，但底层操作**确实已经发生**；不要把这种错误当作“回滚”的充分条件（4.3：提交阶段的 I/O/同步失败会让实例进入 failed 状态）。
- 并发时故障归属的 goroutine 不确定，因此并发测试应断言“故障总数/最终状态不变量”，不要断言具体哪个 goroutine 失败。
- 使用 `KindCrash` 后，Wrapper 不再关闭底层文件；测试应保留底层 `*os.File` 的引用并在清理时关闭。

## 3. `internal/hook`：命名交错点

### 3.1 设计

- 引擎持有一个或多个 `hook.Hooks` 值（推荐引擎包级变量，例如 `var Hooks hook.Hooks`），在选定的位置调用 `Hooks.Do("snapshot.register")` 这类命名字符串。
- **未注册时快速路径**：`Do` 只做一次原子读（`armed` 计数为 0）就返回，不加锁、不发信号、不分配。`internal/hook` 的 Benchmark 显示约 1.2 ns/op、0 allocs；生产构建不注册任何回调，因此不需要条件编译或 build tag 来“关闭”它。
- **测试注册**：
  - `Hooks.At(name)` 注册**一次性**回调，只被未来的某一次 `Do` 使用；同一名字的多个 `At` 按注册顺序被不同的 `Do` 依次消耗（适合“只有第一个写者暂停”）。
  - `Hooks.Every(name)` 注册**重复**回调，每次 `Do` 都用它，直到 `Remove`/`Reset`（适合“每个读者都要暂停”）。
- **回调**：`reg.On(func(){...})` 在引擎 goroutine 上内联执行；回调可以阻塞（等 channel），也可以在内部完成测试动作。回调返回后，`Do` 还会在“门”上等待，直到 `Release` 或 `ReleaseAll`；若测试只靠回调阻塞来控制时序，应在注册后调用 `ReleaseAll`（或提前 `Release`）让门保持敞开。
- **控制**：
  - `WaitEntered(ctx)`：等到引擎到达该点并进入回调（无回调时即到达 `Do` 内部）。
  - `Release()`：放行一次；对一个一次性注册可重复调用且安全。重复注册每次 `Release` 放行一个到达或即将到达的调用。
  - `ReleaseAll()`：永久打开门，当前和今后该注册的所有调用都不再在门处阻塞。
  - `WaitDone(ctx)`：等到引擎越过该点（第一次发生即可）并返回 `nil`。
  - `Remove()`：不再被未来的 `Do` 使用；已经阻塞的调用需要 `Release`/`ReleaseAll` 才放行。
  - `Reset()`：移除所有注册；不要在有调用正阻塞时调用。适合测试清理。
- **确定性顺序**：同一名字上的回调按注册顺序、每次 `Do` 消耗最前面的注册，由不同调用使用。测试通过 channel 决定每次进入后做什么，因此顺序完全由测试控制。
- **并发安全**：`Hooks`、`Registration` 都可并发使用；`-race` 通过。不同名字之间没有全局顺序；测试要的先后关系由回调/channel 表达。
- 回调不应 panic；`On(nil)`、重复 `On`（在已进入后）、空点名都会 panic，属于测试编码错误。

### 3.2 建议的 hook 点名与 DESIGN 4.4 的对应

以下是**约定**，供 M1/M2 引擎实现时使用；目前两个包本身不包含这些点。点名的统一格式是 `领域.动作`。测试应在调用 `Do` 时保证不持有其他 hook 参与者需要的锁，否则测试自己会死锁（推荐在临界区边界调用，并在 docs 中注明）。

| 点名 | 引擎应在哪里调用（4.4 同步边界） | 与 4.4 的对应 / 可验证的交错 |
| --- | --- | --- |
| `snapshot.register` | 读者（含写事务基础快照）取得快照根之后、把读者登记进活跃集合之前；与 `commit.publish`、`gc.reclaim` 在同一把协调锁内完成 | 4.4 要求“取快照、注册读者、发布新 meta、回收页在同一个同步边界内协调”。在登记前暂停读者，可验证写者发布后读者不会拿到与新 meta 不一致的页 |
| `commit.publish` | 新 meta 同步成功之后、切换当前 meta / 发布新根的临界区开始前（或临界区内但持有协调锁时） | 验证“提交已持久化，但旧页尚未对读者/回收可见”的窗口：此时新读者仍应看到旧根或完整的约定状态，旧页仍受保护 |
| `gc.reclaim` | 计算并执行待回收页复用之前 | 验证 4.4 第 3 条：只有不存在 txid 小于退役提交的活跃快照时，待回收页才可复用。把回收暂停后让新读者注册，可检查回收不会越过新读者 |
| `gc.reuse` | 分配器把某个待回收页实际交给写事务之前 | 验证 4.4 第 2/5 条：新 meta 同步成功前旧页不可复用；待回收页不能借给当前写事务 |
| `txn.begin` | 写事务取得写锁之后、读取当前 meta 之前 | 验证 4.6 单写者：可让第二个写事务在取锁后暂停，确认它不能读到未提交状态 |
| `txn.rollback` | 回滚开始释放本事务页之前 | 验证 4.4 第 4 条：本事务分配的页回到可分配集合，旧树不受影响 |
| `checkpoint.close` | 正常关闭写两个 clean meta 之前 | 验证 4.3 正常关闭：没有活跃写事务和读者时才执行 |

**最小可用集合**就是任务要求的三点：`snapshot.register`、`commit.publish`、`gc.reclaim`。它们都对应 4.4 最后一句“取快照、注册读者、发布新 meta 和回收页必须在同一个同步边界内协调”。M1 还没有读者时，可先只接 `commit.publish` 和 `gc.reclaim`；M2 接入 `snapshot.register`。具体放置位置由引擎实现者在 M1/M2 里确定并写入那部分的文档，测试按这里约定的一致名字注册。

**M2 验收中“写者在某点暂停、读者/回收按指定顺序继续”的示意**（对应 `internal/hook/hook_test.go` 里的 `TestWriterPausedReaderAndReclaimProceedInOrder`）：

```go
publish := Hooks.At("commit.publish")
snapshot := Hooks.At("snapshot.register")
reclaim := Hooks.At("gc.reclaim")

writerPaused := make(chan struct{})
snapshotDone := make(chan struct{})
publish.On(func() {
	close(writerPaused) // 告诉测试：写者已到发布点，且被卡在回调里
	<-snapshotDone      // 直到测试允许才返回
})
publish.ReleaseAll() // 回调返回后，提交门保持敞开
go func() { Hooks.Do("commit.publish") }()
<-writerPaused

snapshotDoneReader := make(chan struct{})
go func() { Hooks.Do("snapshot.register"); close(snapshotDoneReader) }()
_ = snapshot.WaitEntered(ctx)
snapshot.Release() // 读者在这里按测试指定的时刻继续
<-snapshotDoneReader

go func() { Hooks.Do("gc.reclaim") }()
_ = reclaim.WaitEntered(ctx)
reclaim.Release()
close(snapshotDone) // 现在才让写者回来
```

该测试断言事件顺序严格为 `commit.publish:writer-paused → snapshot.register → gc.reclaim → commit.publish:writer-resumed`，并由 `-race` 验证数据竞争。

### 3.3 已知边界

- hook 是**测试插桩**，不是同步原语：它不保证不同点之间的顺序，也不阻止引擎在 `Do` 前后做任意事情。点放错位置（例如在持有锁时调用并期望另一个需要该锁的 goroutine 继续）会由测试自身造成死锁；测试应使用带超时的 `WaitEntered`/`WaitDone` 并在失败时给出清晰的超时错误。
- 未注册时只保证“一次原子读快速返回”，不保证 `Do` 完全免费；性能敏感路径仍应尽量减少点密度。当前基准：未注册约 1.2 ns/op，无分配；已注册且敞开门约 13 ns/op。不要依赖具体数字，只依赖“未注册不获取锁、不分配”的语义。
- 回调在引擎 goroutine 上执行，回调里的阻塞会阻塞该引擎 goroutine，这是设计意图；回调内不应做长时间计算或调用 `Hooks.Do` 同一点（会自锁）。
- 没有编译期“关闭”开关；生产构建不注册回调即可，未注册路径不需要条件编译。

## 4. 如何测试

```sh
# 两个包的功能测试
go test ./internal/fault ./internal/hook

# 数据竞争
go test -race ./internal/fault ./internal/hook

# 静态检查
go vet ./internal/...

# 可选：覆盖率与 hook 基准
go test -cover ./internal/fault ./internal/hook
go test -run '^$' -bench . ./internal/hook
```

当前结果（Go 1.26.4，darwin/arm64，Apple M3 Max）：

- `go test ./internal/fault ./internal/hook`：通过。
- `go test -race ./internal/fault ./internal/hook`：通过（另以 `-count=5` 重复通过）。
- `go vet ./internal/...`：无输出。
- 覆盖率：`fault` 87.6%（未覆盖的主要是若干不可能的 Plan 校验分支和 `Error` 的少量格式化分支），`hook` 91.5%。
- 基准：`BenchmarkDoUnregistered` ≈ 1.2 ns/op，`BenchmarkDoRegistered` ≈ 13 ns/op，两者均 0 allocs/op。

测试覆盖的行为（详见两个包的 `_test.go`）：

- **fault**：触发精确性（第 N 次恰好触发一次、各操作计数独立）；不触发时透明（含 nil/空 Plan、各 Op 原样透传）；短写（含 0 字节与越界保护）、撕裂写（验证文件内容是新前缀+旧后缀）、同步失败（Before 跳过底层、After 执行底层）、ENOSPC（`errors.Is(err, syscall.ENOSPC)` 与 `*fault.Error` 字段）、默认错误；After 写失败仍落盘且注入错误覆盖底层错误；`Truncate`/`Close`/`ReadAt` 的故障；一次性规则；同 Op 多规则、不同 Op 同 Nth；规则校验与重复规则拒绝；Plan 可被多个 Wrapper 独立使用；`KindCrash`（Before 不落盘、After 落盘、之后全部 `ErrCrashed` 且不访问文件、不递增计数）；真实临时文件上的短写+同步失败+文件内容检查；8 goroutine 并发（`-race`）下故障计数与底层调用数精确。
- **hook**：未注册时 `Do` 不阻塞；`At` 阻塞直到 `Release`、只触发一次；回调在引擎 goroutine 上运行并阻塞 `Do`；提前 `Release` 不阻塞；`WaitEntered`/`WaitDone` 超时错误；`Every` 每次触发、`ReleaseAll`、`Remove`；多个 `At` 按注册顺序；4 个 goroutine 同时被同一名字的点暂停；**写者暂停时读者/回收按指定顺序继续的完整事件序列**；16 个并发注册各自恰好进入一次；并发 `Do` + `Every`；`Remove` 不放行已阻塞调用；`Reset`；panic 类误用；零值可用且两个 `Hooks` 互不影响；示例与基准。

## 5. 已知边界与不夸大的说明

- **`kill -9` 与 `fsync` 是两件事。** `kill -9` 只杀进程，操作系统页缓存仍在，已 `write` 但未 `fsync` 的数据仍可能落盘；它验证的是“进程突然消失后重开”的逻辑，不验证断电。真正的断电语义要靠“同步顺序 + 故障注入”来论证：例如用 `PhaseBefore` 的同步失败证明“未完成第二次同步就不能报告提交成功”，用 `PhaseAfter` 证明“同步可能已生效但调用方看到错误”。M6 的说明（DESIGN 5 M6）已明确：测试不声称做了物理拔电实验。
- **故障注入不替代物理断电实验，也不模拟文件系统/硬件行为。** `internal/fault` 在应用层返回错误和截断写入；它不能产生真实断电导致的乱序落盘、控制器缓存重排或介质位翻转。后者应由 M6 直接构造字节损坏、以及在人造文件系统/虚拟机层面的实验覆盖（v1 不要求）。
- **`KindCrash` 不是进程崩溃。** 它只是 Wrapper 的停止开关。进程崩溃用子进程 `kill -9` 验证（M6）。
- **本包不包含引擎集成。** 本文档第 3.2 节的点名是约定；M1/M2 才会在引擎里实际放置 `Hooks.Do` 调用并接上 `fault.Wrapper`。在那之前，`docs/FAULT.md` 中关于“验证了什么”的测试只覆盖这两个包自身，不覆盖存储引擎行为。
- **`fault` 的并发故障归属不确定**，但总数确定；`hook` 不提供跨点全局排序，顺序由测试的 channel 决定。
- 两个包均无第三方依赖、无 CGO、无后台 goroutine、无定时器；`fault` 的唯一锁是 Wrapper 的互斥锁，`hook` 未注册路径无锁。
