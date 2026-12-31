# DSDB v1 需求 → 测试用例追踪矩阵（M0）

> 状态：M0 冻结。本文是 M0 的追踪矩阵：把 [DESIGN](DESIGN.md) 3.1 的每项 v1 SQL 能力、[sql.md](sql.md) §10 的每类错误，映射到 `testdata/spec` 的夹具标签与可执行测试。夹具的 `# covers:` 标签必须能在本文查到，本文中的每个夹具标签也必须至少出现在一个夹具里；由 `internal/sqltest/traceability_test.go` 自动校验。
>
> 图例：**O** = `testdata/spec/oracle` 的共享语义夹具（SQLite 3.54.0 真实执行，DSDB 引擎落地后同批执行）；**D** = `testdata/spec/dsdb` 的 DSDB 专属夹具（M0 只解析与结构校验，M3 起由 DSDB 适配器执行，见 [TESTING.md](TESTING.md)）；**API** = API 契约场景（当前由文档与 `internal/fault`/`internal/hook` 单元测试支撑，引擎可执行测试在表中注明的里程碑落地）。

## 1. 覆盖原则

- 正例与负例都进入矩阵：错误类别单独成表，未支持的构造单独列出。
- 共享语义用 SQLite 做 oracle；DSDB 特有规则（错误分类、事务状态、列名、`RowsAffected`、`EXPLAIN`、只读事务等）用 `dsdb/` 夹具固定，不为了对齐 SQLite 而改规格。
- 一条能力有多个夹具时全部列出；一个夹具可覆盖多条能力。
- “DSDB 夹具已写”不等于“引擎已通过”：M0 尚无引擎，`dsdb/` 夹具目前证明的是规格可被无歧义地写出，并在 M3 起成为验收测试。缺口与限制见 §5 与 [M0-ACCEPTANCE.md](M0-ACCEPTANCE.md)。

## 2. v1 SQL 能力 → 夹具

| 需求标签 | 能力（DESIGN 3.1 / sql.md） | 夹具 | 类型 |
| --- | --- | --- | --- |
| `SQL-TYPES` | 五种类型：INTEGER/REAL/TEXT/BLOB/NULL；静态类型、无 type affinity | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[dsdb/53-errors-type-numeric.spec](../testdata/spec/dsdb/53-errors-type-numeric.spec) | O, D |
| `SQL-LITERAL` | 整数/实数/字符串/`X'...'`/NULL 字面量、最小整数折叠、实数字面量溢出 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec) | O |
| `SQL-STATIC-TYPE` | 表达式静态类型、聚合结果类型、比较/逻辑结果为 INTEGER、`NULL` 静态类型 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[dsdb/53-errors-type-numeric.spec](../testdata/spec/dsdb/53-errors-type-numeric.spec)、[dsdb/55-metadata-rowsaffected.spec](../testdata/spec/dsdb/55-metadata-rowsaffected.spec) | O, D |
| `SQL-NULL` | 三值逻辑、NULL 传播、`IS [NOT] NULL`、NULL 排序最小、`NULL / 0` 为 NULL | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[dsdb/53-errors-type-numeric.spec](../testdata/spec/dsdb/53-errors-type-numeric.spec) | O, D |
| `SQL-ARITH` | `+ - * / %`、整数除法向零截断、混合数值类型为 REAL、除零/溢出/NaN → `ErrNumeric`、`-0.0` 规范化 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[dsdb/53-errors-type-numeric.spec](../testdata/spec/dsdb/53-errors-type-numeric.spec) | O, D |
| `SQL-EXPRESSION` | 比较、AND/OR/NOT、优先级、短路、一元运算、括号 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec) | O |
| `SQL-PARAM` | `?` 位置参数用于任意表达式位置，参数个数/类型规则 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec) | O |
| `SQL-COMMENTS` | `--` 行注释；`/* */` → `ErrSyntax` | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[dsdb/50-errors-syntax.spec](../testdata/spec/dsdb/50-errors-syntax.spec) | O, D |
| `SQL-IDENTIFIERS` | 标识符折叠/引号、长度 1–128、空标识符 → `ErrSize`、保留字规则 | [dsdb/50-errors-syntax.spec](../testdata/spec/dsdb/50-errors-syntax.spec)、[dsdb/52-errors-bind-exists.spec](../testdata/spec/dsdb/52-errors-bind-exists.spec)、[dsdb/56-errors-size-api.spec](../testdata/spec/dsdb/56-errors-size-api.spec) | D |
| `SQL-DDL` | `CREATE TABLE`、`DROP TABLE`、`CREATE [UNIQUE] INDEX`、`DROP INDEX`；DDL 随事务提交/回滚 | [oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec) | O |
| `SQL-IF-EXISTS` | `IF [NOT] EXISTS` 命中时 no-op（不校验定义、不改变对象） | [dsdb/52-errors-bind-exists.spec](../testdata/spec/dsdb/52-errors-bind-exists.spec) | D |
| `SQL-NAMESPACE` | 表名与索引名共享命名空间；冲突 → `ErrExists`；`DROP` 按名称空间解析 | [dsdb/52-errors-bind-exists.spec](../testdata/spec/dsdb/52-errors-bind-exists.spec)、[dsdb/57-index-explain.spec](../testdata/spec/dsdb/57-index-explain.spec) | D |
| `SQL-INDEX` | 单列索引、`UNIQUE` 索引、多 NULL 不冲突、`DROP TABLE` 自动删索引、索引名唯一 | [oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[dsdb/57-index-explain.spec](../testdata/spec/dsdb/57-index-explain.spec) | O, D |
| `SQL-CONSTRAINT` | `PRIMARY KEY`、`NOT NULL`、`UNIQUE`；主键违反（重复或 NULL）→ `ConstraintPrimaryKey`；失败语句不留半成品 | [oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[dsdb/54-constraints-readonly.spec](../testdata/spec/dsdb/54-constraints-readonly.spec) | O, D |
| `SQL-INSERT` | 单行/多行 `INSERT`、列名列表、省略列填 NULL、多行原子 | [oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec) | O |
| `SQL-UPDATE` | `UPDATE` 匹配行计数（含值未变）、SET 右侧旧行求值、约束原子性 | [oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec) | O |
| `SQL-DELETE` | `DELETE` 计数、无匹配 0、整条原子 | [oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec) | O |
| `SQL-DML` | INSERT/UPDATE/DELETE 综合、DDL 与 DML 同事务、参数化 DML | [oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec) | O |
| `SQL-ROWCOUNT` | `RowsAffected`：INSERT/UPDATE/DELETE/DDL/事务控制/`Exec` 查询 | [oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[dsdb/55-metadata-rowsaffected.spec](../testdata/spec/dsdb/55-metadata-rowsaffected.spec) | O, D |
| `SQL-SELECT` | `SELECT` 列表、FROM 单表/`INNER JOIN`、`WHERE`/`GROUP BY`/`HAVING`/`ORDER BY`/`LIMIT` 的组合、空集聚合 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec)、[oracle/40-join-group.spec](../testdata/spec/oracle/40-join-group.spec)、[dsdb/55-metadata-rowsaffected.spec](../testdata/spec/dsdb/55-metadata-rowsaffected.spec) | O, D |
| `SQL-SELECT-NO-FROM` | 不带 `FROM` 的 `SELECT` → `ErrUnsupported`（即使无列引用） | [dsdb/50-errors-syntax.spec](../testdata/spec/dsdb/50-errors-syntax.spec) | D |
| `SQL-STAR` | `SELECT *` / `t.*` 展开；`*` 与表达式混用的列位置 | [oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec)、[dsdb/55-metadata-rowsaffected.spec](../testdata/spec/dsdb/55-metadata-rowsaffected.spec) | O, D |
| `SQL-ALIAS` | 列别名（`AS` 原样保留）、表别名、别名隐藏原表名、别名重复 → `ErrBind` | [oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec)、[dsdb/52-errors-bind-exists.spec](../testdata/spec/dsdb/52-errors-bind-exists.spec)、[dsdb/55-metadata-rowsaffected.spec](../testdata/spec/dsdb/55-metadata-rowsaffected.spec) | O, D |
| `SQL-COLUMN-NAMES` | 列名规则：别名、裸列、`*` 展开、`exprN`（最终结果位置）、重复列名允许、`EXPLAIN` 的 `plan` | [dsdb/55-metadata-rowsaffected.spec](../testdata/spec/dsdb/55-metadata-rowsaffected.spec)、[dsdb/56-errors-size-api.spec](../testdata/spec/dsdb/56-errors-size-api.spec) | D |
| `SQL-WHERE` | `WHERE` 真值过滤、NULL 丢弃、`WHERE` 中不得含聚合、位置类型检查 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[oracle/20-ddl-dml.spec](../testdata/spec/oracle/20-ddl-dml.spec)、[oracle/40-join-group.spec](../testdata/spec/oracle/40-join-group.spec) | O |
| `SQL-JOIN` | 仅 `INNER JOIN ... ON`；内连接过滤、多表、自连接、空结果 | [oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec)、[oracle/40-join-group.spec](../testdata/spec/oracle/40-join-group.spec) | O |
| `SQL-AGG` | `COUNT(*)`/`COUNT(e)`/`SUM`/`AVG`/`MIN`/`MAX`；NULL 忽略、空集聚合、类型规则 | [oracle/40-join-group.spec](../testdata/spec/oracle/40-join-group.spec)、[dsdb/55-metadata-rowsaffected.spec](../testdata/spec/dsdb/55-metadata-rowsaffected.spec) | O, D |
| `SQL-GROUP` | `GROUP BY`、NULL 键分组、表达式分组、空输入输出零行 | [oracle/40-join-group.spec](../testdata/spec/oracle/40-join-group.spec) | O |
| `SQL-HAVING` | `HAVING` 过滤组；无 `GROUP BY` 的聚合查询 | [oracle/40-join-group.spec](../testdata/spec/oracle/40-join-group.spec) | O |
| `SQL-ORDER` | `ORDER BY` ASC/DESC、NULL 位置、表达式/别名/序号、并列与唯一 tie-break、聚合查询中的排序 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[oracle/40-join-group.spec](../testdata/spec/oracle/40-join-group.spec) | O |
| `SQL-LIMIT` | `LIMIT`/`OFFSET`、`LIMIT 0`、超过行数、参数化 | [oracle/10-types-expressions.spec](../testdata/spec/oracle/10-types-expressions.spec)、[oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec) | O |
| `SQL-TX` | 显式 `BEGIN`/`COMMIT`/`ROLLBACK`、读己之写、DDL 回滚、事务内错误 → aborted、只能 `ROLLBACK` | [oracle/30-tx-aliases.spec](../testdata/spec/oracle/30-tx-aliases.spec)、[dsdb/54-constraints-readonly.spec](../testdata/spec/dsdb/54-constraints-readonly.spec)、[dsdb/58-resource-budget.spec](../testdata/spec/dsdb/58-resource-budget.spec) | O, D |
| `SQL-READONLY` | `BEGIN READ ONLY`：读到固定快照、写 → `ErrReadOnly` + aborted、回滚后无残留 | [dsdb/54-constraints-readonly.spec](../testdata/spec/dsdb/54-constraints-readonly.spec) | D |
| `SQL-EXPLAIN` | `EXPLAIN <SELECT>`：单列 `plan`（TEXT）、至少一行、不执行被解释查询、非查询 → `ErrUnsupported`；节点文本 M4 冻结 | [dsdb/55-metadata-rowsaffected.spec](../testdata/spec/dsdb/55-metadata-rowsaffected.spec)、[dsdb/56-errors-size-api.spec](../testdata/spec/dsdb/56-errors-size-api.spec)、[dsdb/57-index-explain.spec](../testdata/spec/dsdb/57-index-explain.spec) | D |
| `SQL-SYNTAX` | 词法/文法错误清单（空语句、未结束字符串/引号/BLOB、非法 BLOB、整数溢出、保留字、缺 `AS`、比较链、`*` 误用、子句顺序、多语句、块注释、重复约束、空列） | [dsdb/50-errors-syntax.spec](../testdata/spec/dsdb/50-errors-syntax.spec) | D |
| `SQL-UNSUPPORTED` | 已识别但 v1 不做/当前里程碑未实现的构造清单（布尔、十六进制整数、IN/BETWEEN/CASE/CAST/LIKE/DISTINCT/子查询/CTE/UNION/窗口/各类 JOIN、类型名、索引形式、表级约束、RETURNING 等） | [dsdb/51-errors-unsupported.spec](../testdata/spec/dsdb/51-errors-unsupported.spec) | D |
| `SESSION-AUTOCOMMIT-ERROR` | 自动提交下语句级错误整条回滚、会话仍 `idle`；显式事务下 → `aborted` | [dsdb/50-errors-syntax.spec](../testdata/spec/dsdb/50-errors-syntax.spec)、[dsdb/58-resource-budget.spec](../testdata/spec/dsdb/58-resource-budget.spec) | D |
| `API-QUERY-VS-EXEC` | `Query` 只接受行语句，非行语句 → `ErrInvalid` 且不执行、不改状态；`Exec` 执行查询时丢弃行且 `RowsAffected=0` | [dsdb/56-errors-size-api.spec](../testdata/spec/dsdb/56-errors-size-api.spec) | D |
| `ORACLE-SMOKE` | oracle 运行器、类型解析、参数展开、`changes()` 行数探针的冒烟验证 | [oracle/00-smoke.spec](../testdata/spec/oracle/00-smoke.spec) | O |

## 3. 错误类别 → 用例（sql.md §10 / api.md §6）

| 错误类别 | 标签 | 夹具 / 证据 | 类型 |
| --- | --- | --- | --- |
| `ErrSyntax` | `ERR-SYNTAX` | [dsdb/50-errors-syntax.spec](../testdata/spec/dsdb/50-errors-syntax.spec)（20 条） | D |
| `ErrUnsupported` | `ERR-UNSUPPORTED` | [dsdb/51-errors-unsupported.spec](../testdata/spec/dsdb/51-errors-unsupported.spec)（48 条） | D |
| `ErrBind` | `ERR-BIND` | [dsdb/52-errors-bind-exists.spec](../testdata/spec/dsdb/52-errors-bind-exists.spec) | D |
| `ErrExists` | `ERR-EXISTS` | [dsdb/52-errors-bind-exists.spec](../testdata/spec/dsdb/52-errors-bind-exists.spec) | D |
| `ErrType` | `ERR-TYPE` | [dsdb/53-errors-type-numeric.spec](../testdata/spec/dsdb/53-errors-type-numeric.spec) | D |
| `ErrNumeric` | `ERR-NUMERIC` | [dsdb/53-errors-type-numeric.spec](../testdata/spec/dsdb/53-errors-type-numeric.spec) | D |
| `ErrConstraint`（`ConstraintNotNull`/`ConstraintUnique`/`ConstraintPrimaryKey`） | `ERR-CONSTRAINT` | [dsdb/54-constraints-readonly.spec](../testdata/spec/dsdb/54-constraints-readonly.spec)（三种子类各有正反例；含多行/多行更新原子性、UNIQUE 多 NULL） | D |
| `ErrReadOnly` | `ERR-READONLY` | [dsdb/54-constraints-readonly.spec](../testdata/spec/dsdb/54-constraints-readonly.spec) | D |
| `ErrResource` | `ERR-RESOURCE` | [dsdb/58-resource-budget.spec](../testdata/spec/dsdb/58-resource-budget.spec)（`budget: 1` 触发 `ORDER BY` 超限；自动提交保持 idle，显式事务 → aborted） | D |
| `ErrSize` | `ERR-SIZE` | [dsdb/56-errors-size-api.spec](../testdata/spec/dsdb/56-errors-size-api.spec)（空标识符、129 字节标识符、128 字节边界通过） | D |
| `ErrInvalid` | `ERR-INVALID` | [dsdb/56-errors-size-api.spec](../testdata/spec/dsdb/56-errors-size-api.spec)（非行语句交给 `Query`）；嵌套 `BEGIN`/空闲 `COMMIT`/`ROLLBACK` 见 [dsdb/54-constraints-readonly.spec](../testdata/spec/dsdb/54-constraints-readonly.spec) | D |
| `ErrTxAborted` | `ERR-TXABORTED` | [dsdb/54-constraints-readonly.spec](../testdata/spec/dsdb/54-constraints-readonly.spec)（`COMMIT`/`SELECT`/`Query` 在 aborted 上；`ROLLBACK` 成功）、[dsdb/58-resource-budget.spec](../testdata/spec/dsdb/58-resource-budget.spec) | D |
| `ErrBusy` | `ERR-BUSY` | API 契约：`api.md` §4/§6.2/§6.4（写锁冲突 → `Begin`/`BEGIN`/自动提交写返回 `ErrBusy`，未进入事务、可重试；同文件第二句柄、另一进程持锁、`Close` 遇活跃句柄 → `ErrBusy` 且保持打开）。**引擎可执行用例属 M2（事务/锁）**；M0 未执行 | API |
| `ErrTxDone` | `ERR-TXDONE` | API 契约：`api.md` §4.2/§6.2/§6.4（`Tx` 已 `Commit`/`Rollback` 后再调用 → `ErrTxDone`）。**引擎可执行用例属 M2**；M0 未执行 | API |
| `ErrClosed` | `ERR-CLOSED` | API 契约：`api.md` §4.7/§6.2/§6.4（关闭 `DB` 后其派生 `Tx`/`Session`/`Rows` 的操作 → `ErrClosed`；`Close` 幂等）。**引擎可执行用例属 M2/M3**；M0 未执行 | API |
| `ErrIO` | `ERR-IO` | `internal/fault`（短写/撕裂/同步失败/ENOSPC/崩溃注入，`fault_test.go` 27 个用例）与 `docs/FAULT.md`；`api.md` §6.2 规定 `ErrIO` 使实例 failed、`Commit` 失败不得当作回滚。**引擎映射与 failed 状态用例属 M1/M2**；M0 未执行引擎路径 | API |
| `ErrCorrupt` | `ERR-CORRUPT` | `api.md` §3.2/§6.2（magic/CRC/结构损坏、双 meta 无效、同 txid 不一致、损坏页读取）；`docs/FORMAT.md` §3/§7.3 定义损坏分类与验收清单。**引擎损坏读取用例属 M1/M6**；M0 未执行 | API |

> 5 个实例/句柄级类别（`ErrBusy`、`ErrTxDone`、`ErrClosed`、`ErrIO`、`ErrCorrupt`）无法用当前“单会话 SQL 夹具”表达：它们需要第二句柄、已结束事务、注入 I/O 故障或损坏文件等 API 层场景。M0 已把它们冻结为明确的 API 契约与故障注入能力，并列出精确触发条件；可执行引擎测试分别在 M1/M2 落地，**不计入 M0 已执行结果**。

## 4. 非 SQL 的 M0 交付物 → 证据

| 交付物 | 位置 | 可执行证据 |
| --- | --- | --- |
| 夹具格式与解析 | `internal/sqltest/spec.go`、`value.go`、`docs/TESTING.md` | `TestAllFixturesParse`、`TestOracleFixtures`、`TestCompareCase`、`TestCompareRows` |
| SQLite oracle 运行器 | `internal/sqltest/oracle.go` | `TestOraclePinnedVersion`（要求 3.54.0）、`TestOracleFixtures`（5 个共享夹具）、`TestExpandParams`、`TestMarkerNonceAvoidsCollision` |
| Go 模块与测试骨架 | `go.mod`、`internal/{sqltest,fault,hook}` | `go vet ./...`、`go test ./...`、`-race`、`-cover` |
| 故障注入接口 | `internal/fault`、`docs/FAULT.md` | `fault_test.go`：按第 N 次 ReadAt/WriteAt/Sync/Truncate/Close 注入 Before/After 失败、短写、撕裂、ENOSPC、崩溃；并发安全 |
| 事务交错 hook | `internal/hook`、`docs/FAULT.md` §3 | `hook_test.go`：`At`/`Every`、按序释放、超时、`Reset`、并发；`TestWriterPausedReaderAndReclaimProceedInOrder` 证明“写者暂停、读者/回收按序继续”的调度能力 |
| CI 固定版本 | `.github/workflows/ci.yml`、`scripts/install-sqlite.sh`、`docs/CI.md` | 本机实测脚本安装/校验/重装/坏缓存；YAML 经 PyYAML 与 actionlint 校验；GitHub Actions 未实际运行（仓库无提交/推送） |
| 文件格式提纲 | `docs/FORMAT.md` | 列出 M1 待冻结项 D-01..D-20、候选布局、验收清单；无代码依赖 |
| 追踪矩阵 | 本文 | `TestTraceability`：夹具标签 ↔ 矩阵双向一致，17 个错误类别全部登记 |

## 5. M0 已知缺口与推迟项

| 缺口 | 现状 | 计划 |
| --- | --- | --- |
| DSDB 引擎不存在 | `dsdb/` 夹具只解析、不执行；`ErrBusy`/`ErrTxDone`/`ErrClosed`/`ErrIO`/`ErrCorrupt` 无引擎可执行用例 | M1（存储/损坏/IO）、M2（事务/锁/句柄）、M3（SQL 适配器执行全部夹具） |
| `EXPLAIN` 计划文本 | 只固定 `plan` 列、`TEXT`、至少一行、不执行查询 | M4 冻结算子名/缩进 |
| `Stats` 访问计数 | 字段与语义已冻结，数值 M4 起有意义；M0 无断言 | M4 |
| 内存预算会计公式 | 仅冻结 `budget:` 夹具机制与 `ErrResource` 类别；排序/聚合/连接/建索引的精确字节公式未冻结 | M3/M4/M5 随实现冻结并补低预算用例 |
| 范围扫描/索引正确性 | `CREATE INDEX` 仅固定 DDL、UNIQUE 约束与命名规则；索引查询/计划/访问计数 | M4 |
| 崩溃/损坏恢复 | `fault`/`hook` 已可用；恢复协议测试未存在 | M1（元数据两槽/页不变量）、M6（系统矩阵） |
| `docs/sql.md` 与夹具曾不一致（无 `FROM` 的 `SELECT`、`52` 用例顺序、`53` NaN 触发路径） | 已在本轮修正：表达式夹具改用单行表 `one`；`DROP TABLE other` 移到索引命名冲突用例之前；NaN 用例改用运行时溢出产生 Inf | 后续新增夹具须过 `TestTraceability` 与 oracle 测试 |

## 6. 维护规则

1. 新增/修改夹具的 `covers:` 标签时，同步更新本文件 §2 或 §3；`TestTraceability` 会拒绝未登记标签。
2. 新增错误类别或 SQL 能力时，先改 `docs/sql.md` / `docs/api.md` 与本矩阵，再加夹具与实现（DESIGN §7）。
3. 每个 v1 能力至少一个正例；每类错误至少一个负例（实例/句柄级类别在对应里程碑补可执行用例，不得删除本表中的登记）。
4. 不允许通过删除失败用例、放宽不变量或跳过测试来“通过”；M0 已记录的限制见 §5 与验收记录。
