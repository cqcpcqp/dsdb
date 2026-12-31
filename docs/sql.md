# DSDB v1 SQL 语义规格

> 状态：M0 冻结。本文是 SQL 行为的唯一规格；实现、测试与本文不一致时，以本文为准并必须修正实现或先改本文。
>
> 相关文档：[设计文档](DESIGN.md)、[Go API 契约](api.md)、[文件格式提纲](FORMAT.md)、[测试说明](TESTING.md)。
>
> 本文不规定物理计划、页布局、查询结果在无 `ORDER BY` 时的顺序，也不规定错误消息文本；这些由其他文档或里程碑决定。

## 1. 约定

- **语句**：一次 `Exec`/`Query` 只接受一条语句，末尾分号可有可无。空输入、只有空白/注释、多条语句（含 `;;`）→ `ErrSyntax`。SQL 文本必须是合法 UTF-8。
- **关键字**：ASCII 不区分大小写。
- **注释**：只支持 `--` 到行尾的注释；`/* ... */` 不支持（`ErrSyntax`）。
- **标识符**：未加引号时以 ASCII 字母或 `_` 开头，后续为字母、数字或 `_`；大小写按 ASCII 折叠，即 `Foo` 与 `foo` 是同一个名字。双引号标识符按原样匹配，`""` 表示一个 `"`；内容可以为任意非 NUL 字符串。标识符长度限制为 1–128 个 UTF-8 字节；空标识符或超长 → `ErrSize`（空 `""` 也是 `ErrSize`）。保留字不能作为未加引号的标识符，否则 `ErrSyntax`；加引号后可以。
- **保留字**：`SELECT`、`FROM`、`WHERE`、`GROUP`、`BY`、`HAVING`、`ORDER`、`LIMIT`、`OFFSET`、`INSERT`、`INTO`、`VALUES`、`UPDATE`、`SET`、`DELETE`、`CREATE`、`TABLE`、`DROP`、`INDEX`、`ON`、`AS`、`AND`、`OR`、`NOT`、`NULL`、`IS`、`INNER`、`JOIN`、`UNIQUE`、`PRIMARY`、`KEY`、`IF`、`EXISTS`、`ASC`、`DESC`、`BEGIN`、`COMMIT`、`ROLLBACK`、`READ`、`ONLY`、`EXPLAIN`、`INTEGER`、`REAL`、`TEXT`、`BLOB`、`TRUE`、`FALSE`。聚合函数名（`COUNT`、`SUM`、`AVG`、`MIN`、`MAX`）不是保留字，可以作为列名。
- **名字显示**：标识符保存为声明时的原文（去掉引号、还原 `""`）；错误消息、结果列的 `name`（见 §6）使用保存的原文。
- **大小写比较**：表名、列名、索引名、别名以及未加引号的引用按 ASCII 折叠后比较；双引号引用按字节精确比较。存储和显示保留声明时的原文。
- **缺失对象**：表或列不存在、列名歧义、参数个数不匹配 → `ErrBind`；对象已存在（表、索引、同表内重复列名、名称冲突）→ `ErrExists`；已识别但 v1 不做的构造 → `ErrUnsupported`；既不符合文法也不属于已识别构造 → `ErrSyntax`。完整分类见 §10。

## 2. 词法

- **整数**：十进制数字序列。作为字面量必须 ≤ `9223372036854775807`（`2^63-1`），否则 `ErrSyntax`。紧邻的一元负号与整数 `9223372036854775808` 在解析时折叠为最小整数 `-9223372036854775808`。
- **实数**：包含小数点或指数的十进制数（如 `1.5`、`.5`、`5.`、`1e3`、`1.5e-2`）。不得为 NaN；解析后溢出为 ±Inf 的实数字面量 → `ErrNumeric`。
- **字符串**：单引号包围，`''` 表示一个 `'`；可以跨行，不能包含 NUL，必须是合法 UTF-8；无其他转义。不能正常结束 → `ErrSyntax`。
- **BLOB**：`X'hex'` 或 `x'hex'`，十六进制位数必须为偶数，大小写均可，内部不能有空白；空 BLOB 写作 `X''`；否则 `ErrSyntax`。
- **布尔字面量**：`TRUE`/`FALSE` 是已识别但 v1 不支持的构造 → `ErrUnsupported`。布尔值用整数 0/1 表示。
- **参数**：`?` 是位置参数；一次语句中第 k 个 `?` 绑定第 k 个参数，参数个数必须一致，否则 `ErrBind`。参数可出现在任何表达式位置（包括 INSERT 值、UPDATE SET/WHERE、JOIN ON、HAVING、ORDER BY、GROUP BY、LIMIT/OFFSET）。参数的静态类型就是其绑定值的类型（§3.2）。不支持 `?1`、`:name`、`@name`、`$name` → `ErrUnsupported`（无法识别为参数写法时按 `ErrSyntax`）。
- **十六进制整数** `0x...` → `ErrUnsupported`。

## 3. 类型系统

### 3.1 类型

只有五种类型：`INTEGER`（64 位有符号整数）、`REAL`（IEEE-754 双精度）、`TEXT`（合法 UTF-8 文本）、`BLOB`（任意字节）、`NULL`。没有布尔、日期、定点数类型，没有长度/精度声明。TEXT 和 BLOB 都可以包含任意 UTF-8 字节序列（TEXT 含 NUL 被允许；但 SQLite 命令行对照夹具不覆盖 NUL，见 §12）。

- REAL 不允许 NaN；**`-0.0` 在所有值产生处规范化为 `0.0`**（含参数、算术、聚合结果）。
- REAL 的 ±Inf 是合法值（参数可直接传 ±Inf；算术可能溢出为 Inf）。
- 除 INTEGER 与 REAL 之间可做数值比较和数值运算外，不做任何类型间隐式转换。没有“类型亲和性”（type affinity）。

### 3.2 表达式的静态类型

每个表达式有一个静态类型（`INTEGER`、`REAL`、`TEXT`、`BLOB`、`NULL`）。`NULL` 静态类型**只**用于裸 `NULL` 字面量（加括号仍是 `NULL`）；任何运算符或函数都会给出具体类型。运行期值可以为 NULL，这由 NULL 的传播规则决定，不影响静态类型。

| 表达式 | 类型规则 | 静态类型 |
| --- | --- | --- |
| 整数字面量 | — | INTEGER |
| 实数字面量 | — | REAL |
| 字符串、BLOB 字面量 | — | TEXT / BLOB |
| `NULL` | — | NULL |
| `?` | 运行时绑定值的类型；值可以是 INTEGER/REAL/TEXT/BLOB/NULL | 同绑定值 |
| 列引用 | 建表时的列类型 | 列类型 |
| `+` `-` `*` | 两个操作数都必须是数值类型或 NULL（即 INTEGER、REAL、NULL）；出现 TEXT/BLOB → `ErrType` | 若两者都是 INTEGER → INTEGER；否则 REAL；若两者都是 NULL → INTEGER |
| `/` | 同上 | 同上；`INTEGER / INTEGER` 是向零截断的整数除法 |
| `%` | 两个操作数都必须是 INTEGER 或 NULL；出现 REAL/TEXT/BLOB → `ErrType` | INTEGER（两个 NULL 也是 INTEGER） |
| 一元 `+` `-` | 操作数是数值类型或 NULL | INTEGER/REAL（NULL 时为 INTEGER） |
| `=` `!=` `<>` `<` `<=` `>` `>=` | 见 §4.2 | INTEGER |
| `AND` `OR` `NOT` | 操作数必须是 INTEGER 或 NULL（布尔上下文）；否则 `ErrType` | INTEGER |
| `IS NULL` / `IS NOT NULL` | 操作数任意类型 | INTEGER |
| `COUNT(*)`、`COUNT(e)` | `e` 可为任意静态类型 | INTEGER |
| `SUM(e)` | `e` 必须为 INTEGER、REAL 或 NULL | INTEGER（INTEGER）、REAL（REAL）、INTEGER（NULL，值恒为 NULL） |
| `AVG(e)` | 同上 | REAL（INTEGER/REAL）、REAL（NULL，值恒为 NULL） |
| `MIN(e)` `MAX(e)` | `e` 任意静态类型 | 同 `e`（NULL 时为 NULL） |

- 括号不改变静态类型。
- 参数类型在绑定阶段确定，因此类型错误在绑定阶段报告（`ErrType`）；参数个数错误是 `ErrBind`。
- 表中所有列的类型都可为 NULL（列值可以是 NULL），除非有 `NOT NULL`/`PRIMARY KEY` 约束；静态类型仍为列类型。

### 3.3 值的相等与顺序

- INTEGER：数学相等/大小。
- REAL：IEEE 相等/大小；`-0.0` 已规范化为 `0.0`。
- TEXT：按 UTF-8 字节序列的字典序（BINARY），不按语言/Unicode 排序规则。
- BLOB：按无符号字节的字典序。
- NULL：不与任何值相等；在排序中最小（见 §6.5）。
- INTEGER 与 REAL 比较时按数值比较（`1 = 1.0` 为真）。
- 不同静态类型（数值 vs TEXT/BLOB、TEXT vs BLOB）不比较；`ErrType`（§4.2）。

### 3.4 NULL 与布尔

- NULL 的算术、比较（除 `IS NULL`/`IS NOT NULL`）、逻辑运算结果为 NULL，但**静态类型和类型检查仍按 §3.2 进行**：类型不合法的表达式即使运行期是 NULL 也报 `ErrType`。
- 布尔上下文（`WHERE`、`JOIN ON`、`HAVING`、`AND`/`OR`/`NOT` 的操作数）要求静态类型为 INTEGER 或 NULL，否则 `ErrType`。评估：INTEGER `0` 为假，非零为真，NULL 为未知。
- 三值逻辑：`NOT` 取反（NULL 仍 NULL）；`AND`：假与任何值为假，真与真为真，其余为 NULL；`OR`：真与任何值为真，假与假为假，其余为 NULL。`WHERE`/`ON`/`HAVING` 只在结果为真（非零 INTEGER）时保留/输出行；假和 NULL 都丢弃。
- `AND`、`OR` 从左到右求值，并在结果已确定时短路（`0 AND ...` 不评估右侧，`1 OR ...` 不评估右侧）。其他运算符两侧都求值（除 NULL 传播外无短路；例如 `NULL / 0` 返回 NULL，不报除零）。
- 比较：任一侧值为 NULL → 结果 NULL；两侧均非 NULL 且类型兼容 → 0/1。`NULL = NULL` 的结果是 NULL（静态类型 INTEGER，值为 NULL）。

## 4. 表达式

### 4.1 优先级与结合性

由低到高：

1. `OR`
2. `AND`
3. `NOT`（右结合前缀）
4. 比较：`=`、`!=`、`<>`、`<`、`<=`、`>`、`>=`、`IS NULL`、`IS NOT NULL`（非结合）
5. 加减：`+`、`-`（左结合）
6. 乘除模：`*`、`/`、`%`（左结合）
7. 一元 `+`、`-`（右结合前缀）
8. 括号、列引用、字面量、参数、聚合调用

因此 `NOT a = 1` 等价于 `NOT (a = 1)`。`a = b = c` → `ErrSyntax`（比较不结合）；需要时加括号。

### 4.2 比较

- 两个操作数静态类型必须：相同；或都是数值（INTEGER/REAL）；或至少一侧是 NULL（静态 NULL 不限制另一侧）。否则 `ErrType`。
- 任一侧运行期值为 NULL → 结果 NULL；否则按 §3.3 得出 0/1。结果静态类型 INTEGER。
- 不支持 `IS` 后接非 NULL（如 `IS TRUE`、`IS NOT 5`）→ `ErrUnsupported`；`IS [NOT] DISTINCT FROM` → `ErrUnsupported`。

### 4.3 算术与数值错误

- 整数 `+`、`-`、`*`、一元 `-`、整数 `SUM` 溢出 int64 → `ErrNumeric`（不提升为 REAL）。
- 除数为 0（INTEGER 或 REAL，`/` 或 `%`）且被除数非 NULL → `ErrNumeric`；任一侧为 NULL → NULL。
- 任何算术/聚合产生 NaN（如 `Inf - Inf`、`0 * Inf`、`Inf / Inf`）→ `ErrNumeric`。
- REAL 溢出的结果是 ±Inf（合法值），不报错；REAL 下溢为 `0.0`。
- 整数除法向零截断：`-7 / 2 = -3`；取模符号随被除数：`-7 % 2 = -1`、`7 % -2 = 1`。
- `INTEGER + REAL`、`INTEGER * REAL` 等结果为 REAL。

## 5. 语句

### 5.1 名称空间与对象

- 表名和索引名共享同一个数据库级名称空间：`CREATE INDEX t ...` 与已有表 `t` 冲突；`CREATE TABLE idx ...` 与已有索引 `idx` 冲突。
- `CREATE TABLE`、`CREATE INDEX` 支持 `IF NOT EXISTS`；`DROP TABLE`、`DROP INDEX` 支持 `IF EXISTS`。
- 名称按 §1 的折叠规则比较。
- 每张表至少一列。行有隐藏 rowid，SQL 不能引用；`INTEGER PRIMARY KEY` 不是 rowid 的别名（见 §12）。
- 表、索引、约束都属于当前数据库；没有 schema 限定名（`a.b` 作为表名 → `ErrUnsupported`）。
- 系统表不暴露。

### 5.2 表达式所处位置的限制

| 位置 | 允许的表达式 |
| --- | --- |
| `WHERE`、`JOIN ON` | 普通表达式（列、字面量、参数、算术、比较、逻辑）；必须为布尔上下文类型；**不得含聚合**（含聚合 → `ErrType`）；不得含子查询（`ErrUnsupported`） |
| `GROUP BY` 表达式 | 普通表达式，不得含聚合（→ `ErrType`）；整数序号见 §6.4 |
| `HAVING` | 普通表达式 + 聚合；必须为布尔上下文类型；不得含未分组列（→ `ErrBind`） |
| `SELECT` 列表 | 普通表达式 + 聚合；聚合查询中不得含未分组列（→ `ErrBind`） |
| `ORDER BY` | 普通表达式 + 聚合；可用输出序号/别名（§6.5）；聚合查询中不得含未分组列（→ `ErrBind`） |
| `INSERT` 的值表达式 | 不含列引用的普通表达式 + 参数（没有 FROM，也就没有列）；不得含聚合（`ErrType`） |
| `UPDATE SET` 的右侧 | 可引用本表当前行旧值的普通表达式 + 参数；不得含聚合（`ErrType`） |
| `LIMIT`/`OFFSET` | 不含列/聚合/参数的常量表达式 + 参数；结果必须是 INTEGER 且 ≥ 0（§6.6） |
| 任何位置 | 子查询、`EXISTS`、`IN`、`BETWEEN`、`CASE`、`CAST`、`DISTINCT`、`LIKE`、窗口函数、标量函数 → `ErrUnsupported` |

- 聚合调用只能出现在 `SELECT` 列表、`HAVING`、`ORDER BY`；嵌套聚合 → `ErrType`。
- `COUNT`/`SUM`/`AVG`/`MIN`/`MAX` 之外的名字后跟 `(` → `ErrUnsupported`（未知函数）。不允许 `COUNT(DISTINCT e)` → `ErrUnsupported`；`SUM(*)` → `ErrSyntax`。
- `*` 只能作为 `SELECT` 列表项或 `COUNT(*)` 的参数，出现在其他位置 → `ErrSyntax`。

### 5.3 `CREATE TABLE`

```
CREATE TABLE [IF NOT EXISTS] name ( column_def [, column_def]* )
column_def := name type_name [column_constraint]*
type_name := INTEGER | REAL | TEXT | BLOB
column_constraint := NOT NULL | UNIQUE | PRIMARY KEY
```

- 类型名大小写不敏感；必须是四种之一。缺少类型或使用其他类型名（含 `INT`、`VARCHAR`、`DOUBLE` 等）→ `ErrUnsupported`。列类型没有参数（`TEXT(20)` → `ErrUnsupported`）。
- 同一列上每种约束最多出现一次；重复 → `ErrSyntax`。约束顺序任意。
- `PRIMARY KEY` 隐含 `NOT NULL` 且唯一；每表至多一个主键（列级）。多个列声明 `PRIMARY KEY` → `ErrUnsupported`。表级约束 `PRIMARY KEY (...)`、`UNIQUE (...)`、`CHECK (...)`、`FOREIGN KEY`、`REFERENCES`、`DEFAULT`、`COLLATE`、`AUTOINCREMENT`、`GENERATED` → `ErrUnsupported`。
- 列名重复（按 §1 折叠）→ `ErrExists`。空表至少一列；`CREATE TABLE t ()` → `ErrSyntax`。
- 列为空（没有列）或末尾多逗号 → `ErrSyntax`。
- 名称已存在（表或索引）且没有 `IF NOT EXISTS` → `ErrExists`；有 `IF NOT EXISTS` 且任意对象（表或索引）同名 → 成功且无操作，不校验定义、不改变任何对象。名字只与索引冲突时同样 no-op。
- 成功的建表在当前事务/自动提交事务内生效。DDL 可回滚。建表时提交者必须能看到自己的新表。
- 主键/唯一约束在 M4 生效；M3 的 `CREATE TABLE` 遇到 `PRIMARY KEY` 或 `UNIQUE` 必须报 `ErrUnsupported`，不能静默忽略。`NOT NULL` 从 M3 起生效（DESIGN 里程碑表）。

### 5.4 `DROP TABLE`

```
DROP TABLE [IF EXISTS] name
```

- 删除表及其所有索引。表不存在（包括仅存在同名索引）：没有 `IF EXISTS` → `ErrBind`；有 `IF EXISTS` → 成功且无操作。
- `DROP TABLE` 只按表名称空间查找；同名索引不算表。
- 删除不可回滚出已删除的数据（除事务回滚外）；事务内 DROP 可以随 ROLLBACK 恢复。

### 5.5 `CREATE [UNIQUE] INDEX`

```
CREATE [UNIQUE] INDEX [IF NOT EXISTS] name ON table ( column )
```

- 仅支持单列索引；多列（`(a, b)`）、表达式索引、`WHERE` 部分索引 → `ErrUnsupported`。
- 表或列不存在 → `ErrBind`。列类型不限。
- 名称与任意表或索引冲突（按 §1）且没有 `IF NOT EXISTS` → `ErrExists`；有 `IF NOT EXISTS` 且同名对象存在（无论表还是索引）→ 成功且无操作（不校验表/列）。
- `UNIQUE` 索引要求该列所有非 NULL 值唯一；含多个 NULL 的行不冲突。违反时 `ErrConstraint`（`ConstraintUnique`）。唯一索引与列级 `UNIQUE` 语义相同。
- 索引自动维护：INSERT/UPDATE/DELETE 与索引修改在同一事务视图内。`DROP TABLE` 自动删除其索引；`DROP INDEX` 删除索引本身。索引存在性、约束和查询正确性在 M4 验收。
- 索引名与表名共享命名空间；索引名不能与已有表同名。

### 5.6 `DROP INDEX`

```
DROP INDEX [IF EXISTS] name
```

- 只删除索引；名称不存在（含仅有同名表）：无 `IF EXISTS` → `ErrBind`；有 `IF EXISTS` → 成功且无操作。

### 5.7 `INSERT`

```
INSERT INTO table [ ( column [, column]* ) ] VALUES ( expr [, expr]* ) [, ( expr [, expr]* )]*
```

- 不写列名时按建表列顺序填充全部列。列名列表必须存在且不重复；重复列 → `ErrBind`；列数必须等于值个数 → `ErrBind`。未列出的列填 NULL。
- 每个值表达式按 §5.2 限制求值：不得引用列（`ErrBind`），不得含聚合（`ErrType`）。值的静态类型必须是目标列类型或 NULL，否则 `ErrType`；运行期 NULL 只能写入可空且非主键列，否则 `ErrConstraint`（`ConstraintNotNull` 或 `ConstraintPrimaryKey`）。
- 多行 `VALUES` 是一个语句：按行顺序检查约束；任一行失败（`ErrConstraint`/`ErrNumeric`/`ErrType` 等）则整条语句不留下任何修改。`RowsAffected` = 实际插入行数。
- 无 `DEFAULT`、`RETURNING`、`OR REPLACE/IGNORE`、`INSERT ... SELECT` → `ErrUnsupported`。
- 一行必须满足格式尺寸限制；超限 → `ErrSize`（上限由 `FORMAT.md`/M1 决定；SQL 层只要求返回该类别并整条回滚）。

### 5.8 `UPDATE`

```
UPDATE table SET column = expr [, column = expr]* [WHERE expr]
```

- 目标列必须存在；同一语句中重复设置同一列 → `ErrBind`。SET 右侧可引用本表旧行值、参数、常量；不得含聚合（`ErrType`）、子查询（`ErrUnsupported`）。右侧静态类型必须是目标列类型或 NULL，否则 `ErrType`。
- `WHERE` 按 §5.2；没有 `WHERE` 等价于 `WHERE 1`。类型检查针对整条语句，即使没有行命中也会执行（例如右侧类型不合法仍报 `ErrType`）。
- 所有 SET 右侧在**旧行**上求值后一起写入新行（`SET a = b, b = a` 交换）。一行最多更新一次。
- 命中 `WHERE` 的行数为 `RowsAffected`，即使新值与旧值相同也计入。约束逐行立即检查（主键/唯一索引的冲突包含本语句已更新和尚未更新的行）；任一行失败整条语句回滚，不留下部分更新。`WHERE` 不含聚合。`UPDATE` 不改变 rowid。
- `ORDER BY`/`LIMIT` 与 `UPDATE` 连用 → `ErrUnsupported`。

### 5.9 `DELETE`

```
DELETE FROM table [WHERE expr]
```

- `WHERE` 按 §5.2；没有 `WHERE` 删除全部行。`RowsAffected` = 删除行数。整条语句原子；索引随删除维护。
- `ORDER BY`/`LIMIT` 与 `DELETE` 连用 → `ErrUnsupported`。

### 5.10 `SELECT`

```
SELECT select_item [, select_item]*
  FROM table_ref
  [WHERE expr]
  [GROUP BY expr [, expr]*]
  [HAVING expr]
  [ORDER BY order_item [, order_item]*]
  [LIMIT expr [OFFSET expr]]
select_item := * | table.* | expr [AS name]
table_ref := table_name [AS alias] [INNER JOIN table_name [AS alias] ON expr]*
order_item := expr [ASC | DESC]
```

- 不支持不带 `FROM` 的 `SELECT` → `ErrUnsupported`（即使没有列引用）。`SELECT 1` 是常见构造，但 v1 不支持。
- 别名必须写 `AS`（列别名和表别名都如此）；省略 `AS` 的别名 → `ErrSyntax`。别名与未加引号的名称按 §1 折叠。
- 表别名/别名重复（包括同一张表的自连接未起别名）→ `ErrBind`。给了表别名后，原表名不再可见；`SELECT` 中 `t.*` 用可见的别名/表名。
- 一个查询只能有一个 `FROM` 子句；`FROM a, b`、`CROSS JOIN`、`LEFT/RIGHT/FULL [OUTER] JOIN`、`NATURAL JOIN`、`USING (...)` → `ErrUnsupported`。
- 只有 `INNER JOIN ... ON`：**必须写 `INNER` 和 `ON`**；裸 `JOIN`、缺 `ON` → `ErrUnsupported`。`ON` 必须是布尔上下文表达式（`ErrType`），可引用两侧列，不得含聚合（`ErrType`）。JOIN 的结果是内连接：`ON` 为真（非零 INTEGER）的组合保留；假和 NULL 丢弃。多个 JOIN 左结合。
- 子查询（FROM/WHERE/SELECT 中）、`UNION`/`INTERSECT`/`EXCEPT`、`CTE`（`WITH`）、窗口函数（`OVER`）、`DISTINCT`、`ALL` → `ErrUnsupported`。
- 列引用：`col` 或 `table.col`；`table` 是表名或表别名。未限定列名必须恰好匹配一个可见表的列；匹配 0 个 → `ErrBind`，多个 → `ErrBind`（歧义）。限定名要求该表可见且列存在。未加引号/双引号规则见 §1。
- `*` 展开为所有可见表按 `FROM` 顺序的全部列；`t.*` 展开为该表的列；不存在的 `t` → `ErrBind`。`SELECT *` 至少要有一个表。
- 别名只在 `ORDER BY` 中可见（§6.5）；`WHERE`/`GROUP BY`/`HAVING` 不得使用输出别名（未加引号的未知名 → `ErrBind`；若恰好与输入列同名则按输入列解释）。
- 不允许 `FROM` 后直接跟 `WHERE` 以外的子句顺序错乱；子句顺序必须如文法，否则 `ErrSyntax`。
- 没有 `ORDER BY` 时结果顺序未定义；实现不得承诺与插入顺序、索引顺序或 SQLite 一致。有 `ORDER BY` 时见 §6.5。`LIMIT`/`OFFSET` 见 §6.6。

## 6. 查询语义

### 6.1 查询阶段

1. 解析（词法/文法）。
2. 绑定：解析表、别名、列、参数，检查聚合使用位置和分组合法性，计算静态类型，解析 `ORDER BY` 别名/序号；任何名称/类型问题在此报错（`ErrBind`/`ErrType`/`ErrUnsupported`/...）。
3. 执行：FROM/JOIN → WHERE → 分组 → 聚合 → HAVING → SELECT 投影 → 排序 → OFFSET/LIMIT。`ORDER BY` 可以在投影后按表达式求值（表达式只依赖已投影的值/分组键）；实现方式不限，语义按本节。
4. 结果列元数据（名称、静态类型）在绑定后就确定。即使零行也返回列元数据。

### 6.2 FROM 与 JOIN

- 单表：该表全部行（已提交快照 + 本事务修改）。
- `INNER JOIN`：对左表行和右表行做嵌套循环的内连接；`ON` 为真保留。多表 JOIN 视为依次内连接。
- 右表在 `ON` 中可用左表列；左表在与后续表 JOIN 时可用前面所有表的列。可见性按 FROM 顺序。
- 两张表有同名列时，未限定引用歧义 → `ErrBind`；`ON` 与 `SELECT` 中需限定。

### 6.3 聚合与分组

- 查询为**聚合查询**，当且仅当：有 `GROUP BY`，或 `SELECT`/`HAVING`/`ORDER BY` 中出现聚合调用。
- 非聚合查询中出现 `HAVING` → `ErrUnsupported`。（`HAVING` 必须有聚合查询作为上下文。）
- 聚合查询中：
  - **有 GROUP BY**：按各 `GROUP BY` 表达式的值分组。NULL 与 NULL 视为同组；其余按值相等（数值 1 与 1.0 的分组：由于静态类型一致，同一表达式不会同时产生两种类型；参数也一样是静态类型；若实现允许多态值，按数值相等合并）。输出每组一行；没有任何输入行时输出零行。
  - **无 GROUP BY**：整个输入（包括零行）构成唯一一个组，恰好输出一行。`COUNT(*)` 零行时为 0，`SUM`/`AVG`/`MIN`/`MAX` 为 NULL。
  - 输出行中任何**不在聚合调用内部**的列引用，都必须**结构上等于**某个 `GROUP BY` 表达式（忽略括号和别名拼写差异）；否则 `ErrBind`。例如 `GROUP BY a + 1` 后 `SELECT a + 1` 合法，`SELECT a` 不合法；`GROUP BY a` 后 `SELECT a, COUNT(*)` 合法；`SELECT a, COUNT(*)` 无 GROUP BY 不合法。
  - `GROUP BY` 表达式不得含聚合（`ErrType`）；`GROUP BY` 中不能使用输出别名；整数序号按 §6.4 只对 `GROUP BY` 的序号解析适用（正整数字面量 N 表示第 N 个输出列；该列表达式不得含聚合）。
  - `HAVING` 在分组/聚合后按组求值；引用列时同样受“必须是分组表达式或在聚合内”限制。`HAVING` 结果为真才输出该组。
  - `WHERE` 在分组前执行，不能用聚合；`WHERE` 过滤后的行参与分组/聚合。
  - 聚合函数忽略 NULL 输入（`COUNT(*)` 计行数，`COUNT(e)` 计非 NULL 的 `e` 值）。`MIN`/`MAX` 忽略 NULL；没有非 NULL 值时为 NULL。`SUM`/`AVG` 忽略 NULL；无非 NULL 值时 NULL。INTEGER 的 `SUM` 溢出 → `ErrNumeric`。`SUM` 的静态类型为 INTEGER 时返回 INTEGER，为 REAL 时返回 REAL；`AVG` 总是 REAL（静态 INTEGER/REAL 时）；`MIN`/`MAX` 保持参数的静态类型。
  - 聚合参数若是 NULL 字面量：`SUM(NULL)`/`AVG(NULL)`/`MIN(NULL)`/`MAX(NULL)` 恒为 NULL；`COUNT(NULL)` 为 0。
  - 聚合与聚合嵌套（如 `SUM(COUNT(*))`）→ `ErrType`。聚合出现在 `WHERE`/`ON`/`GROUP BY`/`SET`/`VALUES`/`LIMIT` → `ErrType`。

### 6.4 GROUP BY 的序号

- `GROUP BY` 中的**正整数字面量 N**（仅字面量，不是表达式）表示第 N 个输出列（1-based）。N 超出输出列数 → `ErrBind`。若该输出列是聚合或含聚合 → `ErrType`。`GROUP BY 0` → `ErrBind`。其余整数表达式按普通表达式处理（例如 `GROUP BY 1 + 0` 是常量表达式，把所有行分为一组）。
- `ORDER BY` 的序号规则相同（§6.5）；`HAVING` 不支持序号（整数字面量是常量）。

### 6.5 ORDER BY

- `ORDER BY` 项按顺序比较；每项 `ASC`（默认）或 `DESC`。逐项比较，第一项不等即决定；前面相等才看下一项。
- 每个 `ORDER BY` 项的解析顺序：
  1. **正整数字面量 N** → 第 N 个输出列（1-based，超出 → `ErrBind`）。
  2. **裸标识符**（`name` 或 `"name"`）恰好匹配一个输出列名（按 §1 折叠/精确规则）→ 该输出列；若多个输出列同名 → `ErrBind`。若同时匹配输入列，输出别名优先。
  3. 否则按输入行上下文解析表达式（可含聚合；受分组规则约束）。
- 输出别名/序号对应的输出列表达式如果含聚合，属于聚合查询；在聚合查询中引用未分组列仍按 §6.3 报 `ErrBind`。
- 类型：每个排序项一个静态类型；同一项的值类型相同（NULL 除外）。比较规则：NULL 最小（`ASC` 时排在最前，`DESC` 时排在最后）；其余按 §3.3 的值顺序（INTEGER/REAL 数值序、TEXT 字节序、BLOB 字节序）。同一排序项不出现跨类型非 NULL 值。
- 并列时顺序未定义；`LIMIT` 在并列边界取哪些行未定义。需要稳定结果时，`ORDER BY` 必须包含能唯一确定顺序的列（例如主键/rowid 等唯一列），并且 `LIMIT`/`OFFSET` 只能在这种全序下使用（夹具规则见 §12）。
- `ORDER BY` 可引用不在 `SELECT` 列表中的列；但如果查询是聚合查询，这些列仍须是分组表达式或在聚合内。`SELECT DISTINCT` 不支持，因此不存在“ORDER BY 列必须出现在 SELECT”的限制。

### 6.6 LIMIT 与 OFFSET

- `LIMIT expr [OFFSET expr]`；`OFFSET` 不能单独出现（→ `ErrUnsupported`）。SQLite 的 `LIMIT x, y` 逗号形式 → `ErrUnsupported`。
- 两个表达式都必须是常量表达式（字面量、参数及其组合，不含列、聚合、子查询、函数）；每个必须静态为 INTEGER 或 NULL。运行期值必须是非负 INTEGER（NULL、负数、实数 → `ErrType`）。`LIMIT 0` 返回零行。`OFFSET` 按同规则校验，默认 0。
- `OFFSET` 在 `LIMIT` 之前生效：先排序/确定顺序，再跳过 `OFFSET` 行，再取 `LIMIT` 行。没有 `ORDER BY` 时二者都作用于未定义顺序。`LIMIT` 大于剩余行数时返回全部剩余行。

## 7. 列名与结果元数据

- 输出列名：
  1. `AS` 别名原样；
  2. 裸列引用（含 `t.col`）用该列建表时声明的名字；
  3. `*`/`t.*` 展开出的列用各列原名；
  4. 其他无别名表达式用 `exprN`，N 是该列在**最终输出列**（`*` 展开后）中的 1-based 位置；
  5. `EXPLAIN` 的列为 `plan`（小写）。
- 输出列名可以重复（`SELECT id, id` 两列都叫 `id`）；`Scan` 按位置绑定。
- 静态类型按 §3.2；`*` 使用列声明类型。即使零行也返回元数据。
- 结果值所有权、扫描类型等由 [api.md](api.md) 规定。

## 8. `EXPLAIN`

- `EXPLAIN <SELECT 查询>`：返回单列 `plan`（TEXT），每行一个计划节点；具体文本和缩进在 M4 冻结；M4 之前 `EXPLAIN` → `ErrUnsupported`。
- 不执行被解释查询：不读取用户表数据、不写数据、不触发运行期错误/约束；仍做解析、绑定和类型检查（`ErrSyntax`/`ErrBind`/`ErrType`/`ErrUnsupported` 照常）。
- 只支持查询语句；`EXPLAIN INSERT/UPDATE/DELETE/DDL/事务控制` → `ErrUnsupported`。
- `EXPLAIN` 的 `RowsAffected` 为 0；经 `Exec` 执行计划行被丢弃；经 `Query` 返回计划行。访问计数按 api.md §5.7。
- 计划必须真实反映执行器选用索引/扫描的决策；测试同时断言计划与访问计数（DESIGN M4）。

## 9. 语句结果与事务效果

- `RowsAffected`：INSERT=实际插入行数；UPDATE=命中 `WHERE` 的行数（含值未变）；DELETE=删除行数；DDL/事务控制/经 `Exec` 的查询=0。规则与 api.md §5.2 一致。
- 自动提交（`Session` 空闲）：每条语句自带事务；成功即提交；语句级错误整条回滚，会话仍空闲；写语句拿不到写锁 → `ErrBusy`（不执行，可重试）；I/O/损坏 → 实例 failed。
- 显式事务（`BEGIN`/`Tx`）：语句级错误（§10 的 S 类）→ 事务 Aborted，只能 `ROLLBACK`；`ROLLBACK`/`Rollback` 丢弃全部修改；`COMMIT` 在 Aborted → `ErrTxAborted`。`ErrInvalid`/`ErrTxDone`/`ErrClosed`/`ErrBusy` 不改变事务状态。`Commit` 的 I/O/同步失败 → 实例 failed（不是 Aborted；不能靠 ROLLBACK 当作提交失败回退）。这些状态规则由 api.md §4 完整规定，本文只列 SQL 侧对应。
- DDL 与 DML 同事务：同一事务内建表/索引、修改、删除，提交后一起可见，回滚后一起消失。约束、索引、目录与行数据同一事务视图。
- 事务文本 `BEGIN [READ ONLY]`、`COMMIT`、`ROLLBACK` 只在 `Session.Exec` 中解释（`Tx` 中为 `ErrInvalid`）。`BEGIN READ ONLY` 下任何写语句（DML/DDL）→ `ErrReadOnly`，事务 Aborted。
- 只读事务的查询看到开始时固定的已提交快照；其他写事务的提交不可见。自动提交的查询是单语句只读快照。读自己的写只发生在读写事务内。

## 10. 错误分类

类别标记：**S** = 语句级（自动提交：整条语句回滚、会话仍空闲；显式事务：Aborted）；**I** = 实例级（实例 failed）；**A** = API 误用/状态（不改变事务）；**H** = 锁/句柄。类别的完整语义、优先顺序与可重试性见 api.md §6。

| 情况 | 类别 | 标记 |
| --- | --- | --- |
| 词法/文法错误、非法字面量、未结束字符串/引号、空语句、多语句、子句顺序错误、别名缺 `AS`、保留字作未加引号标识符、比较链未加括号、`*` 用错位置 | `ErrSyntax` | S |
| 已识别但 v1 不做：`TRUE`/`FALSE`、十六进制整数、`IN`/`BETWEEN`/`CASE`/`EXISTS`/`CAST`、`LIKE`、`DISTINCT`、子查询、CTE、`UNION`/`INTERSECT`/`EXCEPT`、窗口函数、`LEFT/RIGHT/FULL/CROSS/NATURAL JOIN`、`USING`、`JOIN` 缺 `INNER`/`ON`、`LIMIT x, y`、`OFFSET` 独立、`INSERT ... SELECT`/`OR REPLACE`/`DEFAULT VALUE`、`RETURNING`、`UPDATE`/`DELETE` 带 `ORDER BY`/`LIMIT`、多列或表达式/部分索引、表级约束、`CHECK`/外键/`REFERENCES`/`DEFAULT`/`COLLATE`/`AUTOINCREMENT`、其他类型名、schema 限定名、未知函数、`COUNT(DISTINCT ...)`、`IS TRUE` 等、`SELECT` 无 `FROM`、`EXPLAIN` 非查询、`?` 以外的参数写法（无法识别时按 `ErrSyntax`）、v1 不支持的 `IS` 形式 | `ErrUnsupported` | S |
| 未知表/列、歧义列、未知/重复表别名、未知排序别名（命中多个）、`ORDER BY`/`GROUP BY` 序号越界、DROP 不存在的对象、INSERT 列不存在或重复、值个数与列数不符、UPDATE 重复设置列、参数个数不匹配、`ORDER BY` 使用多个同名输出列时的歧义、聚合查询引用未分组列、非聚合查询引用输出别名（此时按输入列解析，未知则 `ErrBind`） | `ErrBind` | S |
| 对象已存在：CREATE TABLE/INDEX 重名、表与索引名称冲突、表内列名重复（`IF NOT EXISTS` 命中的情形除外） | `ErrExists` | S |
| 静态类型不匹配：跨类型比较（数值 vs TEXT/BLOB、TEXT vs BLOB）、比较链两侧均无 NULL 约束但类型不合、非数值参与算术、REAL 参与 `%`、非布尔类型用于 `WHERE`/`ON`/`HAVING`/逻辑运算、赋值表达式的类型与列类型不同（非 NULL）、SUM/AVG 参数为 TEXT/BLOB、聚合用在非法位置、嵌套聚合、`LIMIT`/`OFFSET` 值不是非负 INTEGER（运行期）、`GROUP BY` 序号指向聚合列（`ORDER BY` 序号指向聚合列是合法的） | `ErrType` | S |
| 除以 0、整数溢出、整数 SUM 溢出、算术产生 NaN、实数字面量溢出、NaN 参数 | `ErrNumeric` | S |
| 约束违反：主键（重复或 NULL）→ `ConstraintPrimaryKey`；UNIQUE/唯一索引 → `ConstraintUnique`；非主键列 NOT NULL → `ConstraintNotNull` | `ErrConstraint` | S |
| 只读事务中的写语句 | `ErrReadOnly` | S |
| 内存预算超限（排序、聚合、连接、建索引等） | `ErrResource` | S |
| 行/索引键/分隔键超过格式尺寸上限、标识符超长、空标识符（格式/名称尺寸） | `ErrSize` | S |
| 写锁忙、文件被占用、Close 遇到活跃句柄 | `ErrBusy` | H |
| 读/写/同步失败、短写、磁盘满、提交失败、正常关闭同步失败 | `ErrIO` | I |
| magic/CRC/结构损坏、meta 无效、不可恢复损坏 | `ErrCorrupt` | I |
| 已中止事务上的操作、已结束事务、已关闭句柄、API 误用（非行语句交给 `Query`、空闲 `COMMIT`/`ROLLBACK`、嵌套 `BEGIN`、有未关闭 `Rows`） | `ErrTxAborted`/`ErrTxDone`/`ErrClosed`/`ErrInvalid` | H/A |

- **`ErrUnsupported` 与 `ErrSyntax` 的分工**：能用文法识别为某个 SQL 构造、但 v1 不做或当前里程碑未实现 → `ErrUnsupported`；看不懂的拼写/结构 → `ErrSyntax`。实现可以只识别部分不支持的构造；未识别时按 `ErrSyntax` 也可以。**必须**按 `ErrUnsupported` 处理的至少是本文明确列出、且夹具覆盖的构造（见 `testdata/spec` 与追踪矩阵）。
- **`ErrBind` 与 `ErrType` 的分工**：名字/数量/歧义 → `ErrBind`；值的静态类型或类型使用位置 → `ErrType`。
- **`ErrExists` 与 `ErrBind`**：创建时重名、同名冲突、重复列 → `ErrExists`；查找/删除不到、DROP 不存在 → `ErrBind`。
- 错误优先级：多个条件同时成立时，先语法、再绑定、再类型、再约束/数值/资源（执行期）。例如 `INSERT` 的值类型错误优先于约束违反；语句在绑定阶段失败时不会执行任何行（不触发运行期错误）。
- 消息文本不稳定；稳定的是类别、`Constraint`、`Table`、`Column`（见 api.md §6）。约束错误的 `Table`/`Column` 必须填充。

## 11. 内存预算与访问计数（SQL 侧约定）

- **预算**：`Options.MemoryBudget` 是每条语句的工作内存上限；超过 → `ErrResource`（整条语句回滚/显式事务 Aborted）。至少以下必须计入，按确定的字节口径：
  - 排序：每行排序键的值字节数 + 固定每行开销（M3 冻结具体常数，例如 24 字节）；`ORDER BY` 全量排序时按参与排序的行计。
  - 哈希聚合：每组的分组键值字节数 + 每组的聚合状态（固定开销）+ 组表开销；无 `GROUP BY` 的单组聚合只计聚合状态。
  - 连接：执行器物化/缓存的中间行按行值字节 + 固定开销计；流式嵌套循环不物化时可不计，但内表索引查找的行缓存要计。
  - `CREATE INDEX`：构建期间的排序/临时条目按条目字节 + 固定开销计。
  - 结果行是否物化以及物化开销计入与否由执行策略决定，但必须在 M3/M4 的会计规则中写死；同一查询不允许因预算导致结果不同，只允许成功或 `ErrResource`。
  - **不计入**：页缓存、未提交脏页、目录元数据、Go 运行时开销、已释放内存。页缓存超限不会返回 `ErrResource`（DESIGN 4.6）。
  - 精确常数与公式在 M3（排序）、M4（索引构建）、M5（连接/聚合）的验收中固化并测试（低预算触发）。M0 只冻结“计入类别 + 确定性报错”的原则；实现每次发布必须附上当前会计公式。
- **访问计数**（`Rows.Stats()`，M4 起有意义）：字段和语义见 api.md §5.7；SQL 侧补充：
  - `PagesRead` 计逻辑页读取（经页缓存，命中/未命中都计），不是物理 I/O；读目录、表、索引页都计。
  - `IndexLookups`：每次发起索引点查或范围扫描计 1；为唯一性/主键检查发起的索引查找也计；全表扫描不计。
  - `TableScans`：每次开始全表扫描计 1；内表索引查找不计全表扫描；回表取行不计 TableScans（计 RowsScanned）。
  - `RowsScanned`：从表 B+Tree 读取的完整行数，包括被 WHERE/HAVING 过滤的、连接内表的、回表读取的、为约束检查读取的；索引条目不计。
  - `RowsReturned`：实际交付给调用方的行数（`EXPLAIN` 计划行计入；`Exec` 丢弃的查询行不计；提前 Close 只计已交付）。
  - 这些计数只用于 DSDB 自身的“计划 + 真实访问”验证；不承诺与 SQLite 一致。M4 的验收要求：`EXPLAIN` 声明走索引的查询，其 `IndexLookups > 0` 且与全表扫描的 `TableScans`/`RowsScanned` 有可区分差异；这些用例在 M4 冻结。
- **资源错误不得以 panic、静默截断或错误结果代替**；预算调整后同一条新语句可成功。低预算测试是确定性的：预算按确定字节口径计数，不依赖 Go 分配器/GC。

## 12. 与 SQLite 对照的范围与差异

SQLite 只作为**部分语义的 oracle**，不是 DSDB 的规格；夹具中的共享子集必须同时在 SQLite 3.54.0 与 DSDB 上得到相同结果（值、类型与列数），没有 `ORDER BY` 时按多重集比较。SQLite 的唯一用途是对照；差异以本文为准。

**可对照的共享子集**（契约夹具使用）：四类列类型与 NULL；整数/实数/文本/BLOB 字面量与参数；算术（除零、溢出、`%` 用 REAL 之外）；比较与三值逻辑、`IS [NOT] NULL`；单表与 `INNER JOIN ... ON`；`WHERE`/`GROUP BY`/`HAVING`/聚合（不使用依赖实现求和顺序的 REAL 求和）；`ORDER BY`（用唯一 tie-break 或比较多重集）；`LIMIT`/`OFFSET`（必须全序）；`CREATE/DROP TABLE`、`CREATE/DROP INDEX`、`INSERT`/`UPDATE`/`DELETE`、多行 `VALUES`；`NOT NULL`/`UNIQUE` 约束（含多个 NULL）；显式 `BEGIN`/`COMMIT`/`ROLLBACK`（不能用 `BEGIN READ ONLY`，SQLite 不支持该语法）；DDL 事务回滚；表别名和列别名（显式 `AS`）；`SELECT *` 与 `t.*`；BLOB 的 X'...' 字面量；`ORDER BY` 别名/序号（无歧义时）；`HAVING` 无 GROUP BY 的聚合查询；空集聚合。

**夹具不覆盖 / 已知差异**（DSDB 以本文为准）：

1. **类型**：SQLite 有类型亲和性，按列亲和性转换值；DSDB 静态类型、无隐式转换，类型不符报 `ErrType`。SQLite `INT`、`VARCHAR` 等类型名可用，DSDB 用 `ErrUnsupported`。
2. **`INTEGER PRIMARY KEY`**：SQLite 是 rowid 别名（可写 NULL 自动分配、可改、可省略列）；DSDB 是普通的唯一非空列，不是 rowid。
3. **布尔字面量**：SQLite 接受 `TRUE`/`FALSE`；DSDB 为 `ErrUnsupported`。
4. **除零**：SQLite `1/0` 返回 NULL；DSDB `ErrNumeric`。SQLite 的 `1.0/0.0` 也返回 NULL；DSDB `ErrNumeric`。
5. **整数溢出**：SQLite 算术溢出转为 REAL；DSDB `ErrNumeric`。两边的 `SUM` 整数溢出都是错误。
6. **跨类型比较**：SQLite 按存储类排序（数值 < 文本 < BLOB）而不报错；DSDB 非数值跨类型比较为 `ErrType`。
7. **表达式列名**：SQLite 用表达式原文；DSDB 用 `exprN`。列名不参与 oracle 比较。
8. **GROUP BY 引用未分组列**：SQLite 允许并挑某行值；DSDB 报 `ErrBind`。
9. **GROUP BY/HAVING 使用输出别名**：SQLite 允许；DSDB 不允许（GROUP BY 支持序号；HAVING 都不支持别名）。
10. **`LIMIT`**：SQLite 接受 `LIMIT x, y`、负值（无限制）、NULL（无限制）；DSDB `LIMIT x, y` 为 `ErrUnsupported`，负值/NULL 为 `ErrType`。
11. **别名省略 `AS`**：SQLite 允许；DSDB 要求 `AS`。
12. **`JOIN`**：SQLite 允许裸 `JOIN`、`CROSS JOIN`、`USING`、`NATURAL` 等；DSDB 只做 `INNER JOIN ... ON`。
13. **错误状态**：SQLite 在显式事务中某条语句失败后事务通常仍可继续；DSDB 进入 Aborted，只能回滚。
14. **不支持的 v1 构造**：`DISTINCT`、`LIKE`、`IN`、`BETWEEN`、`CASE`、`CAST`、标量函数、子查询、CTE、`UNION`、窗口函数、视图、触发器、`ALTER`、外键、`CHECK`、保存点、`DEFAULT` 等（DSDB `ErrUnsupported`）。
15. **双引号字符串回退**：SQLite 在特定情况下会把双引号内容当作字符串（DQS）；DSDB 双引号只作标识符。
16. **实数字面量溢出**：SQLite `1e400` → Inf；DSDB `ErrNumeric`。
17. **REAL 的 -0.0**：SQLite 可能保留符号；DSDB 规范化为 `0.0`。夹具中 `-0.0` 比较按值相等（0.0）。
18. **TEXT 中的 NUL**：DSDB 允许；SQLite CLI 的 `quote` 输出不保真，夹具不覆盖。
19. **事务控制文本**：SQLite 有 `BEGIN DEFERRED/IMMEDIATE/EXCLUSIVE`、`SAVEPOINT`；DSDB 只有 `BEGIN [READ ONLY]`、`COMMIT`、`ROLLBACK`。
20. **`changes()` 与 `RowsAffected`**：夹具只用相同规则（UPDATE 计命中行、含值未变）的 DML；不把 SQLite 的 `last_insert_rowid` 作为语义。

**oracle 夹具编写规则**：只用共享子集；不依赖无 `ORDER BY` 的顺序（无序结果按多重集比较）；使用 `LIMIT`/`OFFSET` 或 `ORDER BY` 有并列时，必须加唯一 tie-break；不使用 `INTEGER PRIMARY KEY`、`TRUE/FALSE`、除零、溢出、跨类型比较、未分组列、省略 `AS`、裸 `JOIN`、`BEGIN READ ONLY`；REAL 聚合只用精确可表示或小整数值；字符串用单引号且不含 NUL；BLOB 用 X'...'；注释只用 `--`。ora 夹具不包含预期错误（错误类别的语义由 DSDB 夹具覆盖；SQLite 的错误消息不映射到 DSDB 类别）。

## 13. 需要实现时查询的细节

以下不是 M0 必须冻结的实现细节，但实现不得违反本文：

- 排序/聚合/连接/建索引的内存会计公式：M3/M4/M5 冻结并随验收报告。
- `EXPLAIN` 文本格式与计划算子名：M4 冻结。
- 访问计数的具体分配与“计划确实使用索引”的用例：M4 冻结。
- 错误消息文本与格式化：不冻结；不得依赖消息做程序判断。
- 页/行/索引键/分隔键的精确最大值：M1 的 `FORMAT.md` 冻结；SQL 层只要求超限返回 `ErrSize`。
- 行数据物理编码、B+Tree 结构、查询执行算子：M1/M4/M5 决定，不属于 SQL 语义。
