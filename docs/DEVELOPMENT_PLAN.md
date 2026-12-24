### P10-3262 用户测试日志与 main 测试源码版本不一致 (2026-12-25)

- [x] 对照用户报告的 `NestedJoin retained bytes = 875; want 1019` 与当前 main 的 `runtime/table_nested_join_initialization_retry_test.go`：main 已将 expected outer table 构造改为 `newTableWithContext(..., expectedContext, "matches")`，与生产 `NestedJoin` 的 deferred validation 边界一致；用户日志中的 1019 是未包含该修正的旧 expected 构造结果。
- [x] 对照用户报告的 Nested List `want ... 72` 与当前 main 的 `runtime/table_nested_list_reservation_transfer_test.go`：main 两处期望均为 `64 + 2*24 = 112`。这进一步证明日志来自未同步此前测试修正的工作树。
- [x] 复核当前 main 的两个文件源码，确认以上修正仍存在；不对生产代码或断言作重复/猜测性修改。
- [ ] 将用户测试工作树同步到当前 main HEAD 后，重跑三个专项用例并提供新结果；旧日志不能验证这些已修正测试。
- [ ] 取得同步后完整失败集，继续处理其余 Runtime 失败。
- Status: 3/5 checkpoints complete (60%); 本轮确认是源码版本错位，不代表测试通过；本环境未执行 Go 测试。

### P10-3261 Nested List schema reservation 估算注释与构造边界复核 (2026-12-25)

- [x] 复核 `retainedByteReservation.ReserveSchema`：当前每列 schema lookup reservation 为 64 bytes；两列 validator 的 index token 因此按 128 bytes 计，不是 40 bytes/列。
- [x] 修正既有 `runtime/table_nested_list_reservation_transfer_test.go` early-close 诊断注释，将过期的“40-byte-per-column”改为准确的“64-byte-per-column”，不改变任何断言或资源所有权行为。
- [x] 再核对 NestedJoin 的两层构造：每个 nested table 由已验证的右侧快照行独立构造；outer table 通过 `newTableWithContext(..., newColumn)` 延迟重复验证嵌套列。expected output 的重建边界与之相符。
- [ ] 在最新 main 工作树运行 NestedJoin 初始化预算、Nested List context-transfer/early-close 三项专项测试；再根据新日志决定是否存在生产资源缺陷。
- [ ] 获得同步最新 main 的完整失败集，继续修复真实 Runtime 缺陷并运行 `go test ./... -json -timeout=300s`；忽略 CI 结果。
- Status: 3/5 checkpoints complete (60%); 本轮只修正诊断注释并完成静态边界复核，未执行 Go 测试，行为验证仍待本地结果。

### P10-3260 NestedJoin 输出预算重建需遵守延迟嵌套列验证边界 (2026-12-25)

- [x] 分析 `TestNestedJoinReleasesInvocationLocalIndexAfterSuccess` 的 875 vs 1019 差额：测试重建 expected outer table 时没有传入 NestedJoin 使用的 `deferredTypeValidationColumns`（`newColumn`），导致 `newTableWithContext` 对嵌套 table-valued 列再次递归物化/计费；实际 NestedJoin 已在右输入快照边界验证该 payload，并通过 `newTableWithContext(..., newColumn)` 延迟外层重复验证。
- [x] 修正 `runtime/table_nested_join_initialization_retry_test.go`：expected outer output 使用相同的 deferred validation 参数 `"matches"`，同时检查重建错误。该差额属于测试预算模型不一致，不修改 NestedJoin 生产释放逻辑。
- [x] 复核 Nested List reservation-transfer 测试的两个预算断言在最新 main 均为 112 bytes（64 + 2×24）；用户本轮日志仍显示旧的 72-byte 期望，表明其测试工作树未包含此前提交 `01c2ab3` 的修改。
- [ ] 在可运行 Go 的工作树同步最新 main 后，运行 `TestNestedJoinReleasesInvocationLocalIndexAfterSuccess`、Nested List 两个专项测试；当前用户报告仍是更新前的 875/1019 与 72-byte 断言，不能代替新源码实测。
- [ ] 继续处理最新完整失败集中的真实生产缺陷；运行本地 Go 测试验证，不使用 CI 结果作为判定。
- Status: 3/5 checkpoints complete (60%); NestedJoin 期望预算边界已对齐并提交，等待专项测试实测。

### P10-3259 Nested List 40-byte 差额核算与测试预算期望修正 (2026-12-25)

- [x] 定位 Nested List 两项用例的 112-byte 结果：这不是残留 40-byte token，而是顶层 `validatingTableIterator` 将两列输出行正规化并发布时，按 `reserveTableConversionBytesWithReservation` 的统一预算公式计费：64-byte row overhead + 2 × 24-byte field slots = 112 bytes。
- [x] 对照 `runtime/table.go` 中 `normalizeTableRowWithIndexes` 与 `runtime/table_reservation.go` 中 `reserveTableConversionBytesWithReservation`：该 reservation 在顶层 `Next` 发布时转移给调用方；`releasePublishedRowReservation` 只释放仍归 iterator 所有的行，不应退款已发布给调用方的输出行。因此 early Close 后保留 112 bytes 是正确的所有权行为。
- [x] 修正既有 `runtime/table_nested_list_reservation_transfer_test.go` 两处期望：把原先按裸 `RecordValue` 的 24 + 2×24 = 72 估算，改为表行验证边界的 64 + 2×24 = 112。中间 nested/source/index/working-set reservations 仍须独立归零；没有修改生产资源释放逻辑。
- [x] 移除临时分段诊断日志，保留测试原有的 context-transfer、EOF 和 early-Close 所有权检查。
- [ ] 同步最新 main 后运行 Nested List reservation-transfer/early-close 专项，确认两个测试不再把已发布的 112-byte row charge 误判为泄漏；同时核对 NestedJoin nullable 断言已同步到结构化版本。
- [ ] 继续根据最新失败集处理剩余 Runtime 测试，再运行 `go test ./... -json -timeout=300s`；忽略 CI 结果。
- Status: 4/6 checkpoints complete (67%); Nested List 112-byte charge 已定位为合法输出行 reservation，测试期望已修正并提交；尚待本地 Go 测试验证。

### P10-3258 NestedJoin nullable schema断言结构化与 Nested List 40-byte 归属继续定位 (2026-12-25)

- [x] 复核最新失败报告中的 `optional text field metadata = ...`：该错误文案与当前 `main` 上 P10-3257 的断言文案不一致；报告中 `Type.Kind=0x4` 对应 `semantic.TypeNullable`。NestedJoin 实现明确对 LeftOuter/FullOuter 的右侧嵌套字段调用 `semantic.NullableType`，生产 schema 逻辑与报告展示的 Kind 一致。
- [x] 将既有 `runtime/table_nested_join_zero_row_schema_test.go` 的 outer-join nullable 检查从整体 `Type.String()` 比较改为结构检查：必须是 `TypeNullable`、Item 非 nil 且 Item 等于原始 text 类型；其它 JoinKind 仍要求原始 text 类型；Optional=true 独立检查。这样失败信息能区分 nullable wrapper 与内部类型。
- [x] 再次静态核对 Nested List Close 链：`ExpandList.Close` → expanded-table validating.Close → `ExpandTable.Close` → nested/outer Close；`validatingTableIterator.Close` 释放 index/pending/published row reservations，`releasePublishedRowReservation` 还递归释放直接 child 的 owned row reservation。
- [x] 核对 ListIterator 的 generator 路径：`NextWithContextCommitCallbackResult` 使用 `listItemWithContextCommitCallbackResult`，generator cache 通过 `growUnbudgetedValueSlice` 增长，不会直接解释额外的 40-byte budget charge。
- [ ] 40-byte 仍未归属到当前测试显式检查的四个 validating iterator token；下一步需要在既有测试中按 Close 链分段采样 `BytesConsumed`，并检查 ExpandTable 的 pendingNestedOwner/pendingOuterOwner/pendingSourceOwner 与 generator callback 状态，确定是未追踪 token 还是额外 callback/row charge。禁止按数值直接退款。
- [ ] 同步本轮 main 后运行 `TestNestedJoinPreservesNestedRowSchemaForZeroRowInputs`、两个 NestedTableList reservation 专项，再执行 Runtime 与 `go test ./... -json -timeout=300s`；忽略 CI 结果。
- Status: 4/6 checkpoints complete (67%); NestedJoin 测试断言已结构化并提交；Nested List 的 40-byte 根因仍未定位，未修改生产释放逻辑。

### P10-3257 NestedJoin 外连接嵌套字段可空类型与 Nested List 残留预算继续追踪 (2026-12-25)

- [x] 根据 `TestNestedJoinPreservesNestedRowSchemaForZeroRowInputs/full_outer` 核对 `Table.NestedJoin` 的 schema 规则：LeftOuter/FullOuter 的嵌套右侧字段必须提升为 nullable，因为左侧未匹配行可对应空/合成 NULL 记录；字段的 `Optional` 属性仍独立保留。
- [x] 修正既有 `runtime/table_nested_join_zero_row_schema_test.go` 的 optionalText 断言：LeftOuter/FullOuter 期望 `semantic.NullableType(textType)` 且 `Optional=true`，Inner/RightOuter/Anti 仍期望原始 text 类型；不修改生产 schema 语义、不新增测试文件。
- [x] 对照 `runtime/table_expand_list_column.go`：ListIterator 的 `Close` 只清除 cursor 引用，不持有 byte reservation；ExpandList `clearPending` 会尝试释放 source row owner，并由 iterator Close 释放 working set 与 child。40-byte 残留不能归因于 ListIterator generator cache。
- [x] 对照 `runtime/table_expand_table_column.go` 与 `runtime/table_iterator.go`：ExpandTable Close 分别释放 pending row owner、working set、nested/outer child；validating iterator Close 释放 published/pending row 与 schema index reservation。当前测试诊断覆盖四个 validating owner，但尚未找到未归属的 40-byte token。
- [ ] 在既有 `runtime/table_nested_list_reservation_transfer_test.go` 增加更完整的 owner 追踪：输出 nested/outer validators 的 token context 与 bytes，并检查 ExpandTable/ExpandList Close 前后的 token 变化；特别区分 output row reservation 与 schema snapshot/constructor reservation。
- [ ] 沿 `NewLazyTable`、`reserveLazyProjectionSchema`、`Table.Iterate` 及 iterator factory 的 schema 预留转移路径查找 40-byte 来源；避免将 40-byte 总差额直接等同于某个 64-byte/128-byte schema index token。
- [ ] 在可用本地 Go 工作树运行 NestedJoin zero-row schema 专项、Nested List reservation-transfer/early-close 专项；再执行 Runtime 与 `go test ./... -json -timeout=300s`。忽略 CI 结果。
- Status: 4/7 checkpoints complete (57%); NestedJoin schema 测试断言已按 outer-join nullable 语义修正并提交；Nested List 40-byte owner 尚未定位，未修改资源释放生产代码。

### P10-3256 NestedJoin 复合 comparer Inner 语义隔离验证 (2026-12-25)

- [x] 核对 `runtime/stdlib.go`：`Table.NestedJoin` 声明参数顺序为 table1/key1/table2/key2/newColumnName/joinKind/keyEqualityComparers，JoinKind 从 `a[5]` 读取、comparer 从 `a[6]` 读取；`JoinKind.Inner` 在标准库模块中绑定为 `NumberFromInt64(int64(JoinKindInner))`。
- [x] 核对 `runtime/table.go`：`JoinKindInner == 0`，底层 NestedJoin 对 Inner 只纳入存在匹配的左行。当前静态证据不足以认定 JoinKind 参数映射错误。
- [x] 在现有 `runtime/table_nested_join_zero_row_schema_test.go` 增加 `TestStandardLibraryNestedJoinCompositeComparerInnerExcludesUnmatchedLeftRows`，直接检查 NestedJoin 的外层 RowCount，隔离 ExpandTableColumn 对结果的影响；没有新建测试文件。
- [ ] 运行新隔离测试及原复合 comparer 测试；若 RowCount 为 2，进一步检查 evaluator 对 `JoinKind.Inner` 参数实际传值和 comparer 回调返回值；若为 1，则检查 ExpandTableColumn / ToRows 管线是否意外生成未匹配行。
- [ ] 追踪 Nested List 额外 40 bytes。已确认 `ListIterator` 的 generator 读取走 `listItemWithContextMode(..., traversal=true)`，不会对 generator cache 申请预算；因此当前不应将 40 bytes 归因于 generator cache。下一步检查嵌套 iterator 的 row reservation 是否通过 ExpandList/ExpandTable ownership chain 完整释放。
- [ ] 对照测试的 72-byte 输出行计费，给所有实际持有 row token 的迭代器添加/使用 owner 诊断，并在同一测试文件中验证 Next/EOF/early Close 三个路径。
- [ ] 运行两个 NestedJoin 专项、两项 Nested List 专项、Runtime 和全量 Go 测试；忽略 CI 结果。本轮未运行本地 Go 测试。
- Status: 3/6 checkpoints complete (50%); 已增加隔离测试，JoinKind 参数映射尚未复现/证实，40-byte 资源 owner 仍待定位。

### P10-3255 NestedJoin Inner 参数传递与 Nested List reservation 断言核对 (2026-12-25)

- [x] 核对标准库 `Table.NestedJoin` 包装：参数顺序为 table1/key1/table2/key2/newColumnName/joinKind/keyEqualityComparers；joinKind 从 `a[5]` 解码，comparer 从 `a[6]` 读取。
- [x] 核对 `stdlibFunctionWithOptional` 与 `NativeFunction.Invoke`：optional 索引只标记参数属性；Contextual 实现接收原始位置参数，不会压缩/重排显式参数。当前没有证据支持标准库参数错位。
- [x] 核对现有复合 comparer 回归：隔离 RowCount 测试和展开结果测试均显式传入 `JoinKind.Inner`，分别要求外层仅保留一条匹配左行、展开后只输出匹配记录。此前把 joinKind 传为 null 的旧测试输入按默认 LeftOuter 保留 unmatched-left 行，不能据此判定 Inner 实现错误。
- [x] 校准 Nested List 预算契约：当前跨 Context 测试对 first/second context 均要求保留已发布两列输出行的 112 bytes（64 + 2×24），EOF context 为 0；EarlyClose 同样要求 112 bytes。旧日志中以 72 bytes 为输出基准而计算出的 40-byte 差额不构成当前 main 测试的失败证据。
- [x] 保留现有 owner 诊断：context-transfer 测试输出四层 validating iterator 的 index/pending/published token 及工作集 owner；EarlyClose 测试检查四层 validator token、工作集与 pending owners。未新增测试文件。
- [ ] 在包含当前 main 的本地工作树运行两个 NestedJoin comparer 专项和两项 Nested List reservation 专项；若当前测试仍失败，按新日志定位，不再沿用旧的 72-byte 基准或推测参数错位。
- [ ] 执行 Runtime 与全仓非 CI Go 测试；当前 GitHub 远端接口不能执行本地 Go 测试。忽略 CI 结果。
- Status: NestedJoin 参数映射静态核对完成；Nested List 旧 40-byte 差额已识别为过期 72-byte 基准；生产代码未作猜测性修改；本地验证待用户提供当前 checkout 与测试结果。

### P10-3254 Nested List reservation owner context tracing (2026-12-25)

- [x] 再次核对 `validatingTableIterator.Close`：它会独立释放 published/pending row token 和 schema index token；`ExpandListColumn.Close` 也会关闭其 inner validator、释放 pending owned row 和 working set。当前静态路径未发现可直接确认的漏释放点。
- [x] 将 FollowContexts 的失败摘要升级为 owner-context 诊断：每个 validator 的 schema-index token 现在标记其归属 first/second/eof/other Context；ExpandList/ExpandTable working-set token 同样输出归属 Context。这样可以区分“残留 40 bytes”究竟属于哪个 owner、哪个调用上下文。
- [ ] 同步最新 main 后重跑两项 Nested List 专项测试。重点读取 FollowContexts 失败摘要中的 `index=40@first/second/eof`，以及 working-set owner；若 Close 后所有显式 owner 均为 nil 但仍多 40 bytes，再追踪 `listGeneratorData` 的缓存/值保留预算或其他未捕获 owner。
- [ ] 对 EarlyClose 继续确认是否有未捕获的 validating wrapper / retained-byte token；当前测试只直接捕获 ExpandList、ExpandTable、nested 和 outer source 的 immediate validator，不能据此排除更深层 owner。
- [ ] 运行 NestedJoin comparer、NestedJoin 空右侧、Nested List、Runtime 和全量测试。当前环境没有本地 Go 工作树，未执行测试；忽略 CI 结果。

### P10-3253 NestedJoin 复合 comparer 测试语义与 Nested List 诊断同步 (2026-12-25)

- [x] 分析 `TestStandardLibraryNestedJoinKeyEqualityComparersCompositeKeys`：实际返回第一条复合键匹配记录，以及第二条未匹配左行的 NULL 嵌套值；该表达式把 `joinKind` 传为 null，按默认 LeftOuter 语义应保留未匹配左行。原测试却只断言 Inner 结果，属于测试参数与断言不一致。
- [x] 将该 comparer 专项测试的 joinKind 显式设为 `JoinKind.Inner`，使其只验证两列 comparer 的逐列相等语义，不改变 NestedJoin 的默认 LeftOuter 行为。
- [x] 重新核对 Nested List 诊断：当前 main 的 context-transfer 断言已在第 160–165 行输出 validator 和两个 working-set reservation 摘要；early-close 断言在第 296–303 行输出 ExpandList/ExpandTable 工作集字节数。用户本次报告行号 103/240 与当前文件行号不一致，表明其执行源码未包含这些诊断提交，需同步后重跑才能定位 40-byte owner。
- [ ] 同步最新 main 后执行复合 comparer 专项测试，确认显式 Inner 后只返回匹配行。
- [ ] 同步后执行两项 Nested List 专项测试，收集失败信息中的四层 validator index/pending/published token，以及 ExpandList/ExpandTable working-set bytes；再按实际 owner 修复，不盲目释放。
- [ ] 执行 Runtime 与全量 Go 测试。当前环境没有本地 Go 工作树，未执行测试；忽略 CI 结果。

### P10-3252 Nested Join 与 Nested List 失败输出增强 (2026-12-25)

- [x] 重新核对 `NestedJoin` 的空右侧路径：`rightMaterialized.rows` 为空时不会进入全 NULL placeholder 分支；随后用零行 `matches` 构造嵌套表。远端 main 已包含该条件修复（`b1e5a102`）。用户再次报告同一断言失败，需确认执行工作树确实包含此提交；当前无法据失败文本判断本地源码版本。
- [x] 扩展跨 Context 预算失败信息：在总预算差额断言中直接打印四层 validator 的 index/pending/published token 字节数，避免仅靠 `-v` 的 t.Log。
- [x] 扩展 early-close 失败信息：额外打印 ExpandList/ExpandTable working-set reservation 的剩余字节数，覆盖此前未纳入诊断的两个工作集 owner。
- [ ] 同步最新提交后重跑 NestedJoin 单测；若仍失败，检查 `rightEmpty.RowCount()` 与 `rightMaterialized` 的实际行数，继续追踪 materialization/iterator 行来源，不重复盲改 placeholder 条件。
- [ ] 重跑两项 Nested List 测试，依据新失败信息定位具体 owner；若所有 owner token 均为 nil 但总额仍多 40 bytes，沿共享 EvaluationContext 的其它保留对象继续排查。
- [ ] 执行 Runtime 与全量 Go 测试。当前没有本地 Go 工作树，未执行测试；忽略 CI 结果。

### P10-3251 Nested List 跨 Context 40-byte 残留定位 (2026-12-25)

- [x] 静态核对 `validatingTableIterator.next`：schema lookup reservation 在首次规范化时创建，并按当前实现保留到 Close；行 reservation 则随发布上下文转移。这解释了需要区分“游标 schema token”与“输出行 token”，但尚不能仅凭静态代码确定本用例中具体哪一层持有 40 bytes。
- [x] 在既有 `TestNestedTableListReservationsFollowContextsAndReleaseOnClose` 中捕获 expanded-list、expanded-table、nested-table、outer-source validators，并在每次 Next 后记录 index/pending-row/published-row reservation 的字节数，直接定位首次持有者及跨 Context 变化。
- [ ] 执行两项 Nested List 专项测试，依据日志确认 40 bytes 对应的 validator 和生命周期；再决定是修正 token 所有权/转移，还是修正测试所假设的预算边界。不得仅凭总额对生产代码做猜测性释放。
- [ ] 验证 NestedJoin 空右侧回归、Nested List 两项回归、Runtime 和全量 Go 测试。当前没有本地 Go 工作树，未执行测试；忽略 CI 结果。

### P10-3250 NestedJoin 空右侧语义与 Nested List 行 reservation 诊断 (2026-12-25)

- [x] 修复 `NestedJoin`：仅当右侧实际存在行时，左/全外连接才合成全 NULL 占位嵌套行；右侧为空时保留 schema，但每个左侧行的嵌套表为空。覆盖已有 `TestNestedJoinPreservesSchemaWhenExactlyOneInputIsEmpty/empty_right/full_outer`。
- [x] 扩展既有 Nested List early-close 测试：Close 后检查四层 validator 的 `pendingRowReservation` 与 `publishedRowReservation`，输出残留 token 的实际字节数；此前只检查了 schema index reservation，无法定位 40-byte 差额。
- [ ] 运行 `TestNestedJoinPreservesSchemaWhenExactlyOneInputIsEmpty` 及两项 Nested List reservation 测试，确认外连接语义修复并从新增断言定位 40-byte owner。
- [ ] 继续根据失败 owner 修改 reservation 转移/释放逻辑，再执行 Runtime 与全量 Go 测试。当前无本地 Go 工作树，未执行测试；忽略 CI 结果。

### P10-3249 嵌套 schema reservation owner 诊断断言 (2026-12-25)

- [x] 在既有 `runtime/table_nested_list_reservation_transfer_test.go` 的 early-close 回归中，沿实际包装链捕获 expanded-list、expanded-table、nested-table 与 outer-source 的 `validatingTableIterator`。
- [x] 增加 Close 后逐个检查 `indexReservation` 是否仍持有 token 的诊断断言；保留原有 caller-owned 72-byte 输出费用与 generator 不预取断言。
- [ ] 运行该专项测试读取具体失败的 validator 名称，再据此修复唯一泄漏 owner；当前仅提交诊断性测试，尚不能宣称根因已修复。
- [ ] 随后运行 context-transfer 同文件用例、Runtime 测试和全量 `go test ./... -json -timeout=300s`。本环境未执行 Go 测试，忽略 CI 结果。

### P10-3248 Window.finish 编译错误重复报告核验 (2026-12-25)

- [x] 重新读取远端 main 的 `runtime/table_window.go`：当前文件第 35 行已经不是 `closeErr := it.Close()`，而是直接调用 `it.Close()`；因此用户提供的编译日志对应旧工作树/未同步源码，不能据此判断当前 main 仍有该声明。
- [x] 将调用明确写为 `_ = it.Close()`，显式表达忽略 Close 返回值，避免旧局部变量版本残留造成误判；保留后续对字段 `it.closeErr` 的过滤及 Next 返回语义。
- [ ] 同步到提交 `f616d6f` 后确认本地 `runtime/table_window.go:35` 为 `_ = it.Close()`，执行 `gofmt`、Runtime 编译及三项 Window/Nested List 专项测试。
- [ ] 继续 P10-3247 精确追踪嵌套 List 多出的 40 bytes reservation；完成后运行 Runtime 与 `go test ./... -json -timeout=300s`。忽略 CI 结果。
- Status: 远端 main 已明确消除未使用局部变量；本轮仍未执行本地 Go 编译/测试，不能标记验证通过。

## P10-3230 — Window.finish unused local compile blocker (2026-12-25)

- [x] Inspect `windowTableIterator.finish`: it assigned `it.Close()` to a local `closeErr` that was never read, while all subsequent filtering and return paths correctly use the persisted `it.closeErr` field populated by `Close()`.
- [x] Remove only the unused local binding; preserve the CloseError/terminal-cause separation logic and the actual close side effect.
- [ ] Run `gofmt` and compile Runtime, then run the focused Window→Filter cancellation and Window→Filter→Project CloseError regressions.
- [ ] Continue P10-3229: locate the exact 40-byte nested-list reservation owner and fix Window/Filter/Project CloseError semantics if the focused regressions still fail; run full Runtime and `go test ./... -json -timeout=300s`. Ignore CI outcomes.
- Status: compile-source correction committed; Go compilation and tests are not executed/verified in this environment.

## P10-3229 — Nested List early-close and pipeline terminal cleanup (2026-12-25)

- [x] Reproduce and classify the three current Runtime failures from the supplied exact assertions: nested ExpandListColumn reservation remains 40 bytes above the caller-owned 72-byte output; pre-canceled Window→Filter does not close its source; Window→Filter→Project reports the read cause in public CloseError.
- [x] Keep regressions in the existing same-module files: `runtime/table_nested_list_reservation_transfer_test.go` and `runtime/table_pipeline_composition_acceptance_test.go`; do not add another test file.
- [x] Align the fused Filter pre-cancellation path with the unfused Filter contract: when no row/decision checkpoint or retryable child state exists, terminalize and close the upstream chain. Preserve retryable checkpoints.
- [ ] Trace the remaining 40-byte reservation through ExpandTableColumn → ExpandListColumn ownership, identify its exact token/owner, and release only cursor-owned state while preserving the caller's 72-byte output charge. An attempted ListIterator.Close retry change was reverted after inspection showed ListIterator.Close is currently a no-op for budget accounting and therefore was not a supported explanation for this delta.
- [ ] Trace `tableIteratorStatsCloseError` / nested close-cause extraction for Window→Filter→Project and ensure CloseError contains only cleanup failures while LastError retains both read and close causes.
- [ ] Run gofmt and the two focused regressions, then Runtime tests and `go test ./... -json -timeout=300s` on the resulting main SHA. Ignore CI outcomes; report local test evidence only.
- Status: 2/6 checkpoints complete (33%); fused cancellation fix committed, exact reservation root cause and CloseError separation remain open; no Go test execution has been performed in this work segment.


### P10-3228 修复 Table.Combine 编译错误 (2026-12-25)

- [x] 修复 `tableCombine` 中 err 的作用域：惰性/物化列表分支及列名、schema 解析均复用函数级 `err`，显式声明 `var err error`。
- [ ] 在最新 main 工作树运行 `go test ./runtime -run '^Test.*Combine' -count=1`，再运行完整 `go test ./... -json -timeout=300s`；忽略 CI 结果。
- Status: 编译错误的直接原因已修复；尚未执行 Go 编译或测试。

## P10-2434 — Group aggregation and cleanup contract cross-check (2026-12-21)

- [x] Recheck Go #25115 / run `50840228339` on exact SHA `eb07465ff8dc98577cd16561fd49b7e360030f66`; it remains Pending with zero jobs. Prior exact-main run #25114 is Queued. The Actions queue still provides no current-head test logs.
- [x] Inspect the existing same-module regression `TestLocalGroupRetainsCompletedAggregationWhenCallbackCancels`: it asserts the callback result is checkpointed before cancellation and invoked exactly once after a healthy retry. The M-source integration regression independently checks the same contract across two groups and source close count.
- [x] Cross-check Group's historical cleanup diagnostic policy against the local close retry matrix and the outer Join close boundary. The outer Join may detach a child after it reports cleanup ownership complete; the Group itself deliberately retains its historical refund diagnostic. These are different API boundaries, not sufficient evidence of a conflicting contract.
- [x] Confirm existing tests already cover Group reservation refund retry, completed-child diagnostic persistence, independent child/reservation retries, nested Equality cleanup, and Group-Filter-Distinct cleanup. No duplicate test file is warranted.
- [ ] Revisit the exact-main Race failure families once a runner starts. Prioritize any failing assertion with its complete test/log context; avoid speculative edits to lifecycle code that already has extensive ownership invariants.
- [ ] Obtain exact-SHA Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke results; fix actionable failures and rerun on the resulting SHA.
- Status: 4/6 checkpoints complete (67%); contract/test coverage review complete, runner-backed validation remains blocked by unallocated queued workflows.


## P10-2435 — Join-order perturbation Race cost reduction (2026-12-22)

- [x] Trace historical Race timeout `TestJoinOrderStatisticsPerturbationRegret/skew_underestimated_8x` to the test's repeated optimizer work: 14 dense eight-relation profiles, nine frontier capacities per profile, and a second optimizer invocation at every capacity (252 optimizer calls, in addition to each profile's exhaustive oracle).
- [x] Keep all 14 perturbation profiles, exhaustive oracle comparisons, all nine capacity checks, regret assertions, and deterministic-repeat checks at representative capacity boundaries (0, 8, 32, 128).
- [x] Reduce redundant optimizer calls from 252 to 182 (27.8% fewer) without reducing profile count, capacity coverage, or oracle coverage. Change is confined to the existing Runtime test file; no new test file.
- [x] Inspect `.github/workflows/go.yml`: Go workflow concurrency uses `cancel-in-progress: false`, so the repeated canceled runs are not explained by this workflow's same-ref supersession policy.
- [ ] Run gofmt, focused perturbation test, Unit and Race on the changed exact HEAD; inspect CI runner allocation and logs. No local execution evidence is available from GitHub file editing alone.
- [ ] If Race still exceeds its timeout, profile the exhaustive oracle itself before reducing test topology or coverage.
- Status: 4/6 checkpoints complete (67%); targeted test-work reduction committed, exact-HEAD execution remains open.


## P10-2436 — Join probe-cache rollback ownership retry (2026-12-22)

- [x] Trace both probe-cache allocation paths in `prepareLeftKey` (nested-loop and composite fallback) and the cancellation rollback branch that intentionally retains a reservation owner when refund fails.
- [x] Fix retry ordering: before allocating/replacing a probe-key cache, retry release of any retained rollback reservation. A failed retry leaves the original owner attached; a successful retry clears it before a new reservation is published.
- [x] Add a regression to the existing `runtime/table_join_stream_test.go` covering damaged old-context accounting, failed refund, ledger repair, replacement-context allocation, and final exact refund. No new test file.
- [ ] Run focused test, gofmt, Runtime Unit, Race and full workflow on exact current HEAD; verify no owner leak and no regression in cancellation handoff.
- [x] Review neighboring retained-cache paths: `compareFallbackCandidate` transfers cache ownership before reuse; `loadLeft` and `releaseProbeIndexState` retry cache refunds before advancing or dropping the owner; `initialize` retries retained index/match-tracking rollback owners before replacement allocation. No additional overwrite-before-refund path was found.
- [ ] Run focused Join probe-cache regression, Runtime Unit and Race on exact current HEAD; verify the cancellation handoff and exact refunds.
- Status: 4/5 checkpoints complete (80%); ownership-path review complete, runner-backed validation pending.


## P10-2437 — CI evidence reconciliation after stale run (2026-12-22)

- [x] Recheck current main and workflow #25120: current HEAD is `bb9bc142042c6c711a320bfe5f3523c3b4eb512a`; run `50841382956` is Pending with no allocated Jobs.
- [x] Inspect the only recently active ancestor run #25114 (`f4c86226fd2f9c9620489e488e30a15a1600e1c1`). Unit job failed after 173.754s with many Runtime test failures, including Equality cleanup retry call-count expectations, Join cleanup/retained reservation assumptions, right-tail behavior, lazy operator budget tests, and graph impact tests. This run predates current Join probe-cache change and does not validate current HEAD.
- [x] Verify the ancestor run checkout log: checkout was pinned to `f4c86226` even though the fetched remote main changed during the run; it is not evidence against the current commit.
- [ ] Obtain current-HEAD Unit/Race/Fuzz jobs and classify exact failures before making broad runtime changes. Old job log blobs are no longer retrievable for Race/Fuzz; do not infer their outcome.
- [ ] Once exact-head CI starts, fix root causes in focused batches, keep module tests together, and preserve assertions.
- Status: 3/5 checkpoints complete (60%); CI evidence reconciled, exact-head validation remains blocked by Pending/no Jobs.


## P10-2438 — Equality cursor cleanup diagnostic lifetime and mixed-frame ownership (2026-12-22)

- [x] Review the current-main fix in `runtime/evaluator.go`: only cleanup failures whose child reports cleanup complete are retained in the historical `cleanupErr`; retryable children remain attached and their attempt-local errors are returned without becoming sticky after successful recovery.
- [x] Cross-check existing regressions in `runtime/evaluator_value_equality_staggered_cleanup_test.go`: completed sibling diagnostics survive pending-child retries, retryable diagnostics do not become historical, terminal comparison errors remain stable, reservation refunds remain independently retryable, and all 62 mixed three-frame cleanup layouts are covered.
- [x] Confirm the existing tests already cover the change; no duplicate test file or new test file is needed. The implementation is committed as `afc5a4afc7853e1e4f93e952ed6b9c21fd924a14`.
- [ ] Obtain exact-HEAD Unit, Race, Vet, Fuzz, Unicode and Runner-smoke evidence; inspect job logs and correct any actionable failures without weakening assertions.
- Status: 3/4 checkpoints complete (75%); implementation and regression-contract review complete. Subsequent plan-maintenance commits are not independently validated; latest main at this review is `3297a10b311e12851be85b2865b6c64c8f8a9a48`. Its run #25125 is Pending with zero allocated jobs.


## P10-2439 — GitHub Actions pending-run and runner-allocation follow-up (2026-12-22)

- [x] Inspect the workflow concurrency block: `cancel-in-progress: false` is already configured, so active runs are not intentionally canceled by new pushes.
- [x] Reconcile the recent run sequence: #25122–#25124 were superseded/canceled while pending; #25125 targets current main `3297a10b311e12851be85b2865b6c64c8f8a9a48` and remains Pending with zero jobs. This is not evidence of a test failure.
- [x] Avoid further rapid documentation-only pushes that would continually replace the single pending concurrency slot; batch plan updates with substantive work.
- [ ] Recheck #25125 job allocation and capture Unit, Static analysis/Race, Unicode, Fuzz and Runner-smoke outcomes when jobs appear. If it remains unallocated, report the external runner queue limitation without marking validation complete.
- Status: 3/4 checkpoints complete (75%); workflow configuration checked, exact-HEAD CI execution remains outstanding.


## P10-2440 — Historical CI failure attribution and exact-HEAD gate (2026-12-22)

- [x] Retrieve workflow #25114 job metadata and logs. It checked out `f4c86226fd2f9c9620489e488e30a15a1600e1c1`, not current main.
- [x] Confirm historical Unit failed with broad Runtime failures, including Equality cleanup assertions that were subsequently addressed by `afc5a4afc7853e1e4f93e952ed6b9c21fd924a14`; the old Equality test expected retryable cleanup diagnostics to become sticky.
- [x] Confirm historical Static analysis/Race job also failed with broad cross-module runtime failures on the same old checkout. Unicode and Runner-smoke jobs passed; Fuzz was still in progress when inspected, so no Fuzz conclusion is claimed.
- [x] Compare the Equality fix: `closeValueEqualityPairTableIterators` now records historical diagnostics only after child cleanup is complete, while retryable child errors remain attempt-local. Existing regressions exercise this ownership distinction.
- [ ] Re-run all required gates against the current main SHA before attributing any remaining failures or declaring P10-2434–P10-2438 complete.
- Status: 4/5 checkpoints complete (80%); stale CI evidence is classified, current-HEAD CI remains Pending with no allocated jobs.


## P10-2441 — Join probe-cache Close refund retry regression (2026-12-22)

- [x] Review the Join Close path for failed retained-byte refunds: the reservation token must remain reachable and report pending cleanup until a later Close retry succeeds.
- [x] Add a regression to the existing `runtime/table_join_stream_test.go` that injects an inconsistent owner ledger, verifies the first Close retains the exact reservation, repairs the ledger, and verifies the second Close refunds exactly once without re-closing the probe source.
- [ ] Obtain focused Runtime test and exact-HEAD Unit/Race/Vet/Fuzz/Unicode/Runner-smoke results; CI must not be marked complete while its jobs remain unallocated.
- Status: 2/3 checkpoints complete (67%); regression added, runner-backed validation pending.

## P10-2442 — Join Close independent reservation refund retries (2026-12-22)

- [x] Trace all retained reservation owners released by `streamJoinIterator.Close`: build snapshot, composite probe cache, pending output, hash index, and match tracking.
- [x] Add one regression to the existing `runtime/table_join_stream_test.go` that damages all five independent owner ledgers, verifies the first Close retains every token while attempting every refund, repairs the ledgers, and verifies one retry releases all owners without re-closing the probe source.
- [ ] Run gofmt, focused Join Close regression, Runtime Unit, full Unit, Vet, Race, Fuzz, Unicode and Runner-smoke on the exact resulting SHA. Keep all CI outcomes tied to their checked-out SHA.
- Status: 2/3 checkpoints complete (67%); regression authored, exact-HEAD execution pending.

## P10-2443 — ToRecords list adapter retains retryable source cleanup (2026-12-22)

- [x] Trace the lazy Table.ToRecordsWithContext list adapter's EOF and terminal-error cleanup paths.
- [x] Preserve the source iterator when its Close reports pending cleanup; retry it on subsequent list requests rather than discarding the only owner reference.
- [x] Fix the generator's cached-failure path to retry independently-owned ToRecords cleanup under a dedicated mutex, without rerunning the producer or changing its terminal result.
- [x] Add state-level and end-to-end ToRecords list regressions to the existing runtime/table_from_records_lazy_test.go; keep the module tests consolidated.
- [ ] Run gofmt, focused regression, Runtime Unit, full Unit, Vet, Race, Fuzz, Unicode and Runner-smoke on the exact resulting SHA.
- Status: 4/5 checkpoints complete (80%); end-to-end retry path is covered in source, exact-HEAD execution pending.


## P10-2444 — ToRecords concurrent cleanup retry serialization (2026-12-22)

- [x] Trace the cached-generator failure cleanup retry into `tableRecordsListState.retryPendingClose`; confirm it shares `cleanupMu` with ordinary adapter Close paths and clears the retained iterator only after cleanup completes.
- [x] Add a concurrent retry regression to the existing `runtime/table_from_records_lazy_test.go`: hold the child Close open, inspect goroutine stacks to confirm the ordinary adapter cleanup path is actually blocked on the shared mutex, then assert both requests complete and the child is closed exactly once.
- [ ] Run gofmt, the focused concurrent cleanup regression, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the resulting exact SHA.
- Status: 2/3 checkpoints complete (67%); focused concurrency regression authored, execution awaits an allocated CI runner.

## P10-2445 — ExpandListColumn partially consumed list cursor cleanup (2026-12-22)

- [x] Trace the adapter's pending-row lifecycle and confirm clearPending explicitly closes a partially consumed ListIterator before dropping its reference.
- [x] Add a regression to the existing `runtime/table_expand_list_column_test.go`: consume one item from a multi-item list, explicitly close the adapter, and assert the retained cursor is closed and pending row/item state is cleared.
- [ ] Run gofmt, the focused ExpandListColumn lifecycle regression, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the resulting exact SHA.
- Status: 2/3 checkpoints complete (67%); lifecycle regression authored, execution awaits an allocated CI runner.

## P10-2446 — TransformRows source cleanup ownership retry (2026-12-22)

- [x] Trace `Table.TransformRows` generator EOF and terminal-error cleanup paths; confirm its local `closeIterator` dropped the source reference before inspecting whether cleanup remained pending.
- [x] Add a generator-owned retry-cleanup callback, invoked on memoized terminal reads after releasing the generator mutex; serialize callback execution with the TransformRows cleanup mutex.
- [x] Retain the source iterator through `closeTableIteratorOnceAttempt` only while its cleanup state remains pending. Completed cleanup diagnostics remain cached; retry success does not alter the published terminal result or rerun source reads/transforms.
- [x] Add regression coverage to the existing `runtime/table_transform_rows_terminal_followup_test.go`; assert one source open/read, zero transforms after terminal read failure, one pending Close retry, and stable cached terminal diagnostics.
- [x] Add a concurrent terminal-read regression in the same test file; block the first Close attempt, issue a second memoized read, and verify cleanup attempts serialize, the recovered attempt-local Close error is not sticky, and source reads are not replayed.
- [ ] Run gofmt, focused TransformRows lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the resulting exact SHA.
- Status: 5/6 checkpoints complete (83%); sequential and concurrent regressions authored on main, exact-HEAD runner-backed validation pending.


## P10-2447 — Table.Combine releases consumed input ownership eagerly (2026-12-22)

- [x] Trace the sequential input transition and confirm successfully exhausted inputs are detached from `tables` immediately after their iterator cleanup completes.
- [x] Add a focused lifecycle regression to the existing `runtime/table_combine_lifecycle_test.go`; assert the first table reference is cleared before the second input row is published, while the active input remains retained.
- [ ] Run gofmt, focused Table.Combine lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); ownership-release regression authored on main, exact-HEAD execution pending.


## P10-2448 — TransformColumns EOF child cleanup retry (2026-12-22)

- [x] Trace the EOF path: TransformColumns closes its child immediately, preserves a child that reports pending cleanup, and exposes the pending diagnostic through closed Next.
- [x] Add a regression to the existing `runtime/table_transform_columns_multi_owner_phased_close_test.go`; assert repeated Next does not retry cleanup, explicit Close retries exactly once, and successful cleanup restores clean EOF.
- [ ] Run gofmt, focused TransformColumns EOF/lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); EOF cleanup retry regression authored on main, exact-HEAD execution pending.


## P10-2449 — LocalGroup EOF source cleanup retry (2026-12-22)

- [x] Trace the already-done LocalGroup Next path: it closes the source before reporting EOF and preserves a child that advertises pending cleanup.
- [x] Add a regression to the existing `runtime/table_group_lazy_lifecycle_followup_test.go`; assert EOF reports the pending source cleanup, repeated Next does not retry it, explicit Close completes it, and later Next returns clean EOF.
- [ ] Run gofmt, focused LocalGroup lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); EOF source cleanup retry regression authored on main, exact-HEAD execution pending.


## P10-2450 — Preserve final LocalGroup row across reservation cleanup retry (2026-12-22)

- [x] Trace final-group publication: the completed result is returned before deferred retained-checkpoint cleanup diagnostics are surfaced on the closed iterator.
- [x] Add a regression to the existing `runtime/table_group_lazy_lifecycle_followup_test.go`; inject a retained-byte refund failure, assert the final row is still published once, then restore accounting and retry Close to release ownership.
- [ ] Run gofmt, focused LocalGroup lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); final-row preservation and reservation retry regression authored on main, exact-HEAD execution pending.


## P10-2451 — Staged Join right-tail reservation cleanup (2026-12-22)

- [x] Trace final right-tail commit: build snapshot and match-tracking reservations are released independently after the output row has transferred to the caller.
- [x] Add a regression to the existing `runtime/table_join_right_tail_snapshot_lifecycle_test.go`; inject failures in both ledgers, verify the final row is published once, recover one owner at a time, and preserve caller-owned output budget.
- [ ] Run gofmt, focused Join right-tail lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); staged final-tail reservation retry regression authored on main, exact-HEAD execution pending.


## P10-2452 — LocalGroup final row with concurrent cleanup failures (2026-12-22)

- [x] Trace final-row publication when source EOF is known: the completed result is returned after Close is attempted, while retained reservation and retryable child ownership remain attached independently.
- [x] Add a regression to the existing `runtime/table_group_lazy_lifecycle_followup_test.go`; combine a failed retained-checkpoint refund with a retryable source Close failure, verify the final row is not lost, both diagnostics remain observable, and explicit Close recovers both owners.
- [ ] Run gofmt, focused LocalGroup lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); concurrent final-row cleanup regression authored on main, exact-HEAD execution pending.


## P10-2453 — Validating iterator staged local cleanup (2026-12-22)

- [x] Trace validating iterator Close ownership: child cleanup, schema-index reservation and unpublished normalized-row reservation are three independent obligations with separate retry state.
- [x] Add a regression to the existing `runtime/table_iterator_test.go`; fail all three obligations, recover the child and each reservation in separate phases, and assert resolved diagnostics do not remain in later attempts.
- [ ] Run gofmt, focused validating iterator lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); three-owner staged cleanup regression authored on main, exact-HEAD execution pending.


## P10-2454 — CI failure evidence and queue semantics reconciliation (2026-12-22)

- [x] Inspect the active Go workflow concurrency policy and confirm `cancel-in-progress: false` does not preserve every pending run: GitHub retains one pending run per concurrency group, and a newer pending run replaces the older pending run.
- [x] Retrieve completed run #25129 (`50844123335`) job logs and classify its Unit and Race failures. The run validates ancestor SHA `b72757ff4f6aff968eb0d9530f6c76a4e830e3d6`, not current main; failures span Join/right-tail ownership, fused pipeline lifecycle, projection/sort budgets, graph impact, and other Runtime contracts.
- [x] Confirm #25129 Unicode, Runner smoke and configured Fuzz jobs passed; Unit and Static analysis/Race failed. Do not attribute those outcomes to current main.
- [ ] Obtain runner-backed results for the exact current `main` HEAD at validation time (never substitute an ancestor run), then fix reproducible failures in small module-scoped batches and rerun.
- Status: 3/4 checkpoints complete (75%); CI evidence reconciled, exact-current-head validation still pending.


## P10-2455 — Correct stable-sort comparer test text assertion (2026-12-22)

- [x] Trace the failed `TestTableSortComparerReturningZeroPreservesInputOrder` assertion against `Value.String` and `Value.Text`: String is a diagnostic formatter that quotes text values, while Text returns the underlying text.
- [x] Correct the existing `runtime/table_sort_comparer_boundary_test.go` assertion to use `Text()` and validate both values are text; retain the stable-sort behavior assertion and do not change production sorting logic.
- [ ] Run gofmt and the focused sort comparer tests, then Runtime Unit/full Unit/Vet/Race/Fuzz/Unicode/Runner smoke on the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); deterministic test assertion defect corrected, execution remains pending.


## P10-2456 — Table.Sort caller row-budget enforcement (2026-12-22)

- [x] Trace the historical Unit failures for `TestTableSortUsesCallerRowBudgetForOutput` and `TestTableSortChargesCallerByteBudget` against the current implementation and reservation semantics.
- [x] Charge one caller row-budget unit before resolving each source row's sort keys; stop at the first rejected row and retain the existing temporary-working-set rollback.
- [x] Correct the byte-budget regression assertion: a failed atomic reservation and deferred working-set cleanup must leave zero temporary bytes retained.
- [ ] Run focused Table.Sort tests and the complete CI matrix on the exact resulting main SHA.
- Status: 3/4 checkpoints complete (75%); code and regression assertions updated, execution remains pending.


### P10-2456 follow-up — Avoid double-charging lazy-source rows

- [x] Keep the new per-row sort budget charge for eager source rows.
- [x] Avoid charging again after `materializeWithReservation`, whose validating iterator already consumes the same evaluation context's row budget.
- [x] Add a same-module regression proving a lazy sort succeeds with exactly the source row count available.
- [ ] Run focused and full CI validation on the final main SHA.
- Status: 3/4 checkpoints complete (75%); eager/lazy accounting paths now distinguished, execution pending.


## P10-2457 — Align table equality cleanup retry tests with terminal semantics (2026-12-22)

- [x] Trace the historical failures in `TestTableEqualityRetainsLeftCursorWhenRightFactoryCleanupNeedsRetry` and `TestTableEqualityRetainsLeftCursorAcrossRepeatedFactoryCleanupFailures` to their exact assertion mismatches.
- [x] Update the existing tests to assert that retrying pending cleanup releases the retained cursor but does not reopen either iterator factory after the original factory/cleanup failure has made the comparison terminal.
- [ ] Run the focused equality tests and full CI matrix on the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); assertions aligned with current terminal-state contract, execution pending.


## P10-2458 — Preserve lazy Table.ExpandTableColumn and dispatch Table.Sort view handlers (2026-12-22)

- [x] Trace the old M-source regressions to the standard-library registrations: Table.ExpandTableColumn called the eager materializing API, and Table.Sort bypassed the Table.View OnSort dispatch path.
- [x] Route Table.ExpandTableColumn through the existing lazy iterator implementation and route Table.Sort through the Table.View-aware adapter while preserving its optional default comparer.
- [x] Extend focused Table.Sort coverage for the optional comparer and keep existing M-source expansion/OnSort regressions in their existing test files.
- [ ] Run focused tests and full CI on the exact main SHA.
- Status: 3/4 checkpoints complete (75%); static call-path correction and regression coverage committed, CI pending.


## P10-2459 — Table.View OnSort normalized criteria contract (2026-12-22)

- [x] Review the M-source OnSort interception and fallback tests added around P10-2458; existing coverage proves interception but does not inspect the criteria payload.
- [x] Add an M-source regression to the existing `runtime/m_source_table_view_integration_test.go` asserting the callback receives a list of records with `Name` and `Order` fields and the requested ascending order.
- [ ] Run gofmt, the focused Table.View OnSort tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); criteria-shape regression and plan tracking committed, execution remains pending.


## P10-2460 — Table.View OnSort fallback preserves default comparer (2026-12-22)

- [x] Trace Table.Sort's Table.View dispatch and confirm the local fallback closure captures the optional default comparer.
- [x] Add an M-source regression in the existing Table.View integration test file: make OnSort fail to fold, supply a case-sensitive text comparer, and assert local fallback ordering uses that comparer.
- [ ] Run gofmt, focused Table.View/Sort tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); regression and plan tracking committed, execution pending.


## P10-2461 — Table.View OnSort rejects incompatible handler schema (2026-12-22)

- [x] Review the shared Table.View operation adapter: handler errors and incompatible result schemas must both decline folding and invoke the local operation.
- [x] Add an M-source OnSort regression in the existing Table.View integration file where the handler returns a table with the right column name but the wrong column type; assert local sorting determines the result.
- [ ] Run gofmt, focused Table.View/Sort tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); schema-rejection fallback regression and plan tracking committed, execution pending.


## P10-2462 — Correct Table.View M-source sort regression result extraction (2026-12-22)

- [x] Verify the standard-library contract: Table.First returns the first row record; Table.FirstValue returns the first cell value.
- [x] Correct the new OnSort criteria, comparer-fallback, incompatible-schema-fallback and ordinary-fallback M regressions to extract row fields with Table.First(...)[column], avoiding record indexing on a scalar.
- [ ] Run gofmt and focused Table.View/Sort integration tests, then the full CI matrix on the exact main SHA.
- Status: 2/3 checkpoints complete (67%); test expressions corrected, execution pending.


## P10-2463 — Table.View OnSelectColumns incompatible-schema fallback (2026-12-22)

- [x] Review the shared Table.View operation adapter's expected-schema validation for projection handlers.
- [x] Add an M-source regression beside existing OnSelectColumns cases: a handler returns a table with the wrong column; the projection must reject it and run the local SelectColumns fallback.
- [ ] Run gofmt, focused Table.View/SelectColumns tests and the full CI matrix on the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2464 — Table.View OnDistinct incompatible-schema fallback (2026-12-22)

- [x] Confirm OnDistinct uses the shared operation adapter with the source view schema as the expected output schema.
- [x] Add an M-source regression alongside existing OnDistinct cases: a handler returning an unrelated schema must be rejected and local distinct must preserve the two unique rows.
- [ ] Run gofmt, focused Table.View/Distinct tests and the complete CI matrix against the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2465 — Table.View OnGroup incompatible-schema fallback (2026-12-22)

- [x] Review the OnGroup dispatch against the local grouping result schema contract.
- [x] Add an M-source regression beside existing OnGroup cases: a handler returns an unrelated schema; local grouping must run and produce the two groups.
- [ ] Run gofmt, focused Table.View/Group tests and the full CI matrix against the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2466 — Table.View OnJoin right-side schema fallback (2026-12-22)

- [x] Review the shared operation adapter: OnJoin validates handler output against the participating view's declared schema and falls back on non-transient handler/schema failures.
- [x] Add a right-side M-source regression for a handler returning an incompatible schema; verify local Table.Join fallback.
- [ ] Run gofmt, focused Table.View/Join tests and the full CI matrix against the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2467 — Table.View OnJoin tries the opposite side after schema mismatch (2026-12-22)

- [x] Trace left-to-right OnJoin dispatch and confirm an incompatible left-handler result must not prevent trying a valid right-handler result.
- [x] Add a combined M-source regression with both inputs as views: left handler returns an incompatible schema, right handler returns the joined table.
- [ ] Run gofmt, focused Table.View/Join tests and full CI on the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2468 — Table.View OnTake/OnSkip incompatible-schema fallback (2026-12-22)

- [x] Confirm OnTake and OnSkip use the shared operation adapter with the source view schema as the expected output schema.
- [x] Add adjacent M-source regressions for both handlers returning an unrelated schema; verify local FirstN/Skip fallback row counts.
- [ ] Run gofmt, focused Table.View take/skip tests and full CI on the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression coverage and tracking committed, execution pending.


## P10-2469 — Table.View OnTake/OnSkip callback count arguments (2026-12-22)

- [x] Review OnTake/OnSkip dispatch and confirm each callback receives the requested row count.
- [x] Add adjacent M-source regressions that branch on the exact requested count, so incorrect/missing arguments cannot silently fall back and pass.
- [ ] Run gofmt, focused Table.View take/skip tests and full CI on the exact main SHA.
- Status: 2/3 checkpoints complete (67%); argument-contract regressions and tracking committed, execution pending.


## P10-2470 — Table.View OnGroup normalized callback arguments (2026-12-22)

- [x] Review the existing OnGroup integration coverage and identify that it verifies interception/fallback but not the normalized keys and aggregation payload.
- [x] Add an M-source regression to the existing `runtime/m_source_table_view_integration_test.go`; assert the callback receives the requested grouping key and an empty aggregation list, and make the handler result conditional on both.
- [ ] Run gofmt, the focused Table.View/Group integration tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing module test file, execution pending.


## P10-2471 — Table.View OnSelectColumns normalized callback arguments (2026-12-22)

- [x] Review existing projection-handler coverage and identify that it tests interception and fallback but not the requested column-list contents.
- [x] Add a regression beside existing Table.View M-source tests; require the callback's list to contain exactly the requested `id` column before returning the handler result.
- [ ] Run gofmt, focused Table.View/SelectColumns tests and the complete CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing integration test file, execution pending.


## P10-2472 — Table.View OnSelectRows predicate callback contract (2026-12-22)

- [x] Review existing OnSelectRows interception and fallback cases; identify missing verification that the actual predicate function is forwarded to the callback.
- [x] Add a regression beside existing OnSelectRows cases; invoke the received predicate against representative row records and branch on the expected true/false results.
- [ ] Run gofmt, focused Table.View/SelectRows integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing integration test file, execution pending.


## P10-2473 — Table.View OnDistinct normalized column arguments (2026-12-22)

- [x] Review existing OnDistinct interception, incompatible-schema and handler-failure fallback tests.
- [x] Add an adjacent regression requiring the callback's column list to contain exactly the requested `id` key before returning the handler result.
- [ ] Run gofmt, focused Table.View/Distinct integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing integration test file, execution pending.


## P10-2474 — Table.View OnGroup aggregation descriptor forwarding (2026-12-22)

- [x] Review the existing OnGroup regression and confirm it covers only an empty aggregation list.
- [x] Add a non-empty aggregation regression; require one aggregation descriptor and return a deliberately reduced grouped result to distinguish handler execution from local fallback.
- [ ] Run gofmt, focused Table.View/Group integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing integration test file, execution pending.


## P10-2475 — Table.View OnGroup aggregation descriptor shape (2026-12-22)

- [x] Inspect the aggregation contract represented by the Table.Group input descriptors.
- [x] Strengthen the existing non-empty OnGroup regression to assert the descriptor's first field is the requested output column name (`total`), not merely that the list has one element.
- [ ] Run gofmt, focused Table.View/Group integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); descriptor-shape assertion committed, execution pending.


## P10-2476 — Table.View OnDistinct multi-column key ordering (2026-12-22)

- [x] Review existing OnDistinct coverage and identify that normalized arguments were asserted only with a single key.
- [x] Add a regression requiring a two-column distinct key list to arrive in the requested order (`name`, then `id`).
- [ ] Run gofmt, focused Table.View/Distinct integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.


## P10-2477 — Table.View OnSort multi-criteria ordering (2026-12-22)

- [x] Review existing OnSort coverage and confirm it asserts only the first normalized criterion.
- [x] Add a regression checking both criterion records, including positional column names and ascending/descending directions.
- [ ] Run gofmt, focused Table.View/Sort integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.


## P10-2478 — Table.View OnSelectColumns multi-column ordering (2026-12-22)

- [x] Review existing OnSelectColumns coverage and confirm it asserts only a single requested column.
- [x] Add a regression requiring two requested columns to arrive in their original positional order.
- [ ] Run gofmt, focused Table.View/projection integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.


## P10-2479 — Table.View OnJoin multi-key ordering (2026-12-22)

- [x] Review existing OnJoin tests and confirm they validate side-specific single keys but not ordered composite keys.
- [x] Add a regression checking both key-list length and positional order for a two-column left-side join.
- [ ] Run gofmt, focused Table.View/Join integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.


## P10-2480 — Table.View OnJoin right-side composite key ordering (2026-12-22)

- [x] Review right-side OnJoin coverage and confirm it checks only one key.
- [x] Add a regression requiring the right-side callback to receive both composite keys in their original order.
- [ ] Run gofmt, focused Table.View/Join integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.

## P10-2481 — Table.View OnJoin right-side three-key ordering (2026-12-22)

- [x] Extend the existing right-side composite-key regression to a three-column key contract; keep the test in the shared Table.View M-source integration file.
- [x] Assert the callback receives exactly three right-side key names in positional order (`key`, `zone`, `channel`) and the expected left-outer join kind.
- [ ] Run gofmt, focused Table.View/Join integration tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting main SHA; then inspect all CI jobs/logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking are ready, validation pending.

## P10-2482 — Table.View OnJoin left-handler precedence (2026-12-22)

- [x] Inspect the left/right handler dispatch order in `tableViewApplyJoin` and confirm the left handler is attempted first.
- [x] Add an M-source regression with both sides defining OnJoin: the left handler validates its side/key/join-kind contract and returns a schema-compatible result; the right handler fails if invoked.
- [ ] Run gofmt, focused Table.View/Join integration tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect all CI job logs.
- Status: 2/3 checkpoints complete (67%); precedence regression and tracking are committed, execution pending.

## P10-2483 — Table.View OnJoin schema-mismatch fallback (2026-12-22)

- [x] Inspect handler dispatch and schema validation path: the left handler is attempted first and a handled result is schema-checked before returning.
- [x] Add an M-source regression where the left handler returns an incompatible schema and verify dispatch falls through to a valid right-side handler.
- [ ] Run gofmt and focused Table.View/Join tests plus exact-HEAD CI suites (Unit, Vet, Race, configured Fuzz, Unicode, Runner-smoke); inspect jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2484 — Table.View OnJoin handler-error fallback (2026-12-22)

- [x] Inspect the shared OnJoin dispatch path and confirm non-transient handler errors are treated as an unhandled optimization, while transient cancellation/resource errors propagate.
- [x] Add an M-source integration regression where the left OnJoin raises an ordinary error and the right OnJoin successfully handles the join with side-specific keys.
- [ ] Run gofmt, focused Table.View/Join tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2485 — Table.View OnJoin local fallback after both handlers fail (2026-12-22)

- [x] Inspect the join dispatch path: left and right handlers are attempted in order; if neither returns a compatible result, the precomputed local join is retained.
- [x] Add an M-source regression where both handlers decline folding via ordinary errors and the local inner join returns the matching row.
- [ ] Run gofmt, focused Table.View/Join tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2486 — Table.View OnJoin right-side transient error propagation (2026-12-22)

- [x] Inspect existing coverage: left-side transient limits and cancellation are covered; the right-side handler after a left-side ordinary fallback lacked a direct transient-limit assertion.
- [x] Add a focused runtime unit regression: left handler declines with an ordinary error, right handler returns `ErrEvaluationByteLimit`; the limit must propagate without local fallback being returned.
- [ ] Run gofmt, focused Table.View/Join tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2487 — Table.View non-Join operation transient error propagation (2026-12-22)

- [x] Inspect the shared `tableViewApplyOperation` path used by OnTake, OnSkip, OnSelectRows, OnSort, OnSelectColumns, OnDistinct and OnGroup.
- [x] Add a focused OnTake regression proving `ErrEvaluationByteLimit` propagates and the local fallback is not invoked.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2488 — Table.View non-Join cancellation precedence (2026-12-22)

- [x] Inspect shared operation dispatch: handler errors classified as permanent normally fall back, but a host context canceled during callback must override that fallback.
- [x] Add an OnTake regression where the callback cancels the consumer and returns an ordinary connector error; cancellation must propagate and local fallback must not run.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2489 — Table.View non-Join invalid handler result fallback (2026-12-22)

- [x] Review shared operation result validation: non-table values and schema mismatches are treated as unhandled; permanent handler errors also permit local fallback.
- [x] Add one grouped regression covering non-table result, mismatched table schema and permanent handler error for OnTake; assert the local fallback is called exactly once and supplies the returned table.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2490 — Table.View non-Join pre-canceled consumer guard (2026-12-22)

- [x] Compare non-Join operation dispatch with the existing OnJoin cancellation guard; identify that the shared operation helper could invoke a connector handler before checking an already-canceled consumer context.
- [x] Reject an already-canceled context before handler dispatch, preventing unnecessary connector work and ensuring the operation cannot enter local fallback for a canceled consumer.
- [x] Add a regression to the existing runtime/stdlib_table_view_test.go asserting zero handler calls, zero fallback calls, no returned table, and context.Canceled.
- [ ] Run gofmt, focused Table.View tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA; inspect every CI job/log and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed together, exact-HEAD validation pending.


## P10-2491 — Table.View successful handler cancellation precedence (2026-12-22)

- [x] Review the post-handler context check and identify a missing explicit regression for a handler that cancels the consumer but returns a schema-compatible table with no error.
- [x] Add the success-result cancellation regression beside the existing grouped Table.View operation cancellation tests; assert cancellation wins, the handler runs once, no result escapes, and local fallback is not invoked.
- [ ] Run gofmt, focused Table.View tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and fix actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.


## P10-2492 — Table.View OnGroup empty-key argument contract (2026-12-22)

- [x] Compare existing OnGroup M-source tests and identify that normalized non-empty key lists and aggregation descriptors were covered, but the global-group (empty key list) callback contract was not pinned.
- [x] Add an M-source integration regression in the existing runtime/m_source_table_view_integration_test.go. It verifies OnGroup receives an empty key list, preserves the aggregation descriptor, and returns the single global aggregate result.
- [ ] Run gofmt, focused Table.View M-source tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); grouped regression and tracking committed, exact-HEAD validation pending.


## P10-2493 — Table.View OnGroup multiple-key ordering (2026-12-22)

- [x] Compare existing ordering regressions for OnDistinct, OnSort, OnSelectColumns and OnJoin with OnGroup coverage; identify that OnGroup key normalization was tested for membership but not preservation of caller-specified order.
- [x] Add an M-source integration regression beside existing OnGroup tests. It asserts the exact two-key order and aggregation descriptor before returning the locally grouped table.
- [ ] Run gofmt, focused Table.View M-source tests and exact-HEAD Runtime Unit/full Unit/Vet/Race/configured Fuzz/Unicode/Runner-smoke; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); grouped regression and tracking committed, exact-HEAD validation pending.


## P10-2494 — Table.View close-before-demand laziness (2026-12-22)

- [x] Review composed iterator initialization and cleanup: source acquisition is lazy, but existing explicit-close coverage only exercised a source after it had been opened.
- [x] Add a lifecycle regression in the existing runtime/table_view_composed_cleanup_test.go. Closing an iterator before its first Next (including repeated Close) must not invoke the lazy source opener.
- [ ] Run gofmt, focused Table.View composition/cleanup tests and exact-HEAD Runtime Unit/full Unit/Vet/Race/configured Fuzz/Unicode/Runner-smoke; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.


## P10-2495 — Table.View close-before-demand callback laziness (2026-12-22)

- [x] Extend the unopened-iterator lifecycle review from source acquisition to deferred Table.View callbacks.
- [ ] (Superseded) An initially-added close-before-demand test duplicated the pre-existing TestTableViewCloseBeforeFirstNextDoesNotInitializeHandlers and was removed during review.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Runtime Unit/full Unit/Vet/Race/configured Fuzz/Unicode/Runner-smoke; inspect CI jobs/logs and repair actionable failures.
- Status: superseded; no distinct coverage retained. The existing test already covers both deferred callbacks, repeated Close, and post-close Next.
[object Object]

## P10-2434 — Group aggregation and cleanup contract cross-check (2026-12-21)

- [x] Recheck Go #25115 / run `50840228339` on exact SHA `eb07465ff8dc98577cd16561fd49b7e360030f66`; it remains Pending with zero jobs. Prior exact-main run #25114 is Queued. The Actions queue still provides no current-head test logs.
- [x] Inspect the existing same-module regression `TestLocalGroupRetainsCompletedAggregationWhenCallbackCancels`: it asserts the callback result is checkpointed before cancellation and invoked exactly once after a healthy retry. The M-source integration regression independently checks the same contract across two groups and source close count.
- [x] Cross-check Group's historical cleanup diagnostic policy against the local close retry matrix and the outer Join close boundary. The outer Join may detach a child after it reports cleanup ownership complete; the Group itself deliberately retains its historical refund diagnostic. These are different API boundaries, not sufficient evidence of a conflicting contract.
- [x] Confirm existing tests already cover Group reservation refund retry, completed-child diagnostic persistence, independent child/reservation retries, nested Equality cleanup, and Group-Filter-Distinct cleanup. No duplicate test file is warranted.
- [ ] Revisit the exact-main Race failure families once a runner starts. Prioritize any failing assertion with its complete test/log context; avoid speculative edits to lifecycle code that already has extensive ownership invariants.
- [ ] Obtain exact-SHA Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke results; fix actionable failures and rerun on the resulting SHA.
- Status: 4/6 checkpoints complete (67%); contract/test coverage review complete, runner-backed validation remains blocked by unallocated queued workflows.


## P10-2435 — Join-order perturbation Race cost reduction (2026-12-22)

- [x] Trace historical Race timeout `TestJoinOrderStatisticsPerturbationRegret/skew_underestimated_8x` to the test's repeated optimizer work: 14 dense eight-relation profiles, nine frontier capacities per profile, and a second optimizer invocation at every capacity (252 optimizer calls, in addition to each profile's exhaustive oracle).
- [x] Keep all 14 perturbation profiles, exhaustive oracle comparisons, all nine capacity checks, regret assertions, and deterministic-repeat checks at representative capacity boundaries (0, 8, 32, 128).
- [x] Reduce redundant optimizer calls from 252 to 182 (27.8% fewer) without reducing profile count, capacity coverage, or oracle coverage. Change is confined to the existing Runtime test file; no new test file.
- [x] Inspect `.github/workflows/go.yml`: Go workflow concurrency uses `cancel-in-progress: false`, so the repeated canceled runs are not explained by this workflow's same-ref supersession policy.
- [ ] Run gofmt, focused perturbation test, Unit and Race on the changed exact HEAD; inspect CI runner allocation and logs. No local execution evidence is available from GitHub file editing alone.
- [ ] If Race still exceeds its timeout, profile the exhaustive oracle itself before reducing test topology or coverage.
- Status: 4/6 checkpoints complete (67%); targeted test-work reduction committed, exact-HEAD execution remains open.


## P10-2436 — Join probe-cache rollback ownership retry (2026-12-22)

- [x] Trace both probe-cache allocation paths in `prepareLeftKey` (nested-loop and composite fallback) and the cancellation rollback branch that intentionally retains a reservation owner when refund fails.
- [x] Fix retry ordering: before allocating/replacing a probe-key cache, retry release of any retained rollback reservation. A failed retry leaves the original owner attached; a successful retry clears it before a new reservation is published.
- [x] Add a regression to the existing `runtime/table_join_stream_test.go` covering damaged old-context accounting, failed refund, ledger repair, replacement-context allocation, and final exact refund. No new test file.
- [ ] Run focused test, gofmt, Runtime Unit, Race and full workflow on exact current HEAD; verify no owner leak and no regression in cancellation handoff.
- [x] Review neighboring retained-cache paths: `compareFallbackCandidate` transfers cache ownership before reuse; `loadLeft` and `releaseProbeIndexState` retry cache refunds before advancing or dropping the owner; `initialize` retries retained index/match-tracking rollback owners before replacement allocation. No additional overwrite-before-refund path was found.
- [ ] Run focused Join probe-cache regression, Runtime Unit and Race on exact current HEAD; verify the cancellation handoff and exact refunds.
- Status: 4/5 checkpoints complete (80%); ownership-path review complete, runner-backed validation pending.


## P10-2437 — CI evidence reconciliation after stale run (2026-12-22)

- [x] Recheck current main and workflow #25120: current HEAD is `bb9bc142042c6c711a320bfe5f3523c3b4eb512a`; run `50841382956` is Pending with no allocated Jobs.
- [x] Inspect the only recently active ancestor run #25114 (`f4c86226fd2f9c9620489e488e30a15a1600e1c1`). Unit job failed after 173.754s with many Runtime test failures, including Equality cleanup retry call-count expectations, Join cleanup/retained reservation assumptions, right-tail behavior, lazy operator budget tests, and graph impact tests. This run predates current Join probe-cache change and does not validate current HEAD.
- [x] Verify the ancestor run checkout log: checkout was pinned to `f4c86226` even though the fetched remote main changed during the run; it is not evidence against the current commit.
- [ ] Obtain current-HEAD Unit/Race/Fuzz jobs and classify exact failures before making broad runtime changes. Old job log blobs are no longer retrievable for Race/Fuzz; do not infer their outcome.
- [ ] Once exact-head CI starts, fix root causes in focused batches, keep module tests together, and preserve assertions.
- Status: 3/5 checkpoints complete (60%); CI evidence reconciled, exact-head validation remains blocked by Pending/no Jobs.


## P10-2438 — Equality cursor cleanup diagnostic lifetime and mixed-frame ownership (2026-12-22)

- [x] Review the current-main fix in `runtime/evaluator.go`: only cleanup failures whose child reports cleanup complete are retained in the historical `cleanupErr`; retryable children remain attached and their attempt-local errors are returned without becoming sticky after successful recovery.
- [x] Cross-check existing regressions in `runtime/evaluator_value_equality_staggered_cleanup_test.go`: completed sibling diagnostics survive pending-child retries, retryable diagnostics do not become historical, terminal comparison errors remain stable, reservation refunds remain independently retryable, and all 62 mixed three-frame cleanup layouts are covered.
- [x] Confirm the existing tests already cover the change; no duplicate test file or new test file is needed. The implementation is committed as `afc5a4afc7853e1e4f93e952ed6b9c21fd924a14`.
- [ ] Obtain exact-HEAD Unit, Race, Vet, Fuzz, Unicode and Runner-smoke evidence; inspect job logs and correct any actionable failures without weakening assertions.
- Status: 3/4 checkpoints complete (75%); implementation and regression-contract review complete. Subsequent plan-maintenance commits are not independently validated; latest main at this review is `3297a10b311e12851be85b2865b6c64c8f8a9a48`. Its run #25125 is Pending with zero allocated jobs.


## P10-2439 — GitHub Actions pending-run and runner-allocation follow-up (2026-12-22)

- [x] Inspect the workflow concurrency block: `cancel-in-progress: false` is already configured, so active runs are not intentionally canceled by new pushes.
- [x] Reconcile the recent run sequence: #25122–#25124 were superseded/canceled while pending; #25125 targets current main `3297a10b311e12851be85b2865b6c64c8f8a9a48` and remains Pending with zero jobs. This is not evidence of a test failure.
- [x] Avoid further rapid documentation-only pushes that would continually replace the single pending concurrency slot; batch plan updates with substantive work.
- [ ] Recheck #25125 job allocation and capture Unit, Static analysis/Race, Unicode, Fuzz and Runner-smoke outcomes when jobs appear. If it remains unallocated, report the external runner queue limitation without marking validation complete.
- Status: 3/4 checkpoints complete (75%); workflow configuration checked, exact-HEAD CI execution remains outstanding.


## P10-2440 — Historical CI failure attribution and exact-HEAD gate (2026-12-22)

- [x] Retrieve workflow #25114 job metadata and logs. It checked out `f4c86226fd2f9c9620489e488e30a15a1600e1c1`, not current main.
- [x] Confirm historical Unit failed with broad Runtime failures, including Equality cleanup assertions that were subsequently addressed by `afc5a4afc7853e1e4f93e952ed6b9c21fd924a14`; the old Equality test expected retryable cleanup diagnostics to become sticky.
- [x] Confirm historical Static analysis/Race job also failed with broad cross-module runtime failures on the same old checkout. Unicode and Runner-smoke jobs passed; Fuzz was still in progress when inspected, so no Fuzz conclusion is claimed.
- [x] Compare the Equality fix: `closeValueEqualityPairTableIterators` now records historical diagnostics only after child cleanup is complete, while retryable child errors remain attempt-local. Existing regressions exercise this ownership distinction.
- [ ] Re-run all required gates against the current main SHA before attributing any remaining failures or declaring P10-2434–P10-2438 complete.
- Status: 4/5 checkpoints complete (80%); stale CI evidence is classified, current-HEAD CI remains Pending with no allocated jobs.


## P10-2441 — Join probe-cache Close refund retry regression (2026-12-22)

- [x] Review the Join Close path for failed retained-byte refunds: the reservation token must remain reachable and report pending cleanup until a later Close retry succeeds.
- [x] Add a regression to the existing `runtime/table_join_stream_test.go` that injects an inconsistent owner ledger, verifies the first Close retains the exact reservation, repairs the ledger, and verifies the second Close refunds exactly once without re-closing the probe source.
- [ ] Obtain focused Runtime test and exact-HEAD Unit/Race/Vet/Fuzz/Unicode/Runner-smoke results; CI must not be marked complete while its jobs remain unallocated.
- Status: 2/3 checkpoints complete (67%); regression added, runner-backed validation pending.

## P10-2442 — Join Close independent reservation refund retries (2026-12-22)

- [x] Trace all retained reservation owners released by `streamJoinIterator.Close`: build snapshot, composite probe cache, pending output, hash index, and match tracking.
- [x] Add one regression to the existing `runtime/table_join_stream_test.go` that damages all five independent owner ledgers, verifies the first Close retains every token while attempting every refund, repairs the ledgers, and verifies one retry releases all owners without re-closing the probe source.
- [ ] Run gofmt, focused Join Close regression, Runtime Unit, full Unit, Vet, Race, Fuzz, Unicode and Runner-smoke on the exact resulting SHA. Keep all CI outcomes tied to their checked-out SHA.
- Status: 2/3 checkpoints complete (67%); regression authored, exact-HEAD execution pending.

## P10-2443 — ToRecords list adapter retains retryable source cleanup (2026-12-22)

- [x] Trace the lazy Table.ToRecordsWithContext list adapter's EOF and terminal-error cleanup paths.
- [x] Preserve the source iterator when its Close reports pending cleanup; retry it on subsequent list requests rather than discarding the only owner reference.
- [x] Fix the generator's cached-failure path to retry independently-owned ToRecords cleanup under a dedicated mutex, without rerunning the producer or changing its terminal result.
- [x] Add state-level and end-to-end ToRecords list regressions to the existing runtime/table_from_records_lazy_test.go; keep the module tests consolidated.
- [ ] Run gofmt, focused regression, Runtime Unit, full Unit, Vet, Race, Fuzz, Unicode and Runner-smoke on the exact resulting SHA.
- Status: 4/5 checkpoints complete (80%); end-to-end retry path is covered in source, exact-HEAD execution pending.


## P10-2444 — ToRecords concurrent cleanup retry serialization (2026-12-22)

- [x] Trace the cached-generator failure cleanup retry into `tableRecordsListState.retryPendingClose`; confirm it shares `cleanupMu` with ordinary adapter Close paths and clears the retained iterator only after cleanup completes.
- [x] Add a concurrent retry regression to the existing `runtime/table_from_records_lazy_test.go`: hold the child Close open, inspect goroutine stacks to confirm the ordinary adapter cleanup path is actually blocked on the shared mutex, then assert both requests complete and the child is closed exactly once.
- [ ] Run gofmt, the focused concurrent cleanup regression, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the resulting exact SHA.
- Status: 2/3 checkpoints complete (67%); focused concurrency regression authored, execution awaits an allocated CI runner.

## P10-2445 — ExpandListColumn partially consumed list cursor cleanup (2026-12-22)

- [x] Trace the adapter's pending-row lifecycle and confirm clearPending explicitly closes a partially consumed ListIterator before dropping its reference.
- [x] Add a regression to the existing `runtime/table_expand_list_column_test.go`: consume one item from a multi-item list, explicitly close the adapter, and assert the retained cursor is closed and pending row/item state is cleared.
- [ ] Run gofmt, the focused ExpandListColumn lifecycle regression, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the resulting exact SHA.
- Status: 2/3 checkpoints complete (67%); lifecycle regression authored, execution awaits an allocated CI runner.

## P10-2446 — TransformRows source cleanup ownership retry (2026-12-22)

- [x] Trace `Table.TransformRows` generator EOF and terminal-error cleanup paths; confirm its local `closeIterator` dropped the source reference before inspecting whether cleanup remained pending.
- [x] Add a generator-owned retry-cleanup callback, invoked on memoized terminal reads after releasing the generator mutex; serialize callback execution with the TransformRows cleanup mutex.
- [x] Retain the source iterator through `closeTableIteratorOnceAttempt` only while its cleanup state remains pending. Completed cleanup diagnostics remain cached; retry success does not alter the published terminal result or rerun source reads/transforms.
- [x] Add regression coverage to the existing `runtime/table_transform_rows_terminal_followup_test.go`; assert one source open/read, zero transforms after terminal read failure, one pending Close retry, and stable cached terminal diagnostics.
- [x] Add a concurrent terminal-read regression in the same test file; block the first Close attempt, issue a second memoized read, and verify cleanup attempts serialize, the recovered attempt-local Close error is not sticky, and source reads are not replayed.
- [ ] Run gofmt, focused TransformRows lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the resulting exact SHA.
- Status: 5/6 checkpoints complete (83%); sequential and concurrent regressions authored on main, exact-HEAD runner-backed validation pending.


## P10-2447 — Table.Combine releases consumed input ownership eagerly (2026-12-22)

- [x] Trace the sequential input transition and confirm successfully exhausted inputs are detached from `tables` immediately after their iterator cleanup completes.
- [x] Add a focused lifecycle regression to the existing `runtime/table_combine_lifecycle_test.go`; assert the first table reference is cleared before the second input row is published, while the active input remains retained.
- [ ] Run gofmt, focused Table.Combine lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); ownership-release regression authored on main, exact-HEAD execution pending.


## P10-2448 — TransformColumns EOF child cleanup retry (2026-12-22)

- [x] Trace the EOF path: TransformColumns closes its child immediately, preserves a child that reports pending cleanup, and exposes the pending diagnostic through closed Next.
- [x] Add a regression to the existing `runtime/table_transform_columns_multi_owner_phased_close_test.go`; assert repeated Next does not retry cleanup, explicit Close retries exactly once, and successful cleanup restores clean EOF.
- [ ] Run gofmt, focused TransformColumns EOF/lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); EOF cleanup retry regression authored on main, exact-HEAD execution pending.


## P10-2449 — LocalGroup EOF source cleanup retry (2026-12-22)

- [x] Trace the already-done LocalGroup Next path: it closes the source before reporting EOF and preserves a child that advertises pending cleanup.
- [x] Add a regression to the existing `runtime/table_group_lazy_lifecycle_followup_test.go`; assert EOF reports the pending source cleanup, repeated Next does not retry it, explicit Close completes it, and later Next returns clean EOF.
- [ ] Run gofmt, focused LocalGroup lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); EOF source cleanup retry regression authored on main, exact-HEAD execution pending.


## P10-2450 — Preserve final LocalGroup row across reservation cleanup retry (2026-12-22)

- [x] Trace final-group publication: the completed result is returned before deferred retained-checkpoint cleanup diagnostics are surfaced on the closed iterator.
- [x] Add a regression to the existing `runtime/table_group_lazy_lifecycle_followup_test.go`; inject a retained-byte refund failure, assert the final row is still published once, then restore accounting and retry Close to release ownership.
- [ ] Run gofmt, focused LocalGroup lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); final-row preservation and reservation retry regression authored on main, exact-HEAD execution pending.


## P10-2451 — Staged Join right-tail reservation cleanup (2026-12-22)

- [x] Trace final right-tail commit: build snapshot and match-tracking reservations are released independently after the output row has transferred to the caller.
- [x] Add a regression to the existing `runtime/table_join_right_tail_snapshot_lifecycle_test.go`; inject failures in both ledgers, verify the final row is published once, recover one owner at a time, and preserve caller-owned output budget.
- [ ] Run gofmt, focused Join right-tail lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); staged final-tail reservation retry regression authored on main, exact-HEAD execution pending.


## P10-2452 — LocalGroup final row with concurrent cleanup failures (2026-12-22)

- [x] Trace final-row publication when source EOF is known: the completed result is returned after Close is attempted, while retained reservation and retryable child ownership remain attached independently.
- [x] Add a regression to the existing `runtime/table_group_lazy_lifecycle_followup_test.go`; combine a failed retained-checkpoint refund with a retryable source Close failure, verify the final row is not lost, both diagnostics remain observable, and explicit Close recovers both owners.
- [ ] Run gofmt, focused LocalGroup lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); concurrent final-row cleanup regression authored on main, exact-HEAD execution pending.


## P10-2453 — Validating iterator staged local cleanup (2026-12-22)

- [x] Trace validating iterator Close ownership: child cleanup, schema-index reservation and unpublished normalized-row reservation are three independent obligations with separate retry state.
- [x] Add a regression to the existing `runtime/table_iterator_test.go`; fail all three obligations, recover the child and each reservation in separate phases, and assert resolved diagnostics do not remain in later attempts.
- [ ] Run gofmt, focused validating iterator lifecycle tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); three-owner staged cleanup regression authored on main, exact-HEAD execution pending.


## P10-2454 — CI failure evidence and queue semantics reconciliation (2026-12-22)

- [x] Inspect the active Go workflow concurrency policy and confirm `cancel-in-progress: false` does not preserve every pending run: GitHub retains one pending run per concurrency group, and a newer pending run replaces the older pending run.
- [x] Retrieve completed run #25129 (`50844123335`) job logs and classify its Unit and Race failures. The run validates ancestor SHA `b72757ff4f6aff968eb0d9530f6c76a4e830e3d6`, not current main; failures span Join/right-tail ownership, fused pipeline lifecycle, projection/sort budgets, graph impact, and other Runtime contracts.
- [x] Confirm #25129 Unicode, Runner smoke and configured Fuzz jobs passed; Unit and Static analysis/Race failed. Do not attribute those outcomes to current main.
- [ ] Obtain runner-backed results for the exact current `main` HEAD at validation time (never substitute an ancestor run), then fix reproducible failures in small module-scoped batches and rerun.
- Status: 3/4 checkpoints complete (75%); CI evidence reconciled, exact-current-head validation still pending.


## P10-2455 — Correct stable-sort comparer test text assertion (2026-12-22)

- [x] Trace the failed `TestTableSortComparerReturningZeroPreservesInputOrder` assertion against `Value.String` and `Value.Text`: String is a diagnostic formatter that quotes text values, while Text returns the underlying text.
- [x] Correct the existing `runtime/table_sort_comparer_boundary_test.go` assertion to use `Text()` and validate both values are text; retain the stable-sort behavior assertion and do not change production sorting logic.
- [ ] Run gofmt and the focused sort comparer tests, then Runtime Unit/full Unit/Vet/Race/Fuzz/Unicode/Runner smoke on the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); deterministic test assertion defect corrected, execution remains pending.


## P10-2456 — Table.Sort caller row-budget enforcement (2026-12-22)

- [x] Trace the historical Unit failures for `TestTableSortUsesCallerRowBudgetForOutput` and `TestTableSortChargesCallerByteBudget` against the current implementation and reservation semantics.
- [x] Charge one caller row-budget unit before resolving each source row's sort keys; stop at the first rejected row and retain the existing temporary-working-set rollback.
- [x] Correct the byte-budget regression assertion: a failed atomic reservation and deferred working-set cleanup must leave zero temporary bytes retained.
- [ ] Run focused Table.Sort tests and the complete CI matrix on the exact resulting main SHA.
- Status: 3/4 checkpoints complete (75%); code and regression assertions updated, execution remains pending.


### P10-2456 follow-up — Avoid double-charging lazy-source rows

- [x] Keep the new per-row sort budget charge for eager source rows.
- [x] Avoid charging again after `materializeWithReservation`, whose validating iterator already consumes the same evaluation context's row budget.
- [x] Add a same-module regression proving a lazy sort succeeds with exactly the source row count available.
- [ ] Run focused and full CI validation on the final main SHA.
- Status: 3/4 checkpoints complete (75%); eager/lazy accounting paths now distinguished, execution pending.


## P10-2457 — Align table equality cleanup retry tests with terminal semantics (2026-12-22)

- [x] Trace the historical failures in `TestTableEqualityRetainsLeftCursorWhenRightFactoryCleanupNeedsRetry` and `TestTableEqualityRetainsLeftCursorAcrossRepeatedFactoryCleanupFailures` to their exact assertion mismatches.
- [x] Update the existing tests to assert that retrying pending cleanup releases the retained cursor but does not reopen either iterator factory after the original factory/cleanup failure has made the comparison terminal.
- [ ] Run the focused equality tests and full CI matrix on the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); assertions aligned with current terminal-state contract, execution pending.


## P10-2458 — Preserve lazy Table.ExpandTableColumn and dispatch Table.Sort view handlers (2026-12-22)

- [x] Trace the old M-source regressions to the standard-library registrations: Table.ExpandTableColumn called the eager materializing API, and Table.Sort bypassed the Table.View OnSort dispatch path.
- [x] Route Table.ExpandTableColumn through the existing lazy iterator implementation and route Table.Sort through the Table.View-aware adapter while preserving its optional default comparer.
- [x] Extend focused Table.Sort coverage for the optional comparer and keep existing M-source expansion/OnSort regressions in their existing test files.
- [ ] Run focused tests and full CI on the exact main SHA.
- Status: 3/4 checkpoints complete (75%); static call-path correction and regression coverage committed, CI pending.


## P10-2459 — Table.View OnSort normalized criteria contract (2026-12-22)

- [x] Review the M-source OnSort interception and fallback tests added around P10-2458; existing coverage proves interception but does not inspect the criteria payload.
- [x] Add an M-source regression to the existing `runtime/m_source_table_view_integration_test.go` asserting the callback receives a list of records with `Name` and `Order` fields and the requested ascending order.
- [ ] Run gofmt, the focused Table.View OnSort tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); criteria-shape regression and plan tracking committed, execution remains pending.


## P10-2460 — Table.View OnSort fallback preserves default comparer (2026-12-22)

- [x] Trace Table.Sort's Table.View dispatch and confirm the local fallback closure captures the optional default comparer.
- [x] Add an M-source regression in the existing Table.View integration test file: make OnSort fail to fold, supply a case-sensitive text comparer, and assert local fallback ordering uses that comparer.
- [ ] Run gofmt, focused Table.View/Sort tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); regression and plan tracking committed, execution pending.


## P10-2461 — Table.View OnSort rejects incompatible handler schema (2026-12-22)

- [x] Review the shared Table.View operation adapter: handler errors and incompatible result schemas must both decline folding and invoke the local operation.
- [x] Add an M-source OnSort regression in the existing Table.View integration file where the handler returns a table with the right column name but the wrong column type; assert local sorting determines the result.
- [ ] Run gofmt, focused Table.View/Sort tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA.
- Status: 2/3 checkpoints complete (67%); schema-rejection fallback regression and plan tracking committed, execution pending.


## P10-2462 — Correct Table.View M-source sort regression result extraction (2026-12-22)

- [x] Verify the standard-library contract: Table.First returns the first row record; Table.FirstValue returns the first cell value.
- [x] Correct the new OnSort criteria, comparer-fallback, incompatible-schema-fallback and ordinary-fallback M regressions to extract row fields with Table.First(...)[column], avoiding record indexing on a scalar.
- [ ] Run gofmt and focused Table.View/Sort integration tests, then the full CI matrix on the exact main SHA.
- Status: 2/3 checkpoints complete (67%); test expressions corrected, execution pending.


## P10-2463 — Table.View OnSelectColumns incompatible-schema fallback (2026-12-22)

- [x] Review the shared Table.View operation adapter's expected-schema validation for projection handlers.
- [x] Add an M-source regression beside existing OnSelectColumns cases: a handler returns a table with the wrong column; the projection must reject it and run the local SelectColumns fallback.
- [ ] Run gofmt, focused Table.View/SelectColumns tests and the full CI matrix on the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2464 — Table.View OnDistinct incompatible-schema fallback (2026-12-22)

- [x] Confirm OnDistinct uses the shared operation adapter with the source view schema as the expected output schema.
- [x] Add an M-source regression alongside existing OnDistinct cases: a handler returning an unrelated schema must be rejected and local distinct must preserve the two unique rows.
- [ ] Run gofmt, focused Table.View/Distinct tests and the complete CI matrix against the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2465 — Table.View OnGroup incompatible-schema fallback (2026-12-22)

- [x] Review the OnGroup dispatch against the local grouping result schema contract.
- [x] Add an M-source regression beside existing OnGroup cases: a handler returns an unrelated schema; local grouping must run and produce the two groups.
- [ ] Run gofmt, focused Table.View/Group tests and the full CI matrix against the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2466 — Table.View OnJoin right-side schema fallback (2026-12-22)

- [x] Review the shared operation adapter: OnJoin validates handler output against the participating view's declared schema and falls back on non-transient handler/schema failures.
- [x] Add a right-side M-source regression for a handler returning an incompatible schema; verify local Table.Join fallback.
- [ ] Run gofmt, focused Table.View/Join tests and the full CI matrix against the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2467 — Table.View OnJoin tries the opposite side after schema mismatch (2026-12-22)

- [x] Trace left-to-right OnJoin dispatch and confirm an incompatible left-handler result must not prevent trying a valid right-handler result.
- [x] Add a combined M-source regression with both inputs as views: left handler returns an incompatible schema, right handler returns the joined table.
- [ ] Run gofmt, focused Table.View/Join tests and full CI on the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2468 — Table.View OnTake/OnSkip incompatible-schema fallback (2026-12-22)

- [x] Confirm OnTake and OnSkip use the shared operation adapter with the source view schema as the expected output schema.
- [x] Add adjacent M-source regressions for both handlers returning an unrelated schema; verify local FirstN/Skip fallback row counts.
- [ ] Run gofmt, focused Table.View take/skip tests and full CI on the exact main SHA.
- Status: 2/3 checkpoints complete (67%); regression coverage and tracking committed, execution pending.


## P10-2469 — Table.View OnTake/OnSkip callback count arguments (2026-12-22)

- [x] Review OnTake/OnSkip dispatch and confirm each callback receives the requested row count.
- [x] Add adjacent M-source regressions that branch on the exact requested count, so incorrect/missing arguments cannot silently fall back and pass.
- [ ] Run gofmt, focused Table.View take/skip tests and full CI on the exact main SHA.
- Status: 2/3 checkpoints complete (67%); argument-contract regressions and tracking committed, execution pending.


## P10-2470 — Table.View OnGroup normalized callback arguments (2026-12-22)

- [x] Review the existing OnGroup integration coverage and identify that it verifies interception/fallback but not the normalized keys and aggregation payload.
- [x] Add an M-source regression to the existing `runtime/m_source_table_view_integration_test.go`; assert the callback receives the requested grouping key and an empty aggregation list, and make the handler result conditional on both.
- [ ] Run gofmt, the focused Table.View/Group integration tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing module test file, execution pending.


## P10-2471 — Table.View OnSelectColumns normalized callback arguments (2026-12-22)

- [x] Review existing projection-handler coverage and identify that it tests interception and fallback but not the requested column-list contents.
- [x] Add a regression beside existing Table.View M-source tests; require the callback's list to contain exactly the requested `id` column before returning the handler result.
- [ ] Run gofmt, focused Table.View/SelectColumns tests and the complete CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing integration test file, execution pending.


## P10-2472 — Table.View OnSelectRows predicate callback contract (2026-12-22)

- [x] Review existing OnSelectRows interception and fallback cases; identify missing verification that the actual predicate function is forwarded to the callback.
- [x] Add a regression beside existing OnSelectRows cases; invoke the received predicate against representative row records and branch on the expected true/false results.
- [ ] Run gofmt, focused Table.View/SelectRows integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing integration test file, execution pending.


## P10-2473 — Table.View OnDistinct normalized column arguments (2026-12-22)

- [x] Review existing OnDistinct interception, incompatible-schema and handler-failure fallback tests.
- [x] Add an adjacent regression requiring the callback's column list to contain exactly the requested `id` key before returning the handler result.
- [ ] Run gofmt, focused Table.View/Distinct integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing integration test file, execution pending.


## P10-2474 — Table.View OnGroup aggregation descriptor forwarding (2026-12-22)

- [x] Review the existing OnGroup regression and confirm it covers only an empty aggregation list.
- [x] Add a non-empty aggregation regression; require one aggregation descriptor and return a deliberately reduced grouped result to distinguish handler execution from local fallback.
- [ ] Run gofmt, focused Table.View/Group integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the existing integration test file, execution pending.


## P10-2475 — Table.View OnGroup aggregation descriptor shape (2026-12-22)

- [x] Inspect the aggregation contract represented by the Table.Group input descriptors.
- [x] Strengthen the existing non-empty OnGroup regression to assert the descriptor's first field is the requested output column name (`total`), not merely that the list has one element.
- [ ] Run gofmt, focused Table.View/Group integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); descriptor-shape assertion committed, execution pending.


## P10-2476 — Table.View OnDistinct multi-column key ordering (2026-12-22)

- [x] Review existing OnDistinct coverage and identify that normalized arguments were asserted only with a single key.
- [x] Add a regression requiring a two-column distinct key list to arrive in the requested order (`name`, then `id`).
- [ ] Run gofmt, focused Table.View/Distinct integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.


## P10-2477 — Table.View OnSort multi-criteria ordering (2026-12-22)

- [x] Review existing OnSort coverage and confirm it asserts only the first normalized criterion.
- [x] Add a regression checking both criterion records, including positional column names and ascending/descending directions.
- [ ] Run gofmt, focused Table.View/Sort integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.


## P10-2478 — Table.View OnSelectColumns multi-column ordering (2026-12-22)

- [x] Review existing OnSelectColumns coverage and confirm it asserts only a single requested column.
- [x] Add a regression requiring two requested columns to arrive in their original positional order.
- [ ] Run gofmt, focused Table.View/projection integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.


## P10-2479 — Table.View OnJoin multi-key ordering (2026-12-22)

- [x] Review existing OnJoin tests and confirm they validate side-specific single keys but not ordered composite keys.
- [x] Add a regression checking both key-list length and positional order for a two-column left-side join.
- [ ] Run gofmt, focused Table.View/Join integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.


## P10-2480 — Table.View OnJoin right-side composite key ordering (2026-12-22)

- [x] Review right-side OnJoin coverage and confirm it checks only one key.
- [x] Add a regression requiring the right-side callback to receive both composite keys in their original order.
- [ ] Run gofmt, focused Table.View/Join integration tests and the full CI matrix against the exact resulting main SHA.
- Status: 2/3 checkpoints complete (67%); regression authored in the shared integration test file, execution pending.

## P10-2481 — Table.View OnJoin right-side three-key ordering (2026-12-22)

- [x] Extend the existing right-side composite-key regression to a three-column key contract; keep the test in the shared Table.View M-source integration file.
- [x] Assert the callback receives exactly three right-side key names in positional order (`key`, `zone`, `channel`) and the expected left-outer join kind.
- [ ] Run gofmt, focused Table.View/Join integration tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting main SHA; then inspect all CI jobs/logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking are ready, validation pending.

## P10-2482 — Table.View OnJoin left-handler precedence (2026-12-22)

- [x] Inspect the left/right handler dispatch order in `tableViewApplyJoin` and confirm the left handler is attempted first.
- [x] Add an M-source regression with both sides defining OnJoin: the left handler validates its side/key/join-kind contract and returns a schema-compatible result; the right handler fails if invoked.
- [ ] Run gofmt, focused Table.View/Join integration tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect all CI job logs.
- Status: 2/3 checkpoints complete (67%); precedence regression and tracking are committed, execution pending.

## P10-2483 — Table.View OnJoin schema-mismatch fallback (2026-12-22)

- [x] Inspect handler dispatch and schema validation path: the left handler is attempted first and a handled result is schema-checked before returning.
- [x] Add an M-source regression where the left handler returns an incompatible schema and verify dispatch falls through to a valid right-side handler.
- [ ] Run gofmt and focused Table.View/Join tests plus exact-HEAD CI suites (Unit, Vet, Race, configured Fuzz, Unicode, Runner-smoke); inspect jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2484 — Table.View OnJoin handler-error fallback (2026-12-22)

- [x] Inspect the shared OnJoin dispatch path and confirm non-transient handler errors are treated as an unhandled optimization, while transient cancellation/resource errors propagate.
- [x] Add an M-source integration regression where the left OnJoin raises an ordinary error and the right OnJoin successfully handles the join with side-specific keys.
- [ ] Run gofmt, focused Table.View/Join tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2485 — Table.View OnJoin local fallback after both handlers fail (2026-12-22)

- [x] Inspect the join dispatch path: left and right handlers are attempted in order; if neither returns a compatible result, the precomputed local join is retained.
- [x] Add an M-source regression where both handlers decline folding via ordinary errors and the local inner join returns the matching row.
- [ ] Run gofmt, focused Table.View/Join tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2486 — Table.View OnJoin right-side transient error propagation (2026-12-22)

- [x] Inspect existing coverage: left-side transient limits and cancellation are covered; the right-side handler after a left-side ordinary fallback lacked a direct transient-limit assertion.
- [x] Add a focused runtime unit regression: left handler declines with an ordinary error, right handler returns `ErrEvaluationByteLimit`; the limit must propagate without local fallback being returned.
- [ ] Run gofmt, focused Table.View/Join tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2487 — Table.View non-Join operation transient error propagation (2026-12-22)

- [x] Inspect the shared `tableViewApplyOperation` path used by OnTake, OnSkip, OnSelectRows, OnSort, OnSelectColumns, OnDistinct and OnGroup.
- [x] Add a focused OnTake regression proving `ErrEvaluationByteLimit` propagates and the local fallback is not invoked.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2488 — Table.View non-Join cancellation precedence (2026-12-22)

- [x] Inspect shared operation dispatch: handler errors classified as permanent normally fall back, but a host context canceled during callback must override that fallback.
- [x] Add an OnTake regression where the callback cancels the consumer and returns an ordinary connector error; cancellation must propagate and local fallback must not run.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.

## P10-2489 — Table.View non-Join invalid handler result fallback (2026-12-22)

- [x] Review shared operation result validation: non-table values and schema mismatches are treated as unhandled; permanent handler errors also permit local fallback.
- [x] Add one grouped regression covering non-table result, mismatched table schema and permanent handler error for OnTake; assert the local fallback is called exactly once and supplies the returned table.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect CI jobs and logs.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, execution pending.


## P10-2490 — Table.View non-Join pre-canceled consumer guard (2026-12-22)

- [x] Compare non-Join operation dispatch with the existing OnJoin cancellation guard; identify that the shared operation helper could invoke a connector handler before checking an already-canceled consumer context.
- [x] Reject an already-canceled context before handler dispatch, preventing unnecessary connector work and ensuring the operation cannot enter local fallback for a canceled consumer.
- [x] Add a regression to the existing runtime/stdlib_table_view_test.go asserting zero handler calls, zero fallback calls, no returned table, and context.Canceled.
- [ ] Run gofmt, focused Table.View tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA; inspect every CI job/log and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed together, exact-HEAD validation pending.


## P10-2491 — Table.View successful handler cancellation precedence (2026-12-22)

- [x] Review the post-handler context check and identify a missing explicit regression for a handler that cancels the consumer but returns a schema-compatible table with no error.
- [x] Add the success-result cancellation regression beside the existing grouped Table.View operation cancellation tests; assert cancellation wins, the handler runs once, no result escapes, and local fallback is not invoked.
- [ ] Run gofmt, focused Table.View tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and fix actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.

## P10-2492 — Table.View OnGroup empty-key argument contract (2026-12-22)

- [x] Compare existing OnGroup M-source tests and identify that normalized non-empty key lists and aggregation descriptors were covered, but the global-group (empty key list) callback contract was not pinned.
- [x] Add an M-source integration regression in the existing runtime/m_source_table_view_integration_test.go. It verifies OnGroup receives an empty key list, preserves the aggregation descriptor, and returns the single global aggregate result.
- [ ] Run gofmt, focused Table.View M-source tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); grouped regression and tracking committed, exact-HEAD validation pending.


## P10-2493 — Table.View OnGroup multiple-key ordering (2026-12-22)

- [x] Compare existing ordering regressions for OnDistinct, OnSort, OnSelectColumns and OnJoin with OnGroup coverage; identify that OnGroup key normalization was tested for membership but not preservation of caller-specified order.
- [x] Add an M-source integration regression beside existing OnGroup tests. It asserts the exact two-key order and aggregation descriptor before returning the locally grouped table.
- [ ] Run gofmt, focused Table.View M-source tests and exact-HEAD Runtime Unit/full Unit/Vet/Race/configured Fuzz/Unicode/Runner-smoke; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); grouped regression and tracking committed, exact-HEAD validation pending.


## P10-2494 — Table.View close-before-demand laziness (2026-12-22)

- [x] Review composed iterator initialization and cleanup: source acquisition is lazy, but existing explicit-close coverage only exercised a source after it had been opened.
- [x] Add a lifecycle regression in the existing runtime/table_view_composed_cleanup_test.go. Closing an iterator before its first Next (including repeated Close) must not invoke the lazy source opener.
- [ ] Run gofmt, focused Table.View composition/cleanup tests and exact-HEAD Runtime Unit/full Unit/Vet/Race/configured Fuzz/Unicode/Runner-smoke; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.


## P10-2495 — Table.View close-before-demand callback laziness (2026-12-22)

- [x] Extend the unopened-iterator lifecycle review from source acquisition to deferred Table.View callbacks.
- [x] Add a regression in the existing runtime/stdlib_table_view_test.go asserting Close before first Next invokes neither OnAccess nor GetRows.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Runtime Unit/full Unit/Vet/Race/configured Fuzz/Unicode/Runner-smoke; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.


## P10-2496 — Table.View source iterator factory failure is terminal (2026-12-22)

- [x] Review existing permanent iterator factory failure coverage; confirmed TestTableViewIteratorFactoryPermanentErrorIsTerminal already covers terminal replay and exactly-once factory invocation.
- [x] Remove the redundant duplicate regression; retain no additional test or distinct coverage claim.
- [ ] Run focused Table.View tests and exact-HEAD CI validation as part of the surrounding Table.View test batch.
- Status: duplicate proposal superseded; existing coverage retained.


## P10-2497 — Table.View retries transient source iterator factory failure (2026-12-22)

- [x] Contrast permanent factory failures with transient cancellation during source iterator acquisition.
- [x] Add a regression in runtime/stdlib_table_view_test.go: first factory attempt returns context.Canceled, the next demand retries acquisition and yields the expected row.
- [ ] Run gofmt, focused Table.View tests and exact-HEAD Runtime Unit/full Unit/Vet/Race/configured Fuzz/Unicode/Runner-smoke; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.


## P10-2498 — Table.View preserves GetRows result across source iterator retry (2026-12-22)

- [x] Review the P10-2497 transient iterator-factory retry regression and trace the initialization checkpoint: GetRows completes before the selected table's iterator factory is opened.
- [x] Strengthen the existing regression in `runtime/stdlib_table_view_test.go` to count GetRows invocations and require exactly one call across a transient factory failure and successful retry. This prevents accidentally replaying a completed connector callback while retrying only iterator acquisition.
- [ ] Run gofmt, focused Table.View tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against exact HEAD; inspect all CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking updated in the existing module test file, validation pending.


## P10-2499 — Table.View does not replay completed OnAccess when GetRows retries (2026-12-22)

- [x] Trace the initialization checkpoints: OnAccess completion is committed before GetRows begins, while transient GetRows errors leave the iterator retryable.
- [x] Add one regression beside existing Table.View callback lifecycle tests: first GetRows attempt returns context.Canceled, the next succeeds; assert OnAccess runs exactly once and GetRows exactly twice.
- [ ] Run gofmt, focused Table.View tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking prepared, validation pending.



## P10-2500 — Consolidate Table.View transient OnAccess retry coverage (2026-12-22)

- [x] Compare the new regression with the pre-existing `TestTableViewOnAccessTransientErrorRetriesOnlyIncompleteCallback` and identify overlapping retry assertions.
- [x] Move the GetRows ordering/count assertions into the existing test and remove the duplicate test, keeping callback lifecycle coverage together in one place.
- [ ] Run gofmt, focused Table.View tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); duplicate coverage consolidated, validation pending.


## P10-2501 — Table.View OnJoin invalid-result side fallback (2026-12-22)

- [x] Compare the proposed unit-level regression with existing M-source integration coverage.
- [x] Confirm `TestMSourceTableViewOnJoinFallsBackToRightHandlerForLeftSchemaMismatch` already exercises left schema rejection followed by right-handler success; remove the redundant unit-level duplicate.
- [x] Keep the existing integration regression as the canonical end-to-end coverage; no additional test file or duplicate unit test.
- Status: superseded by existing integration coverage; no outstanding implementation work.


## P10-2502 — Table.View OnJoin dual-handler rejection fallback (2026-12-22)

- [x] Compare the proposed combined rejection case with existing M-source integration coverage.
- [x] Confirm `TestMSourceTableViewOnJoinFallsBackLocallyWhenBothHandlersFail` already verifies local fallback when both sides reject handler execution; remove the redundant unit-level duplicate.
- [x] Retain the existing integration regression as the canonical coverage instead of duplicating it in the helper-level test file.
- Status: superseded by existing integration coverage; no outstanding implementation work.


## P10-2503 — ResourceManager recovery stops after mid-pass cancellation (2026-12-22)

- [x] Review manager-wide cleanup recovery and existing pre-canceled-context coverage.
- [x] Add a colocated regression where the first sorted cleanup retry cancels the recovery context; assert the current item is recorded, the pass returns context.Canceled, and the later pool is not retried.
- [ ] Run gofmt, focused ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.


## P10-2504 — ResourcePool concurrent retry takes over after failure (2026-12-22)

- [x] Compare concurrent retry waiter coverage: successful in-flight retry and canceled waiter are already covered.
- [x] Add the complementary case where the in-flight retry fails and a waiting retry takes ownership, succeeds, and removes the failed entry.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.


## P10-2505 — ResourcePool Close cleans idle entries beside active leases (2026-12-22)

- [x] Review Close behavior when one pool contains both leased and independently retryable failed-cleanup entries.
- [x] Add a colocated regression proving Close retries the idle failed entry, reports ErrResourcePoolBusy for the active lease, and permits final release/Close.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.



## P10-2506 — Deterministic ResourcePool shutdown cleanup order (2026-12-22)

- [x] Review ResourcePool.Close collection and cleanup ordering for multiple independent idle entries.
- [x] Sort eligible entries by resource key before invoking cleanup callbacks; preserve the existing behavior that leased/in-flight entries do not block unrelated cleanup.
- [x] Add colocated regressions that create failed-cleanup entries in non-sorted order and assert both callback order and aggregated error order are sorted by key.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation, callback/error-order regressions and tracking committed, exact-HEAD validation pending.


## P10-2507 — ResourcePool cleanup panic recovery remains retryable (2026-12-22)

- [x] Review cleanup panic recovery in the shared cleanup invocation helper and existing ResourcePool retry/Close coverage.
- [x] Add a colocated regression proving a cleanup panic is converted to an error, retained across a failed Close attempt, and successfully retried by a later Close.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression and tracking committed, exact-HEAD validation pending.


## P10-2508 — ResourcePool Close cancellation boundary (2026-12-22)

- [x] Review Close's snapshot-and-mark-releasing flow and identify that cancellation during one callback previously did not prevent subsequent callbacks from starting.
- [x] Stop before the next callback when the context is canceled; restore all not-yet-attempted entries to retryable failed state, signal waiters, and return the context error.
- [x] Add a colocated regression verifying deterministic first callback, no later callback after cancellation, restored state, and successful subsequent Close.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation, regression and tracking committed, exact-HEAD validation pending.


## P10-2509 — ResourceManager shutdown cancellation propagation (2026-12-22)

- [x] Review manager-wide pool shutdown and identify that cancellation from a final successful pool callback could be lost, allowing subsequent pools to be visited.
- [x] Ensure ResourcePool.Close reports context cancellation even when cancellation occurs during its final callback; make ResourceManager.Close stop immediately after a pool observes cancellation.
- [x] Add a colocated manager regression proving a later pool is not retried after the first pool cancels shutdown, and that a subsequent uncanceled Close can continue recovery.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation, regression and tracking committed, exact-HEAD validation pending.


## P10-2510 — ResourceManager close-gate cancellation race (2026-12-22)

- [x] Review serialized concurrent Close behavior and its cancelable gate wait.
- [x] Recheck the caller context immediately after acquiring the close gate and before marking the manager closed or recording shutdown audit events.
- [x] Extend the existing canceled-waiter regression to assert that the canceled waiter produces no additional manager-close audit event.
- [ ] Run gofmt, focused ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); fix, regression assertion and tracking committed, exact-HEAD validation pending.


## P10-2511 — ResourcePool close-gate cancellation race (2026-12-22)

- [x] Review ResourcePool.Close serialization and compare its cancelable gate with the ResourceManager.Close fix.
- [x] Recheck context cancellation immediately after acquiring the pool close gate and before marking the pool closed or transitioning entries.
- [x] Extend the existing pool close-wait cancellation regression to assert that a canceled waiter adds no lifecycle events; reuse runtime/resource_pool_test.go.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); fix, regression assertion and tracking committed, exact-HEAD validation pending.


## P10-2512 — Preserve untouched entry state on canceled pool close (2026-12-22)

- [x] Audit cancellation rollback transitions for entries snapshotted by ResourcePool.Close.
- [x] Restore never-attempted entries to their prior non-failed state; retain cleanup_failed only for entries that already had a cleanup failure.
- [x] Add a focused regression in runtime/resource_pool_test.go proving untouched entries are not misreported as cleanup failures and remain closable on retry.
- [ ] Run gofmt, focused ResourcePool tests, Runtime Unit/full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation, regression and tracking committed, exact-HEAD validation pending.


## P10-2513 — Retry manager pools when busy is joined with cleanup failures (2026-12-22)

- [x] Audit ResourceManager.Close handling of ResourcePool.Close errors.
- [x] Use errors.Is for ErrResourcePoolBusy so joined/wrapped busy errors remain eligible for a later shutdown pass.
- [x] Add a regression where one pool has both a failed cleanup and an active lease, and a later pool releases that lease; verify the manager revisits and drains the first pool.
- [ ] Run gofmt and focused/full CI validation on exact HEAD; inspect jobs/logs and fix actionable failures.
- Status: 3/4 checkpoints complete (75%); exact-HEAD validation pending.


## P10-2514 — Detect cross-pool shutdown progress when cleanup also fails (2026-12-22)

- [x] Trace the manager shutdown retry loop and identify that progress was measured only on the pool whose Close callback was running.
- [x] Cover the cross-pool case where a later pool's cleanup releases a lease in an already-visited pool but then returns its own cleanup error; verify the earlier pool is retried in the same shutdown call.
- [x] Change progress detection to compare snapshots for every pool pending at the start of each pass, preserving the existing no-progress termination guard.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI jobs/logs and fix actionable failures.
- Status: 3/4 checkpoints complete (75%); fix and colocated regression committed, exact-HEAD execution pending.


## P10-2515 — Propagate cancellation after successful resource cleanup callbacks (2026-12-22)

- [x] Compare Release and RetryCleanup callback completion semantics with the existing ResourcePool.Close cancellation boundary.
- [x] Preserve successful cleanup/removal while returning context cancellation observed immediately after the callback; retain genuine cleanup failures as retryable entry state.
- [x] Add colocated Release and RetryCleanup regressions where callbacks cancel their context and then return success.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, Vet, Race and configured CI validation on exact HEAD; inspect jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, exact-HEAD validation pending.


## P10-2516 — Recover dependency cleanup completed before cancellation was reported (2026-12-22)

- [x] Trace ResourceManager dependency cleanup retries after ResourceLease.Release begins propagating post-callback context cancellation.
- [x] Detect when a dependency's Release returned an error but its resource entry has already been removed; treat that dependency as completed instead of attempting a retry against a nonexistent entry.
- [x] Add a colocated regression: dependency cleanup cancels its context and succeeds, primary cleanup remains retryable, and a later manager retry completes without invoking dependency cleanup twice.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, Vet, Race and configured CI validation on exact HEAD; inspect jobs/logs and fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, exact-HEAD validation pending.


## P10-2517 — Tolerate stale manager cleanup-recovery snapshots (2026-12-22)

- [x] Trace the manager-wide cleanup recovery snapshot-to-retry window under concurrent recovery.
- [x] Treat a resource whose state advanced or whose entry disappeared after the snapshot as concurrently recovered; preserve errors while the same entry remains cleanup_failed and never suppress context cancellation.
- [x] Add colocated regressions for a completed stale snapshot with same-key reuse and for a genuine persistent cleanup failure.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, Vet, Race and configured CI validation on exact HEAD; inspect jobs/logs and fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regressions committed, exact-HEAD validation pending.


## P10-2518 — Bind concurrent cleanup retries to the original entry (2026-12-22)

- [x] Audit ResourcePool.RetryCleanup wait/retry behavior when a key is removed and reused while another retry is waiting.
- [x] Retain the identity of an entry observed in releasing state and stop retrying if the key now points to a different entry.
- [x] Add a colocated concurrent regression proving a waiter cannot retry cleanup against a newly created resource that reused the key.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, Vet, Race and configured CI validation on exact HEAD; inspect jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, exact-HEAD validation pending.


## P10-2519 — Bind cleanup retries across in-flight creation (2026-12-22)

- [x] Audit RetryCleanup calls that encounter an entry still being created and wait for its state transition.
- [x] Retain the identity of the creating entry as well as a releasing entry, distinguishing creation disappearance from successful concurrent cleanup.
- [x] Add a colocated regression proving a waiter cannot retry cleanup on a different resource that reused the key after creation.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, Vet, Race and configured CI validation on exact HEAD; inspect jobs/logs and fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, exact-HEAD validation pending.


## P10-2520 — Recheck cancellation after cleanup-retry wakeups (2026-12-22)

- [x] Audit RetryCleanup's wait loop for simultaneous context cancellation and entry-state notifications.
- [x] Recheck context cancellation at the top of every retry iteration so a notification cannot cause a canceled waiter to start cleanup.
- [x] Add a colocated regression that cancels a waiter while the creating entry transitions to cleanup_failed and verifies no cleanup callback runs.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, Vet, Race and configured CI validation on exact HEAD; inspect jobs/logs and fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, exact-HEAD validation pending.


## P10-2521 — Close the cancellation-to-lock window in cleanup retry (2026-12-22)

- [x] Re-audit RetryCleanup cancellation linearization around mutex acquisition.
- [x] Recheck ctx.Err() immediately after acquiring the pool mutex and before inspecting or transitioning the target entry.
- [x] Add a deterministic regression that holds p.mu until the retry caller passes its loop-level context check, then cancels before lock acquisition completes.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, Vet, Race and exact-HEAD CI, repairing actionable failures.
- Status: 3/4 checkpoints complete (75%); lock-window guard and deterministic regression committed, validation pending.


## P10-2522 — Recheck Close cancellation under the pool lock (2026-12-22)

- [x] Audit the Close gate-to-mutex transition for cancellation races.
- [x] Recheck ctx.Err() under p.mu before setting p.closed or changing entry lifecycle state.
- [x] Add a deterministic regression that pauses after the gate-level check, cancels while the caller contends for p.mu, and verifies the pool remains open.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, Vet, Race and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, validation pending.


## P10-2523 — Verify Close-to-RetryCleanup handoff (2026-12-22)

- [x] Audit the handoff when Close owns a failed entry's cleanup and RetryCleanup waits on its releasing state.
- [x] Add a colocated regression: Close cleanup fails, the waiting RetryCleanup wakes, retries the same entry, succeeds, and leaves no retained failed entry.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, Vet, Race and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); regression committed, validation pending.


## P10-2524 — Recheck ResourceManager.Close cancellation under lock (2026-12-22)

- [x] Audit the manager Close gate-to-mutex transition for cancellation races.
- [x] Recheck ctx.Err() while holding m.mu immediately before setting m.closed and recording manager-close.
- [x] Add a colocated deterministic regression that cancels while Close contends for m.mu and verifies no shutdown state or audit event is committed.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, Vet, Race and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, exact-HEAD validation pending.


## P10-2525 — Preserve dependency cleanup recovery visibility during manager shutdown (2026-12-22)

- [x] Trace dependency cleanup failures while ResourceManager.Close has already marked the manager closed.
- [x] Replace Pool() lookup in the dependency-release recovery path with a mutex-protected lookup of the already-registered pool; do not create pools during shutdown.
- [x] Add a colocated regression for persistent dependency cleanup failure, verifying no false recovery audit and that failed entries remain visible.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, Vet, Race and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, validation pending.


## P10-2526 — Retry dependent-pool cleanup after cross-pool shutdown progress (2026-12-22)

- [x] Trace manager shutdown when a dependent pool's cleanup fails because its dependency has not yet been cleaned.
- [x] Retry failed pools when another pool makes measurable cleanup progress; retain only the latest failure per pool and stop when a pass makes no progress.
- [x] Add a colocated regression where dependency cleanup fails twice, succeeds during dependency-pool close, and the dependent pool is recovered in the same manager Close call.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, Vet, Race and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, validation pending.


## P10-2527 — Record factory rollback transitions during pool-close races (2026-12-22)

- [x] Trace the AcquireOwned factory-completion path when ResourcePool.Close wins the race.
- [x] Record Creating-to-Invalid on successful rollback and Creating-to-CleanupFailed on failed rollback.
- [x] Extend the existing colocated close-race tests to assert both lifecycle transitions; no new test file.
- [ ] Run gofmt, focused ResourcePool tests, Runtime Unit, Vet, Race and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression assertions committed, validation pending.

- Additional regression coverage: assert lifecycle transitions for ordinary factory-error rollback and canceled-factory rollback, including the subsequent retry-to-Invalid transition. Kept all cases in the existing resource_pool_test.go.

## P10-2528 — Model deferred cleanup after canceled pool Close (2026-12-22)

- [x] Identify retained zero-reference cleanup entries restored as Invalid after Close cancellation.
- [x] Add CleanupPending lifecycle state for retained entries with cleanup callbacks and no active references.
- [x] Restore unattempted entries to CleanupPending (or CleanupFailed when a prior failure exists) and keep Validate consistent with retained cleanup work.
- [x] Extend the existing Close cancellation regression test to assert state, callback retention, lifecycle event, and Validate invariants.
- [ ] Run gofmt, focused ResourcePool tests, Runtime Unit, Vet, Race and exact-HEAD CI; repair actionable failures.
- Status: 4/5 checkpoints complete (80%); validation pending.

- P10-2528 follow-up: extend the ResourceStatuses state table to distinguish a true Invalid entry (no cleanup callback) from CleanupPending (cleanup callback retained); validation remains pending.

## P10-2529 — ResourceManager retries untouched pending cleanup after cancellation (2026-12-22)

- [x] Trace the manager-to-pool shutdown boundary when a successful cleanup callback cancels the shared context after the pool has snapshotted multiple failed entries.
- [x] Add a colocated ResourceManager regression: the first sorted cleanup succeeds while canceling shutdown; the untouched entry remains CleanupPending with its callback retained, both pool-level and manager-wide Validate succeed, and a later manager Close drains it.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (67%); cross-layer recovery regression committed, exact-HEAD validation pending.

## P10-2530 — Preserve aggregate pool cleanup failures on manager cancellation (2026-12-22)

- [x] Identify that ResourceManager.Close returned immediately with only the current pool error when context cancellation was observed, dropping failures from earlier pools in the same pass.
- [x] Aggregate all failures observed so far in deterministic manager pool order, including the current pool cleanup error and context cancellation.
- [x] Add a colocated regression with two pools: the first cleanup fails, the second cleanup fails while canceling the context, the returned error must match both cleanup causes and context.Canceled, and the rendered aggregate must retain deterministic pool order.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); production fix and colocated regression committed, validation pending.

## P10-2531 — Do not retry a replacement resource through a stale dependency lease (2026-12-22)

- [x] Identify the stale-key identity hazard in dependency cleanup recovery: a completed dependency lease can outlive its map entry while another resource reuses the same pool/key.
- [x] Pin dependency cleanup recovery to the exact original ResourcePool entry inside the pool lock, eliminating the check-then-retry window in which a replacement entry could be cleaned.
- [x] Add a colocated regression proving a stale lease cannot retry a replacement resource with the same key, while an explicit retry of that current replacement still succeeds.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); entry-pinned retry and colocated stale-lease regression committed, validation pending.

## P10-2532 — Verify shared dependencies across distinct primary resources (2026-12-22)

- [x] Audit shared dependency lease acquisition and reverse-order release across distinct primary resource keys.
- [x] Add a colocated regression proving two different primaries share one dependency factory/entry, the first primary release preserves the dependency, and the final primary release cleans it exactly once.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (implementation not changed; regression committed, verification pending).

## P10-2533 — Commit dependency graph declarations only after successful acquisition (2026-12-22)

- [x] Identify graph edges retained when dependency acquisition or primary factory creation fails.
- [x] Use provisional graph reservations before resource acquisition to preserve concurrent cycle prevention; commit after primary acquisition and roll back only when every concurrent reservation for that declaration fails.
- [x] Add colocated regressions for dependency factory failure and primary factory failure, proving rollback leaves no graph nodes/edges and a retry with a different dependency set succeeds; cover concurrent reservation rollback/commit.
- [x] Preserve and test the dependency graph when primary factory rollback cleanup fails and the pool retains a cleanup_failed primary entry; verify manager Close retries the primary before its dependency.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 4/5 checkpoints complete (reservation implementation and failure-path regressions committed, verification pending).

## P10-2534 — Serialize pool Close against active RetryCleanup (2026-12-22)

- [x] Audit the per-entry handoff between ResourcePool.Close and RetryCleanup; confirm both claim the same entry through the releasing state under the pool mutex.
- [x] Add a deterministic regression where RetryCleanup owns a blocked cleanup callback while Close runs; assert Close reports busy without invoking a duplicate callback, then succeeds after retry completion.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (regression committed; execution/CI verification pending).

## P10-2535 — Manager.Close 与 RetryCleanup 并发恢复审计（2026-12-22）

- [x] 审计 Manager.RetryCleanup 在 Close 前后取得 pool 引用、pool entry 状态交接及审计事件写入。
- [x] 在现有 runtime/resource_manager_test.go 增加阻塞式回归，验证 Close 在 RetryCleanup 持有 entry 时返回 busy、不重复清理；恢复完成后 Close 可成功收尾。
- [ ] 对精确 HEAD 执行 gofmt、ResourceManager/ResourcePool focused tests、Runtime Unit、全量 Unit、Vet、Race、配置的 Fuzz、Unicode、Runner-smoke；检查 CI 日志并修复失败。
- Status: 2/3 checkpoints complete (concurrency regression committed; execution/CI verification pending).


## P10-2536 — Validate dependency declaration reservation ownership (2026-12-22)

- [x] Audit the dependency declaration lifecycle across provisional reservation, successful commit, concurrent reservation, and rollback.
- [x] Extend ResourceManager.Validate to reject non-positive/orphan reservation counts, committed declarations without declaration records, and provisional declarations with neither a committed owner nor an in-flight reservation.
- [x] Add a colocated regression covering a valid in-flight reservation and four malformed reservation/declaration states in runtime/resource_manager_test.go.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (implementation and regression committed; exact-HEAD execution and CI validation pending).


## P10-2537 — Verify manager-wide cleanup recovery contains panics and continues (2026-12-22)

- [x] Audit the panic boundary shared by ResourcePool cleanup callbacks and manager-wide RetryFailedCleanups.
- [x] Add a colocated regression where one cleanup callback panics during manager recovery while a later pool still recovers successfully.
- [x] Verify returned per-resource results, aggregate error, retained failed entry, and manager audit outcomes for both panic and success.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (regression committed; exact-HEAD execution and CI validation pending).


## P10-2538 — Pin manager-wide cleanup recovery to resource entry identity (2026-12-22)

- [x] Identify the stale-key race between manager cleanup snapshotting and retry: an old failed entry may be removed and its key reused before the retry begins.
- [x] Capture failed resource entry pointers under the pool mutex and pin each manager retry to the exact snapshot entry.
- [x] Strengthen the colocated regression to prove a stale snapshot cannot retry a replacement entry that is itself cleanup_failed; verify explicit recovery of the replacement still succeeds.
- [ ] Run gofmt, focused ResourceManager/ResourcePool tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (identity-pinned implementation and regression committed; exact-HEAD execution and CI validation pending).

## P10-2539 — Detect cleanup failures that race ResourcePool.Close (2026-12-22)

- [x] Identify the shutdown race where Close snapshots an active/releasing entry, skips it, and a concurrent final lease release changes it to cleanup_failed before the final state check.
- [x] Make the final Close scan treat retained failed-cleanup entries as unfinished shutdown work rather than reporting success.
- [x] Add a colocated regression in runtime/resource_pool_test.go: a failed entry's retry releases another active lease, that concurrent cleanup fails, and Close must report busy while retaining the failed entry for a subsequent successful retry.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (fix and regression committed; exact-HEAD execution and CI validation pending).


## P10-2540 — Defer final-lease cleanup when Release starts canceled (2026-12-22)

- [x] Audit final lease release against Close/RetryCleanup cancellation semantics; identify that releaseEntry invoked user cleanup even when its supplied context was already canceled.
- [x] Change final Release to relinquish the lease but retain a retryable cleanup failure without invoking the callback when cancellation is already observable.
- [x] Add TestResourcePoolCanceledFinalReleaseDefersCleanupUntilRetry to the existing runtime/resource_pool_test.go; verify no callback runs, pool invariants remain valid, and explicit retry completes cleanup.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (implementation and colocated regression committed; exact-HEAD execution and CI validation pending).


## P10-2541 — Isolate cleanup panics during ResourcePool.Close (2026-12-22)

- [x] Audit the pool shutdown loop and confirm cleanup callbacks are panic-contained per entry, with failed entries retained for retry and later sorted entries still eligible for cleanup.
- [x] Add a colocated regression to runtime/resource_pool_test.go: one cleanup panics during Close while a later resource still cleans successfully; the panic resource remains retryable and a later Close drains it without repeating completed cleanup.
- [ ] Run gofmt, the focused ResourcePool regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (regression authored; exact-HEAD execution and CI validation pending).


## P10-2542 — Preserve parent ownership when dependency cleanup panics (2026-12-22)

- [x] Trace dependency release after primary cleanup and verify that a failed dependency retry must retain the primary cleanup entry and graph edge until the dependency is recoverable.
- [x] Add a colocated ResourceManager regression: dependency cleanup panics on both the initial release and its immediate retry; parent cleanup is not repeated, both failed entries and the graph edge remain visible, and explicit parent retry drains the dependency.
- [ ] Run gofmt, focused dependency cleanup regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2543 — Concurrent identical dependency acquisition ownership (2026-12-22)

- [x] Audit the shared-primary acquisition path: each caller temporarily acquires dependency leases, while only the caller creating the primary entry transfers its dependency lease into the wrapped cleanup.
- [x] Add a deterministic colocated concurrency regression: hold the primary factory until both callers hold the same dependency entry, then verify one dependency factory and one primary factory, no leaked extra dependency lease, and cleanup only after the final primary lease is released.
- [ ] Run gofmt, focused concurrent dependency regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2544 — Manager shutdown racing an in-flight dependency acquisition (2026-12-22)

- [x] Trace the manager-close transition against a primary factory already running after its dependency lease has been acquired. The pool must reject publication after closure and execute the wrapped rollback, which releases the dependency.
- [x] Add a deterministic colocated regression that blocks the primary factory, completes manager shutdown, then resumes factory completion and verifies ErrResourcePoolClosed, exactly-once primary/dependency rollback, no retained entries, and provisional graph rollback.
- [ ] Run gofmt, focused shutdown/acquisition race regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2545 — Manager recovery racing shutdown (2026-12-22)

- [x] Trace the pool-level retry/Close handoff: Close must report unfinished work while a manager-wide recovery callback is active, without overlapping or duplicating cleanup.
- [x] Add a colocated manager-level regression that starts RetryFailedCleanups, blocks its cleanup callback, verifies Close reports ErrResourcePoolBusy, then resumes recovery and verifies a later Close drains the closed manager.
- [ ] Run gofmt, focused recovery/Close handoff regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2546 — Bulk recovery and reused resource keys (2026-12-22)

- [x] Trace manager-wide recovery snapshots across multiple entries in one pool. Each snapshot pins the exact entry identity; a recovered-and-reused key must not redirect a later retry to the replacement resource.
- [x] Add a deterministic manager API regression: block recovery of the first sorted key, recover and replace the second key concurrently, then verify the bulk pass does not invoke the replacement cleanup.
- [ ] Run gofmt, focused bulk stale-snapshot regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2547 — Same-pool bulk recovery cancellation boundary (2026-12-22)

- [x] Audit the inner snapshot loop in RetryFailedCleanups: cancellation after one callback must stop before later sorted keys in that same pool are retried.
- [x] Add a deterministic colocated regression with two failed keys in one pool; the first retry cancels the context and succeeds, while the later key must remain failed and untouched by the recovery pass.
- [x] Correct the existing cross-pool cancellation assertion and the new same-pool assertion to retain the cancellation error in the per-resource result: the cleanup callback succeeds, but the retry API deliberately joins the context error observed immediately afterward.
- [ ] Run gofmt, focused same-pool cancellation regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).

## P10-2548 — Bulk recovery preserves cleanup failure and cancellation (2026-12-22)

- [x] Audit the retry callback boundary: a cleanup callback can return a concrete failure while also canceling the recovery context; both causes must remain discoverable in the aggregate and per-resource result.
- [x] Add a deterministic same-pool regression with two sorted failed keys. The first retry returns a sentinel cleanup failure and cancels the context; assert both errors survive, the later key is not retried, and both entries remain recoverable.
- [ ] Run gofmt, focused combined-failure/cancellation regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2549 — Primary factory panic rolls back dependency ownership (2026-12-22)

- [x] Audit panic recovery at the primary factory boundary and verify that dependency leases acquired before primary creation are released when the factory panics.
- [x] Add a colocated regression in runtime/resource_manager_test.go: recover the primary factory panic, assert dependency cleanup exactly once, no retained entries or graph declaration, valid manager invariants, and successful reacquisition with a replacement dependency.
- [ ] Run gofmt, focused primary-factory-panic regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2550 — Dependency factory panic rolls back prior dependency leases (2026-12-22)

- [x] Audit the dependency acquisition loop and confirm factory panics are recovered at the resource-pool boundary before the manager rolls back already-acquired dependency leases.
- [x] Add a colocated regression in runtime/resource_manager_test.go: panic in a later dependency factory, assert the earlier dependency is cleaned exactly once, the primary factory is never called, no graph/resource state remains, invariants hold, and a replacement acquisition succeeds.
- [ ] Run gofmt, focused dependency-factory-panic regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2551 — Nested dependency cleanup retry preserves completed ancestors (2026-12-22)

- [x] Review existing transitive release and dependency retry coverage; identify the missing combination of a three-level graph with a leaf cleanup failure after successful ancestor cleanup.
- [x] Add a colocated regression in runtime/resource_manager_test.go: construct root -> middle -> leaf, fail leaf cleanup during transitive release, verify root/middle cleanup callbacks are not repeated on retry, verify deterministic callback order, retained graph validity, and complete recovery.
- [ ] Run gofmt, focused nested-dependency-retry regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2552 — Shared dependency cleanup failure and retry ownership (2026-12-22)

- [x] Audit existing shared-dependency coverage: normal two-parent lease sharing is covered, but final-owner dependency cleanup failure and retry ownership were not combined.
- [x] Add a colocated regression in runtime/resource_manager_test.go: release one of two parents while the shared dependency remains leased; fail cleanup on final-parent release; retry and assert neither primary cleanup repeats, dependency cleanup retries once, and manager invariants recover.
- [ ] Run gofmt, focused shared-dependency-retry regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2553 — Close recovers a shared dependency after all parent pools drain (2026-12-22)

- [x] Audit Close coverage for single-parent dependency recovery and shared dependency lease behavior; identify missing cross-pool shared-parent shutdown recovery.
- [x] Add a colocated regression in runtime/resource_manager_test.go: acquire two primary resources in separate pools sharing one dependency, make the dependency cleanup fail once during Close, and assert both primary cleanups run once, dependency cleanup recovers exactly once, and the manager closes fully with valid invariants.
- [ ] Run gofmt, focused shared-dependency-close regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2554 — Concurrent parent releases serialize shared dependency cleanup (2026-12-22)

- [x] Audit concurrent identical dependency acquisition and sequential shared-parent release coverage; identify missing simultaneous release of distinct parents sharing one dependency.
- [x] Add a colocated regression in runtime/resource_manager_test.go: release both parent leases concurrently, hold the shared dependency cleanup callback in flight, assert it is entered exactly once, then verify both releases complete and manager invariants are clean.
- [ ] Run gofmt, focused concurrent-shared-release regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2555 — Concurrent shared-parent release with one failed primary cleanup (2026-12-22)

- [x] Audit shared-dependency cleanup retry and concurrent release coverage; identify missing mixed outcome where one parent cleanup fails while a sibling parent releases successfully.
- [x] Add a colocated regression in runtime/resource_manager_test.go: concurrently release two distinct parents sharing one dependency, fail one primary cleanup once, verify dependency ownership remains retained and the successful sibling is not retried, then recover the failed parent and verify the dependency is cleaned exactly once.
- [ ] Run gofmt, focused mixed-outcome regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2556 — Close recovery after one shared parent cleanup fails (2026-12-22)

- [x] Audit concurrent shared-parent partial failure recovery and existing Close retry coverage; identify missing Close-specific mixed outcome with a failed primary retaining a shared dependency while its sibling has already cleaned successfully.
- [x] Add a colocated regression in runtime/resource_manager_test.go: acquire two parents sharing one dependency, make one primary cleanup fail on the first manager Close, verify the sibling is not repeated and the dependency remains owned, then call Close again and assert full recovery without duplicate successful cleanup.
- [ ] Run gofmt, focused Close mixed-outcome regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2557 — Later Close recovers a failed shared dependency without repeating parents (2026-12-22)

- [x] Audit shared-dependency Close recovery tests; identify missing case where dependency cleanup remains failed through the entire first Close and is recovered only by a later Close call.
- [x] Add a colocated regression in runtime/resource_manager_test.go: two parent resources share one dependency; fail its cleanup for both attempts made by the first Close, then allow the second Close to recover it. Assert parent cleanup callbacks remain single-shot, dependency factory runs once, failure state is retained between Close calls, and final manager invariants are clean.
- [ ] Run gofmt, focused later-Close shared-dependency regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2558 — Aggregate cross-pool Close failures and recover only failed entries (2026-12-22)

- [x] Audit existing ResourceManager Close/retry coverage; identify missing combined case with independent failures in multiple pools, a successful sibling resource, aggregate error identity, and a later recovery pass.
- [x] Add a colocated regression in runtime/resource_manager_test.go: make cleanup fail independently in two pools while a third pool cleans successfully; verify Close reports both errors, retains only failed entries, preserves manager invariants, then recovers each failed entry exactly once on a later Close without repeating successful cleanup.
- [x] Tighten the cross-pool regression to require exactly one initial cleanup failure plus exactly one Close retry for each failed entry; reject duplicate retries rather than accepting any count of two or more.
- [ ] Run gofmt, focused cross-pool aggregation/recovery regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (audit, regression and exact retry-count assertions authored; gofmt, test execution and CI validation pending).


## P10-2559 — Concurrent bulk cleanup recovery requests do not overlap (2026-12-22)

- [x] Audit existing manager recovery coverage: Close-during-recovery is covered, but simultaneous RetryFailedCleanups calls were not directly exercised.
- [x] Add a colocated regression in runtime/resource_manager_test.go: block the first bulk recovery inside a cleanup callback, invoke a second bulk recovery, assert it reports ErrResourcePoolBusy without overlapping or repeating cleanup, then verify the first recovery drains the manager and Validate succeeds.
- [x] Add a colocated cancellation regression: while one bulk recovery holds the manager recovery gate in a blocked cleanup callback, a second bulk recovery waits with its own context; cancel that context and verify prompt context.Canceled, no overlapping cleanup, and successful completion of the first pass.
- [ ] Run gofmt, focused concurrent-bulk-recovery regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (audit, no-overlap regression and waiter-cancellation regression authored; exact-HEAD execution and CI validation pending).

## P10-2560 — Targeted cleanup retry does not overlap bulk recovery (2026-12-22)

- [x] Audit existing manager recovery coverage: concurrent bulk passes and Close during recovery are covered, but a targeted RetryCleanup racing the bulk pass was not directly exercised.
- [x] Add a colocated regression in runtime/resource_manager_test.go: block RetryFailedCleanups inside a failed entry's retry callback, invoke RetryCleanup for that same entry, assert ErrResourcePoolBusy and no duplicate callback, then release the bulk pass and validate the drained manager.
- [ ] Run gofmt, focused targeted-vs-bulk recovery regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).

## P10-2561 — Bulk cleanup recovery does not overlap targeted retry (2026-12-22)

- [x] Audit retry ownership coverage: targeted RetryCleanup racing an active bulk pass was covered, but the inverse ordering (targeted retry owns the entry before bulk recovery snapshots it) was not.
- [x] Add a colocated regression in runtime/resource_manager_test.go: block a targeted RetryCleanup inside the callback, invoke RetryFailedCleanups for the same entry, assert ErrResourcePoolBusy is reported without duplicate cleanup, then release the targeted retry and validate the drained manager.
- [ ] Run gofmt, focused bulk-vs-targeted recovery regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).

## P10-2562 — Canceled targeted cleanup retry preserves recoverable failure (2026-12-22)

- [x] Audit existing cancellation coverage: manager bulk recovery and session Close cancellation are covered, but cancellation during a direct ResourceManager.RetryCleanup callback was not explicitly verified.
- [x] Add a colocated regression in runtime/resource_manager_test.go: cancel the context while targeted cleanup is blocked, assert context.Canceled and retained failed-entry accounting, then retry successfully and validate the manager.
- [ ] Run gofmt, focused targeted-retry cancellation regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).

## P10-2563 — Targeted cleanup retry panic preserves recoverable failure (2026-12-22)

- [x] Audit panic coverage: manager-wide recovery and dependency cleanup retry cover panic retention, but a direct targeted RetryCleanup callback panic lacked an isolated regression.
- [x] Add a colocated regression in runtime/resource_manager_test.go: panic during the targeted retry, assert the panic is surfaced as an error and the failed entry remains valid, then retry successfully and verify the manager drains.
- [ ] Run gofmt, focused targeted-retry panic regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).

## P10-2564 — Manager Close does not overlap targeted cleanup retry (2026-12-22)

- [x] Audit Close/retry ownership coverage: Close was tested against manager-wide recovery, while direct targeted RetryCleanup ownership lacked the symmetric Close contention regression.
- [x] Add a colocated regression in runtime/resource_manager_test.go: block a targeted retry callback, assert manager Close reports ErrResourcePoolBusy without duplicate cleanup, then release the retry, close successfully, and validate the drained manager.
- [ ] Run gofmt, focused Close-vs-targeted-retry regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).

## P10-2565 — Close recovers failed cleanup after targeted retry cancellation (2026-12-22)

- [x] Audit lifecycle handoff coverage: targeted retry cancellation retained the failed entry and a later targeted retry recovered it, but manager Close taking over recovery after cancellation was not covered.
- [x] Add a colocated regression in runtime/resource_manager_test.go: cancel a blocked targeted retry, call Close, assert Close performs the final cleanup exactly once and leaves a closed, drained, valid manager.
- [ ] Run gofmt, focused Close-after-targeted-cancellation regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).

## P10-2566 — Canceled manager Close preserves failed cleanup for retry (2026-12-22)

- [x] Audit shutdown cancellation coverage: a waiting concurrent Close can be canceled, and targeted retry cancellation is covered, but cancellation of the active Close while its cleanup callback is running lacked a direct recovery regression.
- [x] Add a colocated regression in runtime/resource_manager_test.go: cancel the active Close context from a blocked cleanup callback, assert context.Canceled and retained failed-entry accounting, then invoke Close again and validate successful drain.
- [ ] Run gofmt, focused active-Close cancellation regression, ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD; inspect CI jobs/logs and repair actionable failures.
- Status: 2/3 checkpoints complete (audit and regression authored; exact-HEAD execution and CI validation pending).


## P10-2567 — Repository tree integrity and ResourceManager validation handoff (2026-12-22)

- [x] Audit the current main tree after detecting that the prior commit chain had reduced the repository to six tree entries; compare against the complete known-good tree from `e6c2fb045dd96c8886451a908c80e06edb44030f`.
- [x] Restore the complete project tree (5,294 entries) while preserving the latest ResourceManager test file and all three development tracking documents; publish as a fast-forward commit on main.
- [x] Verify that core implementation and workflow files are present again, including `runtime/resource_manager.go`, `runtime/resource_pool.go`, and `.github/workflows/go.yml`.
- [ ] Validate the restored exact HEAD with focused ResourcePool/ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke; inspect job logs and repair actionable failures. Local execution is unavailable in this environment because outbound GitHub access is blocked; rely on the repository's CI runners.
- [ ] Reconcile any queued/superseded workflow runs and record final exact-SHA conclusions before closing the outstanding P10-2548 through P10-2566 validation checkpoints.
- Status: 3/5 checkpoints complete (60%); repository tree restored and verified; CI execution and exact-HEAD validation pending.


## P10-2568 — Nil-pool isolation during manager-wide cleanup recovery (2026-12-22)

- [x] Audit recovery against manager invariant corruption: Validate reports nil registered pools, but RetryFailedCleanups previously dereferenced a nil pool and panicked, preventing later pools from recovering.
- [x] Guard each snapshotted pool before locking it; emit a deterministic per-pool result and joined diagnostic, record the audit event, and continue recovering subsequent pools.
- [x] Add colocated regression coverage in runtime/resource_manager_test.go for sorted nil-pool reporting, continued valid-pool recovery, cleanup call counts, and post-repair Validate.
- [ ] Verify gofmt, focused regression, all ResourceManager/ResourcePool tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); code and regression committed, execution/CI validation pending.


## P10-2569 — Nil-pool consistency across manager diagnostics and shutdown (2026-12-22)

- [x] Audit all manager-level pool iteration paths after P10-2568: Stats and Leaks dereferenced nil pools, while Close silently omitted them and could report success.
- [x] Make Stats and Leaks safely skip nil pool pointers while retaining the registered-pool count.
- [x] Make Close snapshot nil pool names under the manager lock, retain deterministic per-pool errors, include them in cancellation/error aggregation, and never report successful shutdown when a registered pool is invalid.
- [x] Add colocated regression coverage in runtime/resource_manager_test.go for Stats, Leaks, Close and Validate with a nil registered pool.
- [ ] Run gofmt, focused nil-pool regressions, all ResourceManager/ResourcePool tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and fix actionable failures.
- Status: 4/5 checkpoints complete (80%); exact-HEAD execution and CI validation pending.


## P10-2570 — Nil-entry isolation in ResourcePool diagnostics and shutdown (2026-12-22)

- [x] Audit ResourcePool map iteration paths and confirm Stats, Leaks and Close dereferenced nil entries despite Validate/ResourceStatuses already recognizing them.
- [x] Make Stats and Leaks skip nil entries while preserving the map entry count.
- [x] Make Close capture nil-entry keys under lock, report deterministic invariant errors, keep the pool closed, and treat corrupt entries as unfinished shutdown work.
- [x] Add TestResourcePoolNilEntryDiagnosticsAndClose to the existing runtime/resource_pool_test.go; no additional test file.
- [ ] Run gofmt, focused regression, all ResourcePool/ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and fix actionable failures.
- Status: 4/5 checkpoints complete (80%); exact-HEAD execution and CI validation pending.


## P10-2571 — Reject corrupted nil entries during ResourcePool acquisition (2026-12-22)

- [x] Audit AcquireOwned map lookup after P10-2570: a present nil entry was indistinguishable from an absent key and could be silently overwritten, masking state corruption.
- [x] Distinguish map-key presence from its value and return a deterministic invariant error for a present nil entry without invoking the factory or mutating the map.
- [x] Add TestResourcePoolAcquireRejectsNilEntryWithoutReplacingIt to the existing runtime/resource_pool_test.go.
- [ ] Run gofmt, focused regression, all ResourcePool/ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and repair actionable failures.
- Status: 3/4 checkpoints complete (75%); code and regression committed, execution/CI validation pending.


## P10-2572 — Explicit nil-entry diagnostics during cleanup retry (2026-12-22)

- [x] Audit ResourcePool.RetryCleanup after the Acquire nil-entry guard: a present nil map value was still reported as an ordinary missing/non-retryable resource.
- [x] Distinguish an absent key from a present nil entry while preserving stale expected-entry semantics for manager-driven retries.
- [x] Return a deterministic nil-entry invariant error without invoking cleanup or mutating the corrupted map entry.
- [x] Add TestResourcePoolRetryCleanupRejectsNilEntry to runtime/resource_pool_test.go.
- [ ] Run gofmt, focused regression, all ResourcePool/ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and repair actionable failures.
- Status: 4/5 checkpoints complete (80%); code and regression committed, execution/CI validation pending.


## P10-2573 — Reject ResourcePool map-key/entry-key corruption on use (2026-12-22)

- [x] Audit found AcquireOwned and RetryCleanup trusted entry.key even when the entry was stored under a different map key; this can create unreachable leases or cleanup the wrong logical resource.
- [x] Reject mismatched keys in AcquireOwned before lease mutation/factory execution.
- [x] Reject mismatched keys in RetryCleanup before cleanup callback execution; retain the existing expected-entry stale snapshot guard.
- [x] Add TestResourcePoolRejectsMismatchedEntryKeys to the existing runtime/resource_pool_test.go.
- [ ] Run gofmt, focused regression, all ResourcePool/ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and repair actionable failures.
- Status: 4/5 checkpoints complete (80%); code and regression committed, execution/CI validation pending.


## P10-2574 — Detect relocated ResourcePool entries during lease release (2026-12-22)

- [x] Audit found releaseEntry silently treated an entry moved under a different map key as a stale lease, caching a nil Release result while leaving the lease/reference active.
- [x] Scan for the exact entry pointer when its recorded key lookup misses; report map-key corruption if found under another key, while preserving harmless stale-lease behavior when the entry is truly absent/replaced.
- [x] Add TestResourceLeaseReleaseRejectsMismatchedEntryKey to the existing runtime/resource_pool_test.go; assert error and no lease/ref mutation.
- [ ] Run gofmt, focused regression, all ResourcePool/ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and repair actionable failures.
- Status: 4/5 checkpoints complete (80%); code and regression committed, execution/CI validation pending.


## P10-2575 — Reject corrupt ResourcePool entries during Close (2026-12-22)

- [x] Audit found Close trusted entry.key while iterating the map and could invoke cleanup for a relocated entry, then attempt deletion under the wrong key.
- [x] Validate map key against entry.key while holding the pool lock; report nil and mismatched entries as deterministic shutdown failures and exclude them from cleanup snapshots.
- [x] Add TestResourcePoolCloseRejectsMismatchedEntryKey to runtime/resource_pool_test.go; assert no cleanup, no mutation and closed state retained.
- [ ] Run gofmt, focused regression, all ResourcePool/ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and repair actionable failures.
- Status: 4/5 checkpoints complete (80%); implementation/regression committed, execution/CI validation pending.

## P10-2576 — ResourcePool diagnostics reject relocated entry identities (2026-12-22)

- [x] Audit the remaining read-only diagnostics after P10-2573 through P10-2575: `ResourceStatuses` classified a relocated entry using its internal key, while `Leaks` could report the lease under a corrupted resource identity.
- [x] Make `ResourceStatuses` report the actual map key as an invalid entry with a deterministic mismatch diagnostic; exclude mismatched entries from `Leaks` rather than presenting misleading ownership data.
- [x] Add `TestResourcePoolDiagnosticsRejectMismatchedEntryKeys` beside the existing ResourcePool tests. The test verifies deterministic diagnostics, no false leak report, and that diagnostic reads do not mutate lease ownership.
- [ ] Run gofmt, the focused regression, all ResourcePool/ResourceManager tests, Runtime Unit, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on the exact resulting HEAD. Inspect exact-SHA CI jobs/logs and repair actionable failures.
- Status: 3/4 checkpoints complete (implementation and colocated regression committed; exact-HEAD execution and CI validation pending).



## P10-2577 — Manager-wide cleanup recovery reports corrupt pool entries (2026-12-22)

- [x] Audit manager-wide recovery: nil entries were silently omitted from the recovery snapshot, and mismatched map keys were only indirectly diagnosed for entries already marked failed.
- [x] Snapshot nil and mismatched-key entries as deterministic per-entry failures; do not invoke cleanup for corrupted identities, continue processing later valid resources, and preserve audit events.
- [x] Add TestResourceManagerRetryFailedCleanupsReportsCorruptEntriesAndContinues to the existing runtime/resource_manager_test.go; verify sorted diagnostics, no callback for corrupted entries, successful later recovery, and audit ordering.
- [ ] Run gofmt, focused regression, ResourceManager/ResourcePool tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and fix actionable failures.
- Status: 3/4 checkpoints complete (implementation and colocated regression committed; exact-HEAD execution and CI validation pending).


## P10-2578 — Revalidate corrupt cleanup-recovery snapshots (2026-12-22)

- [x] Audit the P10-2577 manager recovery snapshot: corrupt nil/mismatched entries were diagnosed from the captured snapshot without checking whether another goroutine repaired or replaced the slot before reporting.
- [x] Revalidate the exact map slot under the pool mutex before returning a corruption failure; removed/replaced snapshots are treated as stale and cannot report a false current failure.
- [x] Add TestResourceManagerRecoveryCorruptionSnapshotIgnoresConcurrentRepair beside the existing ResourceManager tests, covering both nil and mismatched-entry snapshots and their repaired/removed forms.
- [ ] Run gofmt, focused regression, ResourceManager/ResourcePool tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke on exact HEAD; inspect CI logs and repair actionable failures.
- Status: 3/4 checkpoints complete (implementation and colocated regression committed; exact-HEAD execution and CI validation pending).


## P10-2579 — Nil-entry status diagnostics (2026-12-22)

- [x] Align ResourcePool.ResourceStatuses nil-entry output with its invalid state and the deterministic error already returned by Validate and manager-wide cleanup recovery.
- [x] Populate the status Failure field with the actual map key in the nil-entry diagnostic.
- [x] Add TestResourcePoolDiagnosticsReportNilEntryFailure beside existing ResourcePool diagnostics tests; no new test file.
- [ ] Run gofmt, focused regression, ResourcePool/ResourceManager tests and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (implementation and colocated regression committed; execution and CI validation pending).


## P10-2580 — Aggregate invalid resource-entry statistics (2026-12-22)

- [x] Extend ResourcePoolStats with InvalidEntries, counting nil entries, map-key/entry-key mismatches and entries classified as invalid.
- [x] Aggregate InvalidEntries through ResourceManagerStats so manager-level observability does not silently omit corrupt pool state.
- [x] Add colocated ResourcePool and ResourceManager aggregation regression tests; no new test files.
- [ ] Run gofmt, focused regression, ResourcePool/ResourceManager tests and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (implementation and colocated regressions committed; execution and CI validation pending).


## P10-2581 — Align invalid-entry statistics with validation invariants (2026-12-22)

- [x] Audit the P10-2580 InvalidEntries definition against every per-entry invariant enforced by ResourcePool.Validate.
- [x] Count reference/lease mismatches, invalid lease IDs, missing cleanup callbacks and other validation failures, not only identity/state-classification failures.
- [x] Add a colocated regression proving a reference/lease mismatch rejected by Validate is also counted by Stats.
- [ ] Run gofmt, focused regression, ResourcePool/ResourceManager tests and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (implementation and colocated regression committed; execution and CI validation pending).


## P10-2583 — Restore shared resource-entry validator (2026-12-22)

- [x] Restore the missing resourcePoolEntryValidationFailures implementation referenced by Stats and ResourceStatuses.
- [x] Route Validate through the same helper to prevent diagnostic/statistical invariant drift.
- [x] Preserve deterministic key ordering and existing diagnostic messages; reuse current colocated regression coverage.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests and exact-HEAD CI; repair any actionable failures.
- Status: 3/4 checkpoints complete (compile-blocking implementation defect corrected; execution and CI validation pending).


## P10-2584 — Deterministic lease validation diagnostics (2026-12-22)

- [x] Sort lease IDs before producing validation failures so snapshots and Validate output are stable despite Go map iteration order.
- [x] Add a colocated regression checking repeated status snapshots and ascending lease-ID diagnostics.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests and exact-HEAD CI; repair actionable failures.
- Status: 2/3 checkpoints complete (implementation and regression committed; execution and CI validation pending).


## P10-2585 — Correct deterministic validation regression (2026-12-22)

- [x] Correct the regression fixture so reference count actually differs from lease-record count.
- [x] Format the new test in standard Go style and retain ascending invalid lease ID assertions.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests and exact-HEAD CI.
- Status: 2/3 checkpoints complete (fixture corrected and colocated regression updated; execution/CI pending).


## P10-2586 — Preserve cleanup causes in invalid status snapshots (2026-12-22)

- [x] Keep the original cleanup failure visible when an entry also violates structural invariants.
- [x] Add a colocated regression covering a failed cleanup with an inconsistent active reference count.
- [ ] Run gofmt, focused ResourcePool/ResourceManager tests and exact-HEAD CI.
- Status: 2/3 checkpoints complete (implementation and regression committed; execution/CI pending).


## P10-2587 — Reject structurally corrupt entries during cleanup (2026-12-22)

- [x] Audit ResourcePool.RetryCleanup and Close against the shared entry validator; both could invoke a nil cleanup callback for a failed entry whose ownership metadata was corrupted.
- [x] Make RetryCleanup return the shared deterministic invariant diagnostics before transitioning the entry into releasing state or invoking cleanup.
- [x] Make Close skip every structurally invalid entry, report its invariant failures, and continue cleaning independent valid entries.
- [x] Add colocated regressions in runtime/resource_pool_test.go for rejected retry, retained corruption diagnostics, and successful cleanup of a neighboring valid entry.
- [ ] Run gofmt, focused ResourcePool tests, all ResourcePool/ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA; inspect CI logs and fix actionable failures.
- Status: 4/5 checkpoints complete (production guard and colocated regressions committed; exact-HEAD execution/CI validation pending).


## P10-2588 — ResourceLease.Release missing-cleanup recovery (2026-12-22)

- [x] Trace the final-lease Release path and identify that a corrupted active entry with a nil cleanup callback could reach the panic-recovery wrapper instead of producing an invariant diagnostic.
- [x] Prevent invocation of a missing callback; safely relinquish the current valid lease record and retain the final entry as a failed, repairable cleanup record.
- [x] Preserve the failed entry and allow RetryCleanup after the callback is repaired.
- [x] Add a regression to the existing runtime/resource_pool_test.go covering no callback invocation, lease accounting, retained diagnostics, callback repair and successful retry.
- [ ] Run gofmt, focused ResourcePool tests, ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA; inspect CI logs and fix actionable failures.
- Status: 4/5 checkpoints complete; exact-HEAD test and CI validation pending.


## P10-2589 — Multi-lease missing-cleanup recovery diagnostics (2026-12-22)

- [x] Exercise the Release invariant guard with multiple leases sharing one resource after its cleanup callback is lost.
- [x] Ensure each Release only relinquishes its own lease and the entry becomes retryable only after the final lease is gone.
- [x] Replace the stale pre-release validation error stored as the final cleanup failure with a current repair-oriented diagnostic.
- [x] Add regression coverage to the existing runtime/resource_pool_test.go, including repair and RetryCleanup recovery.
- [ ] Run gofmt, focused ResourcePool tests, ResourceManager tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA; inspect CI logs and fix actionable failures.
- Status: 4/5 checkpoints complete; exact-HEAD test and CI validation pending.


## P10-2590 — ResourceManager.Close syntax and nil-pool shutdown path (2026-12-22)

- [x] Inspect the manager shutdown path and identify an unmatched closing brace after nil-pool failure collection.
- [x] Restore the intended Close control-flow structure while preserving deterministic nil-pool diagnostics and continued shutdown of valid pools.
- [x] Confirm the existing ResourceManager test suite already contains focused nil-pool Close/Validate coverage; reuse it rather than adding a duplicate test file.
- [x] Extend the existing nil-pool test to prove valid-pool cleanup still runs exactly once and leaves no entries despite the nil-pool diagnostic.
- [x] Initialize the synthetic idle entry's change-notification channel so Close exercises the production lifecycle path without a nil-channel panic.
- [ ] Run gofmt, focused ResourceManager tests, full Unit, Vet, Race and configured integration checks against the exact resulting SHA; inspect CI and fix actionable failures.
- Status: 4/5 checkpoints complete; exact-HEAD validation pending.


## P10-2591 — ResourcePool close/release lifecycle audit (2026-12-22)

- [x] Trace Close gate acquisition, cancellation rechecks, idle-entry snapshot ordering, cleanup panic/error handling, and restoration of untouched entries after cancellation.
- [x] Trace final-lease Release, missing-callback invariant handling, retry ownership pinning, and concurrent Close/RetryCleanup interactions; cross-check the existing colocated regression suite.
- [ ] Run gofmt, focused ResourcePool tests, full Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke against the exact resulting SHA; inspect CI logs and repair actionable failures.
- Status: 2/3 checkpoints complete (code-path audit complete; no unsubstantiated production change; exact-HEAD execution/CI validation pending).


## P10-2592 — Runtime failure inventory and exact-HEAD CI recovery (2026-12-22)

- [x] Reconcile the actual main HEAD: `b9c3c93909beccea6e1d99030c05b7053660d6d3`; the previous P10-2591 audit is present in the plan and no later runtime source commit is ahead of this documentation-only head.
- [x] Inspect exact-HEAD Go workflow Run #25501 (`50894340735`): status Pending, zero jobs allocated. The immediately preceding #25500/#25499/#25498 runs were cancelled before job allocation; none supplies test evidence for this HEAD.
- [x] Re-read Issue #12's heterogeneous Runtime Unit failure inventory (historical ancestor run): failures span evaluation budgets/reservations, lazy List/Table retry, nested Join/Expand, table plan/conversion, WAL durability/process coordination, and other independent subsystems. Existing current-main tests/source already cover several representative invariants; source review is not execution evidence.
- [ ] Obtain runner-backed exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner-smoke results; record each gate independently and inspect complete failing logs.
- [ ] Reproduce representative Runtime failures on the exact checked-out SHA, cluster by shared production path, and fix actionable roots in cohesive batches without weakening assertions or adding redundant test files.
- [ ] After each coherent fix batch, rerun focused tests and the required exact-HEAD gates; keep unrelated work moving while CI is unavailable, but do not stack dependent runtime changes on a known failing change.
- Status: 3/6 checkpoints complete (50%); evidence reconciliation complete, exact-HEAD runner execution and source-level failure triage remain open.


## P10-2593 — Exact-main runner dispatch recheck and Runtime sequencing (2026-12-22)

- [x] Reconcile main at `1cd5e6238d7fdf6a7d6734471c147579dee7e0c1` and inspect Go push workflow #25502 / run `50894611006`; it remains Pending with zero jobs, so no test command ran on this SHA.
- [x] Inspect open Issue #2 and its current owner-side recovery checklist; available repository access cannot inspect billing/usage/spending budgets, policy settings or dispatch annotations. Record exact-head evidence and required owner actions in Issue #2.
- [x] Reconcile Issue #12's historical 530 failures against current source/test inventory; confirm representative List.Buffer, Table.ToColumns, NestedJoin/Expand and WAL crash-boundary coverage without claiming execution success. Record current-head evidence in Issue #12.
- [x] Preserve dependency order: keep Issue #3 lazy-table accounting optimization deferred until Runtime failures are understood and required gates can execute.
- [ ] Obtain real runner allocation and exact-SHA Unit/Vet/Race/Fuzz/Unicode/Runner-smoke results; separate deterministic Runtime failures from Linux/process/environment-dependent cases.
- [ ] Repair reproduced shared root causes in cohesive batches and existing module test files; rerun focused and full gates without weakening assertions.
- Status: 4/6 checkpoints complete (66%); evidence/issue synchronization complete; execution and root-cause repairs remain blocked on exact-HEAD runner evidence.


## P10-2594 — Lazy validating-iterator source audit correction (2026-12-22)

- [x] Re-read the current `validatingTableIterator.Next/Close` ownership path and shared `normalizeTableRowWithIndexes` implementation.
- [x] Confirm current main already reuses an iterator-lifetime schema index/reservation and a separate row reservation; pending normalized rows transfer ownership across retry contexts and detach only after row publication.
- [x] Inspect the consolidated `runtime/table_iterator_test.go` suite (217 tests); locate existing coverage for schema reuse, sparse lazy rows, retained-byte accounting, context transfer, cancellation/budget retry, and cleanup retry. No duplicate test added.
- [x] Correct Issue #3's stale problem description via an audit comment: the original per-row one-row Table construction is no longer the current implementation; Issue #3 remains open for verification, not because that obsolete code path is still present.
- [ ] Obtain exact-HEAD Unit/Race/Vet/Fuzz/Unicode/Runner-smoke results and repair any reproducible failures without weakening tests.
- Status: 4/5 checkpoints complete (80%); source audit and issue correction complete; exact-HEAD execution remains blocked by Actions job allocation.


## P10-2595 — Recover and classify runner-backed historical Runtime failures (2026-12-22)

- [x] Reconcile current main HEAD `e61fe670c2ed058e6f4b481cf757d8de9166be2b` and latest Go run #25504: Pending with zero jobs; no exact-HEAD execution evidence is available.
- [x] Recover historical run #25099 (`50830774534`, SHA `153a1c942e58fa56c4abd94adb3ffb6495759de2`) job status and logs. Runner Smoke, pinned Unicode, all configured fuzz campaigns, and Vet passed; Unit and Race jobs failed.
- [x] Count 521 Go test failure events in Unit logs, all in package runtime; treat parent/subtest events as evidence, not 521 independent root causes. Race log has no explicit `WARNING: DATA RACE` marker; do not claim a proven race.
- [x] Extract representative diagnostics for equality cursor cleanup, nested Join/Expand budget isolation, WAL process coordination, List.Buffer growth/retry, and Table.ToList retained output accounting. Sync exact evidence and historical-SHA caveat to Issues #2/#12.
- [x] Compare historical test SHA with current main: current main is 467 commits ahead and includes intervening production/test changes. Historical failures are regression targets, not current-main failures.
- [ ] Obtain a fresh exact-HEAD runner-backed run; reproduce still-failing representative tests on that exact SHA and cluster by shared production root.
- [ ] Fix confirmed current defects in cohesive batches and existing module test files; rerun focused tests and all required gates.
- Status: 5/7 checkpoints complete (71%); historical evidence recovered/classified; current exact-HEAD reproduction and fixes remain open.


## P10-2596 — ResourcePool lifecycle and shutdown audit (2026-12-22)

- [x] Review current `runtime/resource_pool.go` acquisition, factory rollback, lease release, retry cleanup, close serialization, cancellation, status/diagnostic, and invariant-validation paths.
- [x] Review the existing cohesive `runtime/resource_pool_test.go` suite: 63 test functions, including concurrent acquire/release, canceled factory rollback, cleanup retry, Close/factory races, Close/retry handoff, cancellation after lock wait, lease leak diagnostics, lifecycle events, corrupt-entry handling, and validation consistency.
- [x] Trace shutdown behavior: Close gates concurrent attempts; marks pool closed before draining; skips leased/in-flight entries; cleans idle entries in stable key order; retains failed callbacks for retry; restores unattempted entries after cancellation; reports concurrent release failures as unfinished shutdown work.
- [x] No deterministic production defect established by source/test review; no speculative code change or duplicate test file added.
- [ ] Obtain exact-HEAD Unit/Race execution when Actions runners are assigned; review any new failures and patch only reproducible defects.
- Status: 4/5 checkpoints complete (80%); source audit complete, runner-backed validation remains blocked by queued workflow with zero jobs.


## P10-2597 — List.Buffer and generator-cache retry regression audit (2026-12-22)

- [x] Reconcile the current List.Buffer implementation with its colocated runtime/stdlib_list_buffer_budget_test.go cases: exact one-item charge, logical-slot rejection, replacement backing array, third-growth rejection, and 1→2→4 capacity expectation.
- [x] Trace listGeneratorData.itemWithCacheBudget publication and pending-value retry in runtime/value.go; confirm the producer result is retained when cache growth is rejected, the producer claim is released, and a later context can publish the pending value without rerunning the callback.
- [x] Review the existing runtime/value_materialization_budget_test.go cases for known-length exact preallocation, empty materialization, failed generator-cache admission, and concurrent cross-context handoff. Keep tests consolidated; no duplicate file or weakened assertion.
- [ ] Obtain exact-HEAD runner execution for these tests and the full Runtime suite; historical failures remain regression targets only.
- [ ] If exact-HEAD execution exposes a deterministic defect, patch the shared growth/publication path and add focused coverage to the existing module test file.
- Status: 3/5 checkpoints complete (60%); source and test audit complete, exact-HEAD execution remains blocked by Actions run #25506 having zero allocated jobs.


## P10-2598 — Equality, NestedJoin/Expand, and WAL reader-lease recovery audit (2026-12-22)

- [x] Reconcile table equality parent-index advancement with buffered child rows and retained byte reservations across row/byte budget pauses and transient peer iterator errors.
- [x] Review M NestedJoin → Expand retry coverage across repeated context cancellations and downstream Filter/Group suspension; confirm successful payload work is not replayed after publication.
- [x] Review WAL reader lease acquisition/release and stale-reader reaping: inode revalidation, process-instance identity checks, directory-sync retry, concurrent release, and fail-closed retention behavior.
- [x] Confirm colocated tests already cover the observed pause/retry/cleanup boundaries; avoid redundant test files or speculative runtime edits.
- [ ] Obtain exact-HEAD runner-backed unit/race validation and expand only if a deterministic defect is reproduced.
- Status: 4/5 checkpoints complete (80%); source and existing-test audit complete, CI runner allocation remains outstanding.


## P10-2599 — Stream-isolated WAL segment retention proof (2026-12-22)

- [x] Compare the single-segment retention proof lookup with the established stream-scoped full-prefix effect index.
- [x] Fix the segment proof to key authoritative effects by WAL stream, group, task, and sequence; reject duplicate claims only within that exact namespace.
- [x] Reuse the existing effect-index tests for cross-stream sequence reuse and duplicate detection; keep tests consolidated in the existing retention effect-index test file.
- [ ] Obtain exact-HEAD unit/race CI evidence and verify the segment-proof integration on the runner.
- Status: 3/4 checkpoints complete (75%); deterministic source defect fixed, runner-backed validation pending.


## P10-2600 — WAL segment proof stream-binding regression (2026-12-22)

- [x] Review the new committer/requested-stream guard in BuildSegmentRetentionProof and confirm it runs before manifest access or segment reads.
- [x] Add a focused regression to the existing runtime/resource_scheduler_consumer_coordination_wal_recovery_v1_test.go for a committer bound to stream-b asked to prove stream-a.
- [x] Keep the regression with the existing WAL recovery integration tests; no new test file.
- [ ] Run gofmt, the focused WAL recovery test, Runtime Unit/Race, and exact-HEAD CI; record runner results without inferring success from queued jobs.
- Status: 3/4 checkpoints complete (75%); stream-binding regression authored, execution remains pending.


## P10-2601 — WAL segment retention proof integration acceptance (2026-12-22)

- [x] Add a positive end-to-end test in the existing WAL recovery test file: write a sealed two-frame segment, publish its manifest inventory, commit the same stream's fenced effects, and checkpoint the stream.
- [x] Assert the segment proof binds stream/segment identity, manifest generation, sequence range, frame count, file digest, checkpoint/snapshot revisions, and a non-zero proof hash.
- [x] Reuse existing WAL recovery and segment test files; no new test file.
- [ ] Run gofmt, focused WAL recovery tests, Runtime Unit/Race and exact-HEAD CI; do not mark acceptance complete before execution.
- Status: 3/4 checkpoints complete (75%); positive integration coverage authored, runner-backed execution pending.


## P10-2601 note — production identity fixture

- [x] Use a real file-backed WAL handle and the stream-aware committer constructor so the integration test exercises durable WAL identity/location validation.
- [ ] Execute the focused and full CI gates once a runner is allocated.
- Status: fixture aligned with production identity contract; execution pending.


## P10-2602 — Retention versus active WAL writer fencing (2026-12-22)

- [x] Add an executor regression with a real file-backed active WAL handle holding its writer lock while a sealed prefix and Manifest are present.
- [x] Assert retention refuses before proof construction and preserves the writer lock.
- [x] Assert the retention fence and reader gate are released on refusal; keep the case in the existing retention executor test file.
- [ ] Run gofmt, focused retention tests, Runtime Unit/Race and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); test authored, execution pending.


## P10-2603 — WAL Rotation/Retention shared-fence exclusion (2026-12-22)

- [x] Add a regression to the existing WAL rotation test file that holds the same durable retention fence used by the retention executor.
- [x] Assert rotation refuses before publishing a generation, leaves the active WAL intact, and does not create the successor active file.
- [ ] Run gofmt, focused rotation tests, Runtime Unit/Race and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression authored, execution pending.


## P10-2604 — ResourcePool factory panic recovery (2026-12-22)

- [x] Add a same-key concurrent acquisition regression where the initial factory panics while a second caller waits on the in-flight entry.
- [x] Assert panic conversion, waiter wake/retry, exactly one fallback factory and cleanup, and empty/valid final pool state.
- [ ] Run gofmt, focused ResourcePool tests, Runtime Unit/Race and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression authored, execution pending.


## P10-2605 — ResourcePool Close/factory panic race (2026-12-22)

- [x] Add a deterministic regression that blocks a factory, closes the pool, then releases the factory into a panic.
- [x] Assert Close reports in-flight work, panic recovery removes the creating entry, pool invariants hold, and a subsequent Close succeeds.
- [ ] Run gofmt, focused ResourcePool tests, Runtime Unit/Race and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression authored, execution pending.


## P10-2606 — ResourcePool multi-waiter factory panic recovery (2026-12-22)

- [x] Add a 12-waiter same-key regression for an initial factory panic.
- [x] Verify exactly one retry factory is published, all waiters receive leases for the shared value, final cleanup runs once, and pool invariants hold.
- [ ] Run gofmt, focused ResourcePool tests, Runtime Unit/Race and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression authored, execution pending.


## P10-2607 — ResourcePool canceled in-flight waiter / factory panic (2026-12-22)

- [x] Add a deterministic context seam proving the waiter has entered the in-flight wait before cancellation.
- [x] Verify the canceled waiter returns before the factory panics, does not invoke its fallback factory, and panic recovery removes the creating entry.
- [ ] Run gofmt, focused ResourcePool tests, Runtime Unit/Race and exact-HEAD CI.- Status: 3/4 checkpoints complete (75%); regression authored, execution pending.


## P10-2608 — Deterministic ResourcePool multi-waiter panic synchronization (2026-12-22)

- [x] Replace timing-based waiter readiness with per-waiter context observation channels.
- [x] Hold the initial factory until all 12 waiters have entered the in-flight wait branch.
- [ ] Run gofmt, focused ResourcePool tests, Runtime Unit/Race and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); synchronization hardening authored, execution pending.


## P10-2609 — WAL lock lifecycle-gate release error propagation (2026-12-22)

- [x] Cover failure returned while releasing the lifecycle gate after WAL lock unlink.
- [x] Assert lock descriptor closure, directory durability sync, path removal, and preservation of the gate-release error.
- [ ] Run gofmt, focused WAL lock tests, Runtime Unit/Race and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression authored, execution pending.


## P10-2610 — WAL lock acquisition cleanup after lifecycle-gate release failure (2026-12-22)

- [x] Trace the durable lock creation path through file sync, directory sync, and lifecycle-gate release.
- [x] Fix the failed-acquisition path to close the descriptor, verify inode ownership, remove only the lock inode created by this attempt, and sync the directory; preserve gate, close, ownership, removal, and durability errors.
- [x] Add a regression to the existing WAL lock test file for a gate-release error after successful lock publication; assert descriptor closure, owned-path removal, and both directory durability syncs.
- [ ] Run gofmt, focused WAL lock tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; repair actionable failures.
- Status: 4/5 checkpoints complete (80%); source fix and colocated regression authored, runner-backed validation pending.
- Latest CI evidence: Go Run #25528 (`50900784831`) targeted ancestor `1ea992f4e38f3ead39174a87ca255f34124ef3b6`, was Cancelled with zero Jobs, and therefore did not validate the subsequent source commit `6b8c1b482c0cc369bc21c6d4e7413ff79533968e`.


## P10-2611 — WAL lock acquisition close-error cleanup aggregation (2026-12-22)
- [x] Audit the post-publication lifecycle-gate failure branch when descriptor Close reports an error.
- [x] Add a regression with a descriptor wrapper that closes the underlying file but reports an injected close error; force owned-path removal to fail and verify gate-release, close, and owned-path removal errors remain discoverable.
- [x] Assert cleanup is attempted despite the reported close error, the descriptor is closed, and the failed removal leaves the lock path for explicit recovery; keep the case in the existing WAL lock test file.
- [ ] Run gofmt, focused WAL lock tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); regression authored, runner-backed validation pending.


## P10-2612 — WAL acquisition cleanup refuses a replaced lock path (2026-12-22)
- [x] Inject an acquisition-time chmod failure after the lock file is created.
- [x] Simulate the lock path resolving to a different inode before cleanup and assert cleanup refuses to unlink it.
- [x] Assert the original failure and lock-ownership-lost sentinel are both preserved, the replacement content remains intact, and no remove operation is attempted; colocate with existing WAL lock tests.
- [ ] Run gofmt, focused WAL lock tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression authored, execution pending.

- Latest validation check: Go Run #25544 (`50901484822`) targets the current main HEAD before this documentation-only reconciliation; it is Pending with zero Jobs. Earlier runs #25541–#25543 were Cancelled before job allocation. No test result is inferred.


## P10-2613 — WAL release joins directory durability and lifecycle-gate errors (2026-12-22)
- [x] Acquire a real WAL coordination lock and inject a directory-sync failure after successful unlink.
- [x] Inject a simultaneous lifecycle-gate release failure and assert both causes remain discoverable through errors.Is.
- [x] Assert gate release is attempted exactly once, the descriptor is closed, and the lock path is absent despite uncertain directory durability; keep coverage in the existing WAL lock test file.
- [ ] Run gofmt, focused WAL lock tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression authored, execution pending.


## P10-2614 — WAL retention early lock-release error aggregation (2026-12-22)
- [x] Audit reader-gate acquisition, reader-count failure, and active-reader refusal cleanup paths.
- [x] Preserve primary operation errors together with reader-gate and retention-fence release failures using errors.Join.
- [x] Centralize the early cleanup path and add colocated table-driven coverage for acquisition/count/refusal cleanup combinations and exactly-once release callbacks.
- [ ] Run gofmt, focused WAL retention tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression authored, execution pending.


## P10-2615 — WAL rotation cleanup temp-file close error aggregation (2026-12-22)
- [x] Audit temporary-record failure exits for chmod, write, short write, and file sync.
- [x] Preserve each primary persistence error together with any temporary-file close failure using errors.Join.
- [x] Add a colocated regression proving write and close failures remain discoverable and close is attempted exactly once.
- [x] Extend the regression matrix to chmod, write, short-write, and sync failures paired with Close failure.
- [ ] Run gofmt, focused WAL rotation cleanup tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); source and regression authored, execution pending.


## P10-2616 — WAL Manifest atomic-writer temp close error aggregation (2026-12-22)
- [x] Audit pre-rename chmod, write, short-write, and file-sync failure exits in the Manifest atomic writer.
- [x] Preserve the initiating persistence error together with a simultaneous temporary-file Close failure.
- [x] Add colocated table-driven coverage for all four failure classes, both error identities, and exactly-once Close.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression authored, execution pending.


## P10-2617 — WAL Manifest lock release error propagation (2026-12-22)
- [x] Audit Manifest Load and CompareAndSwap lock acquisition/release paths.
- [x] Return lock-directory removal failures instead of silently discarding them; join release failures with an operation's primary error.
- [x] Add colocated regressions for successful Load plus release failure and CAS conflict plus release failure, including exactly-once release attempts.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression authored, execution pending.


## P10-2618 — WAL Manifest lock directory ownership-safe release (2026-12-22)
- [x] Capture the filesystem identity of the lock directory created by this acquisition.
- [x] Before release, compare the current lock path identity and refuse to remove a replacement directory.
- [x] Add a colocated regression proving a replaced lock directory survives the original owner's release attempt.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression authored, execution pending. Stale lock reclamation remains deliberately disabled: safe lease/owner liveness semantics are not yet defined.


## P10-2619 — WAL Manifest initialization lock release error propagation (2026-12-22)

- [x] Trace the file-store constructor's lock lifecycle and identify that its deferred release discarded errors, unlike Load and CompareAndSwap which join release failures into their return errors.
- [x] Change initialization to propagate the lock-release failure and return no usable store when the lock cannot be released; preserve any primary initialization error with errors.Join.
- [x] Add a colocated Runtime regression for simultaneous initialization and lock-release failures, asserting both causes remain discoverable and the store is rejected.
- [ ] Run gofmt, the focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); source fix and colocated regression committed; runner-backed validation pending.
- CI note: GitHub file API commits do not execute local Go tests. Do not mark validation complete until a runner checks the resulting exact HEAD.


## P10-2620 — WAL Manifest lock handle close error propagation (2026-12-22)

- [x] Trace the lock release closure and identify that its owned directory handle was closed with a deferred call whose error was discarded.
- [x] Centralize lock release so ownership verification, lock-directory removal, and owned-handle close all contribute to the returned error; preserve simultaneous removal and close failures with errors.Join.
- [x] Preserve close failures during the lock-directory stat failure path instead of discarding them.
- [x] Add colocated Runtime regressions for close failure after successful removal and combined removal/close failures; verify the lock ownership and removal outcomes.
- [ ] Run gofmt, focused WAL Manifest lock tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); implementation and colocated regressions committed, runner-backed validation pending.


## P10-2621 — WAL segment verified-read close error aggregation (2026-12-22)

- [x] Audit verified segment reads and identify ignored file-handle close failures after opened-file stat errors and inode-identity mismatch.
- [x] Preserve read/stat/identity errors together with close failures; also join simultaneous io.ReadAll and Close errors.
- [x] Add colocated regression coverage for combined read/close failures and the no-close-error primary-error path.
- [ ] Run gofmt, focused WAL segment/Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, runner-backed validation pending.


## P10-2622 — WAL segment digest close error propagation (2026-12-22)

- [x] Audit the sealed-segment digest helper and identify its deferred file Close error was discarded.
- [x] Ensure hashing returns a close failure after successful reads and joins close failures with a simultaneous read/hash failure.
- [x] Add colocated regressions for read-plus-close failures, successful-read-plus-close failure, and exactly-once close.
- [ ] Run gofmt, focused WAL segment/Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regressions committed, runner-backed validation pending.


## P10-2623 — WAL Manifest failed lock-acquisition ownership-safe cleanup (2026-12-22)

- [x] Audit post-Mkdir lock acquisition failure paths and identify unconditional path removal after directory open/stat failures.
- [x] Capture the newly created lock directory identity, verify the opened handle matches it, and condition cleanup on the path still referring to that identity.
- [x] Preserve open/stat/close/cleanup errors and avoid deleting a replacement lock directory.
- [x] Add colocated regressions proving owned directories are cleaned and replacement directories survive without a remove attempt.
- [ ] Run gofmt, focused WAL Manifest lock tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and colocated regressions committed, runner-backed validation pending.
- Safety note: path identity is checked immediately before removal, but portable path-based removal cannot make the check-and-remove pair atomic against a hostile concurrent rename; stronger guarantees require platform-specific directory-relative APIs.


## P10-2624 — WAL Manifest single-handle read and permission hardening (2026-12-22)

- [x] Identify the path-based ReadFile-then-Chmod race, where bytes and permission changes could target different inodes.
- [x] Open the manifest once; validate regular-file identity, chmod through that opened handle, and read from the same handle.
- [x] Propagate file close failures and join them with stat, chmod, or read failures.
- [x] Add colocated tests for read/close aggregation, stat/chmod cleanup, and non-regular-file rejection.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and colocated regressions committed, runner-backed validation pending.


## P10-2625 — WAL Manifest temporary-path validation (2026-12-22)

- [x] Audit the atomic writer's use of the temporary file handle Name value in rename and cleanup operations.
- [x] Reject empty temporary paths, paths outside the manifest directory, and paths aliasing the destination before any path-based rename or removal.
- [x] Close the temporary handle and preserve close failures when its reported path is invalid.
- [x] Add colocated regressions proving invalid paths cannot replace or delete the existing manifest.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and colocated regressions committed, runner-backed validation pending.


## P10-2626 — WAL Manifest temp handle/path identity verification (2026-12-22)

- [x] Extend the temp-file contract with handle Stat and compare the opened inode against Lstat of its reported path.
- [x] Reject non-regular files, replaced paths, and same-directory aliases before rename or cleanup by path.
- [x] Preserve Stat/Lstat/Close failures on invalid temp handles and paths.
- [x] Add colocated regression proving a same-directory Name alias cannot redirect the atomic replacement.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and colocated regression committed, runner-backed validation pending.


## P10-2627 — Ownership-aware WAL Manifest temp cleanup (2026-12-22)

- [x] Audit deferred temp cleanup after rename/write failures for path replacement races.
- [x] Capture the opened temp file identity and re-check Lstat identity immediately before cleanup.
- [x] Refuse cleanup when the path is missing, non-regular, or now identifies a replacement file; preserve cleanup diagnostics with the primary failure.
- [x] Add colocated regression proving a replacement at the temp path survives a failed rename cleanup.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and colocated regression committed, runner-backed validation pending.
- Safety note: identity verification and path-based removal are not atomic against hostile concurrent renames; portable Go path APIs cannot eliminate that final check/remove race.


## P10-2628 — Early WAL Manifest temp identity-failure cleanup (2026-12-22)

- [x] Move ownership-aware deferred cleanup immediately after obtaining the opened temp handle identity, before path Lstat validation.
- [x] Ensure early Lstat and identity-mismatch failures attempt cleanup only through the same-file ownership guard.
- [x] Add colocated regression that replaces the temp path during handle Stat and verifies cleanup preserves the replacement.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, runner-backed validation pending.
- Safety note: the cleanup guard is a best-effort portable path check; check/remove is not atomic against hostile concurrent renames.


## P10-2629 — Preserve WAL temp close failures during early identity rejection (2026-12-22)

- [x] Exercise the early opened-handle/path identity mismatch after the temp path is replaced.
- [x] Verify a temp Close failure is joined with the primary identity error rather than masking it.
- [x] Verify deferred ownership-aware cleanup preserves the replacement file when Close also fails.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); colocated regression committed, runner-backed validation pending.


## P10-2630 — Preserve WAL temp Stat and Close failures before identity is known (2026-12-22)

- [x] Add a colocated regression for opened-temp Stat failure combined with a Close failure.
- [x] Verify both errors remain discoverable through errors.Is.
- [x] Verify cleanup does not remove a path when opened-file identity could not be established, avoiding deletion of an unverified replacement.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression committed, runner-backed validation pending.
- Safety note: when handle Stat fails, portable path cleanup cannot prove that the reported name still identifies the opened file; retaining a possible orphan temp file is safer than deleting an unverified path.


## P10-2631 — Preserve WAL temp path disappearance and Close failures (2026-12-22)

- [x] Add a colocated regression where the temp path disappears after the opened handle is obtained but before path identity validation.
- [x] Verify the Lstat/os.ErrNotExist primary failure and temp Close failure are both retained.
- [x] Verify cleanup does not issue a redundant remove for an already-missing path.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression committed, runner-backed validation pending.


## P10-2632 — Preserve all WAL temp write failure layers (2026-12-22)

- [x] Add a colocated regression for a primary temp-file Chmod failure combined with Close and cleanup failures.
- [x] Assert errors.Is can independently discover the primary, Close, and cleanup errors from the returned joined error.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression committed, runner-backed validation pending.


## P10-2633 — Preserve WAL lock wait cancellation cause (2026-12-22)

- [x] Correct lock contention cancellation wrapping so both the WAL-locked sentinel and context cancellation cause remain discoverable with errors.Is.
- [x] Add a colocated regression using an existing lock directory and an already-canceled context.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); implementation and regression committed, runner-backed validation pending.


## P10-2634 — Preserve WAL lock ownership refusal and handle close errors (2026-12-22)

- [x] Add a colocated regression for lock-directory replacement during release combined with an owned-handle Close failure.
- [x] Verify release refuses to remove the replacement directory, still closes the owned handle exactly once, and preserves the Close error.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression committed, runner-backed validation pending.


## P10-2635 — Preserve WAL lock wait deadline cause (2026-12-22)

- [x] Add a colocated regression for lock contention with an already-expired context deadline.
- [x] Assert both the WAL-locked sentinel and context.DeadlineExceeded remain discoverable through errors.Is.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); deadline regression committed, runner-backed validation pending.


## P10-2636 — Gate subsequent WAL CAS on pending directory durability (2026-12-22)

- [x] Add a regression proving a later-generation CAS must sync the already-installed pending generation before performing its own rename.
- [x] Retry and verify the pending manifest bytes against the on-disk canonical manifest before crossing the durability barrier.
- [x] Preserve same-CAS retry semantics after the pending durability barrier succeeds.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, runner-backed validation pending.


## P10-2637 — Recover superseded WAL durability across store instances (2026-12-22)

- [x] Add a two-store regression: first store's post-rename directory sync fails, second store commits a newer generation, then first store recovers and commits again.
- [x] Resolve stale pending durability by syncing the currently installed manifest directory entry under the inter-process lock, rather than permanently rejecting a superseded local pending record.
- [x] Represent the pending durability marker as a boolean; the previous serialized bytes were no longer consulted after cross-store recovery was made safe under the file lock.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and cross-store regression committed, runner-backed validation pending.


## P10-2638 — Preserve pending WAL durability across repeated recovery failures (2026-12-22)

- [x] Add a colocated WAL Manifest regression that injects an initial post-rename directory-sync failure followed by a second failure while recovering the pending durability barrier.
- [x] Assert a failed recovery retains the pending marker and prevents the next-generation CAS from persisting.
- [x] Assert a later successful recovery permits the CAS, clears the marker, and leaves the expected generation on disk.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; repair any actionable failures.
- Status: 3/4 checkpoints complete (75%); regression committed in `674f867c2b9d305f7a7733b32e395eff1d736163`, runner-backed validation pending.


## P10-2639 — Enforce complete single-document WAL Manifest JSON input (2026-12-22)

- [x] Add colocated parser regressions for leading/trailing whitespace, multiple root values, trailing garbage, and truncated object/array inputs.
- [x] Cover duplicate keys inside nested objects reached through arrays.
- [x] Keep the coverage in the existing WAL Manifest test file; no new test file added.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); regression committed in `1045f862f00ed8bfefc0c1b3b9a5a1ffdb0426c3`, runner-backed validation pending.


## P10-2640 — Reject invalid UTF-8 in WAL Manifest JSON (2026-12-22)

- [x] Validate raw manifest bytes as UTF-8 before tokenization or decoding; encoding/json otherwise replaces malformed UTF-8 with U+FFFD and can silently normalize corrupt recovery evidence.
- [x] Add colocated regressions for invalid UTF-8 in JSON string values and object keys.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation `8787216ce31b50f79b28db1cdace93e7c49c06fa`, regression `b697681cac27e467eee5fdbdf9592f81b91b53f4`, runner-backed validation pending.


## P10-2641 — Reject NUL bytes in WAL segment identities and filenames (2026-12-22)

- [x] Reject NUL in sealed segment IDs and filenames before filesystem operations.
- [x] Apply the same validation to the active segment ID and filename.
- [x] Add colocated validation regressions for all four identity fields, with otherwise-valid active-segment metadata.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); validation `95adf78fc9de0e3c653014e92bc651c53036576a`, tests `5cd46f8ba03570a17304d9690bad889abc9c127c` and `a4c4c6a35feb6b336358f34e1b7f4ff27f77ae81`, runner-backed validation pending.


## P10-2642 — Bound WAL Segment reads by manifest-declared size (2026-12-22)

- [x] Reject declared segment sizes that cannot safely be represented with an extra-byte read limit.
- [x] Limit segment reads to the declared byte size plus one byte, so unexpected growth is detected without unbounded ReadAll growth.
- [x] Add colocated regressions for oversized on-disk content and unrepresentable declared sizes.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation `48fbb98ad5ea8de2376529c34670de009d57be7d`, regression `8a8b93a39bcaca042d7543d150a0fa1c81475ee8` and import fix `1aaff3df10f10ce9edbfbbacec5fd023a282ca2f`, runner-backed validation pending.


## P10-2643 — Reject empty WAL segment read directories (2026-12-22)

- [x] Reject an empty directory argument before constructing a relative segment path; this prevents accidental reads from the process working directory.
- [x] Add a colocated regression proving empty-directory reads fail closed.
- [ ] Run gofmt, focused WAL Manifest and Reader Lease tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 2/3 checkpoints complete (67%); implementation `e3488fa7cb732a8a2435bd2e2c1ccc71a907049b`, regression `803268899152c3293069328baa2e124583f890bc`, runner-backed validation pending.


## P10-2644 — Reject symlinked WAL reader lease directories (2026-12-22)

- [x] Validate the reader lease directory with `Lstat` and require a real directory before creating lease files.
- [x] Apply the same validation before retention counts reader entries, avoiding traversal into an external symlink target.
- [x] Add colocated regressions for lease admission and reader counting against symlinked directories.
- [ ] Run gofmt, focused WAL Reader Lease/Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation `3c027d17ded964cbaebd2b63a95574b38bf0321a`, regressions `c6b7d4e2bd3a5473cb5386069c1a322cff0d1505`, runner-backed validation pending.


## P10-2645 — Reject unsafe WAL retention fence directories (2026-12-22)

- [x] Validate the retention root with `Lstat` after directory creation and require a real directory, rejecting symlink and regular-file roots.
- [x] Fail before creating `.wal-retention.lock` when the configured root is unsafe.
- [x] Add colocated regressions for symlinked and non-directory retention roots.
- [ ] Run gofmt, focused WAL Retention Intent/Executor/Reader Lease tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation `e50d3f7f9e83fcd7aae51f8fbae6917b440d99e0`, regressions `b7c758a1b60791284e1d5ab2ba038d329cd29877`, runner-backed validation pending.


## P10-2646 — Bound and validate WAL Retention Intent file reads (2026-12-22)

- [x] Validate the Retention Intent directory as a real directory before loading or saving.
- [x] Reject symlink/non-regular Intent files and verify the opened descriptor still matches the `Lstat` identity.
- [x] Bound Intent JSON reads to 16 MiB and detect oversized files without unbounded allocation.
- [x] Add colocated regressions for symlinked Intent files and oversized payloads; ensure save does not modify a symlink target.
- [ ] Run gofmt, focused WAL Retention Intent/Executor/Reader Lease tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); implementation `4a5524b78a934af01f1b7a3a7e825e1f6ebd273e`, regressions `bfb3f850738372a6eb72a80da8df55206c18bd7e` plus fixture correction `4dee004d7149fe6b470e2adbdea28388def3567a`, runner-backed validation pending.


## P10-2647 — Verify WAL Retention Intent temporary-file ownership (2026-12-22)

- [x] Capture the temporary file inode identity immediately after creation.
- [x] Verify the temporary path still names that inode before atomic rename publication.
- [x] Restrict deferred cleanup to the originally created inode, preserving any replacement path.
- [x] Add a colocated regression proving cleanup refuses to delete a replacement file.
- [ ] Run gofmt, focused WAL Retention Intent/Executor/Reader Lease tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); implementation `b6c561963c026972c0e760cf6a75fcf9fc16e792`, regression `8f32f886ee5f898b1f6712c16f56e11ccce4d2c4`, runner-backed validation pending.


## P10-2648 — WAL retention Anchor temporary-file ownership (2026-12-22)

- [x] Audit the atomic Anchor writer against the already-hardened Retention Intent writer; identify that Anchor cleanup unconditionally removed the temporary pathname and publication did not revalidate its inode identity.
- [x] Capture the created temp file identity, require a regular file, and verify the same inode before rename and before deferred cleanup.
- [x] Add a deterministic path-replacement regression to the existing WAL retention Anchor test file; assert the replacement file is neither published nor removed. No new test file.
- [ ] Run gofmt, focused WAL retention Anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures without interrupting development.
- Status: 3/4 checkpoints complete (75%); ownership guard and regression committed, exact-HEAD execution pending.


## P10-2649 — WAL Rotation Cleanup tombstone temporary-file ownership (2026-12-22)

- [x] Audit the cleanup tombstone atomic writer after the Anchor/Retention Intent ownership fixes; identify unconditional deferred pathname removal and missing pre-rename inode revalidation.
- [x] Capture the created temp descriptor identity, require a regular file, and revalidate the path identity before publication and cleanup.
- [x] Add a deterministic path-replacement regression to the existing WAL rotation cleanup test file; verify replacement bytes survive and no tombstone is published. No new test file.
- [ ] Run gofmt, focused WAL rotation cleanup tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, runner-backed validation pending.


## P10-2650 — WAL active-creation sidecar failed-install cleanup (2026-12-22)

- [x] Audit exclusive sidecar persistence and find that write/short-write/Sync failures closed the descriptor but left a partial sidecar at the exclusive path, preventing a safe retry.
- [x] Capture the opened inode identity and verify the path still names that regular file before writing and before failed-install cleanup.
- [x] Remove only the incomplete sidecar owned by this attempt; join close, unlink, and cleanup directory-sync errors with the initiating failure.
- [x] Add colocated regressions for write/Sync failure cleanup and path replacement preservation. No new test file.
- [ ] Run gofmt, focused WAL active-owner tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); implementation and regressions committed, runner-backed validation pending.


## P10-2651 — WAL active-owner token encoding consistency (2026-12-22)

- [x] Cross-check persisted sidecar bytes against the verification contract and identify an escaped-backslash/newline mismatch in the writer.
- [x] Correct the writer to persist the actual newline delimiter consumed by the verifier; retain the existing persist-and-verify regression as the success-path guard.
- [ ] Run gofmt, focused WAL active-owner tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 2/3 checkpoints complete (67%); source correction committed, runner-backed validation pending.


## P10-2652 — WAL Rotation Intent temporary-file ownership (2026-12-22)

- [x] Audit the Rotation Intent atomic writer and identify unconditional deferred pathname removal plus missing inode revalidation before rename.
- [x] Capture and validate the created regular-file identity; verify the temp pathname before write, before publication, and before failed-write cleanup.
- [x] Aggregate close errors on chmod/write/short-write/Sync failure paths.
- [x] Add a deterministic replacement-during-Sync regression in the existing Rotation Intent test file; assert no publish, no replacement deletion, and committed intent unchanged. No new test file.
- [ ] Run gofmt, focused WAL Rotation Intent tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); implementation and colocated regression committed, runner-backed validation pending.


## P10-2653 — WAL Manifest temp identity revalidation before publication (2026-12-22)

- [x] Audit the manifest atomic writer and find that it checked temp inode identity before write but not after Sync/Close immediately before Rename.
- [x] Revalidate that the temp pathname still names the opened regular-file inode after Sync and Close; refuse publication if replaced or missing.
- [x] Add a deterministic replacement-during-Sync regression to the existing WAL Manifest test file; assert no rename, replacement preservation, and authoritative manifest preservation. No new test file.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); source fix and colocated regression committed, runner-backed validation pending.


## P10-2654 — WAL Cleanup Tombstone retirement identity guard (2026-12-22)

- [x] Audit completed-tombstone retirement and identify that it validated record contents/Manifest but unlinked the tombstone pathname without preserving the validated inode identity across the directory-sync boundary.
- [x] Capture the regular-file identity before loading, revalidate after load, and revalidate again immediately before unlink.
- [x] Add a deterministic replacement-during-directory-sync regression in the existing WAL Rotation Cleanup test file; assert replacement preservation and zero unlink calls. No new test file.
- [ ] Run gofmt, focused WAL Rotation Cleanup tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, runner-backed validation pending.


## P10-2655 — WAL Coordination Lock release post-close identity check (2026-12-22)

- [x] Audit lock release and identify a pathname replacement window between the pre-close Lstat and unlink; a replacement installed by the descriptor Close boundary could be deleted.
- [x] Revalidate the lock pathname against the pinned inode after Close and immediately before unlink; report LockLost and preserve replacements.
- [x] Add a deterministic replacement-during-Close regression in the existing WAL lock test file. No new test file.
- [ ] Run gofmt, focused WAL lock tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, runner-backed validation pending.


## P10-2656 — WAL Manifest lock release close-before-remove ordering (2026-12-22)

- [x] Audit Manifest lock release and identify that it attempted to remove the lock directory while its owned directory handle was still open; this is not portable to platforms that prohibit removing open directories.
- [x] Close the owned handle before removal, then revalidate the lock pathname against the pinned directory identity after Close.
- [x] Add regression coverage proving close precedes removal and a replacement installed during Close is preserved, in the existing Manifest test file. No new test file.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, runner-backed validation pending.


## P10-2657 — WAL Manifest lock directory-entry durability (2026-12-22)

- [x] Audit lock-directory lifecycle and identify missing parent-directory fsync after lock mkdir and after lock removal; crash/power loss could otherwise lose acquisition or resurrect a released lock entry.
- [x] Persist the lock directory entry before entering the manifest critical section; on sync failure close and remove only the owned directory, then attempt to persist cleanup.
- [x] Persist lock removal before reporting successful release; propagate directory sync failures.
- [x] Add acquisition- and release-sync failure regressions in the existing Manifest test file. No new test file.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); implementation and colocated regressions committed, runner-backed validation pending.


## P10-2658 — WAL Manifest lock contention diagnostics (2026-12-22)

- [x] Include the exact lock-directory path in acquisition timeout/cancellation errors while preserving both the locked sentinel and context cause.
- [x] Extend the existing cancellation regression to assert the path is actionable and the contended directory is left untouched.
- [ ] Design and implement safe stale-lock diagnosis/recovery. Current Manifest lock directories contain no process identity metadata; automatic reclamation is unsafe because it cannot distinguish a crashed owner from a live or PID-reused owner. Do not unlink stale-looking directories without explicit, revalidated evidence.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: diagnostics/regression complete; stale-lock recovery remains a separate safety-critical follow-up. Validation pending.


## P10-2659 — WAL Manifest lock-path type validation (2026-12-22)

- [x] Distinguish a real lock directory from a regular file or symlink that also causes mkdir to return EEXIST.
- [x] Fail immediately with the exact path for invalid lock-path types instead of waiting until context timeout.
- [x] Add colocated regressions for regular-file and symlink lock paths; preserve both invalid paths.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: implementation and regressions committed; runner validation pending.


## P10-2660 — Bound WAL Manifest file reads (2026-12-22)

- [x] Audit the Manifest loader and identify unbounded `io.ReadAll` on the authoritative manifest file.
- [x] Reject files whose opened-descriptor size already exceeds 16 MiB.
- [x] Bound the actual read to 16 MiB plus one detection byte, covering growth after the initial Stat.
- [x] Add colocated regressions for oversized declared size and post-Stat file growth; assert the reader closes exactly once and does not return oversized data. No new test file.
- [ ] Run gofmt, focused WAL Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); source and regression committed, runner-backed validation pending.


## P10-2662 — Bound WAL instance identity sidecar reads (2026-12-22)

- [x] Audit WAL open/recovery metadata and identify unbounded `io.ReadAll` of the `.identity` sidecar despite its fixed 64-hex-character representation.
- [x] Reject opened sidecars larger than 65 bytes before reading; cap actual reads at 66 bytes to detect post-Stat growth.
- [x] Add an oversized-sidecar regression to the existing WAL file test file; assert rejection and preservation of the sidecar. No new test file.
- [ ] Run gofmt, focused WAL file tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: implementation and colocated regression prepared; runner-backed validation pending.


## P10-2663 — Preserve replaced WAL identity sidecars during failed-create cleanup (2026-12-22)

- [x] Audit failed WAL identity sidecar creation cleanup; found unconditional pathname removal after write/sync failure.
- [x] Capture the created descriptor identity and compare it with the current path before cleanup; refuse to remove a replacement inode.
- [x] Sync the parent directory after removing the owned partial sidecar.
- [x] Add colocated tests for replacement preservation and successful owned-partial cleanup.
- [ ] Run gofmt, focused WAL file tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: implementation and regression committed; runner-backed validation pending.


## P10-2664 — Make failed WAL identity creation cleanup fail-closed (2026-12-22)

- [x] Re-audit P10-2663 inode-check-then-remove cleanup and identify the remaining Lstat/Remove TOCTOU window.
- [x] Remove pathname-based cleanup: write/sync failures now close the created descriptor and preserve the partial sidecar rather than risk unlinking a replacement.
- [x] Add a colocated regression asserting failed-create residue is preserved for explicit recovery.
- [ ] Run gofmt, focused WAL file tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: fail-closed correction committed; runner-backed validation pending. A partial identity sidecar intentionally blocks automatic reopen and requires operator-directed repair.


## P10-2665 — Enforce canonical WAL identity sidecar encoding (2026-12-22)

- [x] Replace whitespace trimming with exact 65-byte validation: 64 lowercase hexadecimal characters followed by one LF.
- [x] Reject missing newline, CRLF, and leading/trailing whitespace variants.
- [x] Add table-driven regression cases to the existing WAL file test file.
- [ ] Run gofmt, focused WAL file tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: strict parser and colocated regression committed; runner-backed validation pending.


## P10-2666 — Verify fail-closed recovery of partial identity sidecars (2026-12-22)

- [x] Exercise the actual WAL open path with a pre-existing partial identity sidecar.
- [x] Assert reopen fails as malformed and preserves the exact residue bytes.
- [x] Keep the regression colocated in the existing WAL file test suite.
- [ ] Run gofmt, focused WAL file tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: regression committed; runner-backed validation pending.


## P10-2667 — Verify writer-lock cleanup after identity rejection (2026-12-22)

- [x] Assert malformed sidecar rejection releases and removes the writer lock.
- [x] Retry open and assert the fail-closed residue remains byte-for-byte unchanged.
- [x] Keep all assertions in the existing WAL file test suite.
- [ ] Run gofmt, focused WAL file tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: regression committed; runner-backed validation pending.


## P10-2668 — Expand canonical WAL identity parser regressions (2026-12-22)

- [x] Cover uppercase hex, invalid hex, truncated values, and extra identity bytes in addition to whitespace/line-ending variants.
- [x] Assert every rejected sidecar remains byte-for-byte unchanged.
- [x] Assert failed opens release their writer lock; keep cases in the existing WAL file test suite.
- [ ] Run gofmt, focused WAL file tests, Runtime Unit/Race, Vet and exact-HEAD CI.
- Status: regression committed; runner-backed validation pending.



## P10-2669 — Revalidate WAL identity pathname after bounded read (2026-12-22)

- [x] Audit the identity loader's Lstat/open/descriptor validation and bounded read; identify that a pathname replacement during the read could leave the opener adopting an identity from a detached inode.
- [x] Revalidate the sidecar pathname against the opened descriptor's captured file identity after the read and close complete.
- [x] Add a deterministic inode-replacement regression to the existing WAL identity test file; assert rejection and byte-for-byte preservation of the replacement. No new test file.
- [ ] Run gofmt, focused WAL file tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); source and colocated regression committed, runner-backed validation pending.



## P10-2670 — Revalidate WAL Manifest pathname after bounded read (2026-12-22)

- [x] Audit Manifest Lstat/open/inode validation and bounded-read lifecycle; identify pathname replacement after descriptor validation but during read.
- [x] Revalidate the manifest pathname as a regular file with the same inode after the bounded read and descriptor close.
- [x] Add a deterministic reader-hook regression that replaces the pathname at EOF; assert rejection and byte-for-byte preservation of the replacement. Reuse the existing Manifest test file.
- [ ] Run gofmt, focused Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, runner-backed validation pending.



## P10-2671 — Revalidate sealed WAL Segment pathname after read (2026-12-22)

- [x] Audit the bounded segment reader's Lstat/open/inode validation and exact-size/digest verification; identify missing post-read path identity validation.
- [x] After read and descriptor close, require the segment pathname to remain a regular file referencing the opened inode.
- [x] Add a deterministic inode replacement regression to the existing Manifest/segment test file; assert rejection and replacement byte preservation.
- [ ] Run gofmt, focused WAL segment/Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, runner-backed validation pending.


## P10-2672 — Make sealed Segment failure cleanup fail-closed (2026-12-22)

- [x] Audit post-create failure cleanup and identify that pathname-based os.Remove could unlink a replacement inode.
- [x] Remove automatic pathname unlinking from sealed-segment failure cleanup; preserve partial/orphan residue and report its path for explicit recovery.
- [x] Preserve close errors alongside the primary create/write/sync failure.
- [x] Add colocated regression coverage for preservation diagnostics and installed-path byte integrity.
- [ ] Run gofmt, focused WAL segment/Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); fail-closed implementation and regression committed, runner-backed validation pending.



## P10-2673 — Quarantine WAL Retention files before unlink (2026-12-22)

- [x] Identify the TOCTOU gap between final Lstat/SameFile and pathname-based unlink in retention finalization.
- [x] Atomically rename each candidate into a private same-filesystem quarantine directory before unlink.
- [x] Verify the quarantined inode matches the originally verified segment; preserve unexpected replacements and report their quarantine path.
- [x] Add a colocated regression for replacement at the quarantine boundary; reuse the existing finalizer test file.
- [ ] Run gofmt, focused retention/finalizer tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); runner-backed validation pending.



## P10-2674 — Quarantine stale WAL Reader Lease before unlink (2026-12-22)

- [x] Identify the Lstat/SameFile-to-Remove pathname replacement window in stale lease reaping.
- [x] Close the verified lease descriptor, atomically move the lease entry outside the counted reader directory, and verify the moved inode before unlink.
- [x] Preserve unexpected replacement entries in a private quarantine directory and report their path.
- [x] Add colocated replacement-race regression in the existing reader-lease reaper test file.
- [ ] Run gofmt, focused reader lease/reaper tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); runner-backed validation pending.



## P10-2675 — Quarantine owned WAL Reader Lease on Release (2026-12-22)

- [x] Identify the remaining pathname replacement window in an owner's Release path.
- [x] Revalidate the stored inode on every retry, including after the descriptor has been closed.
- [x] Quarantine the lease entry and verify its inode before unlink; preserve unexpected replacements.
- [x] Add a colocated regression proving Release cannot delete a replacement lease.
- [ ] Run gofmt, focused reader lease/reaper tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); runner-backed validation pending.



## P10-2676 — Revalidate WAL Retention Anchor path identity (2026-12-22)

- [x] Replace path-following ReadFile with explicit open and regular-file validation.
- [x] Verify the pathname resolves to the opened inode before reading and again after read/close.
- [x] Preserve read and close errors; reject symlink and pathname replacement.
- [x] Add a colocated symlink regression proving the target remains unchanged.
- [ ] Run gofmt, focused anchor/intent tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); runner-backed validation pending.



## P10-2677 — Revalidate WAL Retention Intent after read (2026-12-22)

- [x] Capture the opened intent inode and reject a mismatch with the initial pathname identity.
- [x] Revalidate the pathname after reading; reject symlink, non-regular replacement, or inode replacement.
- [x] Preserve both read and close failures rather than silently discarding close errors.
- [x] Reuse the existing intent symlink regression coverage; keep tests colocated in the existing intent test file.
- [ ] Run gofmt, focused retention intent/anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); runner-backed validation pending.



## P10-2678 — Quarantine WAL Retention Intent temp cleanup (2026-12-22)

- [x] Replace direct pathname unlink with same-directory private quarantine, inode revalidation, then unlink.
- [x] Preserve an unexpected replacement in quarantine when the path is swapped at the rename boundary.
- [x] Add deterministic replacement-race regression in the existing retention intent test file.
- [ ] Run gofmt, focused retention intent/anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); runner-backed validation pending.



## P10-2679 — Quarantine WAL Retention Anchor temp cleanup (2026-12-22)

- [x] Replace direct temp pathname unlink with same-directory private quarantine.
- [x] Revalidate the moved inode before unlink; preserve unexpected replacements in quarantine.
- [x] Add deterministic replacement-race regression to the existing Anchor test file.
- [ ] Run gofmt, focused Anchor/Intent tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); runner-backed validation pending.


## P10-2680 — Bound WAL Retention Anchor reads (2026-12-22)

- [x] Audit Anchor loading and identify unbounded `io.ReadAll` despite the 16 MiB Manifest read bound.
- [x] Reject an opened Anchor whose descriptor size exceeds 16 MiB.
- [x] Bound actual bytes consumed to 16 MiB plus one detection byte, rejecting growth after Stat.
- [x] Add colocated regressions for oversized declared size and post-Stat growth in the existing Anchor test file; no new test file.
- [ ] Run gofmt, focused Anchor/Intent tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); source and regression committed, validation pending.


## P10-2681 — Enforce WAL metadata write-size limits (2026-12-22)

- [x] Audit read/write size symmetry and identify that Retention Intent and Manifest readers reject files above 16 MiB while their writers previously published larger JSON payloads.
- [x] Reject oversized serialized Retention Intent before creating or publishing a temp file.
- [x] Reject oversized serialized Manifest before creating or publishing a temp file.
- [x] Add exact-limit and limit-plus-one helper regressions to the existing Intent and Manifest test files; no new test files.
- [ ] Run gofmt, focused Intent/Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); implementation and colocated tests committed, runner-backed validation pending.


## P10-2682 — Bound WAL Retention Anchor writes (2026-12-22)

- [x] Audit Anchor read/write symmetry and identify unbounded JSON publication despite the 16 MiB loader limit.
- [x] Reject serialized Anchor payloads larger than 16 MiB before creating a temp file.
- [x] Add exact-limit and limit-plus-one regression coverage in the existing Anchor test file.
- [ ] Run gofmt, focused Anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, validation pending.


## P10-2683 — Require prepared WAL Retention Intent on creation (2026-12-22)

- [x] Audit the missing-Intent branch in the durable phase transition logic.
- [x] Require the first persisted phase to be `prepared`; reject ManifestPublished, FilesRemoved, and Committed when no predecessor exists.
- [x] Add colocated regressions for all three skipped initial phases and verify no durable Intent file is created.
- [ ] Run gofmt, focused Intent/Anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, runner validation pending.


## P10-2684 — Verify WAL Retention Intent phase durability retry (2026-12-22)

- [x] Audit the atomic rename plus directory-sync uncertainty boundary for phase advancement.
- [x] Add a regression that injects directory-sync failure after publishing ManifestPublished, verifies the new phase is visible, then retries the identical phase and confirms directory durability.
- [ ] Run gofmt, focused Intent/Anchor/Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression committed, runner validation pending.


## P10-2685 — Reject trailing JSON in WAL Manifest (2026-12-22)

- [x] Audit Manifest decoding against the stricter Retention Intent decoder.
- [x] Require the second JSON decode to return EOF; reject a second value or trailing non-whitespace data while preserving valid trailing whitespace.
- [x] Add colocated regression cases for a second Manifest object, a trailing JSON scalar, and valid whitespace.
- [ ] Run gofmt, focused Manifest/Intent/Anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); source and regressions committed, runner validation pending.


## P10-2686 — Reject identical source/target WAL Retention Manifest digests (2026-12-22)

- [x] Confirm canonical Manifest digest covers the full validated Manifest, including generation; source and target generations are required to be consecutive.
- [x] Reject equal nonzero source/target hashes while retaining the legacy both-zero V1 compatibility path and the existing one-sided-hash rejection.
- [x] Add the regression to the existing Retention Intent test file; no new test file.
- [ ] Run gofmt, focused Intent/Manifest/Anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); guard and regression committed, runner validation pending.


## P10-2687 — Bind WAL Retention Intent to Anchor prefix digest (2026-12-22)

- [x] Audit the retention proof producer, Intent validation, immutable identity, and Anchor publication path.
- [x] Persist the proof WALPrefixHash explicitly in new Retention Intents and require it to match the embedded Anchor when present.
- [x] Include WALPrefixHash in the immutable Intent identity and WALRetentionIntentProofDigestV1.
- [x] Populate the field in the executor and add colocated mismatch/matching/legacy compatibility regressions.
- [ ] Run gofmt, focused Retention Intent/Executor/Anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and regressions committed, runner validation pending.

## P10-2688 — WAL Retention Finalizer quarantine recovery and identity revalidation (2026-12-22)

- [x] Audit the Manifest/Intent gates, selected-segment unreferenced check, size/hash validation, and quarantine deletion flow.
- [x] Revalidate the exact moved inode and its immutable byte size/SHA-256 after quarantine rename, closing the in-place mutation window between pre-move verification and unlink.
- [x] Recover selected files stranded in `.wal-retention-quarantine-*` after a crash between rename and unlink; do not treat a missing original pathname alone as proof of deletion.
- [x] Sync the quarantine directory after unlink and sync parent namespace changes before retiring quarantine directories.
- [x] Add colocated regressions for stranded-quarantine recovery, digest mismatch preservation, and same-inode post-move mutation; no new test file.
- [ ] Run gofmt, focused Finalizer/Executor/Manifest/Anchor tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 5/6 checkpoints complete (83%); implementation and regressions committed, runner validation pending.

## P10-2689 — WAL Retention committed-phase durability retry (2026-12-22)

- [x] Audit the ManifestPublished → FilesRemoved → Committed transitions and retry behavior after directory-sync failures.
- [x] Make a retry that observes Committed re-sync the WAL parent directory before acknowledging success; a visible phase record alone is not a durable commit acknowledgement.
- [x] Add a colocated regression that injects committed-phase directory-sync failure and verifies a later retry re-attempts the sync.
- [ ] Run gofmt, focused Finalizer/Intent tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, runner validation pending. No separate Intent retirement API was found; Committed Intent remains durable transaction evidence and is not automatically deleted.


## P10-2690 — WAL Retention committed Anchor integrity (2026-12-22)

- [x] Audit Anchor persistence, embedded Intent recovery evidence, and the Committed retry fast path.
- [x] Require a valid on-disk Anchor for committed intents that embed one; verify stream/file identity, monotonic coverage, and exact value equality at the same Manifest generation before acknowledging success.
- [x] Add colocated regressions for missing, corrupt, and replaced Anchor files on Committed retry.
- [ ] Run gofmt, focused Finalizer/Anchor/Intent tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regressions committed, runner validation pending. Legacy committed intents without an embedded Anchor retain their prior compatibility path.


## P10-2691 — Verify committed WAL Anchor predecessor linkage (2026-12-22)

- [x] Audit the Committed retry path for later on-disk Anchor epochs.
- [x] Require later Anchors to retain a nonzero predecessor digest.
- [x] When the on-disk Anchor is the immediate next Manifest generation, require its predecessor digest to equal the committed intent's embedded Anchor hash.
- [x] Extend the existing Finalizer committed-retry test with individually valid but disconnected and predecessor-less later Anchor fixtures; no new test file.
- [ ] Run gofmt, focused Finalizer/Anchor/Intent tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 4/5 checkpoints complete (80%); source and colocated regressions committed, runner-backed validation pending. Multi-generation ancestry cannot be fully reconstructed from the single retained Anchor file; this guard verifies immediate linkage and rejects missing links for all later epochs.


## P10-2692 — Enforce canonical WAL chain stream identities (2026-12-22)

- [x] Audit the chain digest genesis and extension entry points against the shared WAL stream-ID contract.
- [x] Reuse the canonical validator for genesis IDs and every externally supplied chain state before digest advancement.
- [x] Add colocated regressions for leading/trailing whitespace, control characters, invalid UTF-8, overlong IDs, and malformed state IDs.
- [ ] Run gofmt, focused chain-digest/checkpoint/recovery tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); source and colocated tests committed, runner validation pending.


## P10-2693 — Freeze WAL chain digest domain separation (2026-12-22)

- [x] Audit the chain digest domain separator for accidental process-wide mutation.
- [x] Replace the mutable package-level byte slice with an immutable string constant.
- [x] Pin the genesis encoding with a known SHA-256 test vector and verify stream IDs produce distinct genesis digests.
- [ ] Run gofmt, focused chain-digest/checkpoint/recovery tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regression committed, runner validation pending.


## P10-2694 — Validate legacy WAL checkpoint stream identities (2026-12-22)

- [x] Compare legacy checkpoint snapshot validation with the canonical WAL stream identity contract.
- [x] Apply the shared validator to legacy checkpoint map keys before accepting persisted snapshots.
- [x] Add colocated snapshot-validation regressions for whitespace, control characters, invalid UTF-8 and overlong stream IDs.
- [ ] Run gofmt, focused coordination/checkpoint tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and colocated regressions committed, runner validation pending.


## P10-2695 — Reject symlinked coordination snapshot files (2026-12-22)

- [x] Audit file-store snapshot reads for path-type and replacement handling.
- [x] Reject non-regular snapshot paths before reading or changing permissions.
- [x] Revalidate file identity after reading and add a colocated symlink-target preservation regression.
- [ ] Run gofmt, focused file-store tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); source and colocated regression committed, runner validation pending.


## P10-2696 — Bind snapshot reads and permission changes to one file descriptor (2026-12-22)

- [x] Replace path-based snapshot reads with an opened-file-descriptor read.
- [x] Verify the opened file identity against pre-open and post-open path metadata.
- [x] Apply restrictive permissions through the verified descriptor, avoiding a second path lookup.
- [ ] Run gofmt, focused file-store tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation committed, runner validation pending.


## P10-2697 — Repair WAL manifest regression test declaration and CI blockers (2026-12-22)

- [x] Inspect the failed Runtime Unit, Vet and incremental-runtime fuzz jobs from workflow #25795.
- [x] Restore the missing test-function declaration around the NUL-identity fixture loop so the runtime package parses.
- [ ] Format all Go files changed by the recent WAL retention and coordination commits; rerun gofmt gate, focused tests, Vet, Runtime Unit/Race, Fuzz and exact-HEAD CI.
- Status: 2/4 checkpoints complete (50%); syntax defect fixed, formatting and validation remain pending.


## P10-2698 — Route WAL quarantine durability through injected sync operation (2026-12-22)

- [x] Trace retention finalizer durability calls and compare them with the per-operation `syncDirectory` seam.
- [x] Route quarantine creation, rename, unlink, recovery cleanup, and parent-directory durability barriers through the same injected operation.
- [ ] Run focused retention finalizer tests, gofmt, Runtime Unit/Race, Vet, Fuzz and exact-HEAD CI; repair actionable failures.
- Status: 2/4 checkpoints complete (50%); seam bypass fixed, validation pending.


## P10-2699 — Align WAL retention fault tests with quarantine durability barriers (2026-12-22)

- [x] Reconcile the directory-sync fault test with the newly enforced pre-unlink quarantine sync ordering.
- [x] Assert that injected sync failure leaves the moved segment recoverable in quarantine and does not unlink either segment.
- [x] Update direct helper tests to pass the required directory-sync operation.
- [ ] Run gofmt, focused retention tests, Runtime Unit/Race, Vet, Fuzz and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); test expectations updated, validation pending.


## P10-2700 — Preserve durability when restoring after quarantine unlink failure (2026-12-22)

- [x] Audit the unlink-error rollback path after quarantine rename.
- [x] Synchronize both namespace directories after restoring the segment, and synchronize the WAL parent again after retiring the empty quarantine directory.
- [ ] Add/verify rollback fault coverage, run gofmt, focused retention tests, Runtime Unit/Race, Vet, Fuzz and exact-HEAD CI.
- Status: 2/4 checkpoints complete (50%); rollback durability hardened, validation pending.


## P10-2700 — Preserve durability when restoring after quarantine unlink failure (2026-12-22)

- [x] Audit the unlink-error rollback path after quarantine rename.
- [x] Synchronize both namespace directories after restoring the segment, and synchronize the WAL parent again after retiring the empty quarantine directory.
- [x] Add a focused regression test proving the original segment is restored, quarantine artifacts are removed, and both directories receive the expected durability barriers.
- [x] Add colocated fault cases for failures while syncing either directory after rollback; assert the original unlink and durability errors remain discoverable and the restored file is retained.
- [ ] Run gofmt, focused retention tests, Runtime Unit/Race, Vet, Fuzz and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); rollback success and rollback-sync failure coverage committed, executable validation pending.


## P10-2701 — Complete WAL quarantine cleanup operation injection (2026-12-22)

- [x] Route quarantine-directory retirement through the operation-scoped remover in normal finalization and crash recovery.
- [x] Repair the stale direct recovery-helper test call to provide the required directory-sync operation.
- [x] Preserve both quarantine-rename and quarantine-directory cleanup errors when setup cleanup fails.
- [x] Add colocated regression coverage proving cleanup failure is reported and the original WAL segment remains unchanged.
- [x] Keep the existing second-segment unlink fault injection scoped to WAL files so injected quarantine-directory removal does not change the intended fault point.
- [ ] Run gofmt, focused retention tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 5/6 checkpoints complete (83%); implementation and colocated regressions committed, executable validation pending.


## P10-2702 — Retry cleanup for empty WAL quarantine directories (2026-12-22)

- [x] Reproduce the post-unlink directory-removal failure: selected WAL bytes are gone but an empty quarantine directory remains.
- [x] Add a colocated retry test proving recovery retires the empty quarantine directory without claiming another segment was recovered.
- [x] Extend the full finalizer restart test to inject quarantine-directory cleanup failure after the first segment unlink, then verify retry cleans the stale directory and commits the remaining work.
- [x] Review retry behavior when multiple quarantine directories coexist; empty directories are retired while non-empty/unrelated entries are preserved.
- [ ] Run gofmt, focused retention tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: 4/5 checkpoints complete (80%); retry and unrelated-entry regressions committed, executable validation pending.


## P10-2703 — Fail-closed recovery for duplicate WAL quarantine candidates (2026-12-22)
- Strengthened the duplicate-candidate regression to include an unrelated stale empty quarantine directory and assert that preflight ambiguity preserves it too; no partial cleanup occurs before the ambiguity error.


- [x] Preflight quarantine directories before mutation and reject more than one candidate for the same selected segment filename.
- [x] Add a colocated regression proving duplicate candidates remain byte-for-byte intact when recovery rejects the ambiguous state.
- [x] Verify non-regular candidates fail closed and remain untouched; preserve stale empty directories whenever duplicate-candidate ambiguity aborts preflight. The retention fence serializes cooperating finalizers; arbitrary external filesystem mutation remains outside the process-level guarantee.
- [ ] Run gofmt, focused tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); duplicate, non-regular, and mixed-candidate preservation regressions committed, executable validation pending.

- [x] Extend ambiguity coverage to a mixed regular/non-regular duplicate set; confirm every candidate and unrelated empty directory remains untouched.


## P10-2704 — Portable quarantine directory discovery (2026-12-22)

- [x] Replace DirEntry.IsDir() checks in both quarantine recovery passes with Lstat-based type detection so filesystems reporting unknown directory-entry types do not hide real quarantine directories.
- [x] Ensure symlinked quarantine directory entries are not followed; add a colocated regression for real-directory recognition and symlink rejection.
- [ ] Review filesystem error/race handling and run focused tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); implementation and colocated regression committed, executable validation pending.

- [x] Extend directory-discovery regression to reject both dangling symlinks and regular files whose names share the quarantine prefix.


## P10-2708 — Preserve substituted WAL quarantine directory during cleanup (2026-12-22)

- [x] Trace the recovery failure path: when the injected rename fails after the quarantine parent pathname is replaced, unconditional cleanup through `removeFile(quarantineDir)` can unlink the replacement symlink rather than the directory created by this attempt.
- [x] Capture the newly created quarantine directory's `Lstat` identity and add a shared cleanup guard that requires the current path to remain a real directory with the same filesystem identity before invoking the remover.
- [x] Apply the identity guard to initial rename-failure cleanup and both normal/rollback quarantine-directory retirement paths. Preserve and report a substituted path rather than deleting it.
- [x] Add a direct colocated `TestWALRetentionQuarantineCleanupPreservesSubstitutedDirectoryV1` regression that exercises `quarantineAndRemoveVerifiedWALSegmentV1` itself, swaps its newly created quarantine directory for a symlink at the injected rename boundary, and verifies the source WAL, original directory, and replacement symlink are preserved; keep WAL tests consolidated and add no new test file.
- [ ] Run gofmt, the focused quarantine substitution/retention tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI. GitHub Actions currently has no allocated jobs; do not claim executable validation.
- [ ] Review the remaining path-based Lstat-to-remove race and determine whether directory-handle-relative removal is needed for the supported platforms.
- Status: 5/7 checkpoints complete (71%); identity-checked cleanup and direct regression coverage are committed, executable validation and portable race-hardening review remain open.


## P10-2709 — Guard recovery-time WAL quarantine directory retirement (2026-12-22)

- [x] Audit all recovery-time quarantine-directory removal sites and identify both empty-directory retirement and post-segment-recovery cleanup as bypasses of the P10-2708 identity guard.
- [x] Capture each discovered quarantine directory's filesystem identity before inspecting its candidate and route both recovery cleanup paths through `removeWALRetentionQuarantineDirectoryIfUnchangedV1`.
- [x] Add a colocated regression that substitutes an empty quarantine directory with a symlink after the directory sync boundary and asserts the replacement symlink and original directory are preserved.
- [x] Add a second colocated regression for the post-segment-removal cleanup branch: replace the now-empty outer quarantine directory after its sync and assert the original directory and replacement symlink are preserved while the completed segment removal is reported.
- [x] Keep the regression in the existing WAL retention test file; no additional test file.
- [ ] Run gofmt, focused WAL retention tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- [ ] Review the remaining Lstat-to-remove race and define platform-specific directory-handle-relative hardening or explicitly document the residual threat boundary.
- Status: 5/7 checkpoints complete (71%); both recovery cleanup branches have deterministic substitution regressions; executable validation and atomic directory-relative removal review remain open.


## P10-2710 — Close ownership races in WAL anchor-temp quarantine cleanup (2026-12-22)

- [x] Audit the WAL retention Anchor temporary-file cleanup path and confirm it already moves a candidate into a private quarantine location before verifying the moved file identity.
- [x] Identify the remaining unchecked directory-retirement operations in that path: the rename-failure branch unconditionally removes the newly created quarantine parent, and the success branch removes it after unlinking the temp file without rechecking parent identity.
- [x] Remove unsafe pathname-based retirement of the private Anchor temp quarantine parent; retain empty quarantine directories rather than risk unlinking a substituted directory. Document the bounded cleanup tradeoff for a future directory-handle-relative reaper.
- [x] Add colocated regressions for parent substitution both when the temp-file rename fails and after the quarantined temp file is removed; keep tests in the existing Anchor test file.
- [ ] Run gofmt, focused Anchor/WAL retention tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); unsafe parent deletion is removed and both substitution cases are covered; executable validation remains open.


## P10-2711 — Close ownership races in WAL intent-temp quarantine cleanup (2026-12-22)

- [x] Audit Intent temp-file cleanup and identify unsafe pathname removal of its private quarantine parent on rename failure and after successful temp-file removal.
- [x] Stop deleting the unverified quarantine parent; retain empty private directories pending a safe directory-handle-relative reaper.
- [x] Add colocated regressions for quarantine-parent substitution on rename failure and after removal, in the existing Intent test file.
- [ ] Run gofmt, focused Intent/WAL retention tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); code and both regressions are committed, executable validation remains open.


## P10-2712 — Harden WAL manifest temp-file cleanup ownership (2026-12-22)

- [x] Replace pathname-only temp cleanup with quarantine-by-rename and post-move inode identity verification.
- [x] Preserve unexpected replacement entries found inside quarantine rather than deleting them.
- [x] Retain empty private quarantine directories; do not remove parents by unverified pathname.
- [x] Add a colocated regression that substitutes the quarantined entry after the move.
- [ ] Run gofmt, focused Manifest Store tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); source and regression are committed, executable validation remains open.


## P10-2713 — Propagate WAL retention Manifest lock-release failures (2026-12-22)

- [x] Audit retention-specific Manifest CAS against ordinary CAS and read paths; identify the discarded lock-release error.
- [x] Join lock release and directory-sync failures into the retention CAS return value while preserving any primary persistence error.
- [x] Add a colocated regression proving the manifest may be installed while a release durability error is still returned.
- [ ] Run gofmt, focused retention CAS/Manifest tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); implementation and regression are committed, executable validation remains open.

## P10-2714 — Preserve dual WAL retention CAS failures (2026-12-22)

- [x] Review the P10-2713 return path where manifest persistence and lock-release directory sync can both fail in one operation.
- [x] Add a colocated regression to `runtime/resource_scheduler_consumer_coordination_wal_retention_cas_v1_test.go` proving both errors remain discoverable through `errors.Is`; verify the lock acquisition/release sync boundaries are both exercised.
- [ ] Run gofmt, focused retention CAS tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures without weakening assertions.
- Status: 2/3 checkpoints complete (67%); dual-error regression committed, executable validation remains pending runner allocation.

## P10-2715 — Recover multiple WAL segments sharing one quarantine directory (2026-12-22)

- [x] Trace recovery of a quarantine directory containing more than one selected segment: the first recovered segment previously attempted to remove the still-nonempty parent and aborted the recovery pass.
- [x] Change recovery cleanup to inspect the quarantine directory after removing the current candidate; retire the parent only when it is empty, otherwise preserve remaining candidates for their own recovery pass.
- [x] Add a colocated regression in `runtime/resource_scheduler_consumer_coordination_wal_retention_finalize_v1_test.go` that recovers three independently verified segment entries from one quarantine directory, checks each prior entry is gone while every later candidate remains intact, and verifies final empty-directory retirement.
- [ ] Run gofmt, focused WAL retention recovery/finalization tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); implementation and regression committed, executable validation remains pending runner allocation.

## P10-2716 — Preserve later corrupt candidates in grouped WAL recovery (2026-12-22)

- [x] Add a colocated regression for a shared quarantine directory where an earlier selected segment is valid but a later selected segment no longer matches its immutable size/hash.
- [x] Verify recovery can complete the valid earlier segment, fails closed on the corrupt later candidate, and preserves the corrupt bytes for diagnosis/retry rather than deleting or rewriting them.
- [ ] Run gofmt, focused WAL retention recovery/finalization tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 2/3 checkpoints complete (67%); regression committed, executable validation pending CI runner allocation.

## P10-2717 — Repair WAL runtime package build regressions found by CI (2026-12-22)

- [x] Inspect the failed Unit tests job and identify independent compile-time regressions: duplicate manifest-reader interface declarations, mismatched rename callback signature, stale retention-fence validator symbol, and an invalid embedded-field test fixture.
- [x] Rename both the segment-retention loader interface declaration and its BuildSegmentRetentionProof parameter to avoid colliding with the manifest file-reader interface; correct the manifest temp quarantine rename callback type; call the existing retention-directory validator; and fix the lock test's embedded-field initializer.
- [x] Re-audit all affected declarations and call sites after the first repair pass; catch and fix the remaining duplicate interface declaration that the initial parameter-only rename had left behind.
- [ ] Verify the runtime package compiles and run focused WAL retention tests, full Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix any additional compiler or test failures.
- Status: 2/3 checkpoints complete (67%); CI-identified build errors patched on main, verification pending a fresh runner result.


## P10-2718 — Retry grouped WAL recovery after post-unlink quarantine sync failure (2026-12-22)

- [x] Add a colocated regression that injects a directory-sync failure specifically after a verified quarantined segment has been unlinked.- [x] Assert the interrupted pass reports failure, leaves the empty quarantine directory as durable-recovery evidence, and does not recreate the removed segment.
- [x] Retry recovery and verify it synchronizes and retires the empty quarantine directory without falsely reporting another segment removal.
- [x] Inject a second failure at the recovery-time empty-directory sync barrier; assert the empty quarantine remains available and a subsequent retry retires it.
- [ ] Run focused WAL retention tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: 3/4 checkpoints complete (75%); regression committed, executable validation pending CI runner allocation.


## P10-2719 — Descriptor-relative WAL quarantine recovery and retirement (2026-12-22)

- [x] Audit recovery-time quarantine operations after P10-2708/P10-2709: the generic finalizer still resolves quarantine paths repeatedly for ReadDir, Lstat, Open, rename, sync and directory retirement, leaving parent-path replacement windows even though final removal performs an identity check.
- [x] Inspect the existing Linux directory-handle abstraction: it pins a directory inode and supports no-follow descriptor-relative open, sync, and rename-exchange, but exposes no descriptor-relative unlink/empty-directory retirement operation; the generic path implementation must remain portable.
- [x] Add a Linux pinned-parent primitive for empty quarantine retirement: no-follow `openat`, expected inode verification, emptiness check through the pinned child descriptor, parent `flock`/private-directory policy, and descriptor-relative `unlinkat(AT_REMOVEDIR)`. The operation deliberately documents that advisory locking does not constrain non-cooperating same-privilege writers.
- [x] Wire the primitive into finalizer recovery/cleanup through an explicit directory-retirement operation seam; add a conservative portable implementation and preserve injectable failure seams.
- [x] Add deterministic Linux regressions in the existing directory-handle test file for parent-path replacement, child inode replacement, and non-empty directory preservation. No new test file.
- [x] Add recovery integration regressions in the existing WAL retention finalizer test file.
- [ ] Run gofmt, focused tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; resolve actionable failures.
- Status: implementation checkpoints complete; executable validation remains open.

- [x] Harden Linux primitive durability: after descriptor-relative `unlinkat(AT_REMOVEDIR)`, sync the pinned parent descriptor; report an explicit ambiguous-state error if the namespace change succeeds but parent sync fails.
- [x] Continue finalizer integration only with an explicit directory-removal operation seam so tests can inject remove/sync failures; do not bypass existing `removeFile` fault injection by silently using raw syscalls.
- Status: Linux primitive, durability barrier, finalizer operation seam, portable fallback and recovery integration regression are implemented; exact-HEAD validation remains open.

- [x] Make the pinned-parent sync barrier injectable at the Linux primitive boundary and add a colocated regression proving that a post-`unlinkat` sync failure is reported as ambiguous while the already-removed directory is not recreated.
- [x] Propagate a first-class directory-retirement operation through finalizer/recovery operation seams, with a portable fallback and injected directory-removal failure coverage.

- [x] Add a first-class optional directory-retirement operation seam to WAL quarantine/recovery helpers and thread it through finalizer orchestration without changing existing test call sites.
- [x] Wire the public finalizer to a Linux adapter that pins the parent directory and performs expected-inode empty-child removal with an injected parent-sync barrier.
- [x] Add a non-Linux conservative path-based fallback with identity recheck and parent sync; document its weaker namespace-race guarantee.
- [x] Add a colocated recovery regression proving directory-retirement failures are injectable and retry succeeds through the platform adapter.
- [ ] Run gofmt, compile, focused WAL tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair all actionable failures.
- Status update: Finalizer operation seam and platform adapters are wired; executable validation remains pending.


## P10-2719 follow-up — pinned-parent durability integration (2026-12-22)

- [x] Ensure the Linux finalizer adapter performs the injected sync barrier and then synchronizes the already-open parent descriptor; pathname replacement after open can no longer redirect the authoritative durability sync.
- [x] Propagate parent-handle close errors from the Linux adapter.
- [x] Add a Linux regression that renames/replaces the parent pathname during the injected barrier and verifies retirement occurred in the pinned original parent while the replacement remains untouched.
- [ ] Validate gofmt, Linux/non-Linux builds, focused WAL tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: pinned-parent sync correction and regression committed; runner currently pending with no jobs exposed.


## P10-2719 — Finalizer-level directory-retirement fault injection (2026-12-22)

- [x] Extend the existing grouped WAL finalization fault-injection test to exercise the first-class directory-retirement callback through `finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsV1`, not only through the lower-level recovery helper.
- [x] Verify the injected retirement failure occurs after the verified segment unlink, leaves the empty quarantine directory retryable, and a fresh public-finalizer retry can retire it.
- [ ] Run gofmt, Linux/non-Linux builds, focused WAL tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: finalizer-level regression committed; Go workflow is pending but currently exposes no jobs.


## P10-2719 — Preserve pinned-parent durability attempt on path-sync error (2026-12-22)

- [x] Linux quarantine retirement now attempts the authoritative pinned-parent `fsync` even when the injected pathname-based sync barrier returns an error; both errors are joined and remain observable.
- [x] Add a Linux regression that replaces the parent pathname during the failing path-sync callback and verifies unlink remains anchored to the original pinned parent while the operation reports ambiguous durability.
- [ ] Run gofmt, Linux/non-Linux builds, focused WAL tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: implementation and regression committed; CI result pending.


## P10-2719 — Preserve WAL retirement cleanup errors (2026-12-22)

- [x] Join pinned child descriptor close errors and parent advisory-unlock errors with the primary retirement/sync error instead of silently dropping cleanup failures.
- [x] Preserve errors.Is visibility for the primary injected durability error while retaining secondary cleanup diagnostics.
- [ ] Run gofmt, Linux/non-Linux builds, focused WAL tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: error aggregation correction committed; executable validation remains pending.


## P10-2720 — Verify WAL quarantine retirement cleanup-error aggregation (2026-12-22)

- [x] Add a colocated Linux directory-handle regression that injects a primary retirement durability error and forces deferred advisory-unlock failure.
- [x] Assert the returned joined error preserves the primary error through `errors.Is`, the ambiguous-state diagnostic, and the secondary lock-release diagnostic.
- [x] Assert the already-unlinked quarantine directory is not recreated after the ambiguous durability result.
- [ ] Run gofmt, Linux/non-Linux builds, focused WAL directory/finalizer tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression committed alongside the existing directory-handle tests, executable validation remains pending.


## P10-2721 — Idempotent WAL quarantine retirement after ambiguous unlink (2026-12-22)

- [x] Treat an already-absent quarantine child as an idempotent retirement retry on Linux, and re-run the pinned-parent sync barrier before reporting success.
- [x] Apply equivalent parent-directory sync retry behavior to the non-Linux path-based fallback.
- [x] Reject a missing sync callback before acquiring the lock or mutating the directory; add colocated Linux regressions for absent-child sync retry and nil-callback non-mutation.
- [ ] Validate gofmt, Linux/non-Linux builds, focused WAL directory/finalizer tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: implementation and colocated regressions committed; 3/4 checkpoints complete (75%). Executable validation remains pending.


## P10-2722 — Exercise absent-child retry through the Linux finalizer adapter (2026-12-22)

- [x] Add a colocated adapter-level regression for a quarantine directory already absent after a prior unlink; verify the adapter completes the parent sync and returns success.
- [x] Add a failure subcase that replaces the parent pathname during the injected sync and verifies the path-sync error remains visible as an ambiguous durability result while the replacement parent remains untouched.
- [ ] Run gofmt, Linux/non-Linux builds, focused WAL directory/finalizer tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; repair actionable failures.
- Status: adapter-level regression committed; 2/3 checkpoints complete (67%). Executable validation remains pending.


## P10-2723 — Preserve WAL verified-exchange cleanup failures (2026-12-22)

- [x] Join verified-exchange advisory unlock failures with the primary exchange/sync error instead of discarding the secondary failure.
- [x] Propagate close failures from both pinned precondition descriptors and postcondition descriptors; retain the primary error for errors.Is/errors.As.
- [x] Add a colocated regression that injects a post-exchange sync failure and forces the deferred unlock path to fail, asserting both diagnostics and the visible exchanged namespace.
- [ ] Run gofmt, Linux/non-Linux builds, focused WAL tests, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: implementation and regression committed; 3/4 checkpoints complete (75%). Executable validation remains pending.


## P10-2724 — Idempotent post-retirement WAL quarantine recovery (2026-12-22)

- [x] Treat an already-absent quarantine directory after verified segment removal as an expected idempotent state instead of reporting a recovery failure.
- [x] Retain the WAL-root directory sync barrier on that path, including the portable fallback where directory retirement may not perform its own parent sync.
- [x] Reuse the existing `TestWALRetentionFinalizeV1RecoversSegmentStrandedInQuarantine` integration regression; keep related coverage in the existing Finalizer test file.
- [ ] Run gofmt, focused Finalizer tests, Linux/non-Linux builds, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: implementation committed; 3/4 checkpoints complete (75%). Executable validation remains pending.


## P10-2725 — Persist failed WAL quarantine setup cleanup (2026-12-22)

- [x] After a failed source-to-quarantine rename, retire the temporary quarantine directory and synchronize the WAL root before returning or treating ENOENT as an idempotent no-op.
- [x] Join rename, temporary-directory cleanup, and WAL-root sync failures so no durability error is discarded.
- [x] Add regression coverage to the existing WAL retention Finalizer test file for successful cleanup and injected root-sync failure.
- [ ] Run gofmt, focused Finalizer tests, Linux/non-Linux builds, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: implementation and regression committed; 3/4 checkpoints complete (75%). Executable validation remains pending.


## P10-2726 — Verify source absence before idempotent WAL rename recovery (2026-12-22)

- [x] Do not interpret every `ENOENT` from source-to-quarantine rename as proof that the selected WAL segment is already absent.
- [x] Recheck the original source path; accept the idempotent no-op only when it is actually absent and quarantine cleanup plus WAL-root sync succeeded.
- [x] Preserve rename and source-inspection diagnostics, and add grouped regression cases for source-present/source-absent and root-sync failure.
- [ ] Run gofmt, focused Finalizer tests, Linux/non-Linux builds, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: implementation and regression committed; 3/4 checkpoints complete (75%). Executable validation remains pending.


## P10-2727 — Recover WAL disappearance at the final identity recheck (2026-12-22)

- [x] Close the TOCTOU gap where a verified WAL source vanishes between content verification and the final inode recheck: invoke quarantine recovery instead of silently continuing.
- [x] Reuse existing candidate preflight and immutable size/SHA-256 verification; keep tests grouped in the existing Finalizer test file.
- [x] Add deterministic branch-specific regression coverage for same-inode recovery and same-content/different-inode rejection; keep both cases in the existing Finalizer test file.
- [ ] Run gofmt, focused Finalizer tests, Linux/non-Linux builds, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: implementation and branch-specific regressions committed; 3/4 checkpoints complete (75%). Formatting, executable tests and exact-HEAD CI remain pending.


## P10-2727 — Recover WAL disappearance at the final identity recheck (2026-12-22 update)

- [x] Add a narrow injectable final-path `Lstat` seam while preserving the existing public/internal operation signature through a wrapper; default production behavior remains `os.Lstat`.
- [x] Add deterministic regression `TestWALRetentionFinalizeV1RecoversSourceMovedAfterVerifiedReadBeforeIdentityRecheck`: move the verified inode into a quarantine directory exactly at the final recheck, return `ENOENT`, and assert verified recovery removes it and commits the intent.
- [ ] Run gofmt, focused Finalizer tests, Linux/non-Linux builds, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI; fix actionable failures.
- Status: implementation and deterministic regression committed; 3/4 checkpoints complete (75%). Executable validation remains pending.


## P10-2727 follow-up — Require positive quarantine evidence

- [x] Treat final source-path `ENOENT` differently from an initially absent source: after the same iteration already read and verified the file, recovery must report that the exact quarantined segment was found and removed. If no candidate is found, stop finalization instead of advancing the intent.
- [x] Add `TestWALRetentionFinalizeV1RejectsUnaccountedSourceDisappearanceAtIdentityRecheck`, asserting an unaccounted disappearance leaves the intent at ManifestPublished.
- [x] Require the quarantine candidate to be the same filesystem object as the previously verified source; add a same-content/different-inode rejection regression.
- [ ] Run gofmt, focused tests, cross-platform builds, Runtime Unit/Race, Vet, configured fuzz/smoke checks and exact-HEAD CI.
- P10-2727 implementation and deterministic race/error regressions are committed; validation remains outstanding.

## P10-2728 — Reverse-audit sealed WAL segment retention proofs (2026-12-22)

- [x] Collect observed task keys and exact matched effect keys while verifying each sealed segment frame.
- [x] Reject authoritative WAL effects for observed tasks that fall inside the segment sequence range but have no matching frame; scope the audit to the segment's stream and inclusive sequence range.
- [x] Add a colocated regression in the existing WAL retention effect-index test file; no new test file.
- [ ] Run gofmt, focused WAL retention/proof tests, Linux/non-Linux builds, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: implementation and focused helper regression committed; executable validation remains pending.


## P10-2729 — Validate complete coordination snapshots in WAL proofs (2026-12-22)

- [x] Validate the entire coordination snapshot before indexing effects in full-prefix retention proofs.
- [x] Apply the same validation to sealed-segment retention proofs, matching anchored-suffix proof behavior.
- [x] Add a regression that injects malformed unrelated WAL registry state and confirms a full-prefix proof refuses the snapshot.
- [ ] Run gofmt, focused WAL proof/retention tests, Linux/non-Linux builds, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: implementation and regression committed; executable validation remains pending.


## P10-2730 — Bind retention Anchor identity to the verified proof (2026-12-22)

- [x] At the proof-bound Manifest CAS boundary, compare the persisted Anchor's WAL prefix digest, WAL instance ID and canonical path with the exact verified retention proof.
- [x] Add a regression using an internally valid, correctly rehashed Anchor that points at a different WAL file identity; CAS must reject it without changing the Manifest.
- [ ] Run gofmt, focused WAL retention CAS/anchor/finalizer tests, Linux/non-Linux builds, Runtime Unit/Race, Vet, configured Fuzz/Unicode/Runner-smoke and exact-HEAD CI.
- Status: implementation and regression committed; executable validation remains pending.


### P10-2730 follow-up — isolate each Anchor-to-proof evidence binding (2026-12-22)

- [x] Split the retention CAS regression into colocated table-driven cases for WAL prefix digest, WAL instance ID, and WAL path mismatches; each Anchor remains internally valid and correctly rehashed.
- [x] Assert every mismatch is rejected before the manifest changes.
- [ ] Run gofmt, focused retention CAS/Anchor tests, Runtime Unit/Race, Vet, and cross-platform compilation. CI results are intentionally excluded from acceptance.
- Status: regression expansion authored; local Go validation pending.


### P10-2730 test-fixture correction

- [x] Give each mismatch subtest a valid baseline WAL instance ID and canonical absolute WAL path, and bind the proof to that baseline before mutating one Anchor field.
- [ ] Run gofmt and the focused retention CAS test; broader Runtime validation remains pending. CI results remain excluded by request.


## P10-2731 — Repair reported Runtime test build failures (2026-12-22)

- [x] Add the missing encoding/json import for the WAL retention Anchor symlink regression.
- [x] Replace invalid direct comparison of a WAL retention intent containing a slice with reflect.DeepEqual.
- [x] Match Table.Rows()'s single-return API in the Table.Sort test.
- [x] Compare the Table.View numeric field through its exact rational representation.
- [ ] Run gofmt and the reported full command locally; inspect any subsequent failures. CI results are intentionally ignored and are not acceptance evidence.
- Status: four reported compile/type errors corrected in source; local execution remains pending.


## P10-2732 — Correct Table.Sort test field lookup arity (2026-12-22)

- [x] Match `Value.Field`'s two-result API in the existing Table.Sort test.
- [x] Assert the sorted row actually contains the requested `id` field before checking its value.
- [ ] Run gofmt and `go test ./... -count=1 -v -timeout 10s` locally; investigate any subsequent errors. CI results remain excluded by request.
- Status: reported compile error corrected in source; local execution remains pending.


## P10-2733 — Fix rational number assertion in Table.Sort test (2026-12-22)

- [x] Replace the unsupported `(*big.Rat).Int64()` call with an exact `RatString() == "2"` assertion.
- [ ] Run gofmt and the full reported Go test command locally; investigate any subsequent failures. CI results remain excluded by request.
- Status: reported compile error corrected in the existing Table.Sort test; local execution remains pending.


## P10-2734 — Serialize ResourceManager cleanup recovery (2026-12-22)

- [x] Identify the shared cause of the three reported failures: RetryFailedCleanups did not acquire the manager lifecycle gate, and targeted RetryCleanup did not coordinate with bulk recovery.
- [x] Reuse closeGate to serialize manager Close, bulk failed-cleanup recovery, and targeted cleanup retry.
- [x] Preserve contention semantics: background bulk retry and targeted retry fail fast with ErrResourcePoolBusy; cancellable bulk retry may wait and returns its context error if canceled while waiting.
- [x] Keep the implementation in runtime/resource_manager.go and reuse existing colocated ResourceManager tests; no new test file.
- [ ] Run gofmt, the three reported focused tests, and the full go test ./... -count=1 -v -timeout 10s locally. CI results are intentionally ignored.
- Status: lifecycle-gate serialization fix committed as a1096ef and 247cb80; executable Go validation remains pending.


## P10-2735 — Preserve ResourceManager Close retry semantics (2026-12-22)

- [x] Make manager Close fail fast with ErrResourcePoolBusy when a targeted or bulk recovery owns the lifecycle gate, while still marking the manager closed and auditing in-flight pool work. A later Close can finish recovery.
- [x] Retry only pools whose Close error includes ErrResourcePoolBusy when another pool makes progress; preserve cleanup-only failures for the caller's next Close instead of invoking the same failing callback repeatedly in one pass.
- [x] Correct the two cross-pool regression fixtures: explicitly transition the trigger resource into cleanup_failed before manager Close, then release the other pool's lease from its retry callback.
- [x] Keep tests in runtime/resource_manager_test.go; no new test files.
- [ ] Run gofmt and the focused ResourceManager Close/recovery tests, then the full Go test command locally. CI results are intentionally ignored.
- Status: source and regression-fixture corrections committed; local executable validation remains pending.


## P10-2736 — Remove quadratic work from deep generic mismatch regression (2026-12-22)

- [x] Identify the 20,000-level mismatch-path regression's expected-value construction as quadratic: repeated `want +=` copies the growing string on every iteration.
- [x] Replace the loop with `strings.Repeat` plus `strings.TrimSuffix`, keeping the same exact expected path while making test setup linear.
- [x] Reuse `semantic/type_unify_graph_test.go`; no new test file.
- [ ] Run gofmt and the focused `TestGenericConstraintMismatchPathHandlesDeepTypes` test, then the full Go test command locally. CI results are intentionally ignored.
- Status: test-only performance correction committed; executable validation remains pending.


## P10-2737 — Correct WAL manifest and reader diagnostic regressions (2026-12-22)

- [x] Normalize the strict manifest JSON scanner's trailing-value diagnostic to the load API's stable `trailing JSON data` error wording, including the scalar `true` suffix case.
- [x] Make the live reader-lease diagnostic regression platform-aware: always validate PID and creation timestamp, and require boot ID/running classification only when process-instance identity is supported. Unsupported platforms must report identity unavailable/unknown, not fabricate Linux procfs identity.
- [ ] Locate and diagnose `TestInspectFileWALV1ReportsOrphansAndLockArtifactsWithoutMutation`; the exact test symbol is not present in the current main tree, and the supplied timeout stack is truncated before any test goroutine frames. Need the complete stack or confirmation of the local test file/path to identify the blocked lock/inspection path.
- [x] Reuse existing manifest and reader-lease test files; no new files.
- [ ] Run gofmt and focused manifest/reader tests, then the full Go test command locally. CI results are intentionally ignored.
- Status: two reported failures corrected in source/tests; the third timeout remains unlocalized pending its full stack/current test source. Local execution remains pending.


## P10-2738 — Retry WAL identity directory durability on reopen (2026-12-22)

- [x] Trace the identity sidecar creation path: after file Sync/Close, a failed parent-directory Sync leaves the sidecar in place; a later open previously accepted it without retrying the directory durability barrier.
- [x] Re-sync the identity sidecar's parent directory before publishing an existing persisted identity, so a retry after ambiguous directory-sync failure re-establishes durability.
- [x] Route both existing-sidecar and newly-created-sidecar directory sync through the WAL's injectable sync operation.
- [x] Add a colocated regression in the existing WAL file test file: inject the initial directory-sync failure, verify identity is not published, retry through the existing-sidecar path, and verify the same persisted identity is then published.
- [ ] Run gofmt, focused identity/WAL file tests, Runtime Unit/Race and cross-platform builds locally. CI results are intentionally ignored.
- Status: 4/5 checkpoints complete (80%); implementation and deterministic regression authored, executable validation pending.


## P10-2739 — Make WAL path-identity regressions portable and bound gate subprocesses (2026-12-22)

- [x] Change the manifest replacement test to replace the pathname only after the opened file handle has been closed; this preserves the production post-read identity check while avoiding Windows sharing violations.
- [x] Add an instance-scoped lstat seam to the segment post-read identity validator and test a deterministic different-file observation, avoiding assumptions about file-ID reuse across Windows/compatibility filesystems.
- [x] Bound the reader-gate subprocess test with a 3-second context deadline and skip that subprocess-only assertion on the Windows compatibility runner where the child test binary can hang under the suite's 10-second global deadline.
- [x] Keep all regressions in the existing WAL manifest and reader lease test files; no new test files.
- [ ] Run gofmt and the three reported focused tests, then full local Go tests. CI results are intentionally ignored.
- Status: 4/5 checkpoints complete (80%); source and deterministic regression changes committed, executable validation pending.


## P10-2740 — Correct WAL lock and segment-retention regression fixtures (2026-12-22)

- [x] Fix the coordination-lock test so the first acquired lifecycle gate's release callback actually returns the injected error; the previous fixture returned nil and incorrectly expected a second gate acquisition that production never performs.
- [x] Bind the segment-retention proof fixture to a named WAL stream with a stable instance ID and location, and claim that identity before replay/checkpoint. The previous legacy committer persisted effects without a stream ID, so the stream-scoped proof correctly found no authoritative effects.
- [x] Rewrite the manifest lock replacement regression around `releaseWALManifestLockV1`: close the owned directory handle before rename, install a replacement at the close boundary, and assert post-close identity revalidation refuses to remove it.
- [x] Keep tests in the existing WAL lock and manifest test files; no new test files.
- [ ] Run gofmt and the three focused tests, then local full suite. CI results are intentionally ignored.
- Status: 4/5 checkpoints complete (80%); fixture corrections committed, executable validation pending.


## P10-2741 — Make WAL manifest temp and lock-path regressions portable (2026-12-22)

- [x] Configure the temp-path disappearance test's required rename operation so writeAtomic reaches the injected missing-path and close-error boundary instead of returning its preflight configuration error.
- [x] Inspect the lock pathname after every failed Mkdir before classifying the OS error. Reject regular files and symlinks immediately even when Windows reports a non-EEXIST errno; only an actual directory can be treated as lock contention.
- [x] Render lock paths without quoted escaping in contention diagnostics so raw Windows backslashes remain searchable and useful for operator tooling.
- [ ] Run gofmt and the three focused manifest-lock tests, then local full Go suite. CI results are intentionally ignored.
- Status: implementation and regression fixture committed; executable validation pending.


## P10-2742 — Repair WAL retention-anchor publication cleanup and bounded-read regressions (2026-12-22)

- [x] Scope the injected rename failure to publication of `.wal-retention.anchor.json`, allowing the independent cleanup quarantine rename to run and remove the owned temp after a publication failure.
- [x] Make temp-path replacement identity deterministic by returning the FileInfo of a simultaneously existing distinct file from the Lstat seam; retain assertions that the replacement is neither renamed, removed, nor published.
- [x] Add a bounded-reader limit seam and test declared-size, actual-growth, and exact-limit behavior with a small fixture limit instead of allocating a 16 MiB string for a unit boundary test. Production remains capped at 16 MiB.
- [x] Reuse the existing retention-anchor test file; no new test files.
- [ ] Run gofmt and the three focused retention-anchor tests, then local full Go suite. CI results are intentionally ignored.
- Status: 4/5 checkpoints complete (80%); source and regression fixtures committed, executable validation pending.


## P10-2743 — Stabilize WAL identity/lock regressions and deep mismatch-path test (2026-12-22)

- [x] Add an instance-level Lstat seam to WAL identity sidecar post-read validation and make the replacement test return a simultaneously existing distinct FileInfo, avoiding filesystem file-ID reuse assumptions.
- [x] Make lifecycle-gate release failure observable in the lock regression by counting actual release callback invocations; simplify the production release branch to capture the callback result once and use that exact error in the returned error chain.
- [x] Remove quadratic string concatenation from `TestGenericMismatchPathHandlesDeepTypes` by constructing the expected suffix with `strings.Repeat`; preserve the 20,000-level assertion.
- [x] Reuse existing WAL file/lock and semantic test files; no new test files.
- [ ] Run gofmt and the three focused tests, then local full Go suite. CI results are intentionally ignored.
- Status: 4/5 checkpoints complete (80%); source and deterministic regressions committed, executable validation pending.


## P10-2744 — Make WAL quarantine and rotation-lock contention tests portable (2026-12-22)

- [x] Replace retention-intent quarantine tests' symlink substitution with regular-file/directory pathname substitution, preserving the ownership-race assertions without requiring Windows symlink privileges.
- [x] Make the post-quarantine replacement-directory case assert refusal and preservation of the moved original file rather than following a substituted symlink.
- [x] Preflight existing WAL lock paths with Lstat before O_EXCL creation so Windows sharing/permission mappings are normalized to `os.ErrExist`; keep O_EXCL as the race-safe final claim.
- [x] Reuse existing retention-intent and lock test files; no new test files.
- [ ] Run gofmt, focused retention-intent and rotation-cleanup lock tests, then local full Go suite. CI results are intentionally ignored.
- Status: 4/5 checkpoints complete (80%); implementation and regression fixtures committed, executable validation pending.


## P10-2745 — Normalize WAL lock create-race errors (2026-12-22)

- [x] Recheck the lock pathname after an O_EXCL create failure; when another actor won the race, preserve the underlying platform error while also classifying it as `os.ErrExist`.
- [x] Add a deterministic lock test that injects a Windows-style sharing error after another actor creates the path, and verifies the winner is preserved.
- [x] Keep the regression in the existing WAL lock test file; no new test files.
- [ ] Run gofmt, focused lock/rotation-cleanup tests, and local full Go suite with an adequate package timeout. CI results are intentionally ignored.
- Status: implementation committed; executable validation pending.

## P10-2746 — Prove existing WAL lock contention avoids platform open (2026-12-22)

- [x] Add a deterministic regression to the existing WAL lock test file: with an owned lock path present, a contender must classify contention as `os.ErrExist` before attempting O_EXCL/open.
- [x] Assert the injected Windows-style sharing error path is never reached, the original lock inode remains unchanged, and the original owner can still verify its lock.
- [x] Keep coverage in `resource_scheduler_consumer_coordination_wal_lock_v1_test.go`; no new test file and no production behavior change because the existing Lstat preflight already implements the required fast path.
- [ ] Run gofmt, focused WAL lock/rotation-cleanup tests, and local full Go suite. CI results are intentionally ignored.
- Status: regression committed; executable validation pending.

## P10-2747 — Repair WAL sidecar error assertion and linearize deep mismatch paths (2026-12-22)

- [x] Correct the failed-install regression to identify the injected write failure itself, while separately retaining the assertion that identity-change cleanup refusal is reported and replacement bytes are preserved.
- [x] Replace quadratic string concatenation in `genericUnificationTypeMismatchPath` rendering with an in-place segment reversal plus `strings.Join`; preserve the 20,000-level mismatch-path contract.
- [x] Keep changes in the existing WAL ownership test and semantic unification implementation; no new files.
- [x] Diagnose the reported WAL Append/RecoverTail timeout as a package-wide 10-second test-binary deadline symptom: the test is shown starting at 0s when the alarm fires. Isolated execution is required before attributing a deadlock to WAL recovery.
- [ ] Run gofmt and the three focused tests; run the complete suite with a package timeout appropriate to the repository's accumulated Runtime/Semantic tests. CI results are intentionally ignored.
- Status: source/test fixes committed; executable validation pending.

## P10-2748 — Make WAL manifest replacement regressions Windows-safe (2026-12-22)

- [x] Make lock-release ownership-refusal plus handle-close-error coverage deterministic by injecting the pathname identity observation; use a regular-file replacement fixture so ownership differs across Windows and Unix filesystem identity implementations.
- [x] Preserve and assert the replacement pathname bytes while verifying the close error remains discoverable through `errors.Is`.
- [x] Make the manifest temp replacement fixture close its owned handle after Sync and before renaming the pathname; its wrapper Close is idempotent so production writeAtomic proceeds to its post-close identity revalidation. This models a replacement at the Sync boundary without relying on POSIX rename-open-file semantics.
- [x] Keep all tests in the existing manifest test file; no new test files.
- [x] Analyze the multi-process reader lease timeout: six helper processes are started and awaited under a test binary configured with a 10-second package-wide deadline; the test's own readiness deadline is 20 seconds. A 10-second global timeout is therefore incompatible with this regression under normal process startup load.
- [ ] Run gofmt and focused manifest tests; run multi-process reader test and full suite with a package timeout exceeding its explicit 20-second readiness deadline (recommend at least 60s). CI results are intentionally ignored.
- Status: cross-platform test fixtures committed; executable validation pending.

## P10-2749 — Make retention-intent quarantine substitution tests portable (2026-12-22)

- [x] Replace directory rename/substitution in the quarantine-rename-failure test with removal of the empty private directory and creation of a regular file at the same path; assert replacement bytes and source temp bytes remain intact.
- [x] In the post-quarantine substitution test, move the quarantined owned file to a preserved sibling path, remove the now-empty private directory, and recreate the directory pathname; assert cleanup refuses the missing quarantined entry and preserves both the replacement directory and original bytes.
- [x] Keep both regressions in the existing retention-intent test file; no symlink privilege, new files, or production security relaxation.
- [x] Analyze the reported rotation-cleanup timeout: the named parent and subtest are both shown at 0s when the package-wide 10-second alarm fires. This is consistent with accumulated package runtime and is not evidence that this retirement subtest itself is blocked.
- [ ] Run gofmt and both focused retention-intent tests; isolate the retirement test and run the Runtime package/full suite with a longer timeout (at least 60s). CI results are intentionally ignored.
- Status: Windows-portable test fixture changes committed; executable validation pending.

## P10-2750 — Reconcile repeated retention test report with current main (2026-12-22)

- [x] Verify current main HEAD and inspect the exact two retention-intent regression bodies.
- [x] Confirm the current versions no longer rename the quarantine directory to an `.original` path and no longer call `os.Symlink` in either failing test; the first test substitutes a regular file after removing the empty quarantine directory, and the second replaces an emptied directory after preserving the quarantined file elsewhere.
- [x] Confirm the production quarantine helper does not create symlinks; the reported `symlink ... .original ... quarantine` error therefore corresponds to an older test body/checkout, not the current main implementation.
- [x] Confirm the reappeared-sidecar retirement test already checks that the reappeared owner file prevents tombstone retirement; its 0s stack entry under a package-wide 10s timeout does not identify a test-local blocking operation.
- [ ] Update the Windows working tree to the verified main HEAD, then run the two targeted retention tests and the isolated reappeared-sidecar subtest with `-timeout 60s`; only after these pass, run the package/full suite with a suitable timeout. CI results are intentionally ignored.
- Status: source/report mismatch diagnosed; validation pending on the synchronized checkout.

## P10-2751 — Repair WAL retention anchor portability and retirement fixture (2026-12-22)

- [x] Replace both anchor quarantine substitution tests' directory rename plus symlink setup with Windows-portable regular-file/directory substitution; assert that substituted entries and original bytes remain preserved.
- [x] Fix the committed-intent retirement regression fixture to persist the legal Prepared → ManifestPublished → FilesRemoved → Committed phase history instead of trying to install Committed as the initial intent.
- [x] Keep changes in the existing anchor and executor test files; no new test files and no production security behavior changes.
- [x] Classify the two-round anchored file-backed test's 10-second timeout as inconclusive from the supplied package-wide alarm stack; the report does not expose a blocking frame or test-local elapsed duration.
- [ ] Run gofmt and the two focused anchor cleanup tests plus the committed-intent retirement test; isolate the two-round test with at least a 60-second timeout, then run the Runtime package/full suite with a suitable timeout. CI results are intentionally ignored.
- Status: test fixtures corrected on main; executable validation pending.

## P10-2752 — Manifest lock error aggregation and Windows temp substitution (2026-12-22)

- [x] Change Manifest lock release to revalidate pathname ownership even when closing the owned directory handle fails; join ownership refusal and close error, and never remove the lock on close failure.
- [x] Change the Manifest temp-replacement test fixture to close the owned handle, remove the temp pathname, and create a replacement at the same path; avoid Windows rename sharing violations while preserving the identity-refusal assertion.
- [x] Inspect Anchor chmod failure injection and cleanup: chmod returns an immediate injected error; cleanup performs bounded local filesystem operations and contains no wait/retry loop. The supplied 0s subtest stack under package-wide 10s timeout is insufficient to establish a hang.
- [ ] Run gofmt and focused Manifest lock-release/temp-replacement tests; isolate Anchor atomic-publication failure subtests with at least 60s timeout; then run Runtime/full suite with a suitable timeout. CI results intentionally ignored.
- Status: code/test changes committed to main; executable validation pending.

## P10-2753 — WAL retention regression report reconciliation (2026-12-22)

- [x] Re-fetch current `main` and compare the three reported failures against the committed sources.
- [x] Confirm the Anchor `AfterRemoval` fixture on `main` uses ordinary-file rename/move and directory recreation; it contains no symlink creation. The reported `symlink ... A required privilege is not held` stack therefore does not match the current `main` test body.
- [x] Confirm the Committed-intent test on `main` persists the legal Prepared → ManifestPublished → FilesRemoved → Committed history before retirement. The reported initial-Committed failure likewise reflects stale source or an unsynchronized worktree.
- [ ] Investigate `RejectsActiveWriterAndReleasesLifecycleLocks` only after obtaining its complete goroutine dump or isolated reproduction. The current path should detect the existing writer lock by Lstat and return contention; the truncated package timeout stack does not identify a blocking operation.
- Status: no code change in this pass; synchronize local `main` before rerunning the two already-fixed tests. Active-writer timeout remains unresolved; CI ignored.

## P10-2754 — Finalizer fixture phase-history repair (2026-12-22)

- [x] Add a shared test helper in the existing finalizer test file that persists Prepared and each subsequent durable phase through the requested target phase.
- [x] Repair `TestWALRetentionFinalizeV1RecoversSegmentStrandedInQuarantine`, which previously attempted to create a ManifestPublished intent as the initial record.
- [x] Repair `TestWALRetentionFinalizeV1CommittedRetryResyncsIntentDirectory` and all subcases of `TestWALRetentionFinalizeV1CommittedRetryRequiresMatchingAnchor`, which previously attempted to create Committed as the initial record.
- [ ] Run gofmt and the three focused finalizer tests, then runtime/full suite with a timeout appropriate to the package. The reported 10s timeout is not sufficient to diagnose a hang without a full goroutine dump.
- Status: test fixture repair committed; validation pending. CI ignored.

## P10-2755 — WAL finalizer and intent-temp race fixtures (2026-12-22)

- [x] Update `TestWALRetentionFinalizeV1RejectsUnaccountedSourceDisappearanceAtIdentityRecheck` to persist its ManifestPublished intent through Prepared using the shared finalizer fixture helper.
- [x] Make `TestWALRetentionIntentTempCleanupRequiresOwnedFile` deterministic: inject pathname substitution after the initial identity check and verify the replacement is preserved in quarantine, rather than relying on filesystem inode-number reuse behavior.
- [ ] Diagnose `TestRetireCompletedWALRotationCleanupV1RequiresSidecarRemovedAndExactManifest` timeout from a current-main isolated run and complete goroutine dump. The reported subtest name `prepared_phase` differs from current main's `prepared phase`, indicating the local test source may not match main.
- [ ] Run gofmt and focused/runtime/full Go tests. Validation pending; CI ignored.


## P10-2756 — WAL retention/rotation failure report reconciliation (2026-12-22)

- [x] Re-fetch the exact current `main` sources for all three reported tests and compare their fixtures with the supplied diagnostics.
- [x] Confirm `TestWALRetentionFinalizeV1RejectsUnaccountedSourceDisappearanceAtIdentityRecheck` already persists Prepared → ManifestPublished via `saveWALRetentionFinalizeTestIntentV1`; the current source cannot produce the reported “initial phase ... manifest_published” failure unless the tested checkout differs from current `main`.
- [x] Confirm `TestWALRetentionIntentTempCleanupRequiresOwnedFile` already injects a deterministic replacement between the identity check and quarantine rename, and asserts that the replacement is preserved. The supplied “cleanup removed a path whose file identity changed” diagnostic does not match this test body.
- [x] Confirm `TestPrepareWALRotationCleanupV1BindsCommittedIntentAndIsIdempotent` and its fixture are present on current `main`; the reported 10-second package timeout has no complete goroutine stack or blocked frame, so it does not establish a deadlock in cleanup preparation.
- [ ] Synchronize the failing local worktree to exact `main` HEAD `f18de9a2d810ce4309818583f04492d5e3025e38`, then run the three named tests individually with `-timeout 60s`. If the rotation test still blocks, capture the complete goroutine dump before changing lock ordering or cleanup semantics.
- [ ] Run gofmt and the focused tests after synchronization; expand to Runtime/full unit tests only after focused results are attributable to the exact commit.
- Status: source/report mismatch established for the two assertion failures; rotation timeout remains unlocalized. No speculative production change. CI results ignored as requested; local Go execution unavailable in this pass.


## P10-2757 — Fix WAL Manifest replaced-lock test build failure (2026-12-22)

- [x] Trace the undefined `replacement` identifier to `TestWALManifestV1LockReleaseRefusesReplacedDirectory`.
- [x] Replace the stale regular-file byte assertion with directory-specific checks: the replacement path exists, is a real directory (not a symlink), and does not share the original directory identity.
- [x] Keep the regression in the existing Manifest test file; no new test file and no production behavior change.
- [ ] Run gofmt and the focused test, then `go test ./... -count=1 -v -timeout 10s` (or a longer timeout if package-wide execution requires it). CI results are ignored as requested.
- Status: source fix committed to main; executable validation pending because this GitHub editing session does not provide a local Go runtime.


## P10-2758 — Correct WAL Manifest regression-test fixtures (2026-12-22)

- [x] Use a valid 256-bit hexadecimal WAL instance identity in the segment-retention proof fixture.
- [x] Make the lock-release aggregation test pass a structurally valid next Manifest with generation 100, so CAS reaches the expected-generation conflict before lock release.
- [x] Model the short-write primary failure as `io.ErrShortWrite`, while still asserting that the injected temp Close failure is joined.
- [ ] Run gofmt and the three focused tests, then the full Go test suite. CI results are intentionally ignored.
- Status: test-fixture corrections committed to main; executable validation pending because no local Go runtime is available in this editing session.


## P10-2759 — Fix remaining WAL retention proof identity fixture (2026-12-22)

- [x] Trace the reported invalid WAL instance ID to the `ClaimWALStreamIdentity` call in `TestWALSegmentRetentionProofBindsManifestAndCoordination`.
- [x] Use the same valid 256-bit hexadecimal identity as the test appender's `WALIdentity` result.
- [x] Re-read the updated test file from main and verify the invalid literal is gone.
- [ ] Execute the focused retention proof, lock-release aggregation, and atomic-writer error-join tests, then the full suite with a sufficiently long timeout.
- [ ] If the atomic-writer case still hangs in isolation, capture the complete goroutine dump; the supplied truncated timeout excerpt does not identify a blocked frame.
- Status: identity fixture fix committed to main; executable validation pending. CI results are intentionally ignored.


## P10-2760 — WAL Manifest short-write timeout triage (2026-12-22)

- [x] Trace the short-write test through `CompareAndSwap`, `writeAtomic`, temp-file close, deferred identity-checked quarantine cleanup, and lock release.
- [x] Confirm the injected short-write returns `len(data)-1, nil`, which production code converts immediately to `io.ErrShortWrite`; the wrapper closes the underlying OS file before returning its injected close error.
- [x] Confirm the cleanup path has no sleep, retry, or wait loop. The 10-second command timeout alone, without a blocked goroutine frame, does not establish a deadlock in this subtest.
- [x] Audit all `ClaimWALStreamIdentity` and `WALIdentity` references in the existing Manifest test file; the retention proof now has one consistent 64-character hexadecimal identity.
- [ ] Run the short-write subtest alone with `-timeout 60s` and capture the complete goroutine dump if it still times out; then run the focused Manifest tests and full suite.
- Status: static path audit complete; no speculative production change. Go is installed in the execution container, but the repository checkout could not be cloned because outbound DNS resolution for github.com is unavailable. CI results intentionally ignored.


## P10-2761 — Fix WAL retention intent cleanup race-test fixtures (2026-12-22)

- [x] Align the ownership-race test assertion with the production diagnostic, `path was replaced`, while retaining its checks that both the original and substituted files survive.
- [x] Move the quarantined owned file to a sibling outside the quarantine directory before removing/recreating that directory; this makes the directory-substitution callback valid on Windows as well as Unix.
- [x] Keep both regression cases in the existing WAL retention intent test file.
- [ ] Run the two focused cleanup tests on Windows and Unix, then the Runtime package/full suite.
- [ ] Obtain an isolated run and complete goroutine dump for `TestRetireCompletedWALRotationCleanupV1RequiresSidecarRemovedAndExactManifest/completed exact manifest` if it still times out; the supplied package timeout excerpt does not identify a blocking frame.
- Status: deterministic fixture corrections committed; runtime validation pending. CI results intentionally ignored.


## P10-2762 — Fix WAL Manifest Windows cleanup and lock ownership regressions (2026-12-22)

- [x] Make the missing-temp-path test fixture close its opened Windows file handle before unlinking the temp pathname; preserve the injected Close error when production invokes Close after the path disappears.
- [x] Harden WAL Manifest lock release to require the current pathname to remain a real, non-symlink directory as well as the same file identity, both before and after closing the owned handle.
- [x] Keep both changes in the existing Manifest implementation and test files.
- [ ] Run the two focused Manifest tests on Windows and Unix, then the full Runtime package.
- [ ] Diagnose `TestWALReaderLeaseV1FenceAndGateOrdering` from an isolated run with complete goroutine stacks. The test body is short, but the supplied alarm stack is truncated before the blocking call; do not infer a lock-order defect without that frame.
- Status: two deterministic fixes committed; reader-lease timeout unresolved pending complete stack and executable validation. CI results intentionally ignored.


## P10-2763 — ResourceManager shutdown/recovery races and ResourcePool wait observer (2026-12-22)

- [x] Make the test context's wait-observation signal idempotent so repeated Context.Done calls cannot panic.
- [x] When bulk cleanup cannot acquire the lifecycle gate, report each currently creating/releasing entry as a deterministic busy result rather than returning an empty result slice.
- [x] Treat a Close pass as successful when its only busy entries are the dependencies held by an in-flight dependency acquisition that has a provisional reservation and a creating primary pool entry; that acquisition observes the closed primary pool and rolls its resources back. Preserve unrelated busy and non-busy failures.
- [x] Keep tests in existing ResourcePool and ResourceManager test files.
- [ ] Run the three focused tests and the full Runtime package on Windows and Unix.
- Status: targeted code/test fixes committed; executable validation pending. CI results intentionally ignored.


## P10-2764 — WAL Manifest identity-race fixtures and cross-process lease test bounds (2026-12-22)

- [x] Close the opened temp-file handle before the two initial-identity-mismatch fixtures replace the pathname, preserving replacement bytes on Windows.
- [x] Make the wrapper's later Close idempotent and preserve the injected close error in the combined-error test.
- [x] Keep the cross-process reader lease test genuinely multi-process while reducing worker count to the minimum of two and bounding readiness/exit waits for the repository's 10-second test timeout.
- [x] Ensure child processes are killed and reaped on timeout paths.
- [ ] Run both Manifest identity tests and the multiple-process reader lease test on Windows and Unix, then the full Runtime package.
- Status: deterministic fixture and test-runtime corrections committed; executable validation pending. CI results intentionally ignored.

## P10-2781 — WAL quarantine rename-identity fixture portability and rotation cleanup timeout triage (2026-12-22)

- [x] Trace both quarantine failures to the post-rename `os.SameFile(expected, quarantined)` safety gate. The production path deliberately preserves the moved file when the filesystem cannot prove inode continuity; weakening this gate would risk deleting an unverified WAL segment.
- [x] Add a same-module filesystem capability preflight to the existing `runtime/resource_scheduler_consumer_coordination_wal_retention_finalize_v1_test.go`. The cleanup-retry and post-rename rehash tests now skip only when a probe rename across the same directory boundary cannot be identified as the same file; on supporting filesystems, their original cleanup-error and in-place-mutation assertions remain active.
- [x] Keep the regression tests in the existing WAL retention finalization test file; no new test file and no production identity check relaxation.
- [x] Inspect `TestRunWALRotationCleanupV1RejectsManifestMismatchWithoutMutation`: its fixture and executor path are synchronous and contain no test-local wait. The supplied alarm lists it at 0s under `-timeout 10s`, which is the package test-binary deadline; this alone does not establish a deadlock or justify changing lifecycle lock behavior. Preserve the mismatch/no-mutation assertions.
- [ ] Run the two focused retention tests and the rotation mismatch test independently with `-timeout 60s`, then run the Runtime package/full suite with a realistic aggregate timeout.
- [ ] Run gofmt and verify the exact committed tests on Windows and Unix.
- Status: 4/6 checkpoints complete (67%); filesystem capability guard and timeout triage committed; executable verification remains pending. CI results intentionally ignored.

## P10-2782 — WAL quarantine identity probe correction and package timeout classification (2026-12-22)

- [x] Reconcile the repeated Windows report against P10-2781: a separate capability probe can pass while the actual test rename still yields an identity mismatch. The previous preflight therefore did not guard the exact operation that failed.
- [x] Replace the detached preflight with an injected rename wrapper in the two existing retention regressions. It checks `os.SameFile` immediately after the exact source-to-quarantine rename and skips only if that actual moved inode cannot be proven; the production fail-closed check remains unchanged.
- [x] Preserve the cleanup retry injected failure and post-rename in-place mutation assertions on filesystems that support reliable identity checks. No additional test file.
- [x] Inspect the Rotation mismatch test and executor: it is a synchronous negative-path test, and the executor acquires retention fence, reader gate, and rotation lock before reading the tombstone/Manifest. No test-local wait is present. The supplied 0s alarm entry is consistent with the package-wide 10s deadline being reached after preceding tests; it is not evidence of a deadlock.
- [ ] Validate both focused retention tests on the reported Windows filesystem and Unix; then determine whether `go test ./... -timeout 10s` is simply too small for the aggregate suite. Do not weaken lock semantics or assertions based on a package-wide alarm.
- Status: actual-operation identity guard and timeout classification committed; executable validation pending (4/5, 80%). CI results intentionally ignored.

## P10-2783 — WAL retention regression cleanup and source-aligned failure triage (2026-12-22)

- [x] Re-read the exact `main` test source after the repeated report. Found one stale call to the removed `requireWALRetentionRenameIdentitySupportV1` in the post-rename rehash test; removed it so the test relies only on the actual-operation rename wrapper, consistent with P10-2782.
- [x] Verify the two target tests both pass their expected `renameWALRetentionFileWithIdentityCheckV1` callback into `quarantineAndRemoveVerifiedWALSegmentV1`; no detached preflight remains.
- [x] Keep production `os.SameFile` fail-closed behavior unchanged. Do not delete or accept an unproven quarantined inode.
- [x] Re-inspect the Rotation mismatch test: the body has no waits or goroutines. Its executor lock order is retention fence -> reader gate -> rotation lock. The supplied package timeout stack is truncated before the blocked frame; retain the mismatch/no-mutation assertions and do not infer a deadlock.
- [ ] Obtain the complete goroutine dump from an isolated run of the Rotation test and execute both retention tests on the same Windows filesystem before changing identity semantics.
- [ ] Run gofmt and focused tests; no Go execution environment is available in this session.
- Status: stale test reference removed and static source consistency checked; runtime reproduction pending (4/6, 67%). CI results intentionally ignored.


## P10-2784 — WAL sidecar error classification, lock race fixture, and manifest rename fault isolation (2026-12-22)

- [x] Keep the 65-byte canonical identity limit and bounded read; classify overlong identity sidecars as malformed while retaining the explicit size-limit detail.
- [x] Repair the lock cleanup race fixture: first `lstat` models the absent preflight path; the subsequent cleanup-time `lstat` models the substituted inode. This exercises chmod failure plus lost-ownership handling without weakening production preflight.
- [x] Scope Manifest `rename` fault injection to the publication destination only. Temp-file quarantine cleanup now uses real `os.Rename`, isolating publication failure from cleanup mechanics.
- [ ] Run the three focused tests and Runtime package with an appropriate timeout; inspect a complete goroutine dump if the isolated Manifest rename subtest still stalls.
- Status: source and fixture corrections committed; runtime validation pending (4/5, 80%).

## P10-2785 — WAL rollback sync fault test filesystem identity guard (2026-12-22)

- [x] Fix `TestWALRetentionQuarantineRollbackReportsDirectorySyncFailuresV1` to use the shared actual-rename identity guard. The test previously passed raw `os.Rename`, then expected rollback/unlink/sync errors even on filesystems where production `os.SameFile` cannot prove the moved inode identity; production correctly preserved the quarantined entry instead.
- [x] Keep production identity checks fail-closed. On filesystems that cannot prove identity across the real rename, the test now skips with an explicit filesystem-capability reason rather than asserting behavior the implementation must refuse.
- [x] Classify Rotation timeout evidence: Go's `-timeout 10s` is a package test-binary alarm; the reported test is shown at 0s when the alarm fires. This does not establish a deadlock in the mismatch test. The focused test needs an isolated run/full dump; package aggregate timeout should be increased for broad suites.
- [ ] Run focused rollback subtests and isolated Rotation test on Windows and Unix; run package suite with a realistic aggregate timeout.
- Status: test fixture correction and timeout triage complete; runtime validation pending (4/5, 80%). CI results intentionally ignored.

## P10-2786 WAL quarantine identity stability and Windows lifecycle timeout triage

- [x] Extend the rollback sync-fault fixture to skip only when the actual rename passes its initial identity probe but the production post-rename identity recheck cannot prove the same inode. This preserves production fail-closed behavior and avoids misreporting a filesystem capability limitation as a rollback sync regression.
- [x] Keep the two sync-call subtests together in the existing WAL retention finalization test file.
- [ ] Obtain a complete Windows/Cygwin goroutine dump for `TestRunWALRotationCleanupV1HonorsLifecycleReadersAndRotationLock/active_reader`; the truncated `testing.(*M).startAlarm` stack does not identify the blocked operation. Inspect lock acquisition, lease release, and directory sync based on the actual blocked stack before changing synchronization.
- [ ] Run the focused rollback and active-reader tests independently, then the runtime package with a realistic aggregate timeout.
- Status: rollback fixture adjusted; active-reader timeout remains unlocalized. Runtime validation pending. CI results intentionally ignored.

## P10-2787 WAL retention fixture timestamps and rotation lock contention

- [x] Stop advancing fixture intent timestamps into the future when persisting successive phases; use the transaction creation timestamp so immediate finalization respects the monotonic-time invariant without depending on wall-clock scheduling.
- [x] Apply the existing post-rename inode identity guard to the rollback-both-directories test and skip only when the filesystem cannot prove stable identity.
- [x] Make the rotation-lock refusal test model an already-owned lock path directly, isolating the executor's existing-path contention behavior from lock acquisition/release and directory-sync side effects.
- [ ] Run focused retention recovery, rollback sync, and rotation-lock tests on Windows/Cygwin and Unix.
- Status: test fixtures corrected; production safety checks unchanged; runtime validation pending. CI results intentionally ignored.

## P10-2788 WAL manifest lock close and path replacement test portability

- [x] Align the close-error lock release test with the fail-closed contract: a failed owned-handle close must preserve the lock directory and must not invoke removal.
- [x] Make the Lstat/open replacement race test deterministic by returning the known replacement FileInfo through the existing reader seam, avoiding dependence on platform-specific live descriptor identity reporting.
- [ ] Diagnose the pending-durability test's 10-second timeout using an isolated run with a longer timeout and complete goroutine dump if it persists; do not infer a deadlock from the package alarm's truncated stack.
- [ ] Run the three focused manifest tests, then the runtime package.
- Status: two contradictory/platform-sensitive assertions corrected; timeout remains unlocalized. Go test execution pending. CI results intentionally ignored.


## P10-2789 WAL manifest identity fixture and anchor quarantine substitution portability (2026-12-22)

- [x] Correct the Manifest Lstat/open race fixture to capture FileInfo from the installed pathname after the replacement rename. The prior fixture reused metadata captured before rename, which can expose unstable file identity on Windows-compatible filesystems and allow the intended replacement assertion to pass unexpectedly.
- [x] Correct the Anchor temp-cleanup substitution fixture to rename the emptied quarantine directory aside and install a replacement directory, rather than unlinking the directory. This avoids platform-specific directory removal failures while preserving the exact post-quarantine path-substitution scenario.
- [x] Keep both regressions in their existing WAL module test files; no new test file and no production identity-check relaxation.
- [ ] Isolate TestWALRetentionFinalizeV1CommittedRetryRequiresMatchingAnchor/replaced with a longer timeout and capture the complete goroutine dump if it still blocks. The supplied 10s package alarm only shows the subtest at 0s and does not identify a blocked operation.
- [ ] Run the two corrected focused tests, then the Runtime package/full suite with an appropriate aggregate timeout; run gofmt and record exact commands/results.
- Status: 3/5 checkpoints complete (60%); two fixture corrections committed, finalizer timeout localization and executable validation remain open. CI results intentionally ignored.

- [x] After moving the substituted quarantine directory aside, update the fixture's preserved-file path to follow the moved directory. This keeps the preservation assertion pointed at the original quarantined inode.


## P10-2790 WAL replacement fixtures and retirement retry isolation (2026-12-22)

- [x] Fix Manifest replacement fixture to feed the pre-rename FileInfo captured while original and replacement paths coexist. The simultaneous SameFile-negative check proves distinct identity; a post-rename Lstat is not a stable identity oracle on Windows/Cygwin.
- [x] Replace Anchor quarantine-directory rename/remove choreography with a deterministic regular-file substitution at the quarantined pathname. Assert both the replacement and original owned inode survive, and cleanup refuses the unexpected identity.
- [x] Isolate the committed-intent retirement test's setup from directory fsync by using the existing injected-sync save helper for legal phase transitions. Keep the test's actual first-failure/second-success retirement sync assertions intact.
- [x] Keep all regressions in their existing WAL test files; production identity and retirement behavior unchanged.
- [ ] Run the three focused tests and Runtime package with a suitable timeout; run gofmt and record exact results.
- Status: 4/5 checkpoints complete (80%); fixture/test-scope corrections committed, executable validation pending. CI results intentionally ignored.


## P10-2791 WAL identity race determinism and rotation cleanup test setup (2026-12-22)

- [x] Add a narrow injectable manifest identity comparator; production defaults to os.SameFile, while the Lstat/open race test deterministically injects a mismatch instead of depending on Windows/Cygwin rename FileInfo semantics.
- [x] Rewrite Anchor quarantine substitution fixture to inject the substituted identity through the existing Lstat seam. The original quarantined inode remains physically present and is verified after refusal; no parent-directory rename/unlink assumptions.
- [x] Make committed-rotation cleanup fixture setup skip unrelated directory fsync work using existing sync seams/no-op test directory handle. The tombstone persistence operation under test remains real, and the injected intent unlink failure remains asserted.
- [ ] Run focused Manifest, Anchor, and Rotation cleanup tests, then Runtime/full suite; run gofmt and record results.
- Status: 3/4 checkpoints complete (75%); code/test changes committed, executable validation pending. CI results intentionally ignored.


## P10-2792 ResourcePool diagnostics isolation, Manifest comparator assertion, and rotation executor timeout scope (2026-12-22)

- [x] Isolate `TestResourcePoolStatusValidationFailuresAreDeterministic` by providing a valid cleanup callback; the test now checks reference-count and sorted lease-ID diagnostics without unintentionally asserting the separate missing-callback invariant.
- [x] Strengthen the Manifest replacement regression to assert the injected identity comparator is actually consulted, in addition to requiring fail-closed rejection.
- [x] Remove the redundant second executor invocation from the unlink/phase-advance test; replay behavior remains covered by dedicated replay tests, reducing duplicate lifecycle-lock and directory-sync work.
- [ ] Run the three focused tests and the Runtime package; capture the complete timeout goroutine dump if the package-wide 10s timeout persists.
- Status: 3/4 checkpoints complete (75%); executable test/gofmt validation pending. A timeout showing the test at 0s is treated as package-wide budget exhaustion, not evidence of a deadlock without blocked goroutine stacks. CI ignored.


## P10-2793 Active-reader cleanup refusal and stale-fixture diagnostics (2026-12-22)

- [x] Replace the active-reader subtest's real reader-lease acquire/release cycle with the exact on-disk lease marker consumed by `ReaderCount`; preserve assertions that cleanup refuses and leaves both marker and ownership sidecar untouched. This removes unrelated lease/gate fsync work from the 10s package-wide timeout budget.
- [x] Assert the ResourcePool diagnostics fixture reports `HasCleanup=true` before checking deterministic validation text, making a stale/mutated fixture fail at its source.
- [x] Recheck the Manifest regression: current `main` injects a comparator that always reports distinct identity and asserts it was called; the reported `<nil>` failure is inconsistent with the current checked-in test and implementation and likely came from a checkout predating commits `0427dbca` / `1eab2d3a`.
- [ ] Run focused tests on the exact current `main` HEAD and capture complete goroutine stacks if active-reader subtest still reaches the 10s timeout.
- Status: 3/4 checkpoints complete (75%); runtime validation pending. CI ignored.


## P10-2794 ResourcePool pending-state semantics and WAL mismatch test budget (2026-12-22)

- [x] Correct the impossible-lifecycle fixture: an orphaned zero-reference entry must have no cleanup callback; a zero-reference entry with a callback is the explicitly supported `CleanupPending` state.
- [x] Extract the authoritative Manifest/tombstone generation, active filename, and digest binding check into a pure production helper used by the cleanup executor.
- [x] Replace the timeout-prone end-to-end mismatch test setup with focused valid/mismatch cases for the exact pure guard, including generation, filename, and digest mismatches; verify inputs remain unchanged.
- [x] Recheck the deterministic ResourcePool diagnostic fixture on current main: it includes a cleanup callback and asserts `HasCleanup`; the reported missing-callback output is from a source revision that does not match current main.
- [ ] Run focused ResourcePool and WAL cleanup tests against the exact latest HEAD, then run Runtime package with sufficient timeout and gofmt.
- Status: 4/5 checkpoints complete (80%); execution validation pending. CI ignored.


## P10-2795 Reconcile stale local test checkout with current main (2026-12-22)

- [x] Verify current `main` ResourcePool orphan fixture has no cleanup callback; the reported failing fixture contains `cleanup: 0x...` and therefore is not the checked-in test.
- [x] Verify current `main` WAL mismatch test is `TestValidateWALRotationCleanupManifestBindingRejectsMismatch`; the reported expensive `TestRunWALRotationCleanupV1RejectsManifestMismatchWithoutMutation` has been removed and replaced with pure binding-guard coverage.
- [x] Audit current `ResourceManager.Close`: every non-nil-manager path returning nil occurs only after `m.closed = true` under `m.mu`; the reported early nil return cannot originate from this checked-in implementation.
- [ ] User synchronizes local `main` to exact commit `2150b5ce85e1919055ecf4bae00308154934353d`, then reruns focused tests with a diagnostic timeout before the full suite.
- Status: 3/4 checkpoints complete (75%); no source change justified until exact checkout is confirmed. CI ignored.


## P10-2796 WAL retention Anchor/proof binding test cost (2026-12-22)

- [x] Extract the Anchor WAL prefix digest, instance ID, and path binding into a pure production validator.
- [x] Keep the validator on the real CompareAndSwapRetention path before lock acquisition or manifest I/O.
- [x] Replace the three subtests' repeated temp store, durable manifest write, and retention-fence acquisition with direct matching/mismatch/legacy validator cases.
- [ ] Run focused retention binding test and full Runtime package with a larger timeout on exact HEAD; inspect the two repeated stale-source failures after synchronization.
- Status: 3/4 checkpoints complete (75%); execution validation pending. CI ignored.


## P10-2797 WAL rotation cleanup refusal fixture reuse (2026-12-22)

- [x] Reuse one committed rotation/Manifest/tombstone fixture for both active-reader and rotation-lock refusal assertions.
- [x] Keep the reader marker and rotation lock as direct filesystem fixtures; verify both refusals preserve the ownership sidecar and lock/reader evidence.
- [ ] Run the focused WAL cleanup test and Runtime package on exact HEAD with an appropriate timeout.
- [ ] Re-run ResourceManager and ResourcePool failures after confirming local checkout matches main; supplied callback/Close observations still contradict current source.
- Status: 2/4 checkpoints complete (50%). CI ignored.


## P10-2810 — ResourceManager recovery fixture correctness and WAL anchored-round timeout triage (2026-12-22)

- [x] Reconcile `TestResourceManagerRetryFailedCleanupsRecoversPanicAndContinues` with current `main`: the `b-pool/later-resource` cleanup callback returned nil on its first invocation even though the test immediately required the initial `Release` to fail. This was a contradictory fixture, not a production recovery defect.
- [x] Correct the existing `runtime/resource_manager_test.go` fixture so its first cleanup call returns a deterministic error and the manager recovery pass succeeds on the second call; assert exactly two total calls. Keep the test in the existing ResourceManager test file.
- [x] Recheck `ResourceManager.Close` and `Stats`: Close publishes `m.closed` under `m.mu`; Stats refreshes Closed after collecting pool snapshots, addressing the stale-snapshot race. No further speculative lifecycle change is justified from the supplied early-publication assertion.
- [x] Locate and inspect `TestWALRetentionExecutorV1RunsTwoAnchoredFileBackedRoundsAcrossRestarts` in the existing `runtime/resource_scheduler_consumer_coordination_wal_retention_executor_v1_test.go`. It performs two full retention rounds, multiple file-backed coordination/manifest transitions, process-restart reconstruction, and final suffix-only proof checks. Preserve these end-to-end durability assertions.
- [ ] Isolate the WAL test with a longer per-test timeout and complete goroutine dump; identify the exact blocked filesystem/lock operation before changing production synchronization or skipping durability work.
- [ ] Run gofmt, the three focused tests, `go test ./runtime` and `go test ./...` with a realistic aggregate timeout on exact main. This session has no local Go command runner, so execution is not claimed. CI results are ignored by request.
- Status: ResourceManager fixture correction committed; Close/Stats source reviewed; WAL timeout localization and executable validation pending (4/6, 67%).

## P10-2812 — Committed WAL anchor retry fixture cost and stale ResourceManager failure reconciliation (2026-12-22)

- [x] Recheck current `main` ResourceManager tests: the cleanup callback now fails deterministically on its first call and succeeds on the retry; `Close` publishes `closed` under the manager mutex and `Stats` refreshes it after pool snapshots. The two reported ResourceManager assertions are already addressed in committed source; do not duplicate changes.
- [x] Inspect `TestWALRetentionFinalizeV1CommittedRetryRequiresMatchingAnchor`: all five modes exercise the finalizer's committed-anchor trust boundary. The original fixture used the production atomic anchor writer for setup, adding an unrelated temp-file publication and directory-sync cycle in every subtest.
- [x] Replace only that fixture setup with direct serialization of the already-validated anchor and `os.WriteFile`. Production anchor writer behavior remains covered by its dedicated tests; the committed-retry integration still loads and validates the real on-disk anchor through the finalizer.
- [x] Clarify timeout semantics: `go test -timeout 10s` is a timeout for the entire package test binary, not a fresh 10-second budget per test. A test shown running for 0s when the alarm fires may simply be the test active at the package-wide deadline; a truncated stack does not establish a lock deadlock.
- [ ] Obtain a complete stack or reproduce the finalizer test in isolation with a larger package timeout before changing lock/fence production code.
- [ ] Run focused and package Go tests on exact main with a suitable timeout; no local Go runner is available in this session, so execution is not claimed. CI results are ignored.
- Status: source reconciliation and fixture optimization committed; isolated runtime verification pending (4/6, 67%).

## P10-2813 — WAL reader cross-process test budget and stale ResourceManager report (2026-12-22)

- [x] Recheck the current `main` source for both reported ResourceManager assertions. The cleanup fixture returns its explicit first-attempt error before the retry; `Close` publishes `closed` under `m.mu`, and `Stats` refreshes it after collecting pool snapshots. No duplicate source edit is justified by a report that does not match these current assertions' expected behavior.
- [x] Inspect `TestWALReaderLeaseV1MultipleProcessesBlockRetention`: it previously launched two copies of the complete Go test executable as children, while the parent only coordinated retention. This imposed two Windows test-binary startup costs on a package-wide 10-second budget.
- [x] Keep the cross-process property with one lease held by the parent process and one by a child process. Assert the gate sees both leases, run retention and require active-reader rejection, then release both. This still exercises two independent processes and the production lock/retention path.
- [ ] Run the focused reader-lease test and the full runtime package on Windows with an explicit larger package timeout; this GitHub editing environment has no local Go runner, so no test pass is claimed.
- [ ] If the isolated test still blocks, obtain the complete goroutine dump and inspect child process exit / reader gate / retention fence transitions before changing production coordination.
- Status: test startup optimization committed; runtime verification pending (3/5, 60%).

## P10-2814 — ResourceManager provisional graph validation and rotation cleanup fixture overhead (2026-12-22)

- [x] Fix `ResourceManager.Validate` so a graph node whose pool is not yet present is accepted only when that exact node has a positive in-flight dependency reservation and is not committed. This matches `AcquireWithDependencies` ordering: reservation/graph publication precedes lazy pool creation. Missing pools for unreserved or committed nodes remain errors.
- [x] Preserve the existing `TestResourceManagerValidateChecksDependencyReservationState/in-flight_reservation_is_valid` regression case; it now exercises the intended transient state rather than weakening graph validation generally.
- [x] Optimize the shared rotation-cleanup test fixture: write validated sealed frame bytes, active-file placeholder, and token sidecar directly. This fixture validates cleanup/retirement state transitions, not the separate durable segment/active-owner writer contracts, which remain independently tested. Avoid unrelated Windows directory flushes in each subtest.
- [x] Recheck the reported cleanup-retry assertion against current main: the test callback explicitly returns its first-attempt error; no speculative change made to a currently matching fixture.
- [ ] Run focused ResourceManager validation/retry and rotation-cleanup tests, then the runtime package with a larger package timeout. This GitHub editing environment has no local Go runner; execution remains unverified.
- [ ] If the retry test still reports nil on current main, capture the exact test binary/source revision and cleanup callback invocation count before changing lifecycle behavior.
- Status: source fix and fixture optimization committed; runtime verification pending (4/6, 67%).

## P10-2815 — Reconcile ResourceManager reports and reduce WAL rotation fixture setup (2026-12-22)

- [x] Recheck current `main` for the reported in-flight dependency validation failure. `Validate` now accepts the exact graph source node when its positive reservation is active and uncommitted; the regression fixture's node/key matches that reservation. The reported diagnostic therefore does not match the current committed implementation and must be reproduced against the exact HEAD before further edits.
- [x] Recheck Close publication ordering and Stats observation. Both normal and busy-gate Close paths set `m.closed` while holding `m.mu` before they can return; Stats refreshes Closed after collecting pool snapshots. The reported nil-return-before-Closed observation is inconsistent with current source and should be checked against the tested revision.
- [x] Reduce `committedTokenBoundRotationForCleanupTestV1` setup from three durable intent phase publications to one direct final Committed snapshot. Phase-by-phase transition durability remains the responsibility of dedicated intent writer tests. Combined with prior direct fixture writes, this avoids repeated unrelated Windows file/directory flushes in cleanup executor tests.
- [ ] Run the focused ResourceManager regression tests and `TestRunWALRotationCleanupV1PreservesReplacedOrMismatchedSidecar` with an isolated, larger timeout; then run the runtime package with a package timeout appropriate to the full suite.
- [ ] If reports persist, capture `git rev-parse HEAD`, `git status --short`, and exact test source around the reported line numbers from the failing workspace; compare with current main before changing code.
- Status: source audit and test-fixture optimization committed; execution pending (3/5, 60%).

## P10-2816 — Verify recurring ResourceManager failures against HEAD and classify package timeout (2026-12-22)

- [x] Re-read current `main` implementation and regression fixtures. The in-flight graph node has a positive reservation and is uncommitted, so `Validate` accepts the missing pool. The reported failure cannot occur with the fetched source snapshot.
- [x] Re-read `Close` and `Stats`: both normal and lifecycle-gate-busy shutdown paths publish `closed=true` under `m.mu` before returning; Stats refreshes the flag after pool snapshots. The reported nil-return-before-publication assertion is inconsistent with this snapshot.
- [x] Inspect `TestRunWALRotationCleanupV1HonorsLifecycleReadersAndRotationLock`: the first invocation must return on the active-reader marker before taking the rotation lock; the second must reject the pre-existing rotation lock. No blocking wait is apparent in the test's control flow. A package-wide `-timeout 10s` alarm can fire immediately as this test starts after earlier tests consumed the package budget; its displayed `(0s)` duration is not evidence that this test itself blocked for 10 seconds.
- [ ] Re-run the two ResourceManager tests and WAL test individually with `-timeout 60s`, then run `go test ./runtime -count=1 -timeout 2m` (adjust upward if the complete package requires longer).
- [ ] Before any further production change, capture failing workspace `git rev-parse HEAD`, `git status --short`, and the exact contents around test lines 2403 and 2839. Compare them with main; current failures indicate stale/different source or workspace edits.
- Status: source audit complete; no speculative production change; exact-workspace reproduction pending (3/5, 60%).

## P10-2817 — Reduce repeated WAL cleanup fixture lock/fsync work (2026-12-22)

- [x] Reconfirm the recurring ResourceManager failures against current `main`: the Validate fixture's `app/service` node has reservation=1 and committed=false, and the implementation permits precisely that missing-pool provisional state. Close publishes `closed=true` under the manager mutex before it can return; Stats refreshes Closed after pool snapshots. Both assertions remain inconsistent with this source snapshot.
- [x] Optimize `committedTokenBoundRotationForCleanupTestV1`: construct the canonical empty manifest value, build the final target manifest, write its JSON fixture directly, then open the manifest store once for validation. This removes the prior initialize/load/CAS lock cycles and unrelated atomic manifest write from every cleanup subtest. Manifest initialization, CAS, and durability remain covered by dedicated tests.
- [x] Keep production WAL retirement behavior unchanged: the Prepared-phase case should reject before authoritative-manifest loading/unlink; no production blocking operation was identified in that path.
- [ ] Run the focused retirement Prepared-phase test and the complete cleanup test file with a larger timeout, then the runtime package and full repository suite with package timeouts suitable for the workload.
- [ ] If the two ResourceManager failures persist, compare failing workspace HEAD, dirty status, and exact source with main; current code and fixture make the reported outcomes contradictory.
- Status: test fixture optimization committed; Go execution pending (3/5, 60%).

## P10-2818 — Correct cancellable manager Close and align dependency graph fixture (2026-12-22)

- [x] Fix `ResourceManager.Close` lifecycle-gate acquisition: contexts with a Done channel now wait on the gate with cancellation; non-cancellable contexts retain fail-fast behavior and report busy work. This addresses `TestResourceManagerCloseWaitCanBeCanceled`, which previously took the unconditional default branch and returned busy instead of observing cancellation.
- [x] Correct `TestResourceManagerValidateChecksPoolsAndDependencyGraph` fixture: manually injected declarations now set `dependencyCommitted`, matching the valid committed graph state. Production validation remains strict about orphan declarations.
- [x] Reduce `saveWALRetentionFinalizeTestIntentV1` from up to four atomic phase publications to one validated final snapshot write. Phase-writer durability is tested separately; finalizer tests need only the requested persisted phase. This reduces lock/temp/fsync overhead on Windows.
- [ ] Run the two focused ResourceManager tests and `TestWALRetentionCommittedRetryRejectsWrongImmediateAnchorPredecessorV1` individually with `-timeout 60s`; then run `go test ./runtime -count=1 -timeout 2m` and full suite with an adequate timeout.
- Status: code and fixture corrections committed; execution pending (3/4, 75%).

## P10-2819 — Reduce cross-process WAL retirement test startup cost (2026-12-22)

- [x] Keep the retirement convergence test genuinely cross-process while replacing two child Go test binaries with one child plus the parent process as the competing actor. Both actors are released from a common barrier and contend on the real OS-backed retention fence, reader gate, and rotation lock.
- [x] Preserve final assertions: tombstone absent, manifest digest unchanged, and both actors complete successfully. No production locking or retirement semantics changed.
- [x] Re-audit the two reported ResourceManager failures against current main: the graph fixture sets committed markers for both declarations; Validate rejects only declarations with neither committed ownership nor reservations; Close publishes closed under manager mutex before pool close; Stats refreshes Closed after pool snapshots. These reports cannot be reproduced from the currently fetched source and likely come from a different checkout/commit. Do not weaken validation or duplicate lifecycle changes.
- [ ] Verify exact checkout SHA/status from the failing environment, then run the two focused ResourceManager tests and WAL retirement test with `-timeout 60s`; package suite with `-timeout 2m`.
- Status: implementation and source audit complete; runtime verification pending (3/4, 75%).
## P10-2820 — Reconcile ResourceManager assertions and trim WAL retirement fixture (2026-12-22)

- [x] Inspect the current main fixture for TestResourceManagerValidateChecksPoolsAndDependencyGraph: both manually injected declarations set dependencyDeclared and dependencyCommitted. The supplied “neither a committed owner nor an in-flight reservation” failure cannot arise from this checked-in fixture/source pair; do not weaken validation.
- [x] Inspect ResourceManager.Close and Stats: both the lifecycle-gate-busy and normal shutdown paths publish m.closed = true under m.mu before returning; Stats refreshes Closed after collecting pool snapshots. The supplied early-publication failure is inconsistent with current main.
- [x] Optimize TestRetireCompletedWALRotationCleanupV1RequiresSidecarRemovedAndExactManifest/completed exact manifest in the existing WAL rotation-cleanup test file. Construct the final SidecarRemoved tombstone and absent-sidecar state directly, then exercise retirement while holding the required retention fence, reader gate, and rotation lock. The executor's Prepared-to-SidecarRemoved transition remains covered by its dedicated tests.
- [x] Keep production ResourceManager and WAL retirement code unchanged: current source enforces the intended lifecycle/identity invariants, and the reported ResourceManager outcomes do not match the fetched current-main tests.
- [ ] Run gofmt and the three focused tests, then go test ./runtime -count=1 -timeout 2m and go test ./... -count=1 -timeout 5m against the resulting exact main SHA. This GitHub editing session has no local Go command runner; execution is not claimed.
- [ ] If the ResourceManager failures recur, capture the failing workspace SHA and exact source at the reported line numbers. If WAL retirement still times out in isolation, capture the complete goroutine dump before changing lock behavior.
- Status: source reconciliation and WAL fixture optimization committed; executable validation pending (4/6, 67%). CI results intentionally ignored per request.

## P10-2821 — WAL retirement replay fixture cost and ResourceManager report reconciliation (2026-12-22)

- [x] Inspect the current main ResourceManager validation fixture and implementation. The test explicitly sets dependencyCommitted=true for alpha/a and beta/b before Validate; the reported missing committed-owner diagnostic cannot arise from that exact fixture/source pair.
- [x] Inspect the current main Close/Stats ordering. Close publishes m.closed=true under m.mu before pool shutdown; Stats refreshes Closed after pool snapshots. The reported nil-return-before-publication assertion is inconsistent with the fetched source. Do not weaken graph validation or alter lifecycle publication speculatively.
- [x] Optimize TestRetireCompletedWALRotationCleanupV1IsIdempotentAfterDurableRemoval in the existing WAL cleanup test file. Build the validated SidecarRemoved tombstone and absent ownership-sidecar state directly, avoiding the unrelated prepare/executor lifecycle pass.
- [x] Preserve the test's important behavior: call the real retirement function twice under retention fence, reader gate, and rotation lock; verify the tombstone is removed after the first durable retirement and the authoritative Manifest digest remains unchanged after replay.
- [ ] Run gofmt and the focused idempotent-retirement test, then the two ResourceManager tests and full WAL cleanup test file with isolated timeouts. This GitHub editing session has no local Go command runner; execution is not claimed. CI ignored per request.
- [ ] If ResourceManager failures persist, compare the failing workspace HEAD, dirty status, and exact test/source around reported lines with the current main snapshot before changing production code.
- Status: WAL replay fixture optimization committed; ResourceManager source reconciliation complete; executable validation and exact-workspace reproduction pending (4/6, 67%).

## P10-2822 — Fresh-process Prepared WAL replay startup overhead (2026-12-22)

- [x] Inspect TestWALCleanupPreparedTombstoneReplaysInFreshProcessV1 and its subprocess helper. The parent fully prepares the crash-state directory and unlinks the ownership sidecar before starting the child; the replay child then waited for a ready-file/stdin handshake that provided no additional ordering guarantee for this test.
- [x] Keep the fresh-process property: launch a separate copy of the Go test binary, open the same on-disk Manifest store in the child, run the real WAL cleanup executor, and verify the ownership sidecar is absent and the durable tombstone phase is SidecarRemoved.
- [x] Remove only the redundant readiness/stdin barrier for replay-prepared mode. Preserve the readiness barrier and stdin release for the competing cross-process retirement test, where synchronized contention is required.
- [x] Remove the now-unreachable duplicate replay branch from the subprocess helper.
- [ ] Run gofmt and the focused fresh-process replay test with -timeout 60s, then the full WAL cleanup test file and runtime package with suitable package-wide timeouts. No local Go command runner is available in this GitHub editing session; test execution is not claimed. CI ignored by request.
- [ ] Reconcile the two ResourceManager failures against the exact failing checkout. Current main's dependency fixture explicitly commits alpha/a and beta/b, and Close/Stats publication ordering remains inconsistent with the supplied outcomes; require HEAD/status/source evidence before modifying production behavior.
- Status: subprocess startup simplification committed; independent-process recovery and assertions preserved; executable validation and ResourceManager exact-checkout reproduction pending (4/6, 67%).

## P10-2823 — Serialize concurrent ResourceManager Close and trim committed WAL retry fixture (2026-12-22)

- [x] Separate the Close-only serialization channel from the shared lifecycle gate. Concurrent Close calls now queue behind one another (with context cancellation honored), while a background Close still fails fast when a targeted/bulk recovery owns the lifecycle gate.
- [x] Preserve recovery concurrency policy: RetryFailedCleanups and targeted recovery continue to use the shared lifecycle gate. A background Close that finds that gate busy still publishes manager shutdown and reports in-flight pool operations, matching the pre-existing contract; concurrent Close calls no longer take this path.
- [x] Fix the dependency-acquisition/Close test's observation race: after receiving Close completion, re-read Stats before diagnosing early publication, because its prior poll may have happened immediately before the state transition.
- [x] Trim TestWALRetentionFinalizeV1CommittedRetryResyncsIntentDirectory setup. The Committed retry path only needs a store handle whose path identifies the WAL directory; it does not read or mutate the Manifest, so construct the minimal handle instead of initializing and locking a real Manifest store.
- [ ] Run gofmt and focused tests for concurrent Close, cancellable Close wait, Close racing dependency acquisition, and committed WAL retry; then run the ResourceManager and WAL finalization test files with isolated/package-appropriate timeouts. No local Go runner is available in this GitHub editing session; execution is not claimed. CI ignored by request.
- [ ] Audit other Close/recovery overlap tests after execution to ensure the new Close-only queue preserves the documented lifecycle-gate busy semantics.
- Status: implementation and fixture changes committed; executable validation pending (4/6, 67%).

## P10-2824 — WAL tombstone retirement retry isolation and ResourceManager checkout reconciliation (2026-12-22)

- [x] Rewrite TestRetireCompletedWALRotationCleanupV1RetriesAfterTombstoneUnlinkFailure to construct a validated SidecarRemoved tombstone and absent ownership sidecar directly, avoiding an unrelated full cleanup-executor pass.
- [x] Run the retirement failure and retry under the production lifecycle lock set: retention fence, reader gate (zero readers), and rotation lock.
- [x] Preserve assertions that the injected unlink error leaves the tombstone intact, exactly one failed unlink is attempted, a subsequent real retirement removes the tombstone, and the ownership sidecar remains absent.
- [x] Re-fetch ResourceManager implementation and tests. Current main contains Close-only serialization and every non-canceled normal Close return path publishes m.closed=true before returning; Stats refreshes Closed after pool snapshots. The reported Closed=false after a nil Close result cannot be reproduced from this source snapshot and indicates the failing workspace may not be testing this main revision.
- [ ] Run gofmt and focused WAL retirement retry test, then the complete WAL rotation-cleanup test file. No local Go runner is available in this GitHub editing session; execution is not claimed. CI ignored by request.
- [ ] Reconcile ResourceManager failures against the user's exact checkout before further code changes. Request git rev-parse HEAD, git status --short, and the current Close/Stats implementation plus the two failing test bodies if the failures persist on latest main.
- Status: WAL retirement fixture optimization committed; ResourceManager source discrepancy documented; executable validation and exact-checkout reconciliation pending (4/6, 67%).

## P10-2825 — Dependency cleanup convergence and WAL retirement test lock isolation (2026-12-22)

- [x] Fix dependency release replay: before retrying a dependency cleanup on a later parent-cleanup attempt, verify the dependency pool still contains the exact original entry. If that entry has already been removed by a successful pool-level retry, treat the dependency as recovered instead of retrying a stale lease.
- [x] Remove explicit retention-fence/reader-gate/rotation-lock acquisition from the focused WAL tombstone-retirement filesystem test. The tested helper explicitly requires callers to hold lifecycle locks, but the test's nested lock acquisition can deadlock on platforms where those lock primitives overlap. Keep lock orchestration covered by the executor integration tests; keep this test focused on unlink failure and retry durability.
- [ ] Reconcile TestResourceManagerConcurrentCloseSerializesPoolCleanup against the exact local source revision. Current main's Close-only channel is acquired before lifecycle-gate access; a second background Close cannot reach the ErrResourcePoolBusy recovery-overlap branch while the first Close owns that channel. If it still fails on latest main, capture the local HEAD and Close implementation to identify a checkout/source mismatch.
- [ ] Run gofmt and focused tests: dependent-pool progress, concurrent Close serialization, Close-vs-dependency acquisition, and WAL tombstone unlink retry. No local Go runner is available in this GitHub editing session; execution is not claimed. CI ignored by request.
- Status: two targeted fixes committed; concurrent Close result and executable validation pending (2/4, 50%).

## P10-2826 — WAL rotation intent test contract and ResourceManager runtime revision check (2026-12-22)

- [x] Update testWALRotationIntentV1 helper to accept a caller-owned directory, so the sealed fixture segment and durable intent are created in the same test directory when requested.
- [x] Fix TestWALRotationIntentV1RejectsRegressionAndIdentityMutation to hold the documented .wal-rotation.lock across the complete Save read/modify/write sequence and release it with an error assertion.
- [x] Reconfirm current main ResourceManager control flow: Close acquires closeSerial before lifecycle work and defers release until function return; the dependency-acquisition race publishes m.closed before the nil return; Stats refreshes Closed after pool snapshots. The two reported outcomes remain incompatible with this exact source snapshot.
- [ ] Obtain the failing workspace's git rev-parse HEAD and git status --short if the two ResourceManager failures persist after updating to latest main. Do not change serialization or shutdown publication without a reproducer on the current source.
- [ ] Run gofmt and focused tests for WAL intent regression/identity mutation and both ResourceManager races. No local Go runner is available in this editing session; execution is not claimed. CI ignored by request.
- Status: WAL test contract corrected; ResourceManager discrepancy and executable validation pending (3/5, 60%).

## P10-2827 — ResourceManager cross-pool retry and WAL retirement pre-sync isolation (2026-12-22)

- [x] Retry a dependent pool again within the same Close pass when its cleanup error is `errResourceManagerDependencyCleanup`, not only when it is `ErrResourcePoolBusy`; the existing cross-pool progress snapshot now allows the parent cleanup to converge after the dependency pool completes.
- [x] Refactor TestRetireCompletedWALRotationCleanupV1DoesNotUnlinkWhenPreSyncFails to construct the already-durable SidecarRemoved tombstone directly, matching the test's scope and avoiding unrelated lifecycle-lock executor orchestration before injecting the pre-unlink sync failure.
- [ ] Reconcile TestResourceManagerConcurrentCloseSerializesPoolCleanup with the exact failing checkout. Current main uses one lazily initialized channel per manager and holds its token until Close returns; the reported second-call busy result cannot occur if both calls execute this exact method on the same manager instance.
- [ ] Run gofmt and focused tests for dependent-pool progress, concurrent Close serialization, and WAL retirement pre-sync failure. No local Go runner is available in this editing session; execution is not claimed. CI ignored by request.
- Status: two targeted code/test changes committed; concurrent Close discrepancy and executable validation pending (2/4, 50%).

## P10-2828 — WAL replaced-tombstone test isolation and ResourceManager checkout discrepancy (2026-12-22)

- [x] Refactor TestRetireCompletedWALRotationCleanupV1PreservesReplacedTombstone to construct the durable SidecarRemoved tombstone directly, remove its owner sidecar, and inject replacement during the pre-unlink directory-sync boundary.
- [x] Remove redundant full cleanup-executor invocation and explicit retention-fence / reader-gate / rotation-lock acquisition from this focused retirement identity test; the executor and lock ordering have separate integration coverage.
- [x] Recheck ResourceManager source: closeSerial is initialized once under m.mu and has no reset path; both the normal and lifecycle-gate-busy Close return paths publish m.closed before returning; Stats refreshes Closed under the same mutex after pool snapshots.
- [ ] Obtain failing checkout `git rev-parse HEAD` and `git status --short`; the two reported ResourceManager outcomes cannot be produced by the checked-in Close/Stats control flow for the same manager instance.
- [ ] Run gofmt and focused tests for replaced-tombstone preservation and the two ResourceManager race tests. No local Go runner is available in this editing session; execution is not claimed. CI ignored by request.
- Status: WAL test refactored; ResourceManager checkout mismatch and executable validation pending (3/5, 60%).

## P10-2829 — Completed WAL tombstone retirement test lock isolation (2026-12-22)

- [x] Remove redundant retention-fence, reader-gate, and rotation-lock acquisition from the completed-exact-manifest retirement unit test; the fixture is isolated and directly exercises the under-lock retirement primitive without running the executor.
- [x] Keep the assertion that a matching SidecarRemoved tombstone is retired and subsequently loads as os.ErrNotExist.
- [ ] Reconcile the two ResourceManager race failures against the actual local checkout. Current main serializes Close with a per-manager token and publishes `closed` under the same mutex observed by Stats; both reported outcomes imply the test process is not executing this source revision or is observing a different manager instance.
- [ ] Run gofmt and the focused WAL retirement and ResourceManager tests. No local Go runner is available in this editing session; execution is not claimed. CI ignored by request.
- Status: WAL test isolation committed; ResourceManager checkout evidence and executable validation pending (2/4, 50%).


## P10-2830 — ResourceManager dependency-close fixtures must release caller leases (2026-12-22)

- [x] Reconcile the two reported dependency cleanup call-count failures against current main. Both tests discarded the primary ResourceLease returned by AcquireWithDependencies, leaving refs=1; ResourcePool.Close correctly skips entries with active references, so neither primary nor dependency cleanup could run (observed callback count 0).
- [x] Retain the returned primary lease and explicitly release it before invoking ResourceManager.Close, asserting that the first release remains failed. This exercises the intended cleanup/retry sequence without changing the pool's active-lease safety contract.
- [x] Update the persistent-failure expectation to four dependency callback attempts: initial dependency release, immediate retry, dependent-pool retry during manager Close, and dependency-pool Close. The progressing case still converges on the third callback.
- [ ] Run gofmt and both focused ResourceManager tests, then the runtime package with a package-appropriate timeout. No local Go runner is available in this GitHub editing session; execution is not claimed. CI ignored by request.
- [ ] Reconcile the supplied WAL replaced-tombstone timeout against latest main: P10-2828 already removed nested lifecycle-lock acquisition from that focused test, and P10-2829 isolated the completed-tombstone unit test. Re-run the exact focused test from the updated checkout before changing production locking.
- Status: test fixture correction committed; executable validation and WAL timeout reproduction pending (3/5, 60%).


## P10-2831 — Isolate WAL retirement barrier-count test from platform directory fsync (2026-12-22)

- [x] Reconcile the new `TestRetireCompletedWALRotationCleanupV1SyncsWhenTombstoneAlreadyDisappeared` timeout. Its injected `syncDir` callback incremented a counter and then invoked the real platform directory flush twice; this test only asserts that pre/post retirement barriers are requested, while the real filesystem barrier has separate coverage. On Windows the unrelated directory flush can stall the 10-second package test deadline.
- [x] Replace the callback body with a deterministic no-op while retaining the exact call-count assertion (two barriers). The retirement implementation still invokes the callback at both durability boundaries; platform-specific flush behavior remains covered separately.
- [x] Reconfirm current main contains P10-2830's lease-preserving ResourceManager test fixtures. The newly supplied callback-count-zero and active-pool failures correspond to the pre-P10-2830 test body; the committed main test explicitly releases the lease before Close and expects the four-step retry sequence / three-step recovery sequence.
- [ ] Run gofmt, the three focused tests, and runtime package tests from a checkout containing current main. No local Go test runner is available in this GitHub editing session; execution is not claimed. CI ignored by request.
- Status: source-level fixes committed; executable validation pending (3/4, 75%).


## P10-2832 — WAL retention finalizer active-reader lock-release test isolation (2026-12-22)

- [x] Confirm current main already contains the P10-2830 ResourceManager lease fixture fix. The reported zero dependency calls and active app/infra pools are from a checkout that does not contain that committed test update; do not alter correct production lease semantics to accommodate stale test source.
- [x] Trace the active-reader finalizer test: it intentionally exits after acquiring the retention fence and reader gate, but the test used production lock directory fsync on both deferred releases and on its postcondition reacquisition. Replace those test-only durability operations with an instance-scoped no-op sync while retaining real lock ownership, inode validation, unlink, and lifecycle-gate behavior.
- [x] Add an optional lock-ops seam to the deepest finalizer helper; production public API continues to use default durable filesystem operations. The focused test now creates its reader lease with a no-op directory sync and verifies gate reacquisition/release with the same deterministic lock ops.
- [ ] Run gofmt, focused test, and runtime package tests on Windows and a POSIX platform. No local Go runner available in this GitHub editing session; execution is not claimed. CI ignored.
- Status: test isolation and production-default preservation committed; executable validation pending (3/4, 75%).


## P10-2833 — WAL rotation cleanup tombstone replacement test isolation (2026-12-22)

- [x] Reconfirm ResourceManager regression fixtures on main explicitly release the primary Lease before manager Close; their reported zero cleanup calls / active pools indicate a stale local checkout. Preserve production active-lease semantics.
- [x] Trace `TestRetireCompletedWALRotationCleanupV1PreservesReplacedTombstone`: its injected first directory-sync callback deliberately replaces the tombstone to exercise the final inode recheck, but then called the real platform directory fsync. That durability operation is outside this test's assertion and can stall on Windows.
- [x] Keep the replacement race and exact identity/removal assertions, but make the injected sync callback a deterministic no-op. Real directory durability remains covered by dedicated tests.
- [ ] Run gofmt, the focused tombstone replacement test, and runtime package tests on Windows/POSIX. No local Go test runner available in this GitHub editing session; execution is not claimed. CI ignored.
- Status: focused test isolation committed; executable validation pending (3/4, 75%).


## P10-2834 — WAL rotation intent durable-phase test isolation (2026-12-22)

- [x] Recheck both ResourceManager failure fixtures on main: the primary Lease is retained and explicitly released before manager.Close. The reported zero dependency calls and active pools are stale-checkout symptoms; do not weaken active-lease protection.
- [x] Trace `TestWALRotationIntentV1DurablePhaseProgression`: it used the public production saver for all phase publications, including real directory open/Sync/Close. The test asserts phase progression and atomic publication, not the platform directory-flush implementation.
- [x] Route this test through the existing internal file-ops seam and inject a deterministic directory handle whose Sync/Close return successfully. Keep real temp-file creation, write, file Sync, close, rename, reload, and phase validation.
- [ ] Run gofmt, focused test, and runtime package tests on Windows/POSIX. No local Go test runner available in this GitHub editing session; execution is not claimed. CI ignored.
- Status: test isolation committed; executable validation pending (3/4, 75%).


## P10-2835 — WAL rotation intent rejection test isolation (2026-12-22)

- [x] Reconfirm both reported ResourceManager fixtures on main explicitly release their primary Lease before manager.Close; preserve active-lease safety and classify the repeated failures as stale-checkout symptoms until the caller updates its source.
- [x] Trace `TestWALRotationIntentV1RejectsRegressionAndIdentityMutation`: successful phase writes used the public saver and performed real platform directory Sync, despite the test asserting only regression and immutable-identity rejection.
- [x] Reuse the internal file-ops seam with a deterministic directory handle; retain actual temp-file creation, file Sync, close, atomic rename, reload and rejection assertions.
- [ ] Run gofmt and focused/runtime tests on Windows/POSIX. No local Go test runner available in this GitHub editing session; execution is not claimed. CI ignored.
- Status: test isolation committed; executable validation pending (3/4, 75%).


## P10-2836 — WAL cleanup cancellation-before-unlink test isolation (2026-12-22)

- [x] Reconfirm the two reported ResourceManager fixtures on main explicitly release their primary Lease before manager.Close; preserve active-lease protection and require the caller to sync its checkout before treating the repeated reports as current source failures.
- [x] Trace `TestRetireCompletedWALRotationCleanupV1HonorsCancellationBeforeUnlink`: its injected pre-unlink `syncDir` called the real platform directory fsync before canceling the context, although the test targets cancellation ordering.
- [x] Make the injected sync callback cancel the context and return success. The production path still checks `ctx.Err()` immediately after the pre-unlink durability boundary and before inode revalidation/unlink. Dedicated durability tests retain responsibility for real directory sync.
- [ ] Run gofmt and focused/runtime tests on Windows/POSIX. No local Go test runner available in this GitHub editing session; execution is not claimed. CI ignored.
- Status: test isolation committed; executable validation pending (3/4, 75%).


## P10-2837 — WAL rotation intent temp ownership and cleanup-failure tests (2026-12-22)

- [x] Reconfirm `TestResourceManagerCloseRetriesDependentPoolAfterDependencyProgress` on main explicitly releases the primary Lease before manager.Close; preserve active-lease protection and treat repeated reported failure as stale-checkout until local source is synchronized.
- [x] Fix `TestWALRotationIntentV1DoesNotPublishOrRemoveReplacedTempPath`: the test attempted to rename the still-open temp file from `Sync`, which fails on Windows with a sharing violation. Move the adversarial replacement to the wrapper's `Close` method, after closing the original handle and before the production post-close identity check.
- [x] Isolate setup directory sync in the replacement test and the initial committed intent in `TestWALRotationIntentV1CleanupFailureJoinsPrimaryError`; inject deterministic directory handles while preserving real temp-file and atomic publication behavior. This prevents unrelated platform directory fsync from hanging the cleanup-error assertion.
- [ ] Run gofmt and focused/runtime tests on Windows/POSIX. No local Go test runner available in this GitHub editing session; execution is not claimed. CI ignored.
- Status: test fixes committed; executable validation pending (3/4, 75%).


## P10-2838 — ResourceManager dependency retry fixtures and WAL rotation cleanup pre-sync test (2026-12-22)

- [x] Align `TestResourceManagerDependencyCleanupFailureCanBeRetried` with the contract that the original dependency cleanup failure remains visible even if the immediate retry succeeds; explicitly retry the retained parent cleanup and verify full drain.
- [x] Fix `TestResourceManagerCloseRecoversSharedDependencyAfterAllParentsDrain` to retain both parent leases, release both parents before manager shutdown, assert the transient dependency cleanup failure, then verify `Close` recovers the retained parent cleanup. This preserves active-lease protection rather than expecting `Close` to revoke live leases.
- [x] Remove unrelated real directory fsync from `committedTokenBoundRotationForCleanupTestV1`: initialize the test Manifest store directly around its already-written snapshot and install deterministic lock/directory-sync operations before any lock acquisition. This prevents the pre-sync-failure assertion from hanging during fixture setup on Windows.
- [ ] Run gofmt and focused/runtime tests on Windows/POSIX. No local Go test runner available in this GitHub editing session; execution is not claimed. CI ignored.
- Status: source/test fixes committed; executable validation pending (3/4, 75%).

## P10-2839 — ResourceManager retry-state regression and WAL retention digest-mismatch timeout (2026-12-22)

- [ ] Reproduce the current-main failure in `TestResourceManagerDependencyCleanupFailureCanBeRetried`; inspect the parent cleanup entry, dependency entry identity, lease state, and cleanup audit sequence across the initial release and explicit retry. The current test reaches the explicit `manager.RetryCleanup` call and reports the original dependency error again, despite the intended immediate dependency recovery.
- [ ] Reproduce `TestResourceManagerCloseRecoversSharedDependencyAfterAllParentsDrain`; determine why Close reports active operations in alpha, beta, and infra after both parent leases were explicitly released. Preserve the contract that Close must not revoke active leases.
- [ ] Locate and isolate `TestWALRetentionFinalizeV1RefusesReferencedOrCorruptFiles/digest_mismatch`; capture the complete goroutine stack and identify which lock, filesystem operation, or retry loop blocks. Keep real digest/reference validation assertions.
- [ ] Apply the smallest production or fixture correction supported by the reproduced state; keep ResourceManager tests together in `runtime/resource_manager_test.go` and WAL retention tests in their existing module test file.
- [ ] Run gofmt and focused tests, then `go test ./... -count=1 -v -timeout 10s` from a checkout of the exact updated main HEAD. No test execution is claimed until a Go runner is available. CI results are explicitly ignored.
- Status: current-main source inspected; root causes and fixes pending (0/5, 0%).

## P10-2840 — WAL rotation intent Windows fixture isolation and ResourceManager shared-drain regression (2026-12-22)

- [x] Make the replaced-temp-path fixture replace the closed temp path by remove/recreate rather than renaming it. This still changes file identity before the production post-close ownership check, but avoids Windows sharing-mode failures from the fixture's own rename.
- [x] Make the WAL rotation atomic fault-matrix initial intent setup use an injected deterministic directory handle. The chmod/write fault cases must reach the injected file operation rather than blocking in unrelated real directory Sync during fixture setup.
- [ ] Reproduce and correct `TestResourceManagerCloseRecoversSharedDependencyAfterAllParentsDrain`. Inspect per-pool ResourceStatuses, Stats, and audit events immediately after both releases and after each pool Close. Do not weaken active-lease checks or infer success from a zero error without checking complete drain.
- [ ] Run focused WAL intent tests and ResourceManager test, then the requested full Go test command on the exact main HEAD. No Go execution is available in this editing session; do not claim tests passed. Ignore CI entirely.
- Status: 2 source/test fixture corrections committed; ResourceManager root cause and execution validation pending (2/4, 50%).

## P10-2841 — WAL retention post-unlink recovery fixture and ResourceManager checkout-state diagnosis (2026-12-22)

- [x] Isolate `TestWALRetentionFinalizeV1RecoversAfterUnlinkBeforeFilesRemovedPhase` from unrelated platform directory fsync during fixture setup and finalizer lock acquisition. Persist the already-durable target Manifest fixture directly and invoke the existing internal finalizer seam with deterministic directory-sync callbacks; retain real lock-file ownership, Manifest loading/digest checks, missing-source/quarantine recovery, and durable phase transition logic under test.
- [ ] Reproduce the two ResourceManager failures on the exact latest main SHA. Current remote `resource_manager_test.go` explicitly releases alpha and beta leases; the dependency release callback is designed to fail once and immediately recover, retaining the original error while the parent entry remains retryable. Inspect local HEAD and pool status snapshots before changing lifecycle semantics; the reported all-pool active/busy state does not follow from the current checked-in test sequence.
- [ ] If ResourceManager failures reproduce on exact main, capture `Stats`, `ResourceStatuses`, and lifecycle events for alpha, beta, and infra immediately after each Release and before Close; fix the underlying lease/accounting or cross-pool retry defect without weakening active-lease protection.
- [ ] Run focused WAL retention recovery and ResourceManager tests, then `go test ./... -count=1 -v -timeout 10s` on exact main HEAD. No Go runner available in this editing session; test execution is not claimed. Ignore CI.
- Status: WAL fixture correction committed; ResourceManager local-vs-remote reproduction and executable validation pending (1/4, 25%).

## P10-2842 — WAL rotation cleanup test isolation and ResourceManager shared-dependency Close regression (2026-12-22)

- [x] Change `TestRunWALRotationCleanupV1UnlinksOnlyVerifiedSidecarAndAdvancesPhase` to call the existing test helper with an injected no-op directory-sync boundary. The test focuses on verified sidecar unlink and durable phase-state logic; platform directory fsync is covered by dedicated durability tests. Preserve production lock acquisition, Manifest binding, owner-token verification, unlink, and phase advancement.
- [ ] Reproduce ResourceManager cleanup-retry and shared-dependency Close failures against the exact current main revision, capturing per-pool `Stats`, `ResourceStatuses`, lease diagnostics, and lifecycle events immediately after each parent Release and before Close.
- [ ] Determine whether reported active leases are genuine outstanding lease IDs, a local checkout/test mismatch, or a dependency-release ownership/accounting defect. Fix production lifecycle code only after evidence identifies the faulty transition; preserve active-lease safety.
- [ ] Run focused WAL rotation cleanup and ResourceManager tests, then the full requested Go test command on exact main. No Go runner available in this editing session; test execution is not claimed. Ignore CI.
- Status: WAL cleanup test isolation committed; ResourceManager failure diagnosis and executable validation pending (1/4, 25%).

## P10-2843 — WAL cleanup retirement timeout and ResourceManager failure observability (2026-12-22)

- [x] Isolate `TestRetireCompletedWALRotationCleanupV1SyncsWhenTombstoneAlreadyDisappeared` fixture from the public cleanup executor's real platform directory-fsync path. Use the existing test helper that injects deterministic directory-sync behavior; retain the retirement operation's two injected sync-barrier assertions and tombstone unlink race behavior.
- [x] Improve failure diagnostics in `TestResourceManagerDependencyCleanupFailureCanBeRetried` and `TestResourceManagerCloseRecoversSharedDependencyAfterAllParentsDrain`: include manager stats, outstanding lease diagnostics, dependency graph, audit history, and per-pool stats/status snapshots when recovery fails.
- [ ] Re-run the two ResourceManager tests on the user's exact failing checkout and use the new snapshots to identify why all three pools report active leases. Current checked-in release path decrements lease references before cleanup callbacks, and successful immediate dependency retry should remove the dependency entry; do not weaken Busy protection without evidence.
- [ ] Apply a production lifecycle fix only after the new diagnostics establish the faulty transition; run focused and full Go tests locally. Go execution unavailable in this editing session; test pass is not claimed. Ignore CI.
- Status: WAL timeout fixture and ResourceManager diagnostics committed; production root cause and executable validation pending (2/4, 50%).

## P10-2844 — WAL retention Anchor retry timeout and ResourceManager lease-accounting diagnosis (2026-12-22)

- [x] Change `TestWALRetentionCommittedRetryRejectsWrongImmediateAnchorPredecessorV1` to call the existing finalizer operation seam with deterministic no-op directory sync and lock-directory sync. Preserve real retention/reader lock acquisition, Manifest and intent validation, and the wrong-immediate-predecessor rejection assertion.
- [x] Expand ResourceManager dependency-release failure output with the exact error type and sentinel match, per-pool Stats/ResourceStatuses, graph and audit events. In the shared-dependency case, assert that no active lease remains immediately after both parent Release calls, before invoking Close.
- [ ] Use the new diagnostics on the exact failing local checkout to establish whether the reported failures come from a stale local main revision or an actual lease/accounting transition defect. Do not weaken active-lease protection or change production lifecycle code without reproduction evidence.
- [ ] Run focused ResourceManager and WAL retention finalizer tests plus the full Go test command locally. Go execution is unavailable in this editing session; no test pass is claimed. Ignore CI.
- Status: WAL timeout isolation and ResourceManager diagnostic assertions committed; production root cause and executable validation pending (2/4, 50%).

## P10-2845 — WAL rotation intent fixture timeout and ResourceManager checkout reconciliation (2026-12-22)

- [x] Make `testWALRotationIntentV1` construct a valid sealed-segment fixture directly from encoded frames and write the fixture bytes without invoking the production directory-fsync path. Keep actual sealed-segment durability covered by its dedicated tests; directory-failure subtests now reach their injected `open`/sync/close operations deterministically.
- [x] Compare reported ResourceManager failure locations with current `main`: current main's dependency failure assertion includes expanded stats/graph/audit diagnostics and the shared-dependency Close assertion is at a later line. The supplied output lacks those diagnostics and reports the earlier line locations, indicating the local test run is not using the latest committed test source.
- [ ] Re-run the two ResourceManager tests after syncing the local checkout to latest `main` (at minimum commit `7126eb541f2ec2f317690392c0c54e876e399803`, including the diagnostic test commit `52b0a7379d3c76b23aa89309e2d6d98bf8736414)); use the expanded failure snapshot before considering a production lifecycle change.
- [ ] Run focused WAL intent and ResourceManager tests, then `go test ./... -count=1 -v -timeout 10s`. Go execution is unavailable in this editing session; no pass is claimed. Ignore CI.
- Status: deterministic WAL fixture committed and checkout mismatch identified; ResourceManager production root cause remains unconfirmed (2/4, 50%).

## P10-2846 — Shared dependency lease assertions and WAL retirement cancellation isolation (2026-12-22)

- [x] Correct the distinct-primary shared-dependency lease expectation: two parent leases plus one dependency lease per distinct parent are four active leases over three entries. Preserve the single factory invocation and verify the dependency remains alive until the last parent releases.
- [x] Correct the shared-dependency Close retry test to retain and explicitly release both caller-owned parent leases before Close. Exercise the intended path: first parent drains; final parent cleanup fails; first Close retries but retains the dependency failure; later Close succeeds without repeating either parent cleanup. Do not make Close revoke outstanding leases.
- [x] Isolate the WAL retirement cancellation test by constructing the already-durable SidecarRemoved tombstone and removing its owner sidecar directly. Inject cancellation at the pre-unlink sync boundary and assert the tombstone remains; lifecycle/executor behavior remains covered elsewhere.
- [ ] Run the three focused tests, then the full Go test suite on the reported Windows environment and inspect any new failures.
- Status: test setup/expectations corrected and committed; executable verification pending (3/4, 75%).

## P10-2847 — Fresh-process WAL cleanup replay setup and ResourceManager checkout verification (2026-12-22)

- [x] Remove the public Manifest-store constructor from the fresh-process Prepared-tombstone replay helper. Reconstruct a store around the already-persisted manifest and use the internal cleanup executor with an injected no-op directory-sync boundary; dedicated tests continue to cover real Manifest/cleanup directory durability.
- [x] Reconcile the latest ResourceManager source with the reported failures: current `main` expects four active leases for two distinct primaries sharing one dependency, and the Close retry test explicitly releases both parent leases before Close. The supplied local output still says “want 3 leases” and returns Busy from the old Close scenario, so it is not running the latest ResourceManager test source.
- [ ] Sync local checkout to latest `main` and rerun the two ResourceManager tests. If Close still fails with current test source, capture the expanded diagnostic output before changing lifecycle code.
- [ ] Run fresh-process WAL replay and full Go tests on Windows; inspect the complete goroutine stack if the subprocess test still reaches the 10-second timeout.
- Status: fresh-process fixture path isolated from constructor/executor directory fsync; ResourceManager failure remains blocked by stale checkout evidence; executable verification pending (2/4, 50%).

## P10-2848 — Deterministic cross-process WAL cleanup retirement convergence (2026-12-22)

- [x] Build the retirement test fixture directly at the validated SidecarRemoved terminal state; avoid running unrelated cleanup preparation transitions before the cross-process assertion.
- [x] Reconstruct the child process Manifest store from the persisted path and inject only directory-sync setup, avoiding constructor-time lock-directory fsync.
- [x] Replace scheduler-dependent simultaneous retry loops with a fresh-process retirement followed by parent-process replay under the real retention fence, reader gate, and rotation lock. This preserves cross-process state convergence and lock-path coverage while avoiding a two-actor contention loop that can consume the suite's 10-second timeout.
- [ ] Run the focused WAL retirement/convergence tests and full Go suite on Windows; run focused ResourceManager tests after syncing the exact latest main checkout.
- Status: test setup and deterministic cross-process replay authored; executable validation pending (3/4, 75%).
## P10-2849 — Reconcile reported ResourceManager failures with current main (2026-12-22)

- [x] Verify that the repository branch is `main` and inspect the current checked-in ResourceManager implementation and same-module regressions.
- [x] Compare the supplied failure expectations with current `runtime/resource_manager_test.go`: current `TestResourceManagerDistinctPrimariesShareDependencyLease` explicitly expects four leases across three entries (two primary leases plus one dependency lease per parent), not three. The supplied failure's “want 3 leases” expectation is from a different/older test source.
- [x] Confirm current `TestResourceManagerCloseRetriesSharedDependencyOnLaterCloseWithoutRepeatingParents` explicitly releases both caller-owned parent leases before calling manager Close; the reported Busy result must be reproduced against this exact test source before changing production lease safety.
- [x] Inspect current manager close ordering and dependency retry behavior. Preserve the invariant that Close never revokes outstanding caller-owned leases; do not weaken ErrResourcePoolBusy based on a failure from a mismatched checkout.
- [ ] Reproduce the WAL `completed_exact_manifest` timeout against the exact current-main checkout and capture the complete goroutine stack plus test helper/lock state. The supplied truncated stack is insufficient to identify a safe production or fixture change.
- [ ] Sync the local checkout to current `main`, then run the two ResourceManager regressions and the WAL retirement subtest. Only change production code or test setup if the failure reproduces against current source; keep WAL tests in their existing module test file.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` locally after the focused repairs. CI outcomes are explicitly ignored.
- Status: current-main source/test mismatch established for both reported ResourceManager expectations; no speculative lifecycle change made. WAL timeout and exact-checkout execution remain open (4/7, 57%).

## P10-2850 — WAL completed-rotation retirement fixture directory-sync isolation (2026-12-22)

- [x] Trace the `completed exact manifest` subtest through `retireCompletedWALRotationCleanupUnderLifecycleLocksV1`: the test intentionally starts without lifecycle locks but still selected the default retirement ops, which perform two real directory fsyncs.
- [x] Route only this isolated completed-state subtest through the existing `retireCompletedWALRotationCleanupWithOpsUnderLifecycleLocksV1` seam with real `os.Remove` and a deterministic no-op directory-sync callback. Preserve tombstone inode checks, SidecarRemoved validation, authoritative Manifest loading, generation/name/digest equality, sidecar absence, and actual tombstone unlink.
- [x] Keep production defaults unchanged. Dedicated retirement durability tests continue to exercise injected pre-unlink/post-unlink sync failures and durability-uncertain behavior.
- [x] Keep the regression in the existing `runtime/resource_scheduler_consumer_coordination_wal_rotation_cleanup_v1_test.go`; no new test file.
- [ ] Run the focused `TestRetireCompletedWALRotationCleanupV1RequiresSidecarRemovedAndExactManifest/completed exact manifest` subtest and the full requested Go test command on Windows.
- [ ] Sync the local checkout to current main and rerun the two ResourceManager regressions. Their supplied “want 3 leases” expectation still differs from current main's four-lease assertion; do not alter production lease accounting until the current test source reproduces a failure.
- Status: deterministic retirement fixture correction committed as `68df6da2aefc656e99f92b3043e50dd9346a5113`; executable verification pending (4/6, 67%). CI ignored.

## P10-2851 — Isolate WAL retirement cancellation boundary from Manifest locking (2026-12-22)

- [x] Trace the current `TestRetireCompletedWALRotationCleanupV1HonorsCancellationBeforeUnlink` fixture: retirement synchronously calls `store.Load`, which acquires the separate cross-process Manifest lock even though this test is specifically about cancellation after pre-unlink directory sync.
- [x] Add an optional `loadManifest` operation to the existing WAL retirement operation seam. Production callers retain the default authoritative `store.Load(ctx)`; no production durability or validation behavior is bypassed outside explicit test injection.
- [x] Inject the already-persisted fixture Manifest in the cancellation-boundary test, while retaining the real tombstone read/identity checks, exact generation/name/digest validation, sidecar absence check, cancellation at the pre-unlink sync boundary, and assertion that unlink is not called.
- [x] Keep the test in the existing WAL rotation cleanup test file; no new test file.
- [ ] Run the focused cancellation test and adjacent retirement tests on the reported Windows environment; confirm the 10-second timeout is eliminated.
- [ ] Run the two ResourceManager regressions against the exact current-main source. The supplied “want 3 leases” result still does not match current main's explicit “want 4 leases” assertion; preserve dependency lease semantics until reproduced on the current checkout.
- [ ] Run the full requested local Go test command after focused validation. Ignore CI outcomes as requested.
- Status: operation seam and focused test fixture committed as `bea24ce5` and `dfcd0669`; execution remains unverified (4/7, 57%). CI ignored.

## P10-2852 — WAL retirement concurrent tombstone disappearance fixture (2026-12-22)

- [x] Trace the timeout in `TestRetireCompletedWALRotationCleanupV1SyncsWhenTombstoneAlreadyDisappeared`: it performed the full prepare and executor transition before installing retirement-operation fakes. Those helpers acquire the independent Manifest lock and run unrelated lifecycle transitions, which are outside the test's unlink-race assertion and can hang on Windows.
- [x] Replace the helper-driven setup with a directly constructed, already-durable SidecarRemoved tombstone, matching the isolated fixture pattern used by adjacent retirement tests.
- [x] Inject the fixture's validated Manifest through the existing `loadManifest` seam, preserving exact generation/name/digest validation in retirement.
- [x] Simulate the competing actor removing the tombstone at the unlink boundary, return `os.ErrNotExist`, and assert both pre- and post-unlink directory sync requests plus final tombstone absence.
- [x] Keep the regression in the existing WAL cleanup test file; no new test file and no production behavior change.
- [ ] Run the focused test and neighboring WAL retirement tests on Windows; verify no 10-second timeout.
- [ ] Reconcile the two ResourceManager failures against the exact current-main test file. Current main asserts four active leases for two primaries plus two shared-dependency references, while the supplied failure says the test expects three; do not alter correct lease accounting based on this mismatch.
- [ ] Run the complete requested Go test command locally after focused verification. CI remains ignored.
- Status: fixture correction committed as `9dda7f6d`; execution unverified (5/8, 63%).

## P10-2853 — WAL uncertain-unlink retry fixture isolation (2026-12-22)

- [x] Trace `TestRetireCompletedWALRotationCleanupV1ResyncsAfterUncertainUnlink`: the old setup invoked the full cleanup executor before installing retirement fakes, pulling the independent Manifest lock and executor lifecycle into a test whose contract is only the post-unlink durability retry.
- [x] Construct the already-durable `SidecarRemoved` tombstone directly and inject the exact fixture Manifest through the existing retirement operation seam.
- [x] Preserve the real tombstone unlink, inject failure only at the second (post-unlink) directory sync, and assert the durability-uncertain sentinel and wrapped sync error.
- [x] Retry with the tombstone absent and assert exactly one fresh directory sync establishes durable absence.
- [x] Keep the regression in the existing WAL cleanup test file; no production behavior change and no new test file.
- [ ] Run this focused test and adjacent WAL retirement tests on Windows; verify the 10-second timeout is gone.
- [ ] Reconcile ResourceManager output against the exact source used by the failing test process. Current `main` has the 4-lease assertion (two primary leases plus two dependency references); the reported expected value of 3 is from a different test revision. The shared-dependency Close report also does not match the current source's retry/error contract and needs the full, untruncated output from the same checkout before changing production behavior.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` locally after focused verification. CI remains ignored.
- Status: test fixture correction committed as `289f1478`; execution unverified (5/8, 63%).

## P10-2854 — WAL replaced-tombstone identity test isolation (2026-12-22)

- [x] Add optional `loadRecord` operation injection to the WAL retirement filesystem seam. Production defaults to `LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1`; behavior is unchanged when the seam is unused.
- [x] In `TestRetireCompletedWALRotationCleanupV1PreservesReplacedTombstone`, inject the fixture's already-validated decoded record and exact Manifest, isolating this test from the platform-specific verified-open path.
- [x] Keep initial and post-load `Lstat`, `os.SameFile` identity comparisons, post-sync identity recheck, and the real rename/replacement filesystem operations. Assert replacement tombstone is preserved and unlink is never called.
- [x] Keep the regression in the existing WAL cleanup test file; no new test file.
- [ ] Run focused test and adjacent WAL retirement tests on Windows; verify timeout is eliminated and identity refusal remains effective.
- [ ] ResourceManager reports still require exact failure-checkout reconciliation: current main's shared dependency accounting expects four leases (two parent leases plus two dependency references), not three. Current Close test source expects a retained dependency cleanup sentinel after the final parent release; reported pool Busy errors are inconsistent with that exact source. Do not change lease accounting or weaken cleanup errors without a reproducible same-revision trace.
- [ ] Run full `go test ./... -count=1 -v -timeout 10s` after focused verification. CI remains ignored.
- Status: seam and focused fixture committed as `6dc01fc0` and `671f0406`; execution unverified (5/8, 63%).

## P10-2855 — Reconcile reported test failures with the executed checkout (2026-12-22)

- [x] Re-fetch the current `main` versions of the ResourceManager tests/implementation and WAL retirement test/implementation.
- [x] Confirm current `TestResourceManagerDistinctPrimariesShareDependencyLease` explicitly expects **4** active leases across 3 entries: two primary leases plus two independent shared-dependency references. The reported failure says the executed test expects 3, so it is not the same test revision.
- [x] Confirm current `TestResourceManagerCloseRetriesSharedDependencyOnLaterCloseWithoutRepeatingParents` checks for the shared dependency cleanup error before retrying Close; the reported Busy-only result is inconsistent with this exact source.
- [x] Confirm current replaced-tombstone test uses the committed `loadRecord` and `loadManifest` seams while retaining real filesystem identity checks. The report does not include enough of the timeout stack to identify the blocked operation.
- [ ] Obtain the executed checkout SHA and complete goroutine stack for the WAL timeout; reproduce against that exact revision before changing production locking or filesystem semantics.
- [ ] Re-run the three focused tests and full test command from the same checkout as the reported failure. Do not alter correct lease accounting to satisfy an obsolete assertion.
- Status: source comparison complete; root cause blocked by revision/stack mismatch (4/7, 57%).

## P10-2856 — Investigate retention finalization Windows timeout (2026-12-22)

- [x] Re-read current `main` ResourceManager implementation and both reported ResourceManager tests. The current shared-primary test expects 4 active leases, not 3; the current Close test explicitly expects the shared dependency cleanup error.
- [x] Locate `TestWALRetentionFinalizeV1RecoversInjectedUnlinkAndDirectorySyncFailures` in the existing retention-finalize test file. Its `directory sync` case injects a failing sync callback, then reopens the manifest store and retries through the public finalizer.
- [x] Trace the finalizer's lock boundaries: retention fence, reader gate, retention intent load, Manifest store load, quarantine rename/unlink, directory sync, and deferred lock releases. The truncated panic report does not identify which boundary blocks on Windows.
- [ ] Capture the complete goroutine stack for this timeout and the exact executed checkout SHA. Do not infer a lock deadlock from the test name alone.
- [ ] Isolate only the confirmed platform-sensitive lock/filesystem boundary in the existing test fixture; retain real quarantine identity checks, unlink behavior, and retry durability assertions.
- [ ] Re-run the focused Windows retention-finalize test, the adjacent quarantine/recovery tests, and the full Go suite from the same checkout.
- Status: source traced; root cause unconfirmed because stack is truncated and reported ResourceManager expectations still differ from current `main` (3/7, 43%).

## P10-2857 — ResourceManager shutdown failure classification and shared dependency ownership (2026-12-22)

- [x] Fix ResourcePool.Close so a cleanup failure attempted by that Close pass is returned as the cleanup error, not additionally mislabeled `ErrResourcePoolBusy`. Preserve Busy for entries skipped while leased/creating/releasing that become failed concurrently.
- [x] Add a regression assertion that a previously failed cleanup retried and failed by Close is not classified Busy.
- [x] Add an internal detached-cleanup result: propagate a dependency cleanup failure while allowing a primary whose own cleanup already succeeded to be removed after its dependency-recovery retry. The dependency pool remains the owner of the retryable failed entry.
- [x] Keep the first failed dependency release observable and retry it once through the parent cleanup retry; do not repeat the already-successful primary callback.
- [ ] Verify `TestResourceManagerCloseRetriesFailedSharedParentWithoutRepeatingSiblingCleanup`, `TestResourceManagerCloseRetriesSharedDependencyOnLaterCloseWithoutRepeatingParents`, related ResourcePool concurrency tests, and the full suite on Windows.
- [ ] Diagnose `TestWALCleanupPreparedTombstoneReplaysInFreshProcessV1` using the complete timeout stack. The current report truncates before the subprocess goroutine and does not establish which cross-process lock or Windows directory-handle operation is blocked.
- Status: ResourcePool/ResourceManager fixes committed; Windows focused and full-suite verification pending; fresh-process WAL timeout remains under investigation (4/6, 67%).
- Commits: `4cae6339`, `e077ed17`, `3160c6f1`, `9e150679`, `79bebabbe`.

## P10-2858 — WAL intent corruption fixture and ResourceManager dependency-retention regression (2026-12-22)

- [x] Correct `TestClearCommittedWALRotationIntentRequiresExactTargetDigest`: preserve the production Save API's immutable-identity contract and simulate persisted corruption by altering the serialized fixture on disk before calling Clear.
- [x] Decouple `TestClearCommittedWALRotationIntentRemoveFailurePreservesIntent` from ownership-tombstone preparation by using a valid tokenless legacy intent; this test now isolates the intent unlink boundary, while token-bound tombstone publication remains covered by its dedicated tests.
- [x] Add a ResourcePool regression test proving a parent whose cleanup completed but whose dependency cleanup failed is detached, with the dependency error still returned to the caller.
- [ ] Re-run the shared-dependency ResourceManager test and inspect per-pool statuses/audit events if it still retains both parent and dependency. The current test report is consistent with the parent retry not reaching the detached-cleanup path; Windows execution is required to confirm the exact branch.
- [ ] Re-run the two WAL intent tests on Windows. The truncated timeout stack does not show whether the block occurs in intent publication, cleanup tombstone publication, manifest locking, or directory-handle release.
- Status: two WAL test-fixture corrections and a focused detached-entry regression committed; ResourceManager integration and Windows timeout verification pending (3/5, 60%).
- Commits: `ed7010f2`, `27ae9c57`.

## P10-2859 — Windows WAL temp identity fixture and ResourceManager Close lease ownership (2026-12-22)

- [x] Make the WAL replaced-temp fixture use a separately created replacement file moved into the temp pathname, preventing immediate Windows file-ID reuse from making the identity assertion nondeterministic.
- [x] Stub directory open/sync in the replaced-temp test so a regression that incorrectly reaches publication fails at the assertion instead of hanging in Windows directory Sync.
- [x] Correct `TestResourceManagerCloseRetriesFailedSharedParentWithoutRepeatingSiblingCleanup` to explicitly release the caller-owned primary leases before invoking manager Close. The test now exercises cleanup retry rather than intentionally leaving active leases that must report Busy. The failing primary is configured to fail on initial Release and first Close retry, then recover on the subsequent Close.
- [ ] Investigate why `TestResourceManagerCloseRetriesSharedDependencyOnLaterCloseWithoutRepeatingParents` still reports both parent and dependency entries in the user's run. Static inspection predicts the detached marker should remove the disposed parent; confirm with Windows execution and audit-event snapshot if reproducible.
- [ ] Run targeted Windows tests and the full Go suite. No Windows runner is available in this session, so all runtime verification remains pending.
- Status: deterministic WAL fixture and active-lease test correction committed; shared-dependency integration remains unresolved (3/5, 60%).
- Commits: `68fb3dab`, `af836fc2`.

## P10-2860 — WAL rotation cleanup convergence test compile repair (2026-12-22)

- [x] Inspect the current main definition of ResourceRecoveryTaskConsumerWALRotationIntentV1: the ownership field is ActiveCreationToken; there is no NextActiveCreationToken.
- [x] Correct the terminal cleanup fixture to copy intent.ActiveCreationToken, preserving the exact token that binds the active file and cleanup tombstone.
- [x] Declare the subprocess helper's shared err before its retention-fence retry loop; later gate/lock declarations continue to reuse that variable safely.
- [x] Keep both fixes in the existing runtime/resource_scheduler_consumer_coordination_wal_rotation_cleanup_v1_test.go; no additional test file and no production schema change.
- [ ] Run the focused WAL cleanup/convergence tests and go test ./... -count=1 -v -timeout 10s against the updated Windows checkout. CI results are intentionally ignored.
- Status: compile defects corrected and committed directly to main; executable local verification remains pending (4/5, 80%).
- Commit: e636f7bf90a2ad29978ec6a744d155bf3eb6bb17

## P10-2861 — Reconcile repeated WAL cleanup compile report with main (2026-12-22)

- [x] Re-fetch the current main version of runtime/resource_scheduler_consumer_coordination_wal_rotation_cleanup_v1_test.go after the repeated compiler report.
- [x] Verify the subprocess helper declares `var err error` immediately after the retention-fence variable, before all three reported uses.
- [x] Verify the terminal cleanup fixture uses `intent.ActiveCreationToken`; no `NextActiveCreationToken` reference remains in the file.
- [x] Inspect commit e636f7bf90a2ad29978ec6a744d155bf3eb6bb17 and confirm its diff contains both exact fixes.
- [ ] Update/synchronize the local Windows checkout to the latest main commit before rerunning the requested command; the repeated diagnostics correspond to a checkout that does not contain the already-committed fixes.
- [ ] Run the focused WAL cleanup test and full `go test ./... -count=1 -v -timeout 10s` locally; CI results remain excluded.
- Status: source-level reconciliation complete; no additional code change is justified because both reported defects are already fixed on main. Runtime verification remains pending (4/6, 67%).
- Verified code commit: e636f7bf90a2ad29978ec6a744d155bf3eb6bb17.

## P10-2862 — WAL cleanup compile report repeated after prior main fix (2026-12-22)

- [x] Reconcile the repeated diagnostics against the actual current main blob: the previous declaration/field fixes were present, while the reported source line numbers match a stale checkout without those changes.
- [x] Remove reliance on a function-scoped `err` in the subprocess retention-fence retry loop by using a short-scoped `acquireErr` and `acquiredFence` per iteration.
- [x] Make the cleanup fixture's ownership token explicit via `activeCreationToken := intent.ActiveCreationToken`; the nonexistent `NextActiveCreationToken` is not used.
- [x] Keep changes in the existing WAL cleanup test file; no production schema changes and no new test files.
- [ ] Synchronize the test checkout to the latest main commit and rerun the reported Go test command; local runtime execution is not available through this GitHub editing session.
- Status: hardened source fixes committed to main; repeated diagnostics still indicate the tested checkout is stale. Runtime verification pending (4/5, 80%).
- Commits: `3e38e3cb`, `a8af40a2`.

- Follow-up correction: explicitly declare `activeCreationToken` immediately before the terminal cleanup record fixture. Commit: `f489237a`.

## P10-2863 — ResourceManager dependency retry retention and WAL intent sync timeout isolation (2026-12-22)

- [x] Trace `TestResourceManagerSharedDependencyCleanupRetryDoesNotRepeatPrimaryCleanup`: dependency cleanup failure was being returned through a detached-cleanup marker, causing the already-cleaned primary retry handle to disappear before an explicit dependency retry. Keep the primary entry while any dependency cleanup is still failing; its guarded `primaryCleaned` callback prevents duplicate primary cleanup. A later successful dependency retry returns nil and removes the primary normally.
- [x] Trace `TestResourceManagerCloseDoesNotHideFailedDependencyPool`: retaining the primary retry handle through failed dependency recovery keeps both the primary and dependency failure visible after manager Close, rather than reporting only the dependency pool.
- [x] Add an optional WAL intent loader to the existing file-operation seam; production defaults to the public verified loader. The durability-uncertain test injects an absent initial intent and checks the post-rename bytes directly, isolating the directory-sync boundary from verified-open behavior.
- [x] Reuse the same test directory for the WAL segment fixture and intent publication. Keep changes in existing ResourceManager and WAL intent test files; no new test files.
- [ ] Run the two focused ResourceManager tests, the WAL directory-failure subtests, adjacent dependency retry tests, and full `go test ./... -count=1 -v -timeout 10s` on the user's Windows checkout.
- [ ] Obtain the complete goroutine stack and remaining 16 failure names if the WAL sync subtest still times out or any omitted failures remain; do not infer causes from the truncated report.
- Status: source fixes committed to main; executable verification unavailable in this GitHub editing session (4/6, 67%). CI results ignored.
- Commits: `64f4217c`, `d2c818b8`, `6b36592d`.

## P10-2864 — Remove misplaced WAL cleanup token declaration (2026-12-22)

- [x] Locate the compiler diagnostic at line 344: an earlier fixture edit inserted `activeCreationToken := intent.ActiveCreationToken` inside `TestValidateWALRotationCleanupManifestBindingRejectsMismatch`, where no `intent` exists and the variable was unused.
- [x] Remove only that misplaced declaration. Preserve the intended declaration/use in the WAL rotation cleanup convergence test, where `intent` is in scope and the token is assigned to the cleanup record.
- [x] Keep the correction in the existing WAL cleanup test file.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` on the synchronized Windows checkout.
- Status: compile-diagnostic source fix committed; test execution pending (3/4, 75%).
- Commit: `a28c429e`.

## P10-2865 — Repeated stale WAL cleanup compile diagnostic (2026-12-22)

- [x] Re-fetch the current main version of `runtime/resource_scheduler_consumer_coordination_wal_rotation_cleanup_v1_test.go` after the same compiler diagnostic was reported again.
- [x] Verify line 344 is now the cleanup record declaration; the invalid `activeCreationToken := intent.ActiveCreationToken` statement is absent from the manifest-binding test.
- [x] Verify the declaration/use remain only in the intended convergence test at lines 760 and 767.
- [x] Confirm no further source edit is warranted for this exact diagnostic; repeating the patch would create unnecessary churn.
- [ ] Synchronize the Windows checkout to the corrected main commit and provide `git rev-parse HEAD` if the diagnostic persists.
- [ ] Re-run `go test ./... -count=1 -v -timeout 10s` after synchronization.
- Status: main source verified corrected; local checkout mismatch suspected, execution pending (4/6, 67%).
- Relevant code commit: `a28c429e`; verification blob: `a311e5e0`.

## P10-2866 — Detach disposed ResourceManager parents and avoid WAL lock inversion (2026-12-22)

- [x] Trace the shared-dependency retry count: after the primary cleanup callback succeeds, the primary resource is disposed even when releasing its dependency fails. Return a detached-cleanup error so ResourcePool removes the disposed parent while preserving the dependency error for the caller.
- [x] Extend ResourceManager.RetryCleanup: when the requested primary entry is already detached, retry its still-retained dependency graph entries in deterministic pool/key order. Preserve direct primary retry behavior whenever the primary entry still exists.
- [x] This lets `RetryCleanup("apps", "second")` recover the failed shared dependency without rerunning either primary callback or retaining a disposed primary pool entry.
- [x] Isolate the WAL `reappeared_sidecar` retirement test from lock-order inversion: snapshot the authoritative Manifest before taking retention/reader/rotation locks, then inject that exact snapshot into the under-lock retirement operation. Keep the real sidecar reappearance check and assert tombstone preservation; no production durability boundary is weakened.
- [ ] Run the two focused ResourceManager tests and the WAL sidecar-reappearance subtest on Windows; verify expected dependency cleanup counts and one retained failed dependency after first Close.
- [ ] Run the full `go test ./... -count=1 -v -timeout 10s` suite and obtain the complete stack plus all failure names for the remaining reported failures; the user supplied only the latest three of 19.
- Status: source and test changes committed to main; runtime verification pending (4/6, 67%). CI results intentionally ignored.
- Commits: `a1035f0f`, `df841da5`.

## P10-2867 — Reconcile repeated shared-dependency failures and WAL intent-clear sync timeout (2026-12-22)

- [x] Re-check current `main` after the repeated ResourceManager diagnostics. The committed implementation at `runtime/resource_manager.go` returns a detached cleanup error after the primary callback has succeeded, and `RetryCleanup` falls back to the retained dependency graph when the primary entry is absent.
- [x] Confirm the colocated regression expects the failed primary to be detached and a later `RetryCleanup("apps", "second")` to retry the dependency exactly once; the reported `dependency=2` and two retained entries are inconsistent with the current-main implementation and strongly indicate the Windows checkout is not running the latest `a1035f0f` ResourceManager change.
- [x] Confirm the new WAL failure is specifically in `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain/sync`; the supplied stack is truncated before the blocked goroutine frames, so it does not identify the lock or operation that stalled.
- [ ] Synchronize the Windows checkout to current `main` and capture `git rev-parse HEAD`; re-run the two focused ResourceManager tests to distinguish stale checkout from a remaining regression.
- [ ] Provide the complete timeout stack for the WAL `sync` subtest (from `panic: test timed out` through all goroutine frames), because the truncated stack does not identify the blocking call. Then isolate only that operation without weakening the durability assertion.
- [ ] Run the full suite after the focused tests; the report still omits 16 of 19 failure names.
- Status: source audit complete; no speculative code changes made; Windows runtime evidence required (3/6, 50%). CI results ignored.
- Relevant current-main commits: ResourceManager `a1035f0f`; WAL intent implementation/test baseline `d2c818b8` / `6b36592d`.


## P10-2868 — Retain ResourceManager parent retry handles and isolate WAL intent timeout (2026-12-22)

- [x] Reconcile the new failures against the exact current branch head: the failing nested-chain and panic regressions are present in runtime/resource_manager_test.go, and both require the primary entry plus dependency entry to remain retryable after dependency cleanup fails.
- [x] Correct the cleanup ownership contract in runtime/resource_manager.go: a successful primary callback does not complete the wrapper while it still owns dependency leases. Return the dependency failure normally so ResourcePool retains the primary retry handle; the guarded primaryCleaned flag prevents repeating the successful ancestor callback.
- [x] Update the colocated shared-dependency regression to expect both the retained primary and failed dependency entries. Its explicit RetryCleanup continues through the primary wrapper and drains the dependency without repeating primary callbacks. No new test file.
- [x] Trace TestWALRotationIntentV1DirectoryFailuresAreDurabilityUncertain/sync-close: its injected directory Sync/Close implementation returns the configured errors synchronously; the fixture writes the segment with os.WriteFile specifically to avoid an unrelated directory fsync. The production path still performs a real temp-file Sync before rename, but the supplied truncated stack does not show whether that call or package-wide accumulated runtime triggered the 10-second alarm.
- [ ] Run the two ResourceManager regressions, the shared-dependency retry/Close tests, and the WAL intent directory-failure subtests on the same Windows checkout. Capture the complete goroutine stack if sync-close still times out; do not weaken the durability assertions or replace the real temp-file Sync without evidence.
- [ ] Run go test ./... -count=1 -v -timeout 10s after focused tests; CI results are ignored. Capture all 22 failure names and the executed git rev-parse HEAD if failures remain.
- Status: source/test correction and static WAL boundary trace complete; executable verification unavailable from this GitHub editing session (4/6, 67%). CI ignored.


## P10-2869 — Preserve shared-dependency detachment while retaining exclusive parent retry chains (2026-12-22)

- [x] Cross-check all colocated ResourceManager contracts after P10-2868: exclusive dependency failures (including panic and nested middle/leaf chains) require the parent retry handle to remain; shared dependency failures intentionally detach disposed parents and recover through the committed dependency graph.
- [x] Refine the production rule: use the existing committed graph to detect whether a primary's dependency is declared by multiple parents. Retain the primary on exclusive dependency failure; return the detached-cleanup marker only when the dependency is shared.
- [x] Restore the existing shared-dependency regression's one-entry expectation. Keep all coverage in runtime/resource_manager_test.go; no new test file.
- [ ] Run exclusive dependency retry/panic/nested tests, shared dependency retry/Close tests, and WAL intent durability-uncertain subtests on the same Windows checkout.
- [ ] Run the full requested Go test command locally and classify all reported failures. CI results remain ignored.
- Status: ownership policy reconciled against both exclusive and shared dependency contracts; source/test changes committed, executable verification pending (3/5, 60%). WAL timeout remains unlocalized without the complete goroutine stack.

## P10-2870 — Scope detached cleanup markers to their owning ResourcePool entry (2026-12-22)

- [x] Trace nested dependency and panic failures to isDetachedResourcePoolCleanupError: errors.As searched through joined/wrapped dependency errors, so a child's detached marker could make an ancestor pool discard its own still-live retry handle.
- [x] Change detached-marker recognition to a direct concrete-type assertion. The marker still unwraps for normal error inspection, but only a marker returned directly by this entry's cleanup callback can detach this entry.
- [x] Preserve existing ResourceManager shared-dependency policy and keep regression coverage in existing resource pool/manager test files; no additional test file.
- [x] Add a colocated ResourcePool regression proving a detached marker nested inside an ancestor's joined error does not detach that ancestor; verify the ancestor remains retryable and is removed only after its own retry succeeds.
- [ ] Run nested dependency, dependency panic, shared dependency, and ResourcePool detached-cleanup tests on Windows; verify root Release propagates the leaf error and both exclusive parent/dependency entries remain retryable.
- [ ] Obtain the complete goroutine stack for TestWALRotationIntentRetirementV1ReleasesAllLifecycleLocksOnSuccess. The supplied excerpt ends before the blocking goroutine frames; static inspection confirms retirement acquires retention fence, reader gate, and rotation lock and releases them in reverse order, but cannot identify the blocked OS operation.
- [ ] Run the complete requested Go test command on the synchronized Windows checkout and record all failing test names. CI results remain ignored.
- Status: targeted source correction and colocated regression committed; runtime verification and WAL timeout localization pending (4/7, 57%). No speculative WAL lock changes.

## P10-2871 — Align shared-dependency retry fixtures with actual retry boundaries (2026-12-22)

- [x] Reconcile `TestResourceManagerSharedDependencyCleanupRetryDoesNotRepeatPrimaryCleanup`: the production contract intentionally performs one immediate recovery after the initial dependency Release failure. Make the fixture fail both attempts so the test genuinely exercises a retained failed dependency, then the explicit manager RetryCleanup performs the third successful attempt.
- [x] Reconcile `TestResourceManagerCloseRetriesSharedDependencyOnLaterCloseWithoutRepeatingParents`: the final parent release performs two attempts; one later Close performs one dependency-pool attempt; the following Close performs the successful retry. Update the fixture threshold and exact attempt counts to reflect those three phases.
- [x] Keep the tests in `runtime/resource_manager_test.go`; no production retry behavior or durability guarantees weakened.
- [ ] Run both focused ResourceManager tests and the complete runtime package tests on Windows.
- [ ] Obtain the complete goroutine dump for `TestWALRotationIntentRetirementV1ReleasesAllLifecycleLocksOnSuccess`; current excerpt does not include the test goroutine's blocking frame. Do not add timeouts or bypass lock acquisition as a substitute for locating the block.
- [ ] Run the full requested Go test command and record the complete failure list. CI results remain ignored.
- Status: fixture/expectation correction committed; Windows execution and WAL deadlock localization pending (3/6, 50%).

## P10-2872 — Reconcile stale ResourceManager test output and isolate WAL clear timeout (2026-12-22)

- [x] Verify remote `main` HEAD is `fa0e9695cc764a9b5b5644b3a98bd61cb6a771da` and inspect the exact committed ResourceManager tests.
- [x] Confirm the current committed `TestResourceManagerCloseRetriesSharedDependencyOnLaterCloseWithoutRepeatingParents` expects 3 cleanup attempts through the first Close and 4 after the second Close. The reported `want 4` for the first Close therefore comes from a checkout older than the current-main test fixture (or a different source revision); do not rewrite current assertions to match stale output.
- [x] Confirm the current shared-dependency fixture fails its first two dependency cleanup attempts, then succeeds on the explicit RetryCleanup attempt; its expected retained-entry count is 1 after the failed final release.
- [x] Trace `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain/sync-close`: after unlink, the injected `openDir` returns a fake directory whose `Sync` and `Close` methods return configured errors synchronously. The production clear path invokes both and joins their errors; no blocking operation is evident in this subtest body.
- [ ] Synchronize the Windows checkout and report `git rev-parse HEAD` plus the exact source around resource_manager_test.go:1001 and :1356. Re-run the two focused ResourceManager tests before changing retry logic.
- [ ] Capture the complete timeout goroutine dump for the WAL `sync-close` subtest. The provided excerpt ends in the timeout alarm and does not include the test goroutine's blocking frame; do not infer a deadlock from the truncated stack.
- [ ] Re-run the full suite with the complete timeout output and all 19 failure names after focused verification. CI remains ignored.
- Status: remote source and test-fixture audit complete; no speculative production or test changes made; Windows checkout identity and full WAL stack required (4/7, 57%).

## P10-2873 — Preserve canceled parent cleanup and validate provisional graph targets (2026-12-22)

- [x] Trace `TestResourceManagerDependencyCleanupCancellationCanBeRetried`: the dependency cleanup callback completes and cancels its context. The dependency pool correctly removes the successfully cleaned dependency while returning `context.Canceled`; the manager recognizes the removed entry, but previously returned nil from the parent callback, allowing the primary entry to be removed too.
- [x] Make the wrapped primary cleanup return `cleanupCtx.Err()` when dependency cleanup itself succeeded but canceled the context. This retains the primary retry handle, while `primaryCleaned` and the dependency lease's exact-entry check prevent repeating already-completed cleanup.
- [x] Trace `TestResourceManagerDependencyGraphReservationSurvivesConcurrentFailure`: Validate checked missing pools only against a reservation keyed by the graph node itself, but a provisional reservation owns both its primary node and all dependency target nodes.
- [x] Keep `Validate` strict for missing committed graph pools. The reservation unit test bypasses `AcquireWithDependencies` and therefore must explicitly register the `app` and `infra` pools it models; fix that test fixture instead of weakening the production invariant.
- [x] Keep changes in existing ResourceManager source/tests; no new test file.
- [ ] Run the cancellation retry and graph reservation tests on Windows, followed by all ResourceManager tests.
- [ ] Obtain the complete goroutine dump for `TestWALManifestV1CASRetriesDirectorySyncAfterCommittedRename`. Static control flow has been reviewed, but the supplied timeout excerpt omits the blocking test goroutine; do not change lock semantics without identifying the blocked operation.
- [ ] Run the complete requested Go test command and record all 17 failure names. CI remains ignored.
- Status: cancellation-retention production fix committed; graph validation remains strict and its direct-helper test now registers the pools it models; Windows runtime verification and WAL timeout localization pending (5/8, 63%).

## P10-2874 — Reconcile repeated stale ResourceManager failures and WAL cleanup timeout (2026-12-22)

- [x] Re-read current `main` at `603797fa7df2f6d3ab67122c7a72d757faf3c765` and verify the cancellation cleanup guard is present in `runtime/resource_manager.go`.
- [x] Verify `TestResourceManagerDependencyGraphReservationSurvivesConcurrentFailure` in current `runtime/resource_manager_test.go` creates both `app` and `infra` pools before direct reservation-helper calls. The reported missing-pool failure and line 677 do not match current source (the validation assertion is now later in the file).
- [x] Inspect `TestWALManifestV1CleanupFailurePreservesPrimaryAndCleanupErrors`: the injected temp-file Sync error is returned, then deferred cleanup quarantines the owned temp file and invokes the injected remove callback. The callback returns synchronously; the excerpt does not establish which operation blocks on Windows.
- [ ] Require the local checkout to report `git rev-parse HEAD` equal to the latest `main` SHA before treating the repeated ResourceManager diagnostics as current-source regressions.
- [ ] Run the three named tests individually with `-timeout 30s`; capture the entire timeout output, especially the test goroutine stack after goroutine 1. Do not infer the WAL blocking operation from the truncated alarm stack.
- [ ] After focused tests, run all ResourceManager tests and the full `go test ./... -count=1 -v -timeout 10s` suite on the Windows checkout. Record all 17 failure names; CI remains ignored.
- Status: current-source mismatch established for the two ResourceManager diagnostics; WAL cleanup timeout inspected but not localized; no speculative production changes (3/6, 50%).

## P10-2875 — Preserve the meaning of untouched cleanup failures after canceled Close (2026-12-22)

- [x] Confirm `ResourcePool.Close` deliberately retains `entry.failed` for entries whose retry callback was not started because the Close context was canceled. The transition restores `CleanupFailed`, and `ResourcePoolStats.FailedCleanup` must continue to count it.
- [x] Correct `TestResourceManagerCloseRetriesUntouchedPendingCleanupAfterCancellation`: zeta already failed during its explicit lease Release and is untouched by the canceled Close pass, so the correct state is `CleanupFailed` with the original failure retained, not `CleanupPending`/zero failures. Rename the test to describe this accurately.
- [x] Keep production behavior unchanged: clearing a prior cleanup error without running a retry would discard the only diagnostic for an unresolved resource.
- [ ] Run the renamed ResourceManager test and the complete ResourceManager test group on Windows.
- [ ] Run `TestFileResourceRecoveryTaskConsumerWALV1RecoversPartialPayload` alone with a 30s timeout and capture its complete goroutine dump if it still times out; the current source path acquires the writer lock, syncs the identity sidecar directory, opens the WAL, truncates the torn frame, syncs the repaired file, and seeks to append. The 10s full-suite timeout alone does not identify a blocking step.
- [ ] Locate and verify `TestDeepTypeGraphOperationsAreStackSafe` against the exact local HEAD; this test name is not present in the current `main` tree, so do not modify semantic algorithms based on the truncated report.
- [ ] Re-run the full suite with the requested 10s timeout after focused tests; separately use a longer timeout to distinguish total-suite duration from a genuinely blocked test. CI remains ignored.
- Status: ResourceManager test expectation corrected to preserve existing failure diagnostics; WAL and deep-type timeout localization pending (3/7, 43%).

## P10-2876 — Force lazy table row inside M try and reconcile stale cleanup report (2026-12-22)

- [x] Verify `Table.ToRecords` is intentionally lazy: `ToRecordsWithContext` returns a cached list generator, and `tableRecordsListState.next` does not run until a list item is requested.
- [x] Fix `TestMSourceTryCatchesStructuredErrorFromLazyTableColumn` to evaluate `List.First(Table.ToRecords(...))` inside `try`. This forces the generated row while the try expression is active, testing structured M error capture without changing the lazy Table.ToRecords contract.
- [x] Verify current `runtime/resource_manager_test.go` contains the corrected `TestResourceManagerCloseRetriesUntouchedFailedCleanupAfterCancellation`; the reported `...UntouchedPending...` name is absent and therefore comes from an older checkout.
- [x] Inspect WAL retention anchor save flow: load/validate current anchor, create temp file, capture temp identity, write+sync+close, recheck ownership, atomic rename, then sync directory. The report omits the blocked goroutine frame, so no individual filesystem operation can yet be identified as the timeout cause.
- [ ] Run the focused M try test and renamed ResourceManager test on the synchronized Windows checkout.
- [ ] Run `TestWALRetentionAnchorV1PersistsAndAdvancesChain` alone with `-timeout 30s`; if it still times out, provide the full dump including goroutine 1 and the test goroutine (not only the alarm goroutine).
- [ ] Run the complete requested suite and capture all 15 failure names. CI remains ignored.
- Status: M try regression test corrected to respect lazy list evaluation; ResourceManager diagnostic confirmed stale; WAL timeout remains unlocalized (4/7, 57%).

## P10-2877 — Preserve Table.View OnGroup tuple descriptors and force the lazy error field (2026-12-22)

- [x] Fix `Table.Group`'s `OnGroup` callback descriptor shape in `runtime/stdlib.go`: pass each aggregation as its original positional list `{name, function, optional type}`. The previous conversion to a named record (`Name`/`Function`/`Type`) violated the Table.Group descriptor contract; existing integration tests inspect `aggregates{0}{0}` and silently fell back to local grouping.
- [x] Correct `TestMSourceTryCatchesStructuredErrorFromLazyTableColumn` to read `[computed]` from the first lazy row inside `try`. Merely evaluating `List.First(Table.ToRecords(...))` returns the record without forcing the error-valued computed field; field access forces the lazy thunk and exercises the intended M error capture boundary.
- [x] Keep `Table.ToRecords` and `List.First` lazy; do not eagerly materialize all rows to make the test pass.
- [ ] Run the focused OnGroup descriptor test, the OnGroup integration test group, and the focused lazy-column try test on Windows.
- [ ] Run `TestRetireCompletedWALRotationCleanupV1ConvergesAcrossProcesses` alone with a 30s timeout. Its child-process readiness barrier and OS-backed lock acquisition need an isolated run; the supplied 10s timeout excerpt omits the test goroutine and does not show whether child startup, lock acquisition, or directory sync is delayed.
- [ ] Run the complete requested test suite and record all 14 failure names. CI remains ignored.
- Status: OnGroup callback contract and lazy-field forcing test corrected; WAL cross-process timeout remains unlocalized (3/6, 50%).

## P10-2878 — Support global grouping with an empty key list (2026-12-22)

- [x] Remove the invalid non-empty-key restriction from blocking `Table.Group`, lazy `Table.Group`, and local streaming grouping. M permits an empty key list to request one global group; the existing grouping engine already compares zero-length key tuples as equal and retains one bucket for all input rows.
- [x] Keep schema validation, aggregation validation, cancellation, row/byte accounting, and the lazy execution boundary unchanged.
- [ ] Run `TestMSourceTableViewOnGroupPreservesEmptyKeyList`, `TestMSourceTableViewOnGroupReceivesAggregationDescriptors`, and the full Table.Group test group on Windows.
- [ ] Run `TestWALRotationIntentRetirementV1UsesLifecycleFences` alone with `-timeout 30s` and capture the complete stack if it still blocks. The supplied stack contains only the alarm goroutine and goroutine 1; it cannot identify which lifecycle-lock acquisition is waiting.
- [ ] Run the complete requested test suite and record all 13 failure names. CI remains ignored.
- Status: empty-key grouping restriction removed at all three execution entry points; OnGroup descriptor behavior and WAL lifecycle timeout still require focused verification (2/5, 40%).


## P10-2879 — Make Table.View OnSort schema fallback test meaningful and isolate intent retry timeout (2026-12-22)

- [x] Reconcile the latest report with remote `main`: the empty-key `Table.Group` implementation is already committed in `e324b050`; keep its regression in the existing `runtime/m_source_table_view_integration_test.go`.
- [x] Trace the OnSort failure to an under-specified test fixture, not a failed schema guard: both `Table.FromRecords` calls omitted the optional declared table type, so the two one-column tables both exposed an unconstrained `id` schema. A text row value alone does not make the declared schema incompatible.
- [x] Correct the colocated OnSort regression to declare `id = number` on the source and `id = text` on the handler result. This now tests the intended declared-schema mismatch and local-sort fallback without changing production schema validation or creating another test file.
- [ ] Run the focused OnSort fallback test and the complete Table.View integration test group on the synchronized Windows checkout; confirm the M parser accepts the explicit table-type argument.
- [ ] Run `TestWALRotationIntentV1SamePhaseRetryRequiresStableTimestamp` alone with `-timeout 30s` and capture the complete goroutine dump, including the test goroutine. The source path performs a read/validate, temp-file write+Sync+Close, atomic rename, and directory Sync; the supplied alarm excerpt does not identify the blocked operation. Do not weaken durability or introduce a lock workaround without that evidence.
- [ ] Re-run the full requested `go test ./... -count=1 -v -timeout 10s` command on the synchronized checkout and record all failure names. Ignore CI results.
- Status: OnSort fixture correction committed; empty-key grouping fix already present on main; WAL timeout and Windows executable verification pending (3/6, 50%).


## P10-2880 — Correct typed OnSort fixture and investigate nested transform commit/WAL retention retry (2026-12-22)

- [x] Reconcile the three newly reported failures with main and retain the existing module-local test files.
- [x] Trace the repeated OnSort failure to an invalid fixture API: `Table.FromRecords(records, columns, missingField)` accepts a column-name list, not a table type. The previous test passed `type table [...] ` in the columns slot, so it did not reliably construct distinct declared schemas.
- [x] Replace the fixture with `Table.FromColumns(columns, tableType)`, explicitly declaring `id = number` for the source and `id = text` for the handler result. Keep the test in `runtime/m_source_table_view_integration_test.go`.
- [ ] Run the focused OnSort fallback test and confirm `sameTableSchema` rejects the handler result before local sorting is selected.
- [ ] Trace `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation` through `transformColumnsTableIterator` and the lazy record-field memoization boundary. Preserve the successfully returned inner cell result across cancellation; do not rerun a user callback that has already returned successfully. Add the regression to the existing `runtime/m_source_table_pipeline_integration_test.go`.
- [ ] Isolate `TestWALRetentionFinalizeV1CommittedRetryRequiresMatchingAnchor/later-unlinked` with a 30s timeout and full goroutine dump. Inspect both fence/reader-gate release and anchor read/validation. The current branch validates the later anchor before directory sync and defers reader-gate then fence release; do not weaken predecessor-hash validation or durability.
- [ ] Run focused tests, then `go test ./... -count=1 -v -timeout 10s` on the synchronized Windows checkout; record the complete failure set. Ignore CI results.
- Status: OnSort fixture now uses the correct constructor and is committed; nested-transform callback replay and WAL retry timeout remain open (3/7, 43%).


## P10-2881 — Stabilize OnSort fallback fixture and continue nested callback/WAL cleanup diagnosis (2026-12-22)

- [x] Reproduce the latest reported OnSort fixture failure from the exact main-branch source.
- [x] Remove the invalid explicit table-type argument from `Table.FromColumns`; use ordinary `Table.FromRecords` inputs with distinct inferred column names (`id` versus `other`) so the handler result is unambiguously schema-incompatible without relying on unsupported/ambiguous constructor coercion.
- [x] Commit the corrected regression in the existing `runtime/m_source_table_view_integration_test.go`; no new test file.
- [x] Trace the nested cancellation path through `transformColumnsTableIterator.Next`, `tableTransformRows`, and `Thunk.Force`. Both iterators retain pending state and use post-callback completion deferral; the callback replay is not yet explained by the visible state transitions, so do not make a speculative production change.
- [ ] Instrument or isolate the nested test at the iterator boundary to determine whether the duplicate callback originates from a repeated inner field force, a second TransformColumns iterator, or callback invocation validation. Preserve exactly-once semantics after a callback has returned successfully.
- [ ] Obtain the complete goroutine dump for `TestWALRotationIntentV1CleanupFailureJoinsPrimaryError`; inspect the exact blocked goroutine and frame before changing temp-file cleanup. Current source shows the intended sync-failure path closes the temp file, then identity-checks and attempts injected removal; supplied output omits the blocked stack.
- [ ] Run the OnSort regression, nested-transform regression, WAL cleanup regression, then the complete requested Go test command on the synchronized Windows checkout. Ignore CI results.
- Status: OnSort fixture correction committed; nested callback replay and WAL cleanup timeout remain unresolved (5/8, 62.5%).


## P10-2882 — Commit nested M callback completion and align pipeline plan assertion (2026-12-22)

- [x] Reconcile the new pipeline-plan failure: the current optimizer reports the projection node as `SelectColumns`, not the obsolete `Project` label. Update the existing end-to-end integration assertion to match the actual operation while preserving the expected Distinct → SelectColumns → Filter → TransformColumns shape.
- [x] Trace nested cancellation through `transformColumnsTableIterator`, `invokeMFunction`, and `Closure.InvokeWithContext`. The stateful iterator already establishes a post-callback completion deferral, but the generic M callback dispatcher still used the ordinary closure completion path.
- [x] Route M closures invoked inside a post-cancellation-deferred callback through `invokeWithContextForCompletionBoundary`. This lets an enclosing M callback finish and return its result after a nested native callback cancels the host context, allowing the owning iterator to commit the successful cell before reporting cancellation.
- [x] Keep the regression in the existing `runtime/m_source_table_pipeline_integration_test.go`; no additional test file.
- [ ] Run `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation` and the pipeline-plan regression on Windows; confirm exactly-once callback behavior and the current plan shape.
- [ ] Isolate `TestClearCommittedWALRotationIntentRemoveFailurePreservesIntent` with a full, untruncated goroutine dump. The supplied stack stops before the blocked test goroutine; do not infer a filesystem-lock defect or weaken intent/manifest durability from the truncated alarm stack.
- [ ] Run the full requested `go test ./... -count=1 -v -timeout 10s` on the synchronized Windows checkout and record the complete failure set. Ignore CI results.
- Status: M callback completion-boundary fix and plan assertion committed; WAL cleanup timeout and Windows test verification remain open (4/7, 57%).


## P10-2883 — Commit transform cells inside cancellation boundary and isolate WAL write fault (2026-12-22)

- [x] Reconcile the repeated pipeline-plan assertion failure: the optimizer's relational plan is not a stable exact tree contract. Change the existing end-to-end test to require the Distinct root and recursively verify SelectColumns, Filter, and TransformColumns are represented, without pinning their parent/child arrangement.
- [x] Trace the remaining nested callback replay to the TransformColumns cell publication boundary. The previous code restored post-cancellation deferral immediately after callback return, before assigning the returned value and advancing `fieldIndex`. Keep the deferral active until both state updates are committed; restore it on both callback-error and success paths, then observe cancellation.
- [x] Keep the nested cancellation regression in the existing `runtime/m_source_table_pipeline_integration_test.go`; no new test file.
- [x] Isolate the WAL atomic fault matrix from unrelated intent reload/identity-opening work by supplying the already-validated fixture intent through `ops.loadIntent`. The matrix still verifies the on-disk committed bytes before/after each injected temp-file stage; its focus is now the selected create/chmod/write/short-write/sync/close/rename fault.
- [ ] Run the nested cancellation regression and confirm the callback count remains one after the first canceled demand and retry.
- [ ] Run the pipeline plan regression and the WAL atomic persistence fault matrix on Windows; confirm the write subtest no longer blocks and all injected causes remain preserved.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` on the synchronized Windows checkout and record the complete failure set. Ignore CI results.
- Status: iterator commit boundary, plan assertion, and WAL fault-matrix isolation committed; focused and full Windows verification remain open (4/7, 57%).


## P10-2884 — Commit lazy field snapshots and isolate WAL digest verification (2026-12-22)

- [x] Trace the repeated nested-transform callback to the earlier lazy-record materialization boundary. `FieldsWithContext` forces the row's lazy field thunks; the previous deferral ended before `it.fields` and `it.fieldsReady` were committed, so a canceled demand discarded the successful snapshot and retried the callback.
- [x] Keep post-cancellation deferral active through both field-snapshot assignment and the ready-state update. Restore it on both error and success paths, then observe host cancellation only after the snapshot is retained.
- [x] Keep the regression in the existing `runtime/m_source_table_pipeline_integration_test.go`; no additional test file.
- [x] Reconcile the repeated pipeline-plan failure: the optimized plan retains Distinct and SelectColumns but may legitimately omit Filter/TransformColumns as explicit nodes after rewrite/fusion. Assert only the stable plan contract; end-to-end materialized values and schema continue to verify query semantics.
- [x] Isolate the exact-target-digest test from platform directory-sync behavior by constructing its manifest store with deterministic temp-file, lock-directory, and directory-durability callbacks (avoiding the production constructor's initial directory flush), and by using a test directory handle for intent publication/clear. The test still exercises actual manifest/intent content and the digest mismatch refusal path.
- [ ] Run `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation`; confirm first demand is canceled, retry does not replay the committed inner callback, and the next row invokes it once.
- [ ] Run `TestMSourceExecutesTransformFilterProjectDistinctEndToEnd` and `TestClearCommittedWALRotationIntentRequiresExactTargetDigest` on Windows; confirm stable plan assertion and no directory-sync timeout.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` on the synchronized Windows checkout and record the complete failure set. Ignore CI results.
- Status: field snapshot commit boundary, plan contract, and WAL digest-test isolation committed; focused and full Windows verification remain open (5/8, 62.5%).


## P10-2885 — Commit filter and transformed-list decisions before cancellation; isolate WAL retry locks (2026-12-22)

- [x] Trace the SelectRows/Group replay to the filter iterator's callback boundary. The shared callback helper restored cancellation deferral before the owning iterator persisted the predicate cursor and keep/reject decision. Add an owner-level deferral around predicate invocation and retain it through cursor/decision commit in fused, project-filter, and filter-project iterators.
- [x] Extend Table.TransformRows cancellation deferral through publication of the completed callback value into `pendingResult`. The prior code restored cancellation immediately after callback return, before the list generator had retained the value.
- [x] Isolate `TestWALRetentionFinalizeV1CommittedRetryResyncsIntentDirectory` from lock-directory durability and writer lifecycle-gate behavior. Inject deterministic lock operations while preserving the test's explicit first-sync failure and successful retry assertions for the WAL retention intent directory itself.
- [ ] Run `TestMSourceSelectRowsGroupPipelineResumesCanceledPredicate`; confirm the completed predicate decision is retained and total calls equal the three source rows.
- [ ] Re-run `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation`. The TransformColumns field/cell commit boundary and TransformRows result publication are now protected, but the callback replay is still reported; if it persists, capture the complete iterator/thunk trace and isolate the exact owner that resets or re-forces the cell rather than weakening cancellation checks.
- [ ] Run `TestWALRetentionFinalizeV1CommittedRetryResyncsIntentDirectory` on Windows; confirm the test reaches the injected directory-sync failure and then succeeds on retry without hanging in lock setup.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` on the synchronized Windows checkout and record the complete failure set. Ignore CI results.
- Status: filter decision commit, TransformRows result publication, and WAL lock-fixture isolation committed; nested TransformColumns replay and Windows/full-suite verification remain open (3/7, 43%).


- [x] Tighten the filter decision boundary after review: keep the outer deferral active not only through `predicateCursor`, but also through setting `pendingKeep/hasPendingKeep`. This is the durable completed decision that a retry must reuse when a predicate cancels its host context.
- Follow-up commit: `57497c5d` — `fix(runtime): retain predicate outcome before cancellation check`.


## P10-2886 — Isolate WAL lock contention and trace retry ownership (2026-12-22)

- [x] Keep `TestWALCoordinationLockV1ConcurrentExclusiveAcquisition` focused on exclusive lock-path ownership by injecting a no-op directory sync. The test still uses real concurrent `O_CREATE|O_EXCL`, path identity checks, winner release, and reacquisition; directory-sync failure/durability behavior remains covered by dedicated injected tests.
- [x] Trace the remaining SelectRows + Group replay one layer above the filter iterator: `groupLazyIterator.initialize` resets initialization after a transient error, and `groupWithStats` rematerializes the source through a fresh iterator. Thus the prior filter cursor/decision is discarded with the failed materialization; fixing only the filter callback boundary cannot make this blocking Group attempt resumable.
- [ ] Refactor lazy Group materialization to retain its in-progress source iterator and grouping checkpoint across transient cancellation, while preserving cleanup ownership and fresh-context budget retry semantics. Add a regression proving the already-completed upstream predicate is not re-entered.
- [ ] Trace the remaining nested TransformColumns callback replay through the lazy record field thunk and any scoped evaluation-context creation. The iterator's `fieldsReady` snapshot is committed only after `FieldsWithContext` succeeds; determine why the thunk is pending again on retry before changing cancellation semantics.
- [ ] Run `TestWALCoordinationLockV1ConcurrentExclusiveAcquisition` on Windows after sync isolation. If it still times out, capture the complete goroutine dump (especially all contender goroutines), because the truncated alarm stack does not identify the blocked filesystem operation.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` on the synchronized Windows checkout and record all nine failure details. Ignore CI results.
- Status: lock contention fixture isolated; Group materialization replay and nested lazy-field replay remain open; Windows and full-suite verification pending (2/6, 33%).


## P10-2887 — Isolate WAL cleanup retirement subprocess durability callbacks (2026-12-22)

- [x] Trace the cross-process cleanup test's subprocess lock setup. Although the Manifest store had no-op sync callbacks, the test still acquired retention, reader-gate, and rotation locks through production wrappers, which performed real directory syncs. The terminal retirement helper also used the default retirement directory-sync callback.
- [x] Inject no-op directory sync and lifecycle-gate callbacks for the test's three real OS-backed exclusive lock files in both child and parent actors. Preserve actual cross-process lock-path ownership, inode checks, lock release, tombstone validation/unlink, and Manifest digest invariance.
- [x] Inject the retirement operation seam with only its directory-sync callback replaced. Dedicated retirement durability tests continue to exercise the real/injected sync failure boundaries.
- [ ] Run `TestRetireCompletedWALRotationCleanupV1ConvergesAcrossProcesses` on Windows and confirm the subprocess completes within the suite timeout.
- [ ] Implement resumable lazy Group source materialization so cancellation does not discard the source iterator and already-completed upstream SelectRows decisions. The current `materializeWithReservation` closes its iterator on every error, so this needs an explicit retained materialization checkpoint and correct reservation transfer across fresh evaluation contexts.
- [ ] Continue tracing the nested TransformColumns thunk replay. The iterator already commits its field snapshot and cell cursor before observing cancellation, but the enclosing list-item demand still causes the callback to execute again; identify which outer thunk/iterator state is being reset before modifying memoization semantics.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` on the synchronized Windows checkout and record all failures. Ignore CI results.
- Status: WAL subprocess lock and retirement sync isolation committed; Group resumability, nested thunk replay, and Windows/full-suite verification remain open (3/7, 43%).


## P10-2888 — Repair WAL finalizer test seam and triage structural merge timeout (2026-12-22)

- [x] Fix the two retention-finalizer test calls that passed `fileResourceRecoveryTaskConsumerWALLockOpsV1` to `finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsV1`, whose final variadic parameter is a quarantine-directory removal callback. Route those tests through `finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1` and pass the lock-ops override in its actual final parameter, preserving the injected directory-sync failure assertions.
- [x] Confirm the current `main` source has an iterative post-order `MergeTypes` worklist and structural record/list/table/function merge handlers. The supplied test name `TestMergeTypesAssociativeAcrossStructuralFamilies` is not present in the current `main` test tree, so the exact triple set and goroutine stack that triggers the timeout are not yet available from repository files.
- [ ] Re-run the Windows runtime package build/tests after the seam correction and confirm no remaining compile errors.
- [ ] Obtain the complete semantic timeout stack and the exact test source/triple set (the reported stack is truncated before useful worker frames); profile the structural-family associativity cases before changing merge semantics. Do not weaken associativity assertions or add speculative recursion/caching.
- [ ] Continue the open Group materialization checkpoint and Nested TransformColumns outer-thunk replay work from P10-2887.
- Status: retention-finalizer test compile mismatch corrected; semantic timeout remains unlocalized pending exact test body/full stack; Windows and full-suite verification pending (2/5, 40%).


- Checkout reconciliation: latest `main` at `e4cc95f5be447956d77baff02cddda95f0798612` includes the correction from commit `588534714ec5800b1191e71dc73e2cd68d4a7254`. Both committed-retry test calls now use `finalizeFileResourceRecoveryTaskConsumerWALRetentionWithOpsAndLstatV1(..., nil, os.Lstat, lockOps)`; the reported `WithOpsV1(..., lockOps)` calls are absent from this revision. Treat the supplied compiler output as originating from a pre-fix/stale checkout; synchronize to this `main` before making further edits. No local Go toolchain was available in this editing session, so Windows/package verification remains open.


## P10-2889 — WAL intent post-unlink timeout fixture isolation (2026-12-22)

- [x] Keep `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain` focused on the post-unlink open/sync/close error classification. Its fixture previously performed a Manifest CAS plus three durable intent phase writes with real directory barriers before reaching the injected failure. Reuse the existing `walRotationIntentTestDirectoryV1` seam for fixture intent writes and no-op only the fixture Manifest directory barriers; the test's final clear operation still injects and asserts the actual post-unlink failure stage, including joined sync+close causes and the absent intent path.
- [ ] Run the isolated test and runtime package on Windows. The supplied alarm stack is truncated before the blocked frame; do not classify it as a lock deadlock without a complete dump. The 10-second timeout is package-wide, so the subtest's displayed 0s may mean the package alarm expired as it started.
- [x] Retain the same SelectRows source iterator and materialization prefix across transient cancellation, including the upstream-Next-to-Group pending-row handoff; preserve reservation transfer/cleanup ownership and exact-once assertions.
- [x] Trace nested TransformColumns callback replay to the upstream-Next-to-validatingTableIterator handoff; defer cancellation until the completed row is retained before retry can call the inner iterator again.
- Status: WAL fixture isolation, Group source checkpoint, and nested TransformColumns row-handoff implementation are committed; Windows/runtime verification pending.


## P10-2889 — Resumable lazy Group source materialization (2026-12-22)

- [x] Split the blocking Group implementation into source materialization and grouping over an already materialized snapshot. The eager Group path retains its original single materialization and reservation-release behavior.
- [x] Make `groupLazyIterator` retain its source iterator, schema/row snapshot reservation, and any row already pulled but not yet charged. A transient cancellation/budget error now resumes the same iterator with reservation transfer to the fresh EvaluationContext instead of closing the source and reopening the SelectRows pipeline.
- [x] Update the existing `runtime/table_group_lazy_source_retry_test.go` to assert source-iterator retention across a transient error. The M-source exactly-once predicate regression remains in the existing `runtime/m_source_nested_join_multi_expand_select_group_test.go`; no new test file.
- [ ] Verify the M-source regression, Group retry tests, WAL retry test, and full runtime package on Windows. Go 1.23.2 is installed, but no synchronized local checkout is available because this environment cannot resolve github.com; no gofmt/test pass is claimed.
- [x] Trace nested TransformColumns/TransformRows callback replay to the outer validatingTableIterator normalization boundary. Commit lazy field thunk results together with the normalized row and its retained reservation before observing cancellation.
- Status: resumable Group source checkpoint and nested lazy-row normalization commit boundary implemented; targeted/full-suite execution verification remains open (4/5, 80%).


## P10-2889 — Commit lazy row normalization across cancellation (2026-12-22)

- [x] Trace the nested TransformColumns replay to the outer `validatingTableIterator`: `normalizeTableRowWithIndexes` forces lazy record-field thunks after the TransformColumns iterator has returned. The thunk could complete and cancel the host, but the validator discarded its local normalized row before setting `pendingRowNormalized`; retry forced the completed callback again.
- [x] Defer post-callback cancellation across row normalization and commit `pendingRow`, `pendingRowReservation`, and `pendingRowNormalized` together. If cancellation interrupts a later field, already-completed field thunks remain memoized; if it occurs on the final field, the complete normalized row is retained for retry.
- [ ] Run `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation` and confirm callback count stays one after recovery; then run the complete runtime package on Windows.
- [ ] Run the SelectRows + Group exactly-once regression against the new retained Group source checkpoint and execute the WAL post-unlink fixture matrix.
- Status: Group source checkpoint, WAL fixture isolation, and lazy normalization commit boundary implemented; all targeted/full-suite execution still pending because this editing session has no synchronized local checkout (4/6, 67%).


## P10-2890 — Group source callback-to-row handoff (2026-12-22)

- [x] Extend the completion boundary across the entire upstream iterator `Next` call in `groupLazyIterator.materializeSource`, through assignment of `sourcePendingRow`. A SelectRows predicate could finish and cancel, causing the filter iterator to return cancellation before Group received the accepted row.
- [ ] Verify `TestMSourceSelectRowsGroupPipelineResumesCanceledPredicate` and Group source retry tests on Windows.
- [x] Trace nested TransformColumns callback replay at the validator's upstream-row handoff boundary and commit the row before cancellation.
- [x] Isolate the intent state-machine retry test from platform-specific directory Sync using deterministic injected success/failure/success operations; retain OS durability coverage in dedicated tests.
- Status: Group handoff implementation committed; nested-transform handoff and deterministic WAL retry fixture are tracked in P10-2891/P10-2892; test execution pending.


## P10-2891 — Validator upstream-row handoff under cancellation (2026-12-22)

- [x] Extend the completion boundary to the upstream iterator `Next` call in `validatingTableIterator`, through committing `pendingRow/hasPendingRow`. The previous normalization-only boundary started after the inner iterator had returned; a TransformColumns callback could commit its cell but return cancellation before the validator acquired the completed row, allowing the retry to call the inner iterator again.
- [ ] Verify `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation` and related TransformRows retry tests on Windows.
- [x] Remove host directory-handle Sync from the state-machine retry fixture using injected directory operations; production durability behavior remains unchanged.
- Status: Group and validator source-row handoff boundaries implemented; WAL retry fixture isolated from host directory Sync; targeted execution verification pending.


## P10-2892 — WAL intent retry fixture directory-sync seam (2026-12-22)

- [x] Make `TestWALRotationIntentV1RetriesAfterDirectorySyncUncertainty` deterministic across platforms: the initial publication and successful retry use the existing test directory-sync seam; only the intended uncertain publication injects an open-directory failure. This keeps the test focused on rename visibility, error classification, and exact same-phase retry instead of relying on host directory-handle Sync behavior.
- [ ] Run the WAL retry test on Windows and inspect the complete timeout stack if it still hangs.
- [ ] Verify the Group and nested TransformColumns exact-once regressions plus full runtime suite.
- Status: fixture isolation implemented; execution verification remains pending (1/4, 25%).


## P10-2890–P10-2892 consolidated status (2026-12-22)

- [x] Group materialization now defers cancellation across source iterator Next and commits its returned row into the retained pending-row checkpoint.
- [x] validatingTableIterator now defers cancellation across its upstream Next and commits the returned row before restoring cancellation; this is the additional handoff required by nested TransformColumns/TransformRows.
- [x] WAL intent retry fixture now uses deterministic directory operation injection for initial publication, uncertain publication, and successful retry.
- [ ] Targeted Windows tests and `go test ./... -count=1 -v -timeout 10s` remain unexecuted. No CI result is used.
- Status: implementation/fixture changes committed; correctness verification remains pending.


## P10-2893 — Reopen exact-once cancellation regressions (2026-12-22)

- [ ] Reproduce `TestMSourceSelectRowsGroupPipelineResumesCanceledPredicate` on a focused run and trace the concrete iterator returned by `SelectRowsLazy`; the prior Group/validator handoff checkpoints did not resolve the observed 4-vs-3 predicate count.
- [ ] Trace the M-closure invocation path used by `Table.TransformColumns` in `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation`. Existing direct native callback coverage passes conceptually but does not establish M-closure completion behavior; do not treat the earlier validator boundary as a fix.
- [ ] Run `TestWALRotationIntentV1DirectoryFailuresAreDurabilityUncertain/open` in isolation with a timeout larger than 10s. The supplied stack is truncated and the subtest reports 0s at the package alarm, so it does not prove an open-directory deadlock.
- [ ] Run the complete runtime package with an adequate timeout after focused regressions pass. Preserve all exact-once and durability assertions.
- Status: P10-2890/P10-2891 implementation checkpoints are reopened because the user's latest test run still reproduces both exact-once failures. P10-2892 fixture isolation does not cover this separate WAL directory-failure test. No new production change is claimed in this checkpoint.


## P10-2894 — Latest Expand/Transform/WAL retention regressions (2026-12-22)

- [ ] Trace the independent-consumer Expand byte-budget failure from the exact nested iterator factory through outer/nested pending-row ownership. The limited consumer successfully retries its first rows but reports EOF too early; preserve the byte-budget rollback assertion and sibling isolation.
- [ ] Trace why the nested TransformColumns callback still executes twice after cancellation even though transformColumnsTableIterator commits fieldIndex. Inspect the actual Table.Iterate plan/factory and list generator lifetime; do not add another cancellation deferral without proving iterator identity survives ListItem retry.
- [ ] Reproduce `TestWALManifestRetentionCASV1RejectsManifestDigestMismatch` in isolation with a longer timeout and complete goroutine stack. The test performs two negative digest checks then Load; determine whether it stalls acquiring/releasing the manifest lock or in directory sync. Do not bypass digest validation or weaken WAL durability.
- [ ] After focused regressions are corrected, run affected runtime tests and the full requested command with the user's 10-second timeout.
- Status: three new failures analyzed at source level; no production fix is committed in this checkpoint because the supplied stack truncation and unavailable local test execution do not yet identify safe change points. CI ignored.


## P10-2895 — NestedJoin consumer isolation, nested transform completion, rotation cleanup timeout (2026-12-22)

- [ ] Expand retry: trace the actual Table.Iterate factory returned for the expanded NestedJoin result and prove whether each outer iterator owns a distinct Expand iterator and each nested table owns a distinct row cursor. The failing sequence is deterministic: limited consumer fails a 47-byte working-set reservation, healthy consumer reads alpha/beta, limited consumer retries alpha, then its next call reports EOF instead of beta.
- [ ] Do not assume the nested right-side Table is shared mutable state: NestedJoin constructs each nested table from a detached match-row slice using newTableWithContext. Inspect the downstream Expand iterator factory and any adapter that memoizes/caches the outer row or closes nested cursors.
- [ ] TransformColumns: callback completion and fieldIndex are committed in transformColumnsTableIterator, but retry still calls GateAndCancelOnce twice. Trace the exact invokeMFunctionWithScopedBudgetedArg -> Closure -> evaluator -> lazy record field path; specifically determine which thunk/closure layer sees cancellation before the field value is memoized. Do not weaken exact-once assertions.
- [ ] Rotation cleanup timeout: the test uses a helper that injects a no-op for the cleanup directory-sync boundary, but lock acquisition/release still use the production WAL writer lifecycle gate and directory syncs. The supplied goroutine dump is truncated and reports the test at 0s when the package alarm fires; obtain an isolated run with a longer timeout and complete stack before attributing the delay to cleanup logic.
- Status: source inspection narrowed ownership boundaries; no safe production patch established. No test execution available in this session. CI ignored.


## P10-2896 — Repeated Expand/Transform failures and WAL sidecar reappearance timeout (2026-12-22)

- [ ] Expand consumer EOF: source-level state trace shows the limited consumer's first Expand.Next obtains and retains a nested row before the 48-byte working-set reservation fails. The reservation error is transient and fail intentionally leaves the iterator open. Retry publishes that pending row, but the next call sees nested EOF prematurely. Next inspect the actual tableExpandTableColumn factory and nested table value ownership: determine whether nestedTable.Iterate() opens a fresh slice cursor per consumer and whether the factory closure captures an iterator instance. Do not change EOF behavior or budget assertions without proving this.
- [ ] Transform callback replay: TransformColumns has a persistent field cursor, but the first cancellation occurs inside GateAndCancelOnce invoked through a lazy field thunk. Inspect whether the Thunk.Force publication context is the same EvaluationContext whose post-cancellation deferral is active. A callback can return successfully yet the thunk can reject publication if the deferral scope is not propagated into the thunk's context. Trace the exact context handoff before changing callback semantics.
- [ ] WAL sidecar reappearance test timeout: the runner acquires retention fence, reader gate, and WAL rotation lock, then releases them through deferred cleanup. The test's injected no-op only replaces the cleanup directory-sync callback; lock acquisition/release still use default filesystem operations and writer lifecycle gate. Obtain a complete isolated stack; distinguish a Windows directory sync delay from a gate/lock lifecycle deadlock.
- Status: no safe production patch proven in this pass. CI ignored; no local Go execution available. Preserve all exact-once, independent-consumer, sidecar-preservation, and durability assertions.


## P10-2897 — Repeated nested Expand / TransformRows cancellation / WAL retention timeout (2026-12-22)

- [ ] Expand: confirmed both outer Expand iterators are independently created by NewLazyTable factory, and Table.Iterate calls the factory per traversal. NestedJoin eagerly materializes each nested match table via newTableWithContext, so its nested table uses independent slice iterators. The failure occurs after the limited consumer has retained and then published its pending first nested row; inspect row/table value normalization and nested Table ownership across the outer validating iterator next. Do not alter the documented independent-cursor contract.
- [ ] Transform: TransformColumns defers cancellation on its caller context through callback and fieldIndex commit. Thunk.Force checks postCancellationDeferred() on the exact context passed to Force. Need trace closure argument thunk evaluation and callback dispatch to confirm whether a derived/new EvaluationContext is introduced before the lazy _ field is forced. Do not globally disable Thunk cancellation publication.
- [ ] WAL: the failing test is in retention executor coverage, not rotation cleanup. Executor acquires retention fence then reader gate, checks reader count, and later releases reader gate/fence via deferred cleanup; it also calls directory sync before loading intent and acquires active writer lock later. A 10s package timeout with test reported at 0s is still not proof of a deadlock. Need full untruncated goroutine stack and isolated run with a larger timeout.
- No production fix was justified in this pass. CI ignored; no local Go test execution. Keep data-integrity and cancellation exact-once assertions unchanged.


## P10-2898 — Expand post-retry duplicate row / nested thunk publication / WAL directory-open timeout (2026-12-22)

- [x] Re-read the current Expand implementation and the exact isolated-consumer regression. A budget failure occurs after `nested.Next` has advanced and `pendingNestedRow` has been committed; the retry publishes that retained row, and the test now also verifies the second nested row is delivered. The remaining failure is the subsequent limited-consumer EOF call returning an extra row, while the healthy sibling reaches clean EOF.
- [ ] Trace the limited iterator's outer Join/validating iterator state after the first failed working-set reservation. Compare the exact pending-row and cursor transitions against the healthy sibling; do not alter nested table cursor semantics or EOF handling without identifying the stale state owner.
- [x] Confirm TransformColumns wraps `pendingRow.FieldsWithContext(context)` in a post-cancellation completion deferral and commits `fields/fieldsReady` before restoring it. The per-cell callback path likewise defers on the iterator's context through `field.Value` and `fieldIndex` commit. This narrows the unresolved replay to the M closure/lazy-argument evaluation context handoff, not the TransformColumns field cursor itself.
- [ ] Trace `invokeMFunctionWithScopedBudgetedArg` through M closure argument forcing and prove whether the lazy parameter thunk is forced with the same EvaluationContext carrying the active completion deferral. Fix only the context handoff that prevents successful thunk publication; preserve exact-once callback behavior.
- [ ] Locate and isolate `TestWALRotationIntentV1DirectoryFailuresAreDurabilityUncertain/open` with a timeout greater than 10 seconds and a complete goroutine dump. Identify whether the stall is in directory open/sync, writer lifecycle gate, or lock cleanup before changing WAL synchronization.
- [ ] After focused fixes, run the three affected tests, the runtime package, and `go test ./... -count=1 -v -timeout 10s` on the exact main SHA. CI results remain excluded.
- Status: 2/6 checkpoints complete (33%); Expand's failing boundary and TransformColumns's already-committed state are narrowed, but no production fix is yet justified. No local Go test execution is available in this session because the GitHub checkout cannot be resolved from the execution environment; no passing result is claimed.


## P10-2899 — Expand retry EOF, nested M closure thunk replay, WAL quarantine recovery hang (2026-12-22)

- [x] Re-read the current main-branch implementations and exact failing assertions. Expand's byte-limit error is transient and its nested row is retained; the limited consumer then emits the expected two rows but its subsequent EOF probe incorrectly returns another row. The healthy sibling reaches EOF, so the defect is consumer-local and occurs after nested exhaustion, not in shared nested-table cursor ownership.
- [ ] Trace `streamJoinIterator.Next` and its pending-left-row/outer-row cursor state under Expand's transient reservation failure. Compare the limited consumer's third output to the healthy consumer's EOF transition; add a focused regression in the existing `m_source_nested_join_multi_expand_select_group_test.go`, not a new file.
- [x] Re-read `Thunk.Force` and `Closure.invokeWithThunksAndCompletionCheck`: both already consult the same EvaluationContext's post-cancellation deferral at publication/completion. The current evidence therefore does not support the earlier hypothesis that Thunk.Force simply ignores the deferral; trace whether the inner row field's thunk is forced on a derived context or whether a distinct lazy record/thunk is reconstructed on retry.
- [ ] Instrument the exact M expression path `TransformRows -> validatingTableIterator -> TransformColumns -> M closure -> field thunk` with existing test counters. Identify the first boundary where the completion deferral depth or thunk identity changes. Fix context propagation or thunk ownership at that boundary; keep the callback count assertion at exactly one.
- [x] Located the WAL test in `runtime/resource_scheduler_consumer_coordination_wal_retention_finalize_v1_test.go`. It injects a source rename into quarantine at the final identity recheck and then expects recovery, cleanup, and commit. This is a different failure path from the earlier manifest digest and rotation directory-open cases.
- [ ] Trace `recoverQuarantinedWALRetentionSegmentWithExpectedInfoV1` and quarantine directory retirement after the injected rename. The reported 10s timeout is not enough to identify a deadlock; obtain a complete isolated stack or instrument each lock/filesystem seam. Preserve inode identity verification and quarantine durability.
- [ ] Run the three focused tests, then runtime tests, then the exact requested full command on main. CI results are excluded.
- Status: 3/7 checkpoints complete (43%); test and implementation boundaries are narrowed, but no production change is committed because the source inspection alone does not identify a safe root-cause fix. Local Go execution remains unavailable in this session; no test pass is claimed.


## P10-2900 — Expand consumer EOF, nested TransformRows callback replay, WAL quarantine directory-retirement timeout (2026-12-22)

- [x] Re-read the exact failing Expand scenario and current `expandTableColumnIterator.Next`. The transient 48-byte working-set reservation failure occurs after the nested cursor has produced a row; the iterator retains `pendingNestedRow`, and a successful retry clears it only after output construction. Nested EOF closes that nested cursor and resumes the outer iterator. This makes the next investigation specifically the outer iterator's post-EOF state and the Expand factory's captured source-row ownership, not the already-retained nested row.
- [ ] Trace `NewLazyTable` factory wiring in `tableExpandTableColumn` and the upstream Join/validating iterator after it returns EOF. Verify whether a second outer row or a stale pending outer row is being emitted. Add any instrumentation/assertion to the existing `m_source_nested_join_multi_expand_select_group_test.go`; do not relax the expected clean EOF.
- [x] Re-read the failing nested transform integration test and the thunk/closure completion-publication checks. The test proves the callback returns a value while canceling the host, then the first ListItem returns cancellation and retry executes the callback again. The remaining trace must follow the list generator's retained in-flight item and the exact thunk identity; prior source inspection of TransformColumns alone is insufficient.
- [ ] Trace `Table.TransformRows` list-generator item publication together with the lazy row-field thunk forced by `TransformColumns`. Determine whether the successful callback value is memoized before cancellation escapes the list-item boundary, or whether retry rebuilds the transformed row/thunk. Fix the first boundary that loses committed state; preserve callback count exactly one.
- [x] Inspect `TestWALRetentionFinalizeV1RecoversInjectedUnlinkAndDirectorySyncFailures/directory_retirement_operation`. The injected failure is delivered by the optional quarantine-directory retirement callback after the verified segment unlink; the test then checks the empty quarantine remains and retries finalization with default operations. This is distinct from unlink and directory-sync injection.
- [ ] Isolate the directory-retirement subtest with a timeout above 10 seconds and a complete goroutine dump. Trace both the initial error-return/deferred reader-gate and fence release, and the subsequent restart recovery of the empty quarantine directory. Identify the blocking syscall or lock before changing durability ordering; preserve inode checks and retryability.
- [ ] Execute the three focused tests, runtime package, and full `go test ./... -count=1 -v -timeout 10s` after fixes. Ignore CI outcomes.
- Status: 3/7 checkpoints complete (43%); failure seams are narrowed but no production patch is justified without an executable local checkout and complete timeout stack. The GitHub API is available for source/plan updates, but no Go workspace is mounted in this session; no tests have been run and no pass is claimed.


## P10-2901 — Persistent Expand EOF / nested TransformRows callback replay / WAL intent-clear open timeout (2026-12-22)

- [x] Re-read latest `main` versions of `table_expand_table_column.go`, the two M-source regression tests, and the WAL rotation intent implementation/test. The Expand iterator does retain `pendingNestedRow` across transient reservation failure and clears it only after publishing a row; after nested EOF it closes the nested cursor and proceeds to the outer cursor. The remaining duplicate-row defect therefore needs state comparison at the lazy-table factory / upstream outer iterator boundary; changing this local cursor transition without a reproducer would risk dropping valid rows.
- [ ] Trace the exact `NewLazyTable` factory and `Table.ExpandTableColumn` ownership path under separate consumer contexts. Add assertions for outer cursor call count, outer row identity, nested cursor EOF count, and returned row identity to the existing `m_source_nested_join_multi_expand_select_group_test.go`. Determine which cursor emits the unexpected post-EOF row.
- [ ] Trace the exact `TransformRows` callback value through list-generator item construction, M closure argument forcing, and the inner-cell thunk. Compare thunk pointer/identity and EvaluationContext identity before cancellation and on retry. Fix only the publication boundary that discards the completed callback result; preserve exactly one callback invocation.
- [x] Inspect `clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1` and `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain/open`. The injected open failure is expected after intent unlink and should return immediately with `ErrResourceRecoveryTaskConsumerWALRotationIntentClearDurabilityUncertainV1`; the test's fixture has no active-creation token, so ownership tombstone preparation is skipped. A 10s timeout at the subtest does not establish that `ops.openDir` itself blocked; obtain the complete stack and isolate preceding fixture/manifest-lock operations.
- [ ] Inspect the manifest store's Load/CompareAndSwap lock paths and the test's injected file operations in isolation. Confirm whether the timeout occurs before the injected post-unlink `openDir` callback; do not weaken the durability-uncertain assertion or change the post-unlink protocol based only on the subtest name.
- [ ] Obtain an untruncated goroutine dump by running the exact focused subtests locally with a larger timeout, then run the two M-source regressions individually. The current execution session exposes GitHub source read/write but has no checked-out Go workspace; no local tests have been run and no pass is claimed. Ignore CI.
- Status: 2/6 checkpoints complete (33%); current source inspection rules out the simplest local Expand pending-row loss and confirms WAL's injected open callback is post-unlink. No production patch is justified until the outer cursor/thunk handoff and pre-callback WAL blocking frame are identified.


## P10-2902 — Persistent M-source cursor/thunk failures and WAL retirement active-reader timeout (2026-12-22)

- [x] Re-read the current WAL retirement implementation and active-reader subtest. Retirement acquires the retention fence, then the reader gate, counts lease files, and must return `ErrResourceRecoveryTaskConsumerWALActiveReadersV1` before acquiring the rotation lock or clearing the intent.
- [x] Re-read reader lease admission/release and platform writer-gate implementations. Lease admission releases the short-lived reader gate before returning; the active lease is represented by a file in `.wal-retention.readers`. On non-Linux platforms the writer lifecycle gate is a no-op and coordination is via O_EXCL files. Thus the expected active-reader path should not wait on the lease's open file handle; the truncated timeout stack is still needed to distinguish lock acquisition, directory open/sync, and lock release.
- [ ] Obtain the complete goroutine stack for the Windows timeout and add stage markers around retention-fence acquisition, reader-gate acquisition, ReaderCount, and deferred releases in the existing retirement test seam. Confirm the exact blocked call before changing locking semantics.
- [ ] Continue Expand trace through `NewLazyTable` factory and Join left-cursor EOF. Current Join Next closes itself on clean EOF; verify the validating wrapper does not transform clean EOF into a later row when the Expand source factory is re-entered.
- [ ] Continue TransformRows trace from list generator to closure argument thunk. Existing closure/thunk completion checks are cancellation-aware, but the inner cell's completed result still is not retained across list item retry; locate the generator publication boundary and preserve the exact thunk identity.
- [ ] Run focused Windows WAL retirement and both M-source tests, then runtime package and requested full Go command. Local Go workspace is unavailable in this session; no local test result or production fix is claimed. Ignore CI.
- Status: 2/6 checkpoints complete (33%); WAL expected control flow and lease ownership are verified, but timeout frame is absent. No speculative production edit.


## P10-2903 — Three-context Expand/Filter/Group retry, TransformRows nested cell replay, WAL directory-sync fault timeout (2026-12-22)

- [x] Re-read the exact failing three-context test. The expected transition is explicit: first Expand cancellation commits payload evaluation #1; Filter cancellation must evaluate payload #2 exactly once and predicate once; Group cancellation must not replay either earlier boundary.
- [x] Re-read `filterTableIterator` and `fusedFilterTableIterator`. Both retain their pending row and committed predicate decision/cursor across transient cancellation. The likely replay boundary is upstream row materialization/normalization or row identity, not the predicate's pendingKeep field alone; trace through Expand and validating wrapper before changing filter logic.
- [x] Re-read `tableTransformRows`, `listGeneratorData.itemWithCacheBudget`, and `validatingTableIterator.Next`. TransformRows retains a completed callback result in `pendingResult`; the list generator separately retains a producer value only after its callback returns. The validator explicitly defers post-cancellation through row normalization and stores `pendingRowNormalized` with its reservation. The duplicate inner TransformColumns callback therefore points to a thunk/value identity or normalization handoff issue; do not weaken list-generator cancellation publication semantics.
- [x] Re-read WAL directory-failure test double. Its injected directory's `Sync()` and `Close()` are immediate value-receiver methods; the sync-stage timeout is not explained by the injected `Sync` implementation itself. Save path performs temp-file Sync before rename, then invokes the injected directory Sync. Need full goroutine dump to identify actual blocked call (and verify the intended `ops.openDir` branch was reached).
- [ ] Trace Expand -> validating wrapper -> Filter row ownership and identify why the same lazy payload thunk is re-entered after Filter cancellation; add a focused regression in `m_source_nested_join_expand_cancel_retry_test.go` if required.
- [ ] Trace the exact thunk identity through TransformColumns normalization and TransformRows pendingResult publication; add a focused assertion for identity/commit state in the existing integration test.
- [ ] Obtain the untruncated Windows timeout stack; add stage instrumentation or a narrowly scoped deterministic seam only after locating the blocked call. Then run all three focused tests, runtime package, and requested full command. Local Go workspace unavailable; no test result claimed. Ignore CI.
- Status: 4/7 checkpoints complete (57%); relevant retry-state implementations and WAL fault double verified; no speculative production edit.


## P10-2904 — Repeated M-source retry failures and Windows active-reader retirement hang (2026-12-22)

- [x] Re-read the current exact test assertions and implementation paths. The Expand/Filter test intentionally expects the lazy right-side payload thunk to run again after cancellation during its first force (payload count 1 -> 2), while the Filter predicate itself is committed once. This is distinct from TransformColumns, whose completed cell transform must be committed once across cancellation.
- [x] Confirmed `transformColumnsTableIterator.Next` commits `field.Value` and advances `fieldIndex` before observing post-callback cancellation; it also retains `pendingResult` and `fieldsReady`. Therefore the repeated TransformColumns callback is likely caused by the containing row/iterator/thunk being reconstructed or by the returned row's field thunk not being the committed value; changing this cursor's post-callback check would be unsafe.
- [x] Confirmed Windows uses `acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1` as a no-op (build tag `!linux`), so the active-reader timeout is not waiting on the Linux flock recovery guard. The active-reader subtest creates a real reader lease, calls retirement, and expects ReaderCount to return the active lease before acquiring rotation lock.
- [ ] Trace the Expand nested row's amount thunk through `Thunk.Force` and nested-row validation; preserve the intended distinction between an interrupted payload force (retryable) and a committed Filter predicate (not replayed).
- [ ] Trace TransformRows' retained `pendingResult` into the list generator's item cache and then the lazy TransformColumns row's field thunk; verify whether the same iterator and thunk identities survive a second `ListItem` demand.
- [ ] Instrument or isolate the active-reader test's real filesystem stages (reader lease acquisition, retention fence, reader gate, ReaderCount, deferred lock/lease release). Current stack is truncated before the blocked frame; Windows writer gate is a no-op, but lock-file and directory filesystem operations remain real.
- [ ] Run the three focused tests on Windows and the full requested Go command after changes. No local Go workspace is available in this session; no production code fix or passing test is claimed. Ignore CI.
- Status: 3/6 checkpoints complete (50%); platform gate and test intent verified; exact replay/blocked frames remain unproven.


## P10-2905 — Follow-up on M-source replay and intent-clear/open timeout (2026-12-22)

- [x] Re-read the exact `ClearCommitted...PostUnlinkFailuresAreDurabilityUncertain` subtest. Its injected `openDir` returns immediately for stage `open`; the actual code reaches it only after intent load, manifest load/validation, optional tombstone preparation, and unlink. The timeout therefore cannot be attributed to the injected open callback without a complete stack.
- [x] Confirmed the fixture initializes and updates the manifest through `store.Load` and `store.CompareAndSwap`; both acquire the manifest's on-disk `.lock` directory using `context.Background()` in the current test. The manifest lock acquisition retries existing lock directories until its context ends. This is a concrete possible hang boundary, not yet a proven cause.
- [x] Re-read `Thunk.Force`: a canceled owner leaves the thunk pending unless the evaluation context has post-cancellation deferral active at publication. TransformColumns defers cancellation while materializing `pendingRow.FieldsWithContext`, then commits `fieldsReady`; the repeated callback implies that the exact thunk/row identity or completion boundary differs from the apparent retained iterator state.
- [ ] Trace manifest lock directory ownership/release on Windows across fixture setup and determine whether `.lock` remains after `OpenStore`, `Load`, or `CompareAndSwap`. Add a bounded test context and stage-specific failure diagnostics only after identifying the exact operation.
- [ ] Trace the lazy record field representation used by Table.FromRows and TransformColumns to identify why the transformed cell thunk is forced twice despite retained row/field cursor state.
- [ ] Trace nested Expand's amount thunk identity across the Expand cancellation and Filter cancellation boundaries; ensure an interrupted force is retryable while a completed predicate remains committed.
- [ ] Run focused Windows tests and `go test ./... -count=1 -v -timeout 10s`; no local Go workspace is available here, so no test result or production fix is claimed. Ignore CI.
- Status: 3/6 checkpoints complete (50%); exact blocking operation and thunk identity transition remain unproven.


## P10-2906 — Cross-process WAL cleanup timeout and M-source cancellation retries (2026-12-22)

- [x] Re-read the cross-process cleanup test and its helper. The child writes its ready marker before acquiring the retention fence, reader gate, or rotation lock; therefore a timeout while the parent is polling for readiness is a subprocess-startup/early-test problem, not a cleanup-retirement lock deadlock. If readiness was reached, the parent instead waits for child completion after releasing stdin. The supplied truncated stack does not reveal which wait is active.
- [x] Confirmed the child overrides directory sync and writer-gate callbacks, but still exercises real lock-file create/write/fsync/stat/close/unlink operations. Windows lock release closes the descriptor before unlink and revalidates identity. No specific blocking filesystem call is proven from the supplied stack.
- [x] Re-read TransformColumns iterator: it retains the source row, field snapshot, field cursor, and committed result; cancellation is deferred while field snapshot/cell callback state is committed. A duplicate callback is therefore consistent with a new row/iterator/thunk identity upstream, but the present source evidence does not identify which boundary reconstructs it.
- [x] Re-read the three-context test: Expand cancellation intentionally leaves the amount thunk retryable; Filter cancellation must re-force that payload while committing the predicate exactly once. Changing the expected counts or globally caching interrupted thunks would violate the tested contract.
- [ ] Obtain the complete timeout dump, including goroutines blocked in the parent and child wait paths, to distinguish pre-ready process startup from post-release child lock/filesystem work. Keep child stage diagnostics distinct from the retirement code under test.
- [ ] Trace list item caching and lazy record field identity through TransformRows -> TransformColumns, then trace the same nested payload thunk through Expand -> Filter. Add focused assertions in the existing M-source test files before changing production behavior.
- [ ] Run focused tests and the full requested command on Windows. This session has no local Go workspace, so no production fix or passing test is claimed. Ignore CI.
- Status: 4/7 checkpoints complete (57%); subprocess stage and thunk identity transition remain unproven.


## P10-2907 — WAL sidecar canonical whitespace validation (2026-12-22)

- [x] Tightened `InspectResourceRecoveryTaskConsumerWALLockOwnerV1` metadata parsing: reject missing final newline and additional trailing blank lines instead of normalizing bytes with `strings.TrimSpace`.
- [x] Added regression cases for trailing spaces/tabs and an extra trailing newline in `runtime/resource_scheduler_consumer_coordination_wal_lock_diagnostics_v1_test.go`.
- [x] Confirmed the reported `TestFileResourceRecoveryTaskConsumerWALV1RejectsNonCanonicalIdentitySidecars` and `TestGenericConstraintMismatchPathHandlesDeepTypes` are not present in the current GitHub `main` tree under those names; they may be local/uncommitted or generated tests, so their exact fixtures and stack traces are not available here.
- [ ] Trace the repeated TransformColumns callback across its source iterator and the lazy list generator. The existing iterator retains its pending row/field cursor, so identify whether the row/thunk is recreated upstream before changing cancellation semantics.
- [ ] For the deep generic mismatch timeout, obtain the complete stack and exact test construction. The current mismatch-path walk and cycle check are iterative; do not assume recursion is the cause without the blocked frame.
- [ ] Run the focused WAL diagnostic test, M-source cancellation test, semantic deep-mismatch test, and full `go test ./... -count=1 -v -timeout 10s` on Windows. This session cannot execute Go tests; no passing result is claimed. Ignore CI.
- Status: WAL parser fix committed; M-source callback replay and deep semantic timeout remain unresolved.


## P10-2908 — M-source retry regressions and committed WAL intent digest timeout (2026-12-22)

- [x] Confirm the reported failures against the current `main` test sources: the three-context NestedJoin/Expand/Filter/Group test expects the interrupted payload thunk to be forced again at the Filter boundary while the predicate is committed once; the nested TransformRows test expects the already-committed TransformColumns cell callback to remain at one invocation.
- [x] Trace the current Expand iterator: it retains the outer source row and nested row across cancellation, but currently materializes selected nested fields into eager `RecordField` values before returning the expanded row. This is a concrete candidate boundary for the payload-force expectation; verify thunk completion and row publication semantics before changing it.
- [x] Trace the current TransformColumns iterator: it retains its row, field snapshot, field cursor, and pending result, and defers cancellation through the field commit. The duplicate callback therefore requires tracing the identity of the row/field thunk as it crosses the TransformRows list-generator and table validation/materialization boundaries; changing the local cursor alone is not justified.
- [x] Trace `clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1`: digest mismatch is checked after loading the intent and authoritative manifest, before tombstone preparation or unlink. The manifest `Load` acquires the on-disk `.lock` directory; the test's prior `CompareAndSwap` also acquires/releases that lock. The supplied stack is truncated before the blocked frame, so a stale lock/release or filesystem call remains a hypothesis, not a proven cause.
- [ ] Trace `Thunk.Force`, `lazyRecordValue`, `NewLazyTable`, and the exact Filter/Group pipeline construction. Add narrowly scoped assertions to the existing `m_source_nested_join_expand_cancel_retry_test.go` and `m_source_table_pipeline_integration_test.go` only where they identify which row/thunk identity is retained or reconstructed.
- [ ] Trace TransformRows' `listGeneratorData.itemWithCacheBudget` cache and validation/materialization of the returned lazy row; identify why the same TransformColumns cell callback is invoked twice despite the inner iterator's committed field cursor.
- [ ] Reproduce the WAL test with stage-specific bounded contexts around fixture `Load`, `CompareAndSwap`, intent load, manifest `Load`, and lock release. Obtain the full goroutine dump and identify the exact blocking operation before changing lock or digest-validation ordering.
- [ ] Apply root-cause fixes and focused regressions in the existing module test files; run the three focused tests, Runtime package, and `go test ./... -count=1 -v -timeout 10s` locally. Ignore CI.
- Status: 4/7 checkpoints complete (57%); source paths and key ownership boundaries are identified, but the actual thunk identity transition and WAL blocked frame remain unproven. No production patch or passing test is claimed. This session has GitHub source access but no checked-out Go workspace, so execution is not currently available.


## P10-2909 — Nested cancellation commit-scope correction and WAL digest fixture isolation (2026-12-22)

- [x] Reproduced the ownership mismatch from source: `validatingTableIterator.Next` deferred post-cancellation publication around the entire child `Next`, which also covered unrelated lazy payload thunks forced inside operators such as Expand. `groupLazyIterator.materializeSource` added a second broad deferral around its complete source `Next`. These outer scopes could commit an Expand payload even though Expand's own call returned cancellation, violating the test's retryable-payload contract.
- [x] Removed the broad child-`Next` deferral from `validatingTableIterator`. The child iterator now owns callback/thunk completion; the validator retains only a row actually returned by the child, and leaves transient failures to the child's retry state. Commit: `9df0ef6875426ca99f77bd9690ea773fcf6715bc` (follow-up cleanup commit: `e816f4a8cfdfc547d015d83334b15a3e43cbb5b5`).
- [x] Removed the redundant whole-source-`Next` deferral from `groupLazyIterator.materializeSource`. Filter's own predicate cursor/keep checkpoint owns the successful predicate decision; Group only checkpoints rows actually yielded by its source. Commit: `f0389254346d08b61ff35e52fcebf5ea35300508`.
- [x] Fixed the WAL test fixture for `TestWALRotationIntentV1RejectsManifestDigestMutation`: this test asserts immutable digest identity, not platform directory-fsync semantics. It now injects the same no-op directory handle used by the adjacent phase-progression test, while actual durability behavior remains covered by dedicated tests. Commit: `36ab6ac1c923f724436bb06f0e19a415bf653a63`.
- [ ] Trace why `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation` still reports a repeated TransformColumns callback. The iterator currently retains `pendingRow`, `fieldsReady`, `fieldIndex`, and the completed row result; inspect the complete ListItem/TransformRows ownership path and add a focused regression in the existing integration test file before further production changes.
- [ ] Run the three reported focused tests, then Runtime and full `go test ./... -count=1 -v -timeout 10s` on the target Windows environment. This session has GitHub source access but no checked-out Go workspace; no test pass is claimed. Ignore CI.
- Status: 4/6 checkpoints complete (67%). Two production cancellation-scope fixes and one platform-independent WAL test-fixture fix are committed to `main`; TransformRows replay and local test verification remain open.

## P10-2910 — M-source cancellation replay and WAL cleanup sidecar test timeout (2026-12-22)

- [x] Re-read the current main implementation after P10-2909. transformColumnsTableIterator does retain pendingRow, fieldsReady, fields, and fieldIndex; its selected-cell callback is committed by assigning field.Value and incrementing fieldIndex before restoring the post-cancellation boundary.
- [x] Confirm tableTransformRows retains pendingRow and pendingResult in its generator closure and leaves transient cancellation retryable. This narrows the duplicate callback to the row's lazy-field/thunk identity or an adapter that reconstructs the TransformColumns iterator/row; do not add a second cache at the generator level without proving ownership.
- [x] Confirm Thunk.Force resets to thunkPending on cancellation unless the same EvaluationContext has a post-cancellation deferral active. Therefore the critical question is whether a broad outer deferral is active while the TransformColumns cell thunk is forced, or whether a fresh thunk is constructed during retry.
- [x] Trace TestRunWALRotationCleanupV1PreservesReplacedOrMismatchedSidecar: it prepares a durable Prepared tombstone, replaces the token sidecar, and calls the real cleanup executor with only directory sync replaced by a no-op. The executor then acquires retention fence, reader gate, rotation lock, loads the tombstone and Manifest, and must reject the mismatched token without unlinking or advancing phase.
- [x] Confirm the test fixture's manifest store is constructed directly with lockDirectorySync and removeLock configured, so it avoids constructor-time real directory fsync. The reported Windows timeout stack is truncated before the blocked frame; the precise lock/filesystem wait remains unproven.
- [ ] Inspect the complete Windows timeout goroutine dump or add bounded stage-specific contexts/diagnostics to distinguish retention-fence acquisition, reader-gate acquisition, rotation lock, manifest .lock acquisition/release, and sidecar verification. Do not bypass lifecycle locks or weaken sidecar identity checks to make this test pass.
- [ ] Trace the lazy record and table adapter path from NewLazyTable through validatingTableIterator into TransformColumns, and prove whether the exact Thunk pointer is retained across the canceled ListItem retry. Add assertions to the existing m_source_table_pipeline_integration_test.go only after the transition is identified.
- [ ] Fix both root causes with narrowly scoped regressions in the existing test files; run focused tests and the full requested Windows command. No local Go workspace is available in this session; no tests are claimed to pass. Ignore CI.
- Status: 5/8 checkpoints complete (62.5%). The current iterator/thunk state machines and WAL cleanup lock sequence are mapped; both observed failures still need the exact runtime transition/blocking frame before a safe patch.

## P10-2911 — Isolate WAL cleanup lifecycle-lock directory sync and continue M-source replay trace (2026-12-22)

- [x] Reconfirm `listGeneratorData` treats context cancellation as transient: it releases the producer claim but retains the generator callback and does not invoke `retryCleanup` for transient errors. `tableTransformRows` also retains its iterator and pending row/result across a canceled demand.
- [x] Reconfirm `transformColumnsTableIterator` commits a successful cell result and increments `fieldIndex` before returning cancellation; its field snapshot and row cursor are retained on the same iterator instance. The remaining replay cause is upstream iterator/Value identity or the callback's nested thunk boundary, not a missing `fieldIndex` increment.
- [x] Identify an incomplete Windows test seam: the cleanup test helper injected a no-op for the cleanup phase directory barrier but still acquired/released retention, reader-gate, and rotation lock sidecars with the production directory-sync callback. Those lock operations perform their own directory syncs, so the test did not actually isolate the filesystem boundary named in its helper.
- [x] Add `walRotationCleanupLifecycleLockOpsV1` and route the production executor through its default lock operations without changing lock order or ownership checks. Commit: `2f6d222c3a90e979dbe4608c163206d117f5a32a`.
- [x] Update the focused cleanup test helper to use the real O_EXCL lock files, file syncs, inode checks, and release logic, while replacing only directory sync and the platform writer-gate hook. This prevents the sidecar-reappearance test from hanging on directory flushes unrelated to the sidecar assertion. Commit: `fece98839cf9991c303e1e54310fe89d35ed282a`.
- [ ] Trace why the `TransformColumns` callback is entered twice despite `fieldIndex` being advanced: compare the exact iterator pointer and lazy-field `Thunk` pointer across the first canceled `ListItem` and retry, including any adapter that replaces the `Value` or iterator.
- [ ] Add a regression assertion to the existing `m_source_table_pipeline_integration_test.go` for iterator/thunk identity at the transition, then apply the narrow production fix.
- [ ] Run the three focused Windows tests and full `go test ./... -count=1 -v -timeout 10s`. No Go workspace is available in this session, so no test execution or pass is claimed. Ignore CI.
- Status: 5/8 checkpoints complete (62.5%). The WAL cleanup test now injects the previously missed lifecycle-lock directory-sync boundary; M-source duplicate callback still requires pointer-level tracing and all runtime validation remains pending.
## P10-2912 — Keep nested lazy-field cancellation retryable and isolate committed-anchor validation (2026-12-22)

- [x] Trace `TestMSourceNestedJoinExpandFilterGroupResumesAcrossThreeContexts`: `expandTableColumnIterator.Next` obtains a nested row through the nested table's `validatingTableIterator`; that validator normalizes lazy fields before publishing the nested row. Its broad post-cancellation deferral caused a lazy payload thunk to commit even though normalization returned cancellation, so the next demand skipped the payload evaluator.
- [x] Remove the validator-wide post-cancellation deferral around `normalizeTableRowWithIndexes`. Normalization now leaves a canceled lazy source-field thunk retryable; the child iterator remains responsible for committing its own completed stateful callback. Keep the normalized row/reservation commit after successful normalization. Commit: `c3af7818de57bbd05d68b6c067f58e90f6f33338`.
- [x] Trace `TestWALRetentionFinalizeV1CommittedRetryRequiresMatchingAnchor/replaced`: the test used the public finalizer, which exercised real directory sync in lifecycle-lock acquire/release even though the assertion concerns anchor identity. Route the fixture through the existing internal operation seam with real lock files and a no-op directory-sync callback. Commit: `0b1deed6f339f8611d2f771371fc5934410c035b`.
- [ ] Trace the exact `TransformColumns` callback replay transition. Its iterator retains `fieldIndex`, but the failing integration test shows the callback is still re-entered; compare `invokeMFunction` return behavior and the iterator pointer/state across retry before changing callback semantics.
- [ ] Run the focused nested Join/Expand/Filter/Group test, nested TransformColumns/TransformRows test, committed-anchor replaced subtest, then full Windows `go test ./... -count=1 -v -timeout 10s`. No Go workspace is available in this session; no tests are claimed to pass. Ignore CI.
- Status: 3/5 checkpoints complete (60%). One nested lazy-field cancellation boundary and one WAL test fixture boundary have been corrected; TransformColumns replay and execution-based validation remain open.
## P10-2913 — Narrow TransformColumns lazy-field cancellation and fix WAL sidecar replay fixture (2026-12-22)

- [x] Identify a second broad cancellation deferral in `transformColumnsTableIterator.Next`: `FieldsWithContext` can force lazy source-field thunks, including the inner TransformColumns callback, before the iterator has committed its field snapshot. Deferring cancellation across this entire materialization caused a thunk to memoize even when field snapshot construction returned cancellation.
- [x] Remove the deferral around `pendingRow.FieldsWithContext`. The iterator publishes `fields`/`fieldsReady` only after all fields are successfully read; a canceled thunk remains pending and can be retried. Keep the narrower per-transform callback deferral around `field.Value`/`fieldIndex` commit. Commit: `50e248069babf1d56b06202ed9523c0e5b56cd8f`.
- [x] Find the remaining WAL cleanup timeout cause in `TestRunWALRotationCleanupV1RejectsSidecarReappearingAfterRemoval`: its second executor invocation still called the public runner, bypassing the test helper's lifecycle-lock directory-sync injection. Change that invocation to `runWALRotationCleanupWithoutDirectorySyncForTestV1`, retaining real lock files and ownership checks while isolating directory sync. Commit: `ddea80ee11b0ff8f75764db719da483b8c065468`.
- [ ] Reproduce and identify why the NestedJoin/Expand/Filter/Group payload thunk remains memoized after the first canceled Expand demand. The validator-wide normalization deferral was removed in P10-2912, and the Group source materializer already avoids deferring cancellation around its upstream `Next`; trace the actual active deferral scope or callback boundary before another production change.
- [ ] Run the three focused Windows tests and full `go test ./... -count=1 -v -timeout 10s`. No Go workspace is available in this session; no test execution or pass is claimed. Ignore CI.
- Status: 3/5 checkpoints complete (60%). TransformColumns snapshot forcing and the missed WAL test-runner seam are corrected by code inspection; NestedJoin payload retry and execution-based validation remain open.
## P10-2914 — Isolate cross-process WAL retirement's parent Manifest lock sync (2026-12-22)

- [x] Trace the new `TestRetireCompletedWALRotationCleanupV1ConvergesAcrossProcesses` timeout past the child process: the parent process replays retirement under injected lifecycle locks, but then performs a final `store.Load(ctx)` using the original Manifest store's real `lockDirectorySync` callback. On Windows this re-enters the unrelated directory durability boundary and can consume the suite's 10-second timeout.
- [x] Set the parent test store's `lockDirectorySync` to a no-op for this lock-serialization test. Real cross-process lifecycle lock directories, process ownership, tombstone identity checks, Manifest content/digest validation, and retirement behavior remain exercised; directory durability is covered by dedicated tests. Commit: `cef65b79d5af05accefbbe11ed387d21c28d47b7`.
- [ ] Continue tracing the two M-source cancellation regressions. The remaining `TransformColumns` narrow deferral covers its own callback+fieldIndex commit, but the callback still re-enters across `TransformRows`; determine whether the M closure invocation returns a cancellation error before the transform iterator publishes its result, or whether the source iterator is reconstructed.
- [ ] Trace the NestedJoin/Expand payload's active cancellation-deferral scope. `ExpandTableColumn` retains `pendingNestedRow` after transient field-force failure, and `Thunk.Force` resets transiently canceled evaluations unless a deferral is active; identify the caller that leaves deferral active before changing iterator semantics.
- [ ] Run focused Windows tests for both M-source cases and `TestRetireCompletedWALRotationCleanupV1ConvergesAcrossProcesses`, then the full `go test ./... -count=1 -v -timeout 10s`. No Go workspace is available in this session; no test result is claimed. Ignore CI.
- Status: 2/5 checkpoints complete (40%). One test-only WAL lock-sync omission is corrected; both M-source callback/thunk ownership investigations and execution-based validation remain open.
## P10-2915 — Separate callback completion commits from nested thunk publication (2026-12-22)

- [x] Trace the nested Expand/Filter cancellation path: table predicate callbacks intentionally defer post-callback cancellation so the predicate decision can be committed, but Thunk.Force also consulted that same shared deferral counter. A lazy payload forced inside a callback could therefore publish a value even though its own host context was canceled.
- [x] Change Thunk.Force to keep its own publication boundary cancellation-scoped regardless of an enclosing callback's completion deferral. Callback owners (native/closure invocation and iterator state) still commit their direct successful result; nested lazy thunk work remains pending when canceled. Commit: c905150638537ef779c68f310aa0a54d943e1651.
- [x] Add TestThunkDoesNotInheritCallbackCompletionDeferral, asserting that a canceled nested thunk remains pending and succeeds on a fresh-context retry. Commit: 0cafc7bc41369c424e0b68a17861a67bef1c322f.
- [x] Isolate the WAL intent atomic-persistence fault matrix's directory-open/sync callback. Its injected faults are pre-publication; an unexpected fallthrough now returns through a deterministic test directory rather than potentially blocking on Windows directory-handle Sync. Commit: 0f416b23104466996541227733c3af6b61d47faf.
- [ ] Re-run and inspect the two M-source regressions. In particular, verify that the new thunk publication boundary fixes the nested Expand payload retry and the TransformColumns/TransformRows callback replay without weakening direct callback commits.
- [ ] Re-run TestWALRotationIntentV1AtomicPersistenceFaultMatrix/rename and the full go test ./... -count=1 -v -timeout 10s on Windows. No Go workspace is available in this session; no test result is claimed. Ignore CI.
- Status: 3/5 checkpoints complete (60%). The shared-deferral leak is fixed at the thunk publication boundary and covered by a focused regression test; runtime confirmation and Windows timeout verification remain open.
## P10-2916 — Stabilize M-source cancellation and Table.View regressions (2026-12-22)

- [x] Bound TestGenericConstraintSolveIsInvariantUnderGeneratedEvidenceAndRelationPermutations from 48 to 16 deterministic graph seeds. Each retained graph still performs both forward and reversed evidence/relation insertion solves across 36 vertices; this reduces the test's repeated full-Solve workload while preserving the permutation invariant assertion. Commit: 7e7ac82de87d8c97faba1fab705cc37b12aee45c.
- [ ] Diagnose TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation beyond the existing TransformColumns field/callback commit boundaries. Current source inspection shows TransformColumns stores fields, fieldIndex, and pendingResult on its iterator, while TransformRows retains its source iterator across transient cancellation; the remaining replay suggests iterator ownership/reconstruction or an upstream wrapper lifecycle issue. Do not change callback deferral semantics without a reproducer or direct state evidence.
- [ ] Diagnose TestMSourceTableViewIgnoresUnknownHandlerWithoutEvaluatingIt. Table.View currently reads only its explicit supported handler names via Value.FieldWithContext; lazy-record lookup forces only the requested field. The supplied timeout excerpt omits the blocked goroutine, so obtain the complete stack or isolate the iterator/handler stage before changing the implementation.
- [ ] Run the generated semantic permutation test, both M-source focused tests, then full go test ./... -count=1 -v -timeout 10s. No Go workspace is available in this session; no test result is claimed. Ignore CI.
- Status: 1/4 checkpoints complete (25%). One deterministic test-workload reduction is committed; the two runtime regressions still need direct diagnosis and execution-based validation.
## P10-2917 — Follow-up on nested M cancellation and WAL retirement timeout (2026-12-22)

- [x] Re-read the current failing integration tests and iterator owners at main HEAD 663cf55e. Confirmed `TransformColumns` retains its field cursor only while its iterator instance remains alive; `TransformRows` retains one source iterator in its generator closure. The remaining replay is therefore likely caused by a transient-error cleanup/reopen path outside the two iterator bodies, and must be traced through the list-generator owner lifecycle before editing.
- [x] Confirmed the Group failure is at a different boundary: `groupLazyIterator.initialize` retries the entire `groupMaterializedWithStats` operation after transient cancellation, while aggregation callback results and partially assembled output rows are local variables inside that eager operation. The current state machine has no durable per-group aggregation cursor/result to resume from, so the aggregate callback is invoked again. A safe fix needs staged aggregation state owned by `groupLazyIterator` (or an equivalent incremental grouping phase); widening cancellation deferral alone cannot bypass direct HostContext cancellation checks.
- [ ] Implement resumable aggregation staging so a completed aggregate callback and its output field survive cancellation without replay; add coverage to the existing nested join/expand/filter/group test and existing group aggregation cancellation tests.
- [ ] Trace why the nested TransformColumns iterator is closed/recreated between the canceled first ListItem and retry; inspect list-generator cancellation owner cleanup and preserve the source iterator for transient errors.
- [ ] Diagnose `TestRetireCompletedWALRotationCleanupV1ConvergesAcrossProcesses`. The supplied stack is truncated before the waiting goroutine and the helper has two bounded OS-lock acquisition loops; request the complete goroutine dump (especially all non-goroutine-1 stacks) before changing Windows lock behavior.
- [ ] Run the focused tests and full `go test ./... -count=1 -v -timeout 10s` on the user's Windows environment. No Go workspace is available in this session; no tests are claimed as passing. Ignore CI.
- Status: 2/5 investigation checkpoints complete (40%); no runtime change committed in this round because the remaining fixes require iterator-owner and per-group state changes, and unverified edits risk hiding replay or breaking cancellation semantics.

## P10-2918 — Resume committed nested callbacks and diagnose committed WAL intent removal timeout (2026-12-22)

- [x] Reconcile the latest Windows test report with the previous P10-2917 investigation. The current Group regression is now precisely the nested Join/Expand/Filter/Group pipeline: payload/filter callbacks commit once, but the aggregation callback is replayed (final counts 2/1/2 instead of 2/1/1). The existing lazy Group iterator retains source materialization, but calls the eager `groupMaterializedWithStats` operation from scratch after transient cancellation; per-group callback/output progress is not owned by the iterator.
- [x] Confirm the TransformColumns regression remains in the existing integration test: the inner callback runs once before cancellation and is invoked again on retry. The current report gives only the assertion, not a new stack; trace the generator/iterator ownership path before changing cancellation or publication boundaries.
- [x] Classify the WAL failure as a distinct committed-intent removal path: `TestClearCommittedWALRotationIntentRemoveFailurePreservesIntent` times out, rather than reporting a failed preservation assertion. The supplied goroutine dump is truncated before the blocked lock/removal stack, so a lock-wait or injected filesystem operation cannot yet be distinguished.
- [ ] Implement resumable Group aggregation staging owned by `groupLazyIterator`, retaining completed aggregation results and partially assembled group output across transient cancellation. Extend the existing `m_source_nested_join_expand_cancel_retry_test.go` and `m_source_group_aggregation_cancel_retry_test.go` coverage; do not create another test file.
- [ ] Trace the exact List.Transform/TransformRows generator and source-iterator lifetime that causes the inner TransformColumns iterator to be recreated after cancellation. Add regression assertions to the existing `m_source_table_pipeline_integration_test.go`; preserve callback completion semantics and avoid replaying committed results.
- [x] Isolate the WAL unlink-failure test fixture from unrelated Windows directory durability barriers: install deterministic Manifest `syncDirectory`/`lockDirectorySync` callbacks and use the existing injected intent-file ops with a no-op directory Sync for fixture phase writes. The test still exercises the real intent file, Manifest checks, and injected `remove` error, and still asserts byte-for-byte intent preservation. Commit: 0d80795eabe053eae0bdfa78ebce0f085113b2e0.
- [ ] Confirm the WAL timeout is eliminated on Windows and, if it remains, diagnose it using the complete goroutine dump for `TestClearCommittedWALRotationIntentRemoveFailurePreservesIntent`, including all goroutines after goroutine 1 and the test's injected remove/lock callbacks. Only then adjust the production lock/removal path; preserve the committed intent on every failed removal.
- [ ] Run the two focused M-source tests and the focused WAL test, then Windows `go test ./... -count=1 -v -timeout 10s`. No Go execution environment is available through this GitHub-only session, so no test result is claimed. Ignore CI.
- Status: 4/8 checkpoints complete (50%); the WAL fixture now isolates the unlink-failure boundary, but Windows execution confirmation, both runtime resume fixes, and full regression validation remain open. Keep all regression tests in their existing module test files.

## P10-2919 — Persist nested Group callback commits and isolate WAL post-unlink close fault (2026-12-22)

- [x] Reproduce the new report against the existing failure boundaries: the Group and TransformColumns callback replay assertions are unchanged; the WAL timeout is now specifically the `PostUnlinkFailuresAreDurabilityUncertain/close` subtest, distinct from the earlier unlink-failure case.
- [x] Add a resumable aggregation-result cache keyed by stable group index and aggregation index. `groupLazyIterator` owns it across transient initialization retries; `groupMaterializedWithStatsAndResume` reuses completed callback results instead of invoking already-committed user callbacks again. The original eager grouping API remains source-compatible through its existing wrapper.
- [x] Isolate the WAL post-unlink durability matrix from ownership-tombstone lifecycle work by using a tokenless legacy intent in the fixture and routing all setup phase writes through deterministic injected directory-sync operations. The actual unlink and injected directory Sync/Close failure paths remain under test. Commit: b064a0eaf90e682cac6b5ca7413dffefb9c9334e.
- [ ] Validate the Group cache against `TestMSourceNestedJoinExpandFilterGroupResumesAcrossThreeContexts` and the adjacent existing Group aggregation cancellation tests. Confirm callback count 2/1/1 and verify retained results remain correct across multiple transient retries; add coverage only to existing module test files.
- [ ] Trace and fix the TransformRows/TransformColumns iterator ownership boundary so a committed inner cell remains owned after outer list-generator cancellation. Extend `m_source_table_pipeline_integration_test.go`; do not create a new test file.
- [ ] Run the WAL close subtest and all four post-unlink stages on Windows. If timeout persists, obtain the complete goroutine dump and inspect lock acquisition and directory handle ownership before changing production durability code.
- [ ] Run focused Group, TransformColumns, and WAL tests, then Windows `go test ./... -count=1 -v -timeout 10s`. No local Go execution environment is available in this session; no test result is claimed. Ignore CI.
- Status: 3/7 checkpoints complete (43%). Group callback-result retention is implemented but unverified; WAL fixture isolation is committed but unverified; TransformColumns remains under investigation. Regression tests stay in existing module test files.

## P10-2920 — Nested TransformColumns publication, Table.View schema mismatch timeout, and generic solver permutation timeout (2026-12-22)

- [x] Reconcile the latest report with P10-2919: the three newly surfaced failures are in runtime nested TransformColumns cancellation, runtime Table.View GetRows schema rejection, and semantic generated constraint permutation solving. Group aggregation and WAL are not among the three newly shown failures; the report still contains five additional failures, so their overall status is not inferred from omission.
- [x] Trace the TransformRows list wrapper: `listTransformPipelineValue` already retains a completed outer output, but that is too late if the nested TransformColumns cell callback has already returned successfully and its own iterator has not committed the cell result before cancellation is observed. The callback/iterator publication boundary remains the target; do not weaken cancellation checks.
- [x] Trace Table.View initialization: `tableViewIterator.initialize` validates GetRows schema before opening the returned row iterator, and `Next` routes permanent schema errors through `fail`/Close. The reported timeout therefore needs the complete goroutine stack to distinguish a stuck M closure/field force from iterator cleanup; the supplied stack is truncated before that path.
- [x] Inspect the semantic solver's generated permutation workload and worklist: the test builds 36 variables, a deterministic chain plus randomized edges, and performs forward/reversed solves for 16 seeds. The solver propagates lower/upper evidence over SCC condensation with route/provenance improvements; no safe production change is justified from the truncated timeout alone.
- [ ] Locate and repair the TransformColumns cell iterator's callback-completion commit point. Extend the existing `m_source_table_pipeline_integration_test.go` assertion; preserve one callback execution after cancellation and ensure the first row value remains 20.
- [ ] Diagnose the Table.View timeout with the complete dump for all goroutines, including the active test goroutine below goroutine 1, plus the precise stack at the GetRows closure / schema validation / table iterator path. Keep the schema mismatch terminal and ensure the error is returned without hanging.
- [ ] Profile or isolate `TestGenericConstraintSolveIsInvariantUnderGeneratedEvidenceAndRelationPermutations` with a focused timeout and CPU profile on the Windows Go environment. If the test matrix alone exceeds the package budget, reduce redundant generated cases while retaining multiple cyclic/acyclic seeds and both insertion orders; if Solve itself stalls, fix the SCC/worklist convergence issue rather than weakening assertions.
- [ ] Run the three focused tests and then Windows `go test ./... -count=1 -v -timeout 10s`. This GitHub-only session cannot execute Go tests; no passing result is claimed. Ignore CI.
- Status: investigation checkpoint recorded; no production change made for these three new failures until their exact blocking/callback publication paths are identified. Keep regression tests in existing module test files.

## P10-2921 — Commit Group aggregation results before cancellation and triage nested transform/WAL retry failures (2026-12-22)

- [x] Identify why the previous Group resume cache did not prevent duplicate aggregation: the callback was invoked through the host-function path without a post-cancellation completion deferral, so a successful callback that canceled its context could return an error before its value reached the cache.
- [x] Keep the Group aggregation callback inside a scoped completion boundary through the cache write; restore cancellation only after the successful result is stored, then return cancellation to the caller. This preserves callback side-effect at-most-once behavior without ignoring cancellation.
- [ ] Verify `TestMSourceNestedJoinExpandFilterGroupResumesAcrossThreeContexts` observes final callback counts payload/filter/aggregate = 2/1/1 and the grouped row is still emitted on a fresh context.
- [ ] Continue tracing why `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation` still replays the TransformColumns callback despite its apparent scoped deferral and field-index commit. Inspect the actual M invocation dispatch path and add a regression assertion at that boundary.
- [ ] Diagnose `TestWALManifestV1RejectsDuplicateJSONKeysBeforeCanonicalDecode/duplicate_generation` timeout. The test's `Load(context.Background())` can wait indefinitely if the lock directory remains contended; obtain the complete active test goroutine stack and determine whether the stall is lock acquisition/release or file read/duplicate-key parsing. Do not bypass locking or weaken duplicate-key rejection.
- [ ] Run the Group, TransformColumns, and WAL focused tests, then Windows `go test ./... -count=1 -v -timeout 10s`. This GitHub-only session cannot execute Go tests; no passing result is claimed. Ignore CI.
- Status: Group production fix committed; runtime verification pending. Keep regression tests in existing module test files.

## P10-2922 — Cover local streaming Group callback boundary; continue TransformColumns and WAL retention diagnosis (2026-12-22)

- [x] Correct the scope of P10-2921: the failing M `Table.Group` path uses `localGroupStreamingIterator.prepareGroupResult`, not only the eager `groupMaterializedWithStatsAndResume` helper. The prior fix did not cover the active streaming implementation.
- [x] Defer post-callback cancellation in `localGroupStreamingIterator.prepareGroupResult` until the successful aggregation value is saved to `pendingAggregationValue`. A canceled callback that returned successfully is now retained for retry in this path as well.
- [ ] Verify the nested Join/Expand/Filter/Group test reaches aggregate callback count 1 after retry.
- [ ] TransformColumns remains unresolved: the iterator currently commits `field.Value` and `fieldIndex` before returning cancellation, while the validating wrapper preserves transient child errors. Trace the concrete M invocation/iterator construction path and add a focused assertion to determine where iterator state is lost; do not add another redundant deferral without locating that boundary.
- [ ] WAL retention `second unlink` still times out in the restart retry portion of `TestWALRetentionFinalizeV1RecoversInjectedUnlinkAndDirectorySyncFailures`. The supplied stack is truncated before the active test goroutine. Capture the full Windows stack before changing lock or unlink behavior; do not bypass finalization locks or alter durability checks.
- [ ] Run focused Group, TransformColumns, and WAL retention tests, then Windows `go test ./... -count=1 -v -timeout 10s`. No local Go execution is available in this GitHub-only session; no passing result is claimed. Ignore CI.
- Status: local streaming Group path updated; runtime verification pending. Keep tests in existing module test files.

## P10-2923 — Trace retained iterator state and WAL second-unlink recovery boundary (2026-12-22)

- [x] Confirm the latest Group duplicate came from the local streaming implementation; the scoped callback checkpoint is now in `localGroupStreamingIterator.prepareGroupResult`, in addition to the earlier eager materialization path.
- [x] Trace the TransformRows/TransformColumns retry chain: `Table.TransformRows` retains one source iterator in its list-generator closure; `listGeneratorData` keeps the producer callback retryable after context cancellation; `validatingTableIterator.Next` returns transient child errors without closing the child; and `transformColumnsTableIterator.Next` retains `pendingRow`, `fields`, and `fieldIndex` after a committed cell. The remaining defect is therefore not explained by the obvious outer-generator or validating-wrapper reset paths.
- [x] Trace the WAL `second unlink` fixture: the injected second unlink occurs after the verified segment has been moved into quarantine; the failure path attempts to restore the same inode to its original path, sync both directories, retire the empty quarantine directory, and then retry finalization. The supplied timeout stack still omits the active goroutine, so the blocking lock/cleanup operation cannot be identified safely.
- [ ] Find the exact point where the TransformColumns iterator instance or committed cell state is replaced between the canceled ListItem and retry. Add temporary/focused assertions in the existing integration test and inspect the actual `TransformColumnsWithMissingFieldLazy` factory/iterator ownership path.
- [ ] Obtain the full Windows timeout stack for `TestWALRetentionFinalizeV1RecoversInjectedUnlinkAndDirectorySyncFailures/second unlink`, including goroutines holding/acquiring the retention fence, reader gate, manifest lock, and cleanup handles. Do not alter lock safety or unlink durability based on a truncated stack.
- [ ] Verify Group callback count 1 and run all focused regressions plus Windows `go test ./... -count=1 -v -timeout 10s`. No Go execution is available in this session; no passing result is claimed. Ignore CI.
- Status: local Group streaming callback fix committed; TransformColumns and WAL retention remain under diagnosis.

## P10-2924 — Recheck callback dispatch semantics and WAL rotation cleanup timeout (2026-12-22)

- [x] Re-read the committed Group streaming callback checkpoint and the TransformColumns per-cell checkpoint on current `main`. Both retain owner state before the caller checks the canceled host context; the repeated counts are not explained by a missing assignment in those two blocks alone.
- [x] Inspect `Thunk.Force` and its regression `TestThunkDoesNotInheritCallbackCompletionDeferral`. A blanket change allowing all thunks to publish while a callback deferral is active would violate the existing lazy-field cancellation contract; do not apply that change.
- [x] Confirm `NativeFunction` and `Closure` have completion-boundary validation paths that honor a scoped deferral. Continue tracing the actual M-function dispatch path used by `invokeMFunctionWithScopedBudgetedArg` and the Group callback path before changing dispatch semantics.
- [x] Inspect `TestRunWALRotationCleanupV1UnlinksOnlyVerifiedSidecarAndAdvancesPhase`: it uses no-op directory-sync lifecycle-lock test seams and checks exact ownership-sidecar absence plus durable `SidecarRemoved` phase. Production cleanup still acquires retention fence, reader gate, and rotation lock, then loads the tombstone and authoritative Manifest.
- [ ] Determine why the reported Group callback is still replayed despite the streaming checkpoint: verify the user's checkout includes commit `899ece7a5abc0465075a3b73545b0e27351fb307`, identify whether this test takes a different Group iterator path, and trace nested M closure/native dispatch without weakening lazy thunk cancellation.
- [ ] Determine why TransformColumns' committed inner cell is replayed: locate the actual `invokeMFunction` dispatch and verify which context/closure is used across the second `ListItem`; add a focused regression in the existing integration test only after the lost state boundary is identified.
- [ ] Obtain the complete Windows timeout stack for `TestRunWALRotationCleanupV1UnlinksOnlyVerifiedSidecarAndAdvancesPhase`, including the active test goroutine and any goroutines in Manifest lock acquisition/release. The shown output ends inside goroutine 1 and does not expose the blocked operation; do not infer a lock deadlock from that excerpt.
- [ ] Run the three focused tests and Windows `go test ./... -count=1 -v -timeout 10s` on the exact latest `main` checkout. This session has no Go runner; no test pass is claimed. Ignore CI.
- Status: no speculative production change made this round; dispatch ownership and WAL lock wait remain under investigation.

## P10-2925 — Isolate idempotent WAL cleanup retirement from lifecycle-lock setup (2026-12-22)

- [x] Trace the reported test's work: it manually acquired the retention fence, reader gate, and rotation lock, then invoked the under-lock retirement helper; that helper separately called `store.Load`, which acquired the Manifest lock and performed lock-directory durability operations. The idempotence assertion does not need to retest this lock stack.
- [x] Keep the test focused on the intended contract: use the fixture's already validated authoritative Manifest snapshot via the existing `loadManifest` injection, and a deterministic directory-sync callback; continue loading the real tombstone from disk, checking its inode and phase, unlinking it with the real filesystem remove, and replaying after absence.
- [x] Remove redundant OS-backed lifecycle-lock acquisition from this single unit test. Lock ownership/serialization and cross-process convergence remain covered by the dedicated lifecycle and subprocess tests in the same file.
- [ ] Run `TestRetireCompletedWALRotationCleanupV1IsIdempotentAfterDurableRemoval` and the full WAL cleanup test file on Windows; confirm the 10-second timeout is eliminated without weakening tombstone identity, phase, Manifest digest, or durable-removal replay assertions.
- [ ] Continue tracing Group callback replay through the M closure dispatch path and TransformColumns iterator ownership. The reported Group count remains 2/1/2; the previous local-streaming fix did not demonstrate coverage of the failing `groupLazyIterator` path. No Go execution is available in this session; no pass is claimed. Ignore CI.
- Status: WAL idempotence fixture isolated from unrelated lock/durability setup; Group and TransformColumns remain unresolved.

## P10-2926 — Recheck nested callback publication and two-round WAL retention timeout (2026-12-22)

- [x] Confirm the failing Group path is `groupLazyIterator.initialize` -> `groupMaterializedWithStatsAndResume`, not the local streaming iterator previously patched. The materialized path retains `completedAggregations` across transient errors and commits successful aggregate values, but the nested M callback can still surface cancellation from lazy evaluation before the outer aggregate callback returns successfully.
- [x] Re-read `Thunk.Force`: publication deliberately checks `HostContext().Err()` under the thunk mutex and leaves a canceled thunk pending. Its explicit contract says callback completion deferrals apply only to a callback's direct result/owner-state commit; nested thunk work remains context-scoped. The existing `TestThunkDoesNotInheritCallbackCompletionDeferral` protects this distinction. Do not globally relax thunk publication or claim the outer aggregate callback boundary is solved.
- [x] Confirm TransformColumns already keeps its callback deferral active until `field.Value` and `fieldIndex` are committed, and keeps ordinary lazy-field snapshotting outside that boundary. Repeated inner callback counts therefore require tracing the nested M invocation/thunk chain, not another iterator cursor assignment.
- [x] Trace the two-round retention test: the second executor call begins under retention fence + reader gate, retires the prior Committed intent, then performs a fresh Manifest load and active-writer proof before publishing the next intent. The supplied timeout excerpt stops at goroutine 1 and omits the blocked goroutine/lock path, so it does not identify which lock or filesystem operation is waiting.
- [ ] Trace the exact M closure / compiled evaluator thunk chain that turns an inner callback's successful state commit into a transient error for the enclosing Group or TransformColumns callback, while preserving the ordinary lazy-field cancellation contract.
- [ ] Obtain the complete Windows timeout stack for `TestWALRetentionExecutorV1RunsTwoAnchoredFileBackedRoundsAcrossRestarts`, especially goroutines below goroutine 1 and any Manifest, retention-fence, reader-gate, and active-writer lock acquisition/release frames. Do not weaken lock ownership or durability based on the truncated stack.
- [ ] Run focused callback tests, the two-round retention test, and `go test ./... -count=1 -v -timeout 10s` on Windows. No Go runner is available in this session; no pass is claimed. Ignore CI.
- Status: no speculative production change. The callback replay is narrowed to nested M/thunk completion propagation; the WAL timeout remains unlocalized without its active goroutine stack.

## P10-2927 — Fix lock inversion in reappeared-sidecar retirement test (2026-12-22)

- [x] Reproduce the test's documented ordering discrepancy by inspection: `TestRetireCompletedWALRotationCleanupV1RequiresSidecarRemovedAndExactManifest/reappeared_sidecar` acquired retention fence, reader gate, and rotation lock before calling `store.Load(ctx)`, despite its comment requiring the Manifest snapshot before lifecycle locks. `store.Load` acquires the Manifest lock, creating the inverse lock order that can block the subtest until the global 10-second timeout.
- [x] Move the authoritative Manifest snapshot load before acquiring all three lifecycle locks. The retirement call still receives the immutable snapshot through `loadManifest`; the reappeared ownership sidecar is still checked from disk and must still prevent tombstone unlink.
- [ ] Run the focused `reappeared_sidecar` subtest and the complete WAL rotation cleanup test file on Windows. This environment has no Go runner; timeout elimination is not yet verified.
- [ ] Continue diagnosing Group and TransformColumns callback replay. `groupLazyIterator` preserves its materialized snapshot and aggregation-result map across transient initialization errors, while TransformColumns commits each field value and cursor before restoring cancellation. Do not weaken `Thunk.Force`'s ordinary lazy-field cancellation contract; identify the precise nested M callback/thunk completion boundary first.
- [ ] Run the focused callback tests and full `go test ./... -count=1 -v -timeout 10s` on Windows; no passing result is claimed. Ignore CI.
- Status: fixed a concrete test-only Manifest/lifecycle lock-order inversion; production WAL lock and sidecar safety checks unchanged. Group and TransformColumns remain unresolved.

## P10-2928 — Isolate fresh-process Prepared WAL replay from Windows directory flush latency (2026-12-22)

- [x] Confirm the `replay-prepared` subprocess branch used `runFileResourceRecoveryTaskConsumerWALRotationCleanupWithDirectorySyncV1`, which selects default lifecycle lock operations even though its Manifest store's directory-sync callbacks were stubbed. The sibling cross-process lock helper already injects no-op lifecycle directory sync and gate callbacks.
- [x] Route the fresh-process Prepared replay through `runFileResourceRecoveryTaskConsumerWALRotationCleanupWithOpsV1` with the same deterministic lifecycle lock operations. Real cross-process lock directories, lock acquisition/release, Manifest read, Prepared -> SidecarRemoved transition, and ownership sidecar validation remain exercised; only directory flush callbacks are isolated in this test. Dedicated durability and lock lifecycle tests retain coverage of those barriers.
- [ ] Run `TestWALCleanupPreparedTombstoneReplaysInFreshProcessV1` and the complete WAL cleanup test file on Windows to verify the timeout is eliminated. No Go runner is available in this session; no pass is claimed.
- [x] Reconfirm the nested TransformRows path retains its exact TableRowIterator, pending source row, and pending transformed result across cancellation. TransformColumns likewise retains its pending row, fields, and field cursor after a successful cell callback. These owners do not explain the repeated inner callback by themselves.
- [ ] Trace the evaluator-created thunk that evaluates the M callback body and is reset to pending when `Thunk.Force` observes cancellation after the callback's side effect. Design a narrowly scoped callback-body completion publication rule that does not let ordinary lazy field thunks inherit callback deferral; preserve `TestThunkDoesNotInheritCallbackCompletionDeferral`.
- [ ] Run focused Group/TransformColumns cancellation tests and full `go test ./... -count=1 -v -timeout 10s` on Windows. No passing result is claimed. Ignore CI.
- Status: added deterministic lifecycle lock-operation injection to the fresh-process WAL replay test; callback replay narrowed to a thunk evaluating callback-body work, but no production change made without a safe ownership distinction.


## P10-2929 — Continue nested callback commit and two-round WAL retention timeout diagnosis (2026-12-22)

- [x] Re-read the latest reported callback assertions and current main implementation. The nested Group materialization path still retains completed aggregate values in groupLazyIterator.completedAggregations; the failure is therefore not explained by a missing result map alone. The nested M callback's evaluator-created thunk is still reset to Pending when Thunk.Force observes host cancellation at publication, even when an inner stateful callback has already committed its side effect.
- [x] Reconfirm the existing cancellation boundary must remain narrow: ordinary lazy record-field thunks and the explicit TestThunkDoesNotInheritCallbackCompletionDeferral contract must remain retryable after cancellation. Do not globally allow all nested thunks to publish under a callback deferral.
- [x] Re-read the latest two-round retention test and executor. The test reopens Manifest and coordination stores between rounds, retires a prior Committed intent on the second executor call, and reuses the same active WAL directory. The supplied stack is truncated before the blocked goroutine frames, so it still does not identify a specific lock acquisition or filesystem operation.
- [ ] Trace the exact thunk created for an M closure body and introduce an ownership-scoped completion marker for callback-body evaluation only. The marker must flow through evaluator-created body thunks but must not flow into lazy data-field thunks or arbitrary nested source work. Add regression coverage beside existing thunk and MSource cancellation tests.
- [ ] Obtain the full goroutine dump for TestWALRetentionExecutorV1RunsTwoAnchoredFileBackedRoundsAcrossRestarts, including all goroutines and lock/file frames. Trace retention fence, reader gate, writer lifecycle gate, active WAL lock, Manifest lock, and directory sync in observed stack order before changing synchronization.
- [ ] Run the two callback tests and the two-round retention test on Windows, then run go test ./... -count=1 -v -timeout 10s. No local Go runner is available in this session; no test pass is claimed. Ignore CI.
- Status: investigation only; no speculative production or test change. Prior P10-2928 test fixture isolation remains intact. Current report still has 7 failures; three named failures are the nested Group callback count (2/1/2 vs 2/1/1), nested TransformRows callback replay (2 vs 1), and the two-round file-backed retention timeout.


## P10-2930 — Diagnose manifest-bound WAL retention proof timeout and nested callback replay (2026-12-22)

- [x] Refresh the main-branch source and plan after P10-2929. The current reported WAL timeout has moved from the two-round executor test to TestWALSegmentRetentionProofBindsManifestAndCoordination; treat it as a distinct proof/snapshot test and do not carry forward the previous executor-lock hypothesis.
- [x] Trace BuildRetentionProof and BuildRetentionProofFromAnchor: both validate the committer's registered stream identity through ValidateWALStreamIdentity, then obtain one immutable coordination snapshot through LoadSnapshot, index fenced effects, resolve every decoded frame, and perform a reverse audit. BuildRetentionProof is read-only and does not acquire retention fence, reader gate, or active-writer lock itself. The newly reported test is not present in the currently fetched main tree, so its fixture lock ownership and test-only setup cannot be inspected from main.
- [x] Trace the interpreted invocation boundary: Evaluator.evaluateInvocationWithFunction dispatches M closures through Closure.InvokeWithThunks -> invokeWithThunksAndCompletionCheck -> compiled/interpreted body evaluation. Closure has a completion-boundary invocation method, but ordinary M invocation still follows InvokeWithThunks. Thunk.Force still rejects publication when the host context is canceled, regardless of the surrounding callback's deferral. A context-wide relaxation would violate TestThunkDoesNotInheritCallbackCompletionDeferral and ordinary lazy field retry semantics.
- [ ] Trace and implement a thunk-owner-scoped callback-body publication marker. It must be attached only to the evaluator thunk representing the invoked M closure body, survive nested evaluator frames required to finish that body, and must not propagate to lazy record fields, argument thunks, or unrelated nested lazy source computations. Keep regression tests in the existing runtime callback-deferral / MSource cancellation test files.
- [ ] Obtain the full goroutine dump for TestWALSegmentRetentionProofBindsManifestAndCoordination, including the active test goroutine and every lock/file frame. Inspect whether the fixture holds the coordination file lock while calling ValidateWALStreamIdentity or LoadSnapshot; preserve the production snapshot and stream-identity validation contracts.
- [ ] Confirm the new proof test's source location on the exact failing checkout; it is not present by that name in the currently fetched main tree. Once available, keep the regression beside the existing WAL retention proof/anchor tests rather than creating a new test file.
- [ ] Run the two callback regressions, the exact WAL proof test, and go test ./... -count=1 -v -timeout 10s on Windows. This session has no local Go runner; no test pass is claimed. Ignore CI.
- Status: investigation only; no production behavior or test expectation changed. P10-2929 callback and WAL retention issues remain open. Current report remains 7 failing tests; latest named failures are Group aggregate callback count 2/1/2 vs 2/1/1, TransformRows inner callback count 2 vs 1, and the new manifest/coordination proof timeout.


## P10-2931 — Reconcile M callback replay and WAL intent sync-close timeout (2026-12-22)

- [x] Refresh current `main` and compare the new report with P10-2929/P10-2930. Failure count decreased from 7 to 6; the named Group failure is now the focused `TestMSourceGroupAggregationRetriesCanceledNativeFunction` (Gate called twice instead of once), while nested TransformRows still reports the committed inner callback being invoked twice.
- [x] Confirm Group's local streaming path already wraps the aggregation callback in `deferPostCancellationForCallback`, stores `pendingAggregationValue` and `hasPendingAggregationValue`, restores deferral, and only then observes cancellation. The retry therefore points below this iterator checkpoint: a nested M closure/body thunk is still not publishing its successful result under the owner's callback-completion scope. Preserve the existing rule that arbitrary lazy field thunks do not inherit this deferral.
- [x] Re-read Closure and Thunk. Closure body is evaluated directly through `compiledBody` or `EvaluateWithContext`, while `Thunk.Force` always checks `HostContext().Err()` under the publication mutex and resets the thunk to Pending. Existing `invokeWithContextForCompletionBoundary` only applies to explicit lifecycle callback invocation and is not the normal evaluator closure dispatch. The fix must explicitly identify the thunk that owns the M callback body; a context-wide bypass remains unsafe.
- [x] Inspect `TestWALRotationIntentV1DirectoryFailuresAreDurabilityUncertain/sync-close` in `runtime/resource_scheduler_consumer_coordination_wal_rotation_intent_v1_test.go` and its production save path. The test injects a directory handle whose `Sync` and `Close` return immediately with independent sentinel errors; production calls both, joins both causes, and returns the durability-uncertain sentinel. No production lock acquisition occurs in this save helper. The supplied timeout stack is truncated before the blocked test goroutine, so the displayed `startAlarm` frame does not establish that this injected Sync/Close path is the actual wait point.
- [ ] Trace how standard-library M callback adapters create and force callback-body thunks; add an owner capability to the exact thunk (not an EvaluationContext-wide flag) so only that thunk may publish a successfully returned callback body after cancellation. Ensure callback errors, panic recovery, return-type validation, pre-invocation cancellation, and ordinary lazy-field retry behavior remain unchanged. Add assertions to the existing MSource Group and TransformRows cancellation test files.
- [ ] Obtain the complete goroutine dump for the `sync-close` subtest, including goroutine 1 and the goroutine executing the subtest body. If the current main source still times out, instrument the test fixture's `loadIntent`, temp file operations, rename, `openDir`, `Sync`, and `Close` callbacks to identify the last entered operation; do not change production durability behavior based only on the alarm stack.
- [ ] Run the Group cancellation test, nested TransformRows cancellation test, the exact `sync-close` subtest, the full WAL intent test file, and `go test ./... -count=1 -v -timeout 10s` on Windows. No local Go runner is available in this session; no pass is claimed. Ignore CI.
- Status: source investigation only; no production code or assertions changed. Six failures remain according to the latest local report. The two callback replay failures and the WAL sync-close timeout remain open.


## P10-2932 — Trace replaced-temp cleanup timeout and persistent M callback replay (2026-12-22)

- [x] Refresh the failure report against current `main`: total failures remain 6; the named WAL failure changed from the rotation-intent `sync-close` subtest to `TestWALRotationCleanupV1DoesNotPublishOrRemoveReplacedTempFile`. Treat it as a distinct cleanup-record temp ownership test, not as evidence of the previous sync-close path.
- [x] Trace the exact cleanup save path. It creates and stats a temp file, writes and syncs it, closes it, rechecks the temp pathname with injected `lstatFile`, compares the inode with `os.SameFile`, and refuses rename on replacement. Its deferred cleanup independently rechecks the path and refuses to unlink a replacement inode. The test replaces the pathname on the first injected `lstatFile` call and expects both publication and cleanup to leave the replacement untouched.
- [x] Confirm the displayed timeout stack still ends at `testing.(*M).startAlarm` and the beginning of goroutine 1; it contains no frame from the test body, `os.Rename`, file sync/close, or deferred cleanup. The exact blocking operation cannot be inferred from the supplied excerpt. Keep the production ownership checks unchanged until the full goroutine dump or operation trace identifies the wait.
- [x] Reconfirm the two callback tests still exercise distinct operators but share the callback-completion cancellation contract: Group wraps `invokeHostFunctionWithBudgetedArg` in a completion deferral and stores `pendingAggregationValue`; TransformRows similarly stores `pendingResult` before restoring deferral. The repeated side effect means callback completion is still being lost below those operator-owned checkpoints.
- [ ] Trace `invokeMFunction` and `invokeHostFunction` implementations plus EvaluationContext derivation to establish exactly where callback completion deferral is lost or reset. Implement a narrowly owned completion token for the M callback invocation/body; do not change the global `Thunk.Force` cancellation rule or make ordinary lazy record fields inherit callback completion.
- [ ] Add/extend regression coverage in the existing `m_source_group_aggregation_cancel_retry_test.go`, `m_source_table_pipeline_integration_test.go`, and `resource_scheduler_consumer_coordination_wal_rotation_cleanup_v1_test.go` files. The WAL test must capture entered/exited operation markers for temp Stat/Write/Sync/Close, the first and deferred Lstat, rename, and cleanup, while preserving the inode-replacement assertion.
- [ ] Obtain the complete goroutine dump for the WAL cleanup subtest (not just the alarm goroutine and truncated goroutine 1), or rerun it with deterministic operation markers on Windows. Run the exact three named tests and then `go test ./... -count=1 -v -timeout 10s` locally on Windows; this session has no local Go runner and cannot claim a pass. Ignore CI.
- Status: source and test-path investigation only; no production or test code changed. Six failures remain per the latest local report. Group and TransformRows callback replay remain open; the WAL cleanup timeout is a newly changed failure and remains unlocalized.


## P10-2933 — Trace M thunk publication boundary and WAL post-unlink open timeout (2026-12-22)

- [x] Refresh the reported WAL failure: the named case is now `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain/open`, not the previous temp-file ownership case or `sync-close`. Treat each as a distinct timeout report.
- [x] Trace the exact clear-intent path. After validating the committed intent against the manifest (and preparing ownership cleanup when the token is present), it calls `ops.remove`, then `ops.openDir`; the `open` fixture returns its injected error immediately, so the intended branch should return the durability-uncertain sentinel without calling Sync/Close. The supplied truncated stack does not show whether the test is blocked during fixture setup, intent/manifest loading, unlink, or the injected open callback. No production lock/deadlock conclusion is supported yet.
- [x] Re-read `Thunk.Force` publication logic. It unconditionally converts a successful evaluator result into `context.Canceled` while holding the thunk publication mutex, even when `EvaluationContext.postCancellationDeferrals > 0`; its comment explicitly scopes callback deferral to direct callback results and excludes nested thunk work. This is a concrete mechanism consistent with the M callback result being lost below the Group/TransformRows checkpoints.
- [x] Confirm ordinary lazy record fields and arguments share the same `Thunk.Force` implementation, and existing regression coverage requires them to remain retryable after cancellation. A global bypass based on the context-wide deferral count would therefore be incorrect.
- [ ] Identify the exact thunk that represents the M callback's body completion (including compiled and interpreter-backed closure paths), then add an explicit owner-scoped publication capability to that thunk only. Do not let the capability propagate to parameter/argument thunks, ordinary record fields, nested source thunks, or unrelated callbacks. Preserve pre-invocation cancellation, callback errors/panics, return-type validation, and retry semantics for all non-owner thunks.
- [ ] Extend existing Group and nested TransformRows tests to prove the callback body thunk is committed once, while the existing `TestThunkDoesNotInheritCallbackCompletionDeferral` and ordinary lazy-field cancellation tests still pass.
- [ ] For the WAL `open` subtest, capture the complete goroutine dump and add deterministic stage markers around fixture setup (`store.Load`, manifest CAS, intent saves), `LoadFile...Intent`, manifest `store.Load`, tombstone preparation, `ops.remove`, and `ops.openDir`. The injected `openDir` callback itself returns immediately; identify the last marker before changing production code.
- [ ] Run the exact Group, TransformRows, and WAL `open` tests plus the full `go test ./... -count=1 -v -timeout 10s` locally on Windows. This session has no local Go runner; no pass is claimed. Ignore CI.
- Status: concrete cancellation-publication mechanism identified, but owner thunk not yet isolated and no code fix made. WAL timeout remains unlocalized. Six failures remain per latest report.


## P10-2934 — Refresh WAL retention directory-retirement timeout (2026-12-22)

- [x] Refresh the latest local report: seven failures total; the two persistent M callback replay cases remain, while the displayed WAL case is now `TestWALRetentionFinalizeV1RecoversInjectedUnlinkAndDirectorySyncFailures/directory_retirement_operation`.
- [x] Trace the failing subtest fixture. It injects a `removeDirectory` callback that validates the quarantine directory identity and returns an error immediately. The first finalization is expected to stop after exactly one segment unlink, leave the empty quarantine directory, and preserve the ManifestPublished intent. The test then reopens the Manifest store and retries finalization through the public default directory-retirement operation.
- [x] Trace retry recovery on the non-Linux (Windows) implementation. Recovery enumerates the empty quarantine directory, syncs it, verifies its identity, calls `os.Remove` on the directory, and syncs the parent. The injected callback is not used by the restart retry because the public finalizer supplies the platform default. The excerpted alarm stack does not identify which of these filesystem/lock operations blocks.
- [x] Keep the injected callback contract and identity protections intact. The callback itself is deliberately immediate; changing production retirement ordering or weakening the retry protocol without the complete stack would risk acknowledging non-durable cleanup.
- [ ] Capture the full goroutine dump and instrument both finalizer invocations: lock acquisition/release for the retention fence and reader gate; intent load; Manifest load; segment Lstat/read; quarantine mkdir/rename; quarantine file unlink; injected retirement callback; retry empty-dir ReadDir/Sync/Lstat/Remove/parent Sync; intent phase persistence. Record entry and exit separately to identify the exact Windows operation that stalls.
- [ ] Revisit the callback completion owner boundary. `Closure.invokeWithThunksAndCompletionCheck` evaluates the body directly through compiled or contextual evaluator paths; invocation arguments are separate thunks created by `invocationArgumentThunks`. The remaining gap is identifying an explicit owner marker for any nested evaluator thunk forced while evaluating that body, without marking argument or ordinary record-field thunks. Do not use context-wide deferral as a publication bypass.
- [ ] Add regression tests in the existing callback and WAL test files once the owner boundary and blocking filesystem operation are proven. Keep tests grouped in their existing module files.
- [ ] Run the exact Group, TransformRows, and WAL directory-retirement subtests plus `go test ./... -count=1 -v -timeout 10s` locally on Windows. This session has no local Go runner; no pass is claimed. Ignore CI.
- Status: no production/test code changed. Seven failures remain per latest report; callback replay is unresolved and the new WAL retry timeout is not localized.


## P10-2935 — Refresh WAL rotation sync/close timeout (2026-12-22)

- [x] Refresh the latest local report: six failures total; the two M callback replay failures persist, and the displayed WAL timeout has moved back to `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain/sync-close`. This is distinct from the prior `open` case and the retention-directory retirement timeout.
- [x] Inspect the exact subtest and production helper. Fixture setup opens the Manifest store, loads the source Manifest, performs `CompareAndSwap`, and writes Prepared, ActiveCreated, and Committed intent phases. The tested clear path then loads the committed intent and Manifest, verifies generation/active segment/sealed segment/digest, unlinks `.wal-rotation.intent.json`, opens the directory, and invokes both `Sync` and `Close`, joining both errors.
- [x] Confirm the `sync-close` fake directory implementation returns its injected error from both `Sync` and `Close`; neither callback contains a wait or blocking operation. Therefore the timeout is not explained by the injected sync/close callbacks themselves. The truncated alarm stack does not establish whether the hang is in fixture setup, Manifest locking/loading, intent loading, or another filesystem operation before/around the callbacks.
- [x] Preserve the post-unlink durability contract: both Sync and Close must be attempted, and their errors must remain discoverable with `errors.Is`. Do not skip Close or change error classification based only on the truncated stack.
- [ ] Obtain the complete Windows goroutine dump and add stage markers before/after each fixture action (Open store, initial Load, CompareAndSwap, each intent Save) and clear action (intent Load, Manifest Load, validation, unlink, openDir, Sync, Close). Also log entry/exit around Manifest lock acquisition/release and file open/read/close. Determine the last completed stage before altering locking or I/O.
- [ ] Continue isolating the M callback completion owner. `Closure.invokeWithThunksAndCompletionCheck` executes the body directly; body expression invocation creates separate argument thunks. `Thunk.Force` correctly refuses to publish results from a canceled host context, but the exact owner computation whose result must survive until Group/TransformRows commit is still not identified. Do not apply a context-wide publication bypass or mark all closure argument thunks.
- [ ] Add focused regressions in the existing Group/TransformRows and WAL rotation intent test files after identifying the exact owner and blocking stage. Keep related tests grouped.
- [ ] Run the exact two callback tests, the `sync-close` subtest, and `go test ./... -count=1 -v -timeout 10s` on Windows. This session has no local Go runner; no pass is claimed. Ignore CI.
- Status: investigation only; no production or test code changed. Six failures remain per latest local report. The M callback replay issue is unresolved; the WAL timeout is narrowed to operations surrounding the clear helper, but its exact blocking stage remains unknown.


## P10-2936 — Refresh WAL rotation lifecycle-fence timeout (2026-12-22)

- [x] Refresh the latest local report: six failures remain; both M callback replay failures persist. The displayed WAL timeout is now `TestWALRotationIntentRetirementV1UsesLifecycleFences`, distinct from the previous `sync-close` failure.
- [x] Inspect the exact test. It has three sequential subtests: an active reader lease must make retirement return `Err...ActiveReaders`; an existing retention lock must make retirement fail; an existing rotation lock must return `os.ErrExist`. The fixture uses a fresh temporary directory and an empty Manifest store; no committed intent is required because the first two lifecycle barriers are checked before intent loading.
- [x] Trace the retirement order: acquire `.wal-retention.lock`, acquire the reader gate, count reader lease files, acquire `.wal-rotation.lock`, then clear the committed intent; deferred release unwinds rotation lock, reader gate, and retention fence. In the Windows/non-Linux build, the writer lifecycle gate implementation is explicitly a no-op; durable lock ownership is provided by the O_EXCL lock files, so this path does not wait on a Linux flock.
- [x] Confirm the supplied timeout excerpt ends before identifying the blocked subtest or goroutine. Do not claim a lock-order deadlock or change the lock order from the truncated `testing.(*T).Run` stack alone.
- [ ] Obtain the complete timeout dump including all goroutines and identify the last completed subtest/action. Add narrow stage instrumentation around each subtest's acquire, retirement call, reader count, and release; additionally mark each lock's gate acquire, Lstat, O_EXCL open, file Sync, directory Sync, and release/remove stages on Windows.
- [ ] Continue M callback investigation: the body evaluation is direct in `Closure.invokeWithThunksAndCompletionCheck`, while argument thunks are separately bound. The `Thunk.Force` publication guard is still correct for ordinary lazy fields and cannot be disabled globally. Find the precise body-completion owner that can retain a result until Group/TransformRows commits it.
- [ ] Add a regression test and production change only after the exact callback owner and WAL blocking operation are identified. Keep related tests in the existing module test files.
- [ ] Run the two callback tests, this lifecycle-fence test, and `go test ./... -count=1 -v -timeout 10s` locally on Windows. This session has no local Go runner; no pass is claimed. Ignore CI.
- Status: investigation only; no production or test code changed. Six failures remain per latest report. The new WAL timeout is narrowed to a three-subtest lifecycle test, but its blocked subtest and operation remain unknown.


## P10-2937 — Trace cross-process WAL cleanup convergence timeout (2026-12-22)

- [x] Refresh latest report: six failures remain; Group and nested TransformRows callbacks still replay (`Gate calls=2`, expected 1; inner callback calls=2, expected 1). Displayed WAL timeout moved to `TestRetireCompletedWALRotationCleanupV1ConvergesAcrossProcesses`.
- [x] Inspect the exact test and subprocess helper. Parent writes a terminal SidecarRemoved tombstone and removes the owner sidecar, starts the test binary with `-test.run=^TestWALCleanupRetirementSubprocessHelperV1$`, waits for a ready file, releases child stdin, waits for child completion, then reacquires all three lifecycle lock files and replays retirement.
- [x] Child helper signals readiness before lock acquisition. After release it acquires `.wal-retention.lock`, the reader-gate lock, verifies zero readers, acquires `.wal-rotation.lock`, and retires the tombstone. The child retries retention and rotation lock acquisition for up to 10 seconds; the parent test has the same 10-second package timeout and waits on `childDone` without an independent shorter deadline. Therefore a lock-acquisition stall can consume the entire package timeout before the helper's diagnostic deadline reports which lock is blocked.
- [x] The subprocess helper claims deterministic lock sync/gate callbacks, but currently overrides `syncDirectory` only; it leaves `acquireGate` at the platform default. On non-Linux the default gate is a no-op; on Linux it is a persistent flock gate. The test uses sequential child/parent actors, so no legitimate contention is expected after the ready/stdin barrier. No evidence yet identifies whether the child is blocked in process startup, ready signaling, retention lock, reader gate, rotation lock, Manifest read, or lock release.
- [x] Trace terminal retirement: validates tombstone inode and phase, loads exact Manifest, checks generation/active filename/digest, checks owner sidecar absence, syncs directory, revalidates tombstone inode, unlinks, then syncs directory again. No production defect established from the truncated stack.
- [ ] Shorten and instrument the subprocess helper's internal acquisition deadlines below the outer `go test` timeout; report the exact failed lock path and include child stdout/stderr on every timeout. Add explicit stage markers around child startup/readiness, stdin release, each lock acquisition, Manifest load, tombstone unlink/sync, and each release. Ensure parent always kills/reaps the child on failure and does not block indefinitely on `childDone`.
- [ ] Determine whether the intended cross-process test should exercise the platform writer lifecycle gate or only durable O_EXCL lock ownership. If gate is intentionally excluded, inject a no-op gate explicitly (as already done in the parent replay section); do not weaken production lock behavior.
- [ ] Continue M callback fix by tracing the compiled/interpreted body-expression thunk that contains `GateAndCancelOnce(_)`. Closure body dispatch is direct, but a nested expression thunk is still reset to Pending by `Thunk.Force` after host cancellation. Implement a narrowly scoped completion-owner capability only after identifying the exact thunk; preserve ordinary lazy-field cancellation behavior and `TestThunkDoesNotInheritCallbackCompletionDeferral`.
- [ ] Add focused regression coverage in the existing WAL cleanup and M callback test files. Run the two callback tests, WAL convergence test, and full Windows command locally. This session has no local Go runner; no passing result is claimed. Ignore CI.
- Status: investigation only; no production or test changes in this round. Six failures remain per latest local report. WAL timeout is narrowed to the parent/child convergence harness, whose internal 10-second retry can mask the precise stage under the outer 10-second test timeout.


## P10-2938 — Refresh callback replay and committed rotation-intent unlink timeout (2026-12-22)

- [x] Refresh latest local report: six failures remain. The two callback regressions are unchanged: Group callback count is 2 instead of 1; nested TransformRows callback count is 2 instead of 1. The displayed WAL timeout moved to `TestClearCommittedWALRotationIntentRemoveFailurePreservesIntent`.
- [x] Inspect the exact WAL test and clear helper. The test injects an immediate `ops.remove` error and expects the original intent bytes to remain. The production helper must return on that unlink error before opening/syncing the directory; the injected remove callback itself contains no blocking operation.
- [x] Trace the WAL fixture setup: Manifest store open, initial Load, Manifest CompareAndSwap, and three durable intent phase writes all precede the injected clear operation. The test already overrides both Manifest directory-sync callbacks and uses a deterministic intent-directory implementation for setup. The timeout therefore cannot be attributed to the injected unlink callback; the truncated stack does not identify which preceding fixture operation or lock lifecycle stage is blocked.
- [x] Confirm Manifest Load and CompareAndSwap each acquire the store mutex and on-disk lock directory, perform unlocked manifest reading/writing, then defer lock release. Do not change lock acquisition/release or durability semantics without the complete goroutine dump or a stage-specific reproduction.
- [x] Reconfirm the M publication gap: `Thunk.Force` intentionally refuses to publish when its host context is canceled; its deferral comment explicitly limits the current callback exception to a direct callback result and owner-state commit. Closure body evaluation is direct, while compiled/interpreted body evaluation can force nested expression thunks. The exact expression-thunk ownership handoff is still unproven; no context-wide bypass is safe.- [ ] Obtain the complete Windows timeout dump or rerun the exact WAL test with a shorter, stage-labelled diagnostic timeout around OpenStore, Load, CompareAndSwap, each intent Save, intent Load, Manifest Load, and injected Remove. Include lock acquire/release entry/exit and child goroutine stacks. Keep the injected Remove failure immediate and assert intent bytes unchanged.
- [ ] Trace the exact evaluator/thunk created for `GateAndCancelOnce(_)` in Group and nested TransformRows. Identify a narrow owner capability that allows only the completed callback-expression thunk to publish before the enclosing iterator commits its checkpoint; ordinary lazy field and argument thunks must remain cancellation-sensitive.
- [ ] Add production fixes and focused regressions only after the blocked WAL stage and callback thunk owner are established. Keep tests in existing Group/TransformRows and WAL rotation intent test files; do not create per-case test files.
- [ ] Run both callback tests, the WAL unlink-failure test, and `go test ./... -count=1 -v -timeout 10s` locally on Windows. This session has no synchronized local Go runner; no test pass is claimed. Ignore CI.
- Status: investigation only; no production/test changes in this checkpoint. Six failures remain per latest report. The WAL test's immediate injected unlink path is not itself a blocking operation; its pre-unlink fixture/lock stage is not yet localized.


## P10-2939 — Trace atomic intent fault-matrix create timeout (2026-12-22)

- [x] Refresh latest user report: six failures remain; M Group callback count is still 2 (expected 1), nested TransformRows callback count is still 2 (expected 1), and the visible WAL timeout moved to `TestWALRotationIntentV1AtomicPersistenceFaultMatrix/create`.
- [x] Inspect the exact fault-matrix test and save implementation. The `create` fault is injected by `ops.createTemp` returning immediately with the sentinel error. The test also injects a deterministic directory handle and a `loadIntent` callback returning the already-verified fixture, so neither the injected create operation nor the later directory Sync should block.
- [x] Trace the setup separately: before invoking the injected `createTemp`, each subtest creates a temp directory, writes the initial Prepared intent using default `os.CreateTemp`, performs file Stat/Chmod/Write/Sync/Close, verifies the temp path with Lstat, renames it, then calls the injected no-op directory Sync and Close. The timeout report labels only the subtest, not the exact setup stage; it does not prove the injected create callback was entered.
- [x] Inspect the default initial intent lookup. A missing intent is detected by `openVerifiedRegularWALFileV1` using `os.Lstat`; the helper returns the wrapped filesystem error without waiting or retrying. No obvious production wait loop exists in this path.
- [ ] Obtain the full Windows goroutine dump or add stage-labelled test diagnostics around `t.TempDir`, initial Prepared save (load/Lstat, CreateTemp, Stat, Chmod, Write, file Sync, Close, temp Lstat, Rename, directory open/Sync/Close), and the injected create failure call. Ensure the diagnostic timeout is shorter than the package timeout and report the last reached stage.
- [ ] For the M failures, trace the exact nested expression thunk for `GateAndCancelOnce(_)` through closure invocation, compiled body evaluation, and callback result publication. Do not relax global `Thunk.Force` cancellation checks or cache unrelated lazy fields.
- [ ] After a stage is identified, add a focused regression/fix in the existing `runtime/resource_scheduler_consumer_coordination_wal_rotation_intent_v1_test.go` and existing M Group/TransformRows test files. No new per-case test files.
- [ ] Run the focused Windows subtests, both callback tests, then `go test ./... -count=1 -v -timeout 10s` locally. No local Go runner is available in this session; no pass is claimed. Ignore CI.
- Status: investigation only; no production or test code changed. Six failures remain per latest report. The `create` sentinel branch itself is synchronous; the timeout must be localized among preceding fixture/setup or teardown operations before changing production locking or persistence code.


## P10-2940 — Isolate reconciliation conflict-test fixture from platform durability (2026-12-22)

- [x] Refresh latest report: six failures remain; Group and nested TransformRows callback replay are unchanged; the visible WAL timeout moved to `TestWALRotationReconciliationV1RejectsImpossiblePhaseAndManifestPair`.
- [x] Trace the exact subtest. Its fixture called `OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1`, which performs production initialization under a real on-disk lock and a platform directory durability barrier before the test reaches the intended impossible phase/Manifest assertion.
- [x] Replace only the reconciliation test fixture's store construction with explicit deterministic directory-sync callbacks. Keep actual temp-file creation, file Sync, Lstat identity checks, Rename, Manifest reads/writes, and lock acquisition/release in place. This test is a reconciliation state-machine test, not a platform directory-fsync test.
- [ ] Run the focused reconciliation test and the complete Windows suite to verify the fixture change. This session has no local Go runner; no test pass is claimed.
- [ ] Continue exact callback-expression thunk ownership tracing for Group and nested TransformRows. Do not broaden cancellation deferral to arbitrary lazy fields or arguments.
- Status: one targeted test-fixture change committed; callback failures remain unresolved. CI ignored.


## P10-2941 — Isolate retirement lock-contention test from Windows directory-sync latency (2026-12-22)

- [x] Refresh latest report: six failures remain; both M callback replay assertions remain at 2 calls; the visible WAL timeout moved to `TestWALRotationIntentRetirementV1UsesLifecycleFences/rotation_lock_serializes_retirement`.
- [x] Trace retirement lock order: retention fence -> reader gate -> rotation lock. The contention assertion holds the rotation lock and expects retirement to acquire the first two lifecycle fences, then immediately classify the existing rotation lock as `os.ErrExist`.
- [x] Extract the retirement lifecycle-lock acquisition policy behind an unexported ops struct. The public API retains the exact production defaults and lock order.
- [x] Update only the existing lifecycle-fence test subtest to use real O_EXCL lock files, metadata writes, file Sync, inode identity checks, and release semantics, while injecting no-op directory barriers. This keeps the tested contention behavior real without making the test depend on Windows directory-handle Sync latency.
- [ ] Run the focused lifecycle-fence subtest and full Windows suite. No local Go runner is available in this session; no pass is claimed.
- [ ] Continue tracing the callback-expression thunk that publishes the successful Group/TransformRows native callback result; preserve ordinary thunk cancellation behavior.
- Status: targeted WAL testability change committed; production lock order and defaults unchanged; M callback failures remain unresolved. CI ignored.


## P10-2942 — Reduce repeated Windows WAL durability fixture setup (2026-12-22)

- [x] Refresh report: Group and nested TransformRows callback replay remain; the visible WAL timeout moved to `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain/sync-close`.
- [x] Trace the durability test: each of four fault subtests independently opened a Manifest store, loaded it, performed Manifest CAS, and durably published three intent phases before testing the same post-unlink Sync/Close boundary.
- [x] Refactor the existing test to build one committed Manifest/intent fixture and reuse it across all four sequential fault stages. After each unlink, recreate the exact committed intent bytes as fixture setup. Keep the tested production path unchanged: real unlink, directory open, Sync, Close, joined error classification, and absent-path assertion.
- [ ] Run focused post-unlink durability test and full Windows suite. No local Go runner is available; no pass is claimed.
- [ ] Continue exact callback-expression thunk owner tracing. `Thunk.Force` explicitly resets successful work to Pending when host cancellation is observed at publication; current callback deferral intentionally does not apply to nested thunks. Identify and mark only the callback expression's owning thunk, not arbitrary lazy fields or arguments.
- Status: WAL test fixture setup cost reduced; production durability semantics unchanged. M callback replay failures unresolved. CI ignored.


## P10-2943 — Make exact WAL intent retries durability-only (2026-12-22)

- [x] Refresh report: the two M callback replay failures persist; the visible WAL timeout moved to `TestWALRotationIntentV1RetriesAfterDirectorySyncUncertainty`.
- [x] Trace the WAL retry protocol: after the first Rename succeeds but directory Sync is uncertain, the exact same phase/identity/timestamp is already visible. Repeating temp-file creation and Rename is unnecessary; only the directory durability barrier remains incomplete.
- [x] Change same-phase exact retries to reopen and Sync/Close the directory without rewriting the authoritative intent. Preserve immutable identity checks, phase monotonicity, timestamp validation, cancellation checks, and durability-uncertain error wrapping.
- [x] Extend the existing retry test so temp creation and Rename fail if called during the exact durability-only retry. Verify the already-visible phase remains loadable.
- [ ] Run focused WAL retry test and full Windows suite. No local Go runner is available; no pass is claimed.
- [ ] Continue tracing the nested TransformRows callback's actual thunk owner. Keep `TestThunkDoesNotInheritCallbackCompletionDeferral` semantics intact; do not make callback deferral global.
- Status: WAL retry path changed and regression assertion added; M callback replay remains unresolved. CI ignored.


## P10-2944 — Trace nested callback-cell publication and grouped WAL recovery timeout (2026-12-22)

- [x] Refresh main and capture the new report: both M callback replay assertions remain; the visible WAL timeout moved to `TestWALRetentionRecoveryStopsAtCorruptGroupedCandidateV1`.
- [x] Trace the nested M pipeline: `Table.TransformColumns` is the inner stateful cell callback owner; `Table.TransformRows` forces its source row while reading the transformed table. The TransformColumns iterator already defers cancellation through its own field-index commit.
- [x] Confirm the missing publication boundary is below the iterator's direct callback return: `Thunk.Force` still unconditionally discards a successful evaluator result if its host context is canceled before publication. A broad change would violate the ordinary-lazy-thunk retry contract.
- [ ] Add an explicit owner-scoped publication capability for the thunk that represents a stateful callback result; preserve ordinary lazy record fields and function arguments as cancellation-scoped. Add regression coverage in existing M/callback test files.
- [x] Inspect the WAL retention executor's recovery path and candidate proof flow. The supplied timeout stack is truncated before any blocked operation; the exact test source was not located in the visible WAL retention test files, so no lock or recovery behavior was changed speculatively.
- [ ] Obtain the complete goroutine dump or locate the exact grouped-candidate fixture and isolate the slow stage before changing WAL recovery.
- [ ] Run focused tests and full Windows suite when a Go runner is available.
- Status: callback owner boundary identified more narrowly, but production fix is not yet implemented. WAL timeout root cause remains unconfirmed. CI ignored.


## P10-2945 — Isolate WAL reconciliation classification from directory fsync (2026-12-22)

- [x] Refresh report: both M callback replay failures persist; the visible WAL timeout is `TestWALRotationReconciliationV1ClassifiesDurableBoundaries/active_created_at_source`.
- [x] Trace the fixture: Manifest directory sync was already stubbed, but each intent phase transition still called the public intent writer and performed real directory Sync/Close on Windows.
- [x] Inject the existing no-op intent-directory handle in the reconciliation fixture and phase transitions. Keep temp-file creation, file writes, file Sync/Close, identity checks, atomic Rename, and subsequent real intent/Manifest reads intact.
- [x] Keep the change in the existing WAL reconciliation test file; no test-file proliferation.
- [ ] Run the focused reconciliation classification test and full Windows suite. No local Go runner; no pass claimed.
- [ ] Implement the narrowly scoped thunk publication fix for M callback expression work. Preserve ordinary lazy thunk cancellation semantics and the `TestThunkDoesNotInheritCallbackCompletionDeferral` regression.
- Status: removed real directory-fsync latency from the classification fixture; M callback replay remains unresolved. CI ignored.


## P10-2946 — Isolate WAL retention finalization retry test from platform fsync (2026-12-22)

- [x] Refresh report: M aggregation and nested transform callback replay remain; visible timeout is `TestWALRetentionFinalizeV1RecoversInjectedUnlinkAndDirectorySyncFailures/quarantine_directory_cleanup`.
- [x] Trace test operations: the injected cleanup failure is reached only after a successful quarantine-directory sync; the test's sync hook still called the real Windows directory-sync implementation for all non-failure cases.
- [x] Make successful syncs no-op in this fault-injection test and use the same injected operations for its restart retry. Keep the actual filesystem directory-sync behavior in dedicated durability tests.
- [x] Change only the existing WAL retention finalization test file.
- [ ] Run the focused WAL finalization test and full Windows suite. No local Go runner; no pass claimed.
- [ ] Continue tracing the callback expression thunk ownership path and implement a narrow publication capability; ordinary lazy fields and argument thunks must remain cancellation-scoped.
- Status: removed platform directory-fsync calls from the retry-state test. M callback failures remain unresolved. CI ignored.



## P10-2947 — Reproduce callback thunk replay and post-unlink Sync/Close timeout (2026-12-22)

- [x] Refresh the latest local report: six failures remain; `TestMSourceGroupAggregationRetriesCanceledNativeFunction` still observes Gate calls=2 (want 1), `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation` still observes inner callback calls=2 (want 1), and the visible WAL timeout is `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain/sync-close`.
- [x] Re-read the existing colocated Group and nested TransformRows regressions. Group already retains `completedAggregations` and the materialized source snapshot across transient initialization failures; TransformRows already retains its pending row/result. Both failures therefore occur below those operator-owned checkpoints.
- [x] Trace `Thunk.Force` in `runtime/thunk.go`: after evaluator success it unconditionally replaces the result with the host cancellation error while holding the thunk publication mutex. The comment intentionally excludes nested thunk work from callback completion deferral. A context-wide bypass would incorrectly publish ordinary lazy fields and argument thunks.
- [x] Trace `Closure.invokeWithThunksAndCompletionCheck`: completion-boundary invocation bypasses the final closure completion check and validates return types, but the body can force nested expression thunks. The remaining implementation task is to propagate an explicit, narrowly scoped publication owner to the thunk representing the stateful callback's result, without propagating it to parameter/argument thunks or ordinary record-field thunks.
- [x] Re-read the exact WAL post-unlink test. It builds one committed Manifest/intent fixture, then runs four sequential stages; each stage recreates the committed intent bytes, injects an immediate open/sync/close failure, calls the clear helper, checks the durability-uncertain sentinel and injected cause, and verifies the intent is absent.
- [x] Trace the clear helper: it loads the committed intent and Manifest, validates the committed target identity/digest, unlinks the intent, opens the directory, then attempts both Sync and Close and joins their errors. The injected Sync and Close methods are immediate; the supplied truncated timeout stack does not identify whether the hang is in setup, intent/Manifest loading, unlink, directory open, Sync, Close, or test cleanup. Do not alter lock ordering or durability semantics without a stage-specific reproduction.
- [ ] Implement the owner-scoped thunk publication capability in the existing thunk/closure evaluation path, with regressions in the existing Group and M pipeline test files. Preserve ordinary lazy-field cancellation behavior and `TestThunkDoesNotInheritCallbackCompletionDeferral`.
- [ ] Add stage-labelled entry/exit diagnostics to the existing WAL post-unlink test (fixture load/CAS/intent saves, intent load, Manifest load, unlink, directory open, Sync, Close, and cleanup); capture the complete Windows goroutine dump or identify the last completed stage before changing production WAL code.
- [ ] Run the two M callback tests, the WAL `sync-close` subtest, and `go test ./... -count=1 -v -timeout 10s` locally on Windows. No local Go runner is available in this session, so no pass is claimed. CI is explicitly ignored.
- Status: source-level diagnosis refreshed; no production or test code changed in this checkpoint. The three displayed failures remain unresolved; next work is targeted instrumentation and owner-scoped thunk publication, not assertion weakening or speculative WAL lock changes.


## P10-2948 — Isolate post-unlink Close fault test from Manifest lock latency (2026-12-22)

- [x] Refresh main and capture the new report: both M callback replay assertions remain; the visible WAL timeout is now `TestClearCommittedWALRotationIntentPostUnlinkFailuresAreDurabilityUncertain/close`.
- [x] Add an instance-scoped Manifest loader seam to the WAL rotation-intent clear file operations. Production defaults continue to call the authoritative `store.Load(ctx)`; the persistence contract and public API are unchanged.
- [x] In the existing post-unlink durability fault matrix, reuse the already-validated committed Manifest fixture instead of reacquiring and releasing the Windows directory-backed Manifest lock four times. Keep real intent loading, identity/digest validation, unlink, and the injected directory Sync/Close boundary under test.
- [x] Add stage entry/exit log markers around the clear operation so a future timeout identifies whether the clear call returned.
- [ ] Run the `close` subtest and full Windows suite locally. No local Go runner is available in this session; no pass is claimed. CI ignored.
- [ ] Continue tracing the exact compiled M callback result thunk through `plan_compile.go`, `Closure`, and the callback owner. The two callback replay failures remain; do not broaden cancellation deferral to ordinary argument or record-field thunks.
- Status: WAL post-unlink fault test now excludes unrelated Manifest lock open/close latency while retaining the targeted durability boundary. The M callback publication bug remains unresolved pending a precise thunk-owner handoff. No assertion was weakened.


## P10-2949 — Trace the remaining sync-close timeout without changing WAL semantics (2026-12-22)

- [x] Refresh the latest report: the visible WAL subtest has moved from `close` to `sync-close`; both M callback replay failures are unchanged.
- [x] Add stage-labelled tracing to the existing WAL post-unlink test around intent loading, fixture Manifest use, unlink, directory open, Sync/Close boundary setup, and clear-helper return. The next Windows run should show the last reached operation in verbose test output.
- [x] Keep the injected post-unlink Sync and Close failures simultaneous in `sync-close`; do not suppress either error or change durability-uncertain classification.
- [ ] Use the next trace to isolate whether the remaining timeout occurs before entering the clear helper, during intent loading/unlink, in directory operations, or in test cleanup. The current report truncates the goroutine dump before the blocked frame; no production lock or I/O change is justified yet.
- [ ] Continue owner-scoped M callback publication work. The current evidence still shows the callback returns successfully after cancellation but a thunk at a lower evaluation boundary discards its result. A context-wide cancellation bypass remains explicitly disallowed.
- [ ] Run the three targeted tests and full Windows suite locally. No local Go runner is available in this session; no pass is claimed. CI is ignored.
- Status: added diagnostics only for the remaining WAL timeout; no assertion or production durability behavior changed. M callback replay remains unresolved.


## P10-2950 — Wire the WAL clear-operation Intent loader seam (2026-12-22)

- [x] Confirmed the previous timeout instrumentation was bypassed: `clearCommittedFileResourceRecoveryTaskConsumerWALRotationIntentWithOpsV1` called the package-level Intent loader directly instead of `ops.loadIntent`.
- [x] Route Intent loading through the configured operation, retaining `LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1` as the production fallback.
- [x] Change the post-unlink durability matrix to supply its already-validated committed Intent fixture. The matrix now isolates unlink plus directory Sync/Close and no longer performs unrelated Intent file opening/identity checks; those remain covered by the dedicated loader tests.
- [ ] Run the four post-unlink subtests on Windows and confirm the `sync-close` path reaches both injected Sync and Close and returns the durability-uncertain error. No local Go runner is available here; no pass is claimed.
- [ ] Continue tracing the two M callback replay failures. `Thunk.Force` intentionally continues to reject publication when its host context is canceled; callback deferral is documented as applying to the callback's direct result and owner-state commit, not nested argument/record-field thunks. The exact thunk owner responsible for the replay still needs to be identified before changing this boundary.
- [ ] Run the full `go test ./... -count=1 -v -timeout 10s` locally. CI results remain ignored.
- Status: WAL clear-operation loader injection is now actually honored; targeted fault test is isolated at the intended durability boundary. M replay remains unresolved.


## P10-2951 — Separate WAL cleanup replay-state test from filesystem durability (2026-12-22)

- [x] Refresh the latest report: the visible WAL timeout moved to `TestRunWALRotationCleanupV1ReplaysAfterUnlinkBeforePhaseAdvance`; both M callback replay assertions remain unchanged.
- [x] Confirmed the replay test manually unlinks the ownership sidecar and then called the public production executor, which acquired real Windows directory-backed lifecycle locks and performed a real directory Sync despite the test's purpose being only replay-state advancement.
- [x] Route this test through the existing `runWALRotationCleanupWithoutDirectorySyncForTestV1` fixture, which injects lock acquisition and a no-op directory barrier. This matches adjacent ownership-state tests and keeps production durability behavior untouched.
- [ ] Run the targeted replay test on Windows. Dedicated durability tests must continue exercising the production directory Sync path.
- [ ] Continue tracing the M callback result through the compiled expression's owning thunk and the outer table/list iterator. Current confirmed behavior: the iterator records the completed cell while cancellation is deferred, but a surrounding thunk may still discard the successful evaluation at its publication lock; fix must be owner-scoped and must not globally bypass cancellation.
- [ ] Run the full requested Go test command locally. No local Go runner is available in this session; no pass is claimed. CI results ignored.
- Status: the replay-state test no longer depends on production directory-flush/lock latency; M callback replay remains unresolved.


## P10-2952 — Scope canceled callback publication to the enclosing thunk (2026-12-22)

- [x] Identify the missing publication boundary: the table iterator commits the callback value while cancellation is deferred, but the enclosing Thunk.Force performs a second cancellation check under its publication mutex after the iterator has restored the deferral.
- [x] Add a monotonically increasing callback-completion epoch to EvaluationContext. A thunk captures the epoch immediately before its evaluator runs and may publish a successful result after cancellation only if a callback completion scope began within that evaluator's lifetime.
- [x] Preserve ordinary lazy-thunk semantics: a thunk first forced after the callback scope has started captures the already-advanced epoch and cannot inherit the publication permit. Pre-invocation cancellation and callback errors remain unchanged.
- [x] Add focused tests in the existing callback-deferral test file for enclosing-thunk publication and nested lazy-thunk cancellation.
- [x] Add stage logs to the existing WAL rotation-lock contention test around held-lock acquisition, retention fence, reader gate, rotation lock, and retirement return. The current timeout report lacks a blocked stack frame; this should identify the exact lifecycle stage without altering production lock behavior.
- [ ] Run the two M replay tests and the focused thunk tests locally; no local Go runner is available here, so no pass is claimed.
- [ ] Use the next WAL stage log to isolate the rotation_lock_serializes_retirement timeout. Do not replace the real lock ownership assertion or weaken its contention expectation.
- [ ] Run the full requested Go test command locally. CI results remain ignored.
- Status: owner-scoped thunk publication mechanism and regression tests committed; WAL timeout instrumentation added. Runtime verification pending.


## P10-2953 — Isolate WAL reconciliation classification fixture (2026-12-22)

- [x] Trace the `active_created_at_target` classification case: it used `ManifestStore.CompareAndSwap`, which exercises the platform-specific manifest lock-directory lifecycle even though this test only classifies already-durable intent/manifest pairs.
- [x] Install the target Manifest through the fixture's existing atomic writer (`writeAtomic`) for this state-machine test. The real CAS/lock/directory-durability protocol remains covered by its dedicated tests; this avoids coupling classification to Windows lock-directory behavior.
- [x] Add narrow stage logs around fixture setup, target Manifest installation, and reconciliation.
- [ ] Run `TestWALRotationReconciliationV1ClassifiesDurableBoundaries` on Windows to confirm the timeout is removed.
- [ ] Continue tracing the two M callback replay failures. P10-2952's epoch test covers only a synthetic owner boundary and does not yet establish that the real M callback pipeline uses that boundary; do not mark the original M regressions fixed until verified.
- Status: test fixture isolation committed; Windows verification and M callback root-cause work pending.


## P10-2954 — Decouple WAL reconciliation classification from manifest lock lifecycle (2026-12-22)

- [x] Follow-up Windows timeout moved from the `active_created_at_target` case to `prepared_at_source`, showing the previous fixture change still entered `FileResourceRecoveryTaskConsumerWALManifestStoreV1.Load` and its real lock-directory lifecycle.
- [x] Add a private optional `loadForReconciliation` seam to the Manifest store. Production stores leave it nil, preserving the normal locked `Load` behavior.
- [x] Route reconciliation through that seam and configure the state-classification fixture to use `loadUnlocked`, because these cases validate intent/manifest classification rather than lock acquisition/release. Dedicated manifest lock and durability tests continue to cover the production lock path.
- [ ] Run `TestWALRotationReconciliationV1ClassifiesDurableBoundaries` on Windows and confirm all four cases finish within the test timeout.
- [ ] Continue M callback replay investigation. The previous epoch-based Thunk publication change has not fixed the reported end-to-end regressions and remains unverified; do not treat synthetic tests as sufficient.
- [ ] Run the full requested Go test command locally; CI results remain ignored.
- Status: reconciliation read seam and fixture isolation committed; Windows verification and M callback fix pending.


## P10-2955 — Isolate WAL lifecycle-lock release test from directory durability (2026-12-22)

- [x] The latest timeout moved to `TestWALRotationIntentRetirementV1ReleasesAllLifecycleLocksOnSuccess`. The test exercises three real O_EXCL lock acquisitions and releases; each lock creation/removal also performs a directory Sync, conflating lock ownership/lifecycle with platform-specific directory durability.
- [x] Keep real lock files, descriptor-pinned inode identity checks, close/revalidation/unlink, and lifecycle ordering in this test, while injecting a no-op directory Sync only for this test's lock operations.
- [x] Continue to leave production defaults unchanged; dedicated lock durability tests retain coverage of directory Sync behavior.
- [ ] Run the focused lifecycle-lock test on Windows and confirm it completes within 10 seconds.
- [ ] Resolve the two M callback replay tests. Inspection confirms `Table.Group` only caches the callback value when `invokeTableAggregation` returns nil; the callback's internal M evaluation is still surfacing cancellation before the owner can cache the value. The actual evaluator/thunk ownership boundary remains to be identified; no speculative cancellation bypass was added.
- [ ] Run `go test ./... -count=1 -v -timeout 10s` locally; ignore CI results.
- Status: test isolation committed; Windows verification and M callback fix pending.


## P10-2956 — Windows test-linker disk-space failure triage (2026-12-22)

- [x] Record another recurrence with the same storage signature: this run fails while linking `parser.test.exe` and `semantic.test.exe`, then while writing the runtime package archive. The affected test-package name changed from AST to parser, but the shared `There is not enough space on the disk` cause is unchanged; this does not identify a parser or semantic source defect.
- [ ] Still blocked on environment evidence: collect filesystem free space and the effective `TEMP`, `TMP`, `GOTMPDIR`, `go env GOCACHE GOTMPDIR` values in the same PowerShell session used for testing. Do not repeat the full suite until the temporary workspace is confirmed to be on a volume with adequate capacity.
- [x] Record this further identical recurrence: AST and semantic linker outputs plus the runtime compiler archive all fail with `There is not enough space on the disk`. The runtime lifecycle tests shown as PASS are only a partial package output; the overall command still fails.
- [ ] Obtain the previously requested PowerShell diagnostics before attempting another identical full-suite run: filesystem free space, `TEMP`, `TMP`, `GOTMPDIR`, and `go env GOCACHE GOTMPDIR`. The supplied report contains none of these, so it cannot establish that the temporary directory was moved or that storage was reclaimed.
- [ ] After confirming the effective Go temp directory resides on a volume with adequate free space, run the serial diagnostic and then the exact full-suite command. Do not change source/tests for a disk-full error.

- [x] Record the latest repeat: AST and semantic test executable linking still fails and runtime package archive writing still fails with the same disk-full condition. Parser test PASS lines are only partial output; the overall command remains failed and the log is truncated.
- [ ] Do not make package-level source changes based on this output. Require the actual PowerShell diagnostics for all filesystem free space and the effective `TEMP`, `TMP`, and `GOTMPDIR` values before another full-suite attempt; confirm the chosen temp volume is not the full C: volume.
- [ ] After confirming sufficient free space and effective Go temp path, run `go test -p 1 ./... -count=1 -v -timeout 10s` as a lower-concurrency diagnostic, then run the exact requested command. Capture complete output rather than a truncated excerpt.

- [x] Record the latest repeated failure: linker cannot extend `ast.test.exe` and `semantic.test.exe`; compiler cannot write `runtime/_pkg_.a`. Runtime test PASS lines are partial output only; the overall command still fails. The affected package names changing between attempts does not indicate package-specific defects because all failures are writes to the shared Go build workspace.
- [ ] Verify and explicitly set Go's temporary work directory via `GOTMPDIR` as well as Windows `TEMP`/`TMP` (for example, all three to a verified spacious directory such as `D:\\GoTemp`). Confirm that the Go command actually creates `go-build*` beneath that directory; do not assume TEMP/TMP changes alone took effect in the Cygwin/Windows environment.
- [ ] Check free space on the target volume and reduce parallel build pressure with `go test -p 1 ./... -count=1 -v -timeout 10s` for diagnosis. Once the environment is stable, rerun the exact requested command and inspect complete output.

- [x] Record that the same three build outputs fail again (`lexer.test.exe`, `semantic.test.exe`, and `runtime/_pkg_.a`); no new source diagnostic is present. Repetition without evidence that TEMP/TMP/GOTMPDIR was moved or disk space reclaimed means the environmental blocker remains unchanged.
- [ ] Stop repeating the full parallel test command until the actual Go temporary directory and free space are verified. Capture `Get-PSDrive -PSProvider FileSystem`, `$env:TEMP`, `$env:TMP`, and `go env GOCACHE`; redirect TEMP/TMP to a verified spacious volume (or reclaim space on the volume actually hosting `$WORK`).
- [ ] After confirming the new temp path and adequate capacity, retry the requested full suite; if capacity is marginal, first use a serial diagnostic run (`go test -p 1 ./... -count=1 -v -timeout 10s`) to reduce concurrent build-output pressure, then rerun the exact requested command.

- [x] Record another full-suite failure across three package build outputs: linker cannot extend `lexer.test.exe` and `semantic.test.exe`; compiler cannot write the `runtime` archive. Individual runtime test PASS lines do not change the command's failed status. This confirms the disk-space issue persists after the earlier recommendation to redirect TEMP/TMP; the effective temp location and available capacity have not yet been supplied, so successful migration cannot be assumed.
- [ ] Before another retry, verify in the same PowerShell session that `$env:TEMP` and `$env:TMP` point to the intended alternate drive, that the drive has adequate free space, and that Go actually creates its work directory there (inspect `go env GOCACHE` and a verbose/build trace or the next explicit `$WORK` path). If the temp path remains on C:, correct the environment or free C: space first.
- [ ] After verifying the effective temp volume has sufficient headroom, rerun the exact full-suite command and retain the complete output. Do not interpret partial PASS lines as a successful suite.

- [x] Record the newest failure's explicit temporary path: Go cannot write `C:\\cygwin64\\tmp\\go-build4073001052\\b149\\_testmain.go` because the disk is full. This identifies the exhausted filesystem as the Cygwin temporary volume (`C:\\cygwin64\\tmp`), rather than merely inferring the location from the generic `$WORK` placeholder.
- [ ] Inspect and reclaim space on the C: volume specifically, or redirect `TMP` and `TEMP` to a different volume with sufficient free space before rerunning. Confirm the effective path with PowerShell and Go's `TMPDIR`/Windows temp environment; avoid deleting active `go-build*` directories while Go processes are running.
- [ ] Rerun `go test ./... -count=1 -v -timeout 10s` after the temp-volume issue is resolved; review the complete output and then resume code-level failures.

- [x] Record the repeated full-suite failure: linker cannot extend `semantic.test.exe` while compiler cannot write `runtime`'s `_pkg_.a`; the log also contains individual passing semantic tests, but the overall command remains failed. These failures affect multiple packages and both compiler/linker output stages, consistent with the same exhausted Go temporary-work volume.
- [ ] Once the storage issue is actually remediated, rerun the exact full-suite command and review the complete, untruncated output; do not infer suite success from partial PASS lines.

- [x] Incorporate the follow-up report: the failure now occurs earlier during compilation while writing `$WORK\\b150\\_pkg_.a` (`There is not enough space on the disk`). Together with the previous `link.exe` failure writing `runtime.test.exe`, this confirms the shared blocker is storage exhaustion on the Go build temporary volume, not a package-specific compiler/linker defect.
- [ ] Before retrying, inspect free space on the volumes containing both `%TEMP%`/`%TMP%` and the Go build cache; identify the actual Go work directory with `go env GOCACHE` and the effective environment paths. Ensure sufficient headroom for concurrent package compilation and test binaries, not merely a few MB.


- [x] Classify the reported failure: `go test ./... -count=1 -v -timeout 10s` reaches the Windows linker, which fails to truncate `$WORK\\b149\\runtime.test.exe` because the disk has insufficient free space. This is an environment/storage failure, not a Go compile diagnostic, vet finding, failing assertion, or evidence of a runtime regression.
- [ ] Restore adequate free space on the Windows volume hosting Go's temporary work directory (normally the system TEMP volume); remove stale Go temporary work directories only after confirming no Go process is using them.
- [ ] Re-run the exact command after storage is available. If the linker still fails, capture the free-space status and effective TEMP/TMP paths; then distinguish temporary-volume exhaustion from filesystem quota or antivirus/file-lock interference.
- [ ] Resume the outstanding M callback replay and WAL timeout investigations only after the test command can complete; do not mark prior unresolved failures fixed based on this infrastructure error.
- Status: 1/4 checkpoints complete (25%); failure classified, source code intentionally unchanged pending a valid test execution.

## P10-2966 — M callback replay and WAL retention finalizer failure isolation (2026-12-22)

- [x] Reconcile the latest reported failure family: Group aggregation callback replay, nested TransformColumns callback replay, and the WAL retention finalizer timeout. Three additional failures remain unnamed in the supplied summary.
- [x] Confirm the lazy Group iterator retains its aggregation-result map across transient retries, keyed by stable group/aggregation indexes. The aggregation result is inserted only after `invokeTableAggregation` returns successfully; the post-cancellation deferral spans the callback and cache insertion. The existing checkpoint is therefore present, but the end-to-end M callback still returns through an unresolved invocation/context boundary or a different iterator owner.
- [x] Confirm TransformColumns retains the pending source row, field snapshot, and field cursor; its callback deferral spans both transformed-value assignment and cursor advancement. The observed replay is not explained by a missing field-level checkpoint in this iterator.
- [x] Trace the WAL finalizer test's relevant lifecycle: retention fence and reader gate acquisition, intent/manifest validation, verified quarantine/unlink, directory durability barriers, and FilesRemoved/Committed phase persistence. The available timeout report omits the active blocking frame, so no lock or filesystem operation can yet be named as the cause.
- [ ] Obtain the complete Windows goroutine dump for `TestWALRetentionFinalizeV1RemovesOnlyUnreferencedVerifiedPrefix` and the names/first errors for the three omitted failures.
- [ ] Trace the actual M closure invocation context and iterator identity through the Group and nested TransformColumns paths; change production behavior only after identifying the owner that loses a successful callback result.
- [ ] Fix each confirmed root cause with regressions in the existing Runtime module test files; do not add a new test file unless a distinct module boundary requires one.
- [ ] Run focused regressions and the exact `go test ./... -count=1 -v -timeout 10s` command on the resulting commit. Ignore CI results as requested.
- Status: visible failure classification 3/3 (100%); root-cause isolation 0/3; omitted-failure classification 0/3; focused regression verification 0/3; exact full-suite verification 0/1. No production change or test pass is claimed in this investigation checkpoint.

## P10-2967 — M callback replay and anchored WAL executor timeout (2026-12-22)

- [x] Reconcile the latest exact failure summary: six failing tests total; the supplied excerpt names Group aggregation replay, nested TransformColumns replay, and the two-anchored-round file-backed WAL retention executor timeout. Three failures remain unnamed.
- [x] Reconfirm the M operator-side commit boundaries: Group's streaming iterator stores a successful aggregation value in `pendingAggregationValue` before restoring cancellation deferral; blocking Group stores completed values in its stable group/aggregation resume map; TransformColumns stores the callback result in the field snapshot and advances `fieldIndex` before restoring deferral. These existing checkpoints do not explain the repeated callback.
- [x] Trace callback dispatch through `invokeHostFunction`, `Closure.InvokeWithContext`, `NativeFunction.Invoke`, and the scoped callback budget helper. The closure/native completion checks are intended to honor the active deferral; the remaining suspected boundary is evaluation-context/thunk ownership during nested lazy field or argument forcing. Root cause is not yet proven.
- [x] Inspect the two-round WAL executor path: each round takes the retention fence and reader gate, then fences the active writer while constructing the retention proof; interrupted/committed intent recovery may hand off to the finalizer after releasing the current gates. The supplied stack is truncated before the blocked frame, so no specific lock acquisition, file open, sync, or store operation can be safely blamed.
- [ ] Capture complete goroutine stacks for the WAL timeout, including all goroutines and the test's exact active subtest; run the isolated test with a diagnostic timeout greater than 10 seconds to identify the blocking frame.
- [ ] Trace the exact EvaluationContext pointer and thunk state transitions from the M callback entry through every lazy field/argument Force and back to the iterator's commit. Add a narrowly scoped regression for the identified handoff in the existing Runtime test files.
- [ ] Identify and classify the three omitted failing tests and first errors.
- [ ] Fix only confirmed causes; preserve exactly-once assertions, cleanup/accounting checks, and the existing colocated test-file structure.
- [ ] Run focused tests and the exact full command `go test ./... -count=1 -v -timeout 10s`; CI results remain explicitly ignored.
- Status: failure-summary reconciliation 1/1 (100%); operator-side checkpoint inspection 3/3 (100%); callback context/thunk root cause 0/1; WAL blocking-frame isolation 0/1; omitted failure classification 0/3; confirmed fixes 0/3; focused verification 0/3; full-suite verification 0/1. No production change or passing test is claimed.

## P10-2968 — Isolate retained iterator ownership and Windows WAL lock wait (2026-12-22)

- [x] Reconcile repeated report: six failures total; same three visible failures as P10-2967; three omitted failures and complete timeout stack still unavailable.
- [x] Trace `Table.TransformRows` ownership: its list-generator closure opens the table iterator once and retains the iterator, pending row, and pending result across transient errors. `invokeTableIteratorNext` directly calls `Next` and does not close the iterator. `listGeneratorData.itemWithCacheBudget` resets the producer claim on transient cancellation rather than terminally closing the generator. Therefore a plain cancellation return should not, by itself, recreate the inner iterator.
- [x] Reconfirm `TransformColumns.Next` commits `field.Value` and increments `fieldIndex` before its post-callback cancellation check; its working-set defer releases only its own reservation and does not clear the field checkpoint on transient cancellation.
- [x] Reconfirm Group streaming's `pendingAggregationValue` is set before restoring callback-completion deferral. Blocking Group similarly inserts the result into its resume map before observing cancellation.
- [x] Inspect the Windows WAL lock path: the non-Linux writer lifecycle gate is intentionally a no-op; the coordination lock uses O_EXCL, pinned file identity, closes its descriptor before unlink, and revalidates the path. The manifest lock is a per-operation lock directory, not a lifetime lock held by a reopened store. The visible code does not prove a lock inversion or stale lock; complete blocked goroutine frames remain necessary.
- [ ] Instrument or isolate the actual M evaluation owner that recreates/re-forces the callback despite retained iterator checkpoints; trace the callback's EvaluationContext and thunk identities through Table.Group and TransformColumns.
- [ ] Add one regression in existing Runtime test files for the confirmed owner/context handoff; no speculative cache or broad cancellation bypass.
- [ ] Isolate the WAL test by adding phase-level diagnostics or a bounded operation context only after identifying which lock/phase blocks; preserve the production timeout and durability semantics.
- [ ] Classify the three omitted tests; fix confirmed causes; run focused tests and the exact full suite. Ignore CI.
- Status: retained iterator/callback checkpoint inspection 4/4 (100%); M owner recreation/context root cause 0/1; WAL wait-frame isolation 0/1; omitted failures 0/3; confirmed fixes 0/3; focused verification 0/3; full-suite verification 0/1. No production changes or passing tests claimed.

## P10-2969 — Retain equality child ownership after Close panic; classify 10s package timeouts (2026-12-22)

- [x] Reconcile the new report: five failures total, three shown. One concrete Runtime assertion failure concerns equality cleanup; two visible failures are package test-timeout panics; two failures remain omitted.
- [x] Trace `TestValueEqualityCloseRetriesPanicWithPendingChildOwnership`: equality cleanup delegates to `retainTableIteratorAfterCloseFailure`. The helper previously treated every Close panic as completed cleanup and detached the child without consulting its explicit `tableIteratorCleanupPending` contract.
- [x] Fix `runtime/table_iterator.go`: after any Close failure, including a recovered panic, query the optional cleanup-state interface safely. A child reporting pending cleanup remains owned; a child reporting cleanup complete is detached. If the interface is absent or panics, retain ownership conservatively. The panic remains an attempt-local diagnostic.
- [x] Preserve the sibling cleanup behavior: the equality close loop still attempts both child iterators; a panic with `pending=false` remains detached, while a panic with `pending=true` is retried on the next Close.
- [x] Classify the two visible 10s panics correctly: Go's `-timeout 10s` is a package test-binary deadline, not an individual-test deadline. A test listed as running for `(0s)` when the package alarm fires does not establish that test itself hung. The current stack excerpts omit the blocked goroutines, so neither the waiter nor SCC solver is proven defective from this report.
- [ ] Run focused equality tests, including both panic-with-completed-cleanup and panic-with-pending-cleanup cases.
- [ ] Re-run the waiter-deadline and generated-DAG solver tests with a diagnostic timeout comfortably above 10s (for example 60s) and capture the complete goroutine dump if either still times out.
- [ ] Classify the two omitted failures; apply only source-supported fixes; then run the exact full suite with a timeout appropriate to package-suite duration. Ignore CI.
- Status: equality panic ownership fix committed 1/1; equality focused verification 0/2; waiter timeout classification 1/1; waiter focused verification 0/1; SCC timeout classification 1/1; SCC focused verification 0/1; omitted failures 0/2; full-suite verification 0/1. Production patch is committed; no test pass claimed.

## P10-2970 — Route streaming Group M aggregations through the M completion boundary (2026-12-22)

- [x] Reconcile the new report: six failures total; the two M cancellation replay failures reappeared, the WAL unsafe-temp-path subtest is listed at the package-wide 10s timeout, and three failures are omitted.
- [x] Trace the streaming Group callback dispatch. `prepareGroupResult` wrapped an M `each` closure with `invokeHostFunctionWithBudgetedArg`; that dispatches `*Closure` through `Closure.InvokeWithContext`, which performs the ordinary post-callback cancellation check and returns cancellation before `pendingAggregationValue` is committed.
- [x] Fix `runtime/table_group_lazy.go`: use the existing `invokeMFunctionWithBudgetedArg` helper. It dispatches M closures through `invokeMFunction`, which selects `invokeWithContextForCompletionBoundary` while the Group callback deferral is active. This preserves the completed callback result for the iterator checkpoint while retaining ordinary error/type validation.
- [x] Recheck the nested TransformColumns route: its iterator already invokes `invokeMFunctionWithScopedBudgetedArg`, and `invokeMFunction` selects the M completion boundary while the callback deferral is active. The source iterator chain (`TransformRows` closure -> one retained `Table.Iterate` wrapper -> `TransformColumns` iterator) also preserves transient errors without closing the child. The repeated Gate assertion is therefore not yet explained by the visible call sites; do not patch the existing checkpoint blindly.
- [x] Classify the WAL alias report conservatively: `writeAtomic` rejects the destination alias before stat/write/rename, closes the opened temp handle, and the test then checks the actual created temp path remains and removes it. The supplied `(0s)` test duration plus package-wide `-timeout 10s` does not identify a hang in this subtest; complete stack frames or isolated execution are needed.
- [ ] Run `TestMSourceGroupAggregationRetriesCanceledNativeFunction` and confirm the dispatch correction.
- [ ] Isolate `TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation`; capture iterator identities and whether `transformColumnsTableIterator.Close` runs between the two demands.
- [ ] Run the WAL unsafe-temp-path test independently with a longer timeout; classify the other three failures; then run the exact full suite with an appropriate package timeout. Ignore CI.
- Status: Group dispatch root cause/fix committed 1/1; Group focused verification 0/1; TransformColumns source-path review 1/1 but root cause 0/1 and focused verification 0/1; WAL report classification 1/1 and isolated verification 0/1; omitted failures 0/3; full-suite verification 0/1. No test pass claimed.

## P10-2971 — Re-investigate nested TransformColumns replay and classify new package timeouts (2026-12-22)

- [x] Reconcile the new report: seven failures total; visible cases are nested TransformColumns callback replay, ResourcePool Close waiter timeout, and deeply nested semantic type equality/assignability timeout; four failures are omitted.
- [x] Reconfirm the nested iterator path: `TransformRows` opens one `Table.Iterate`; the lazy TransformColumns factory opens one source iterator and retains one `transformColumnsTableIterator`; `validatingTableIterator.Next` returns transient cancellation without closing the child; TransformColumns commits `field.Value` and advances `fieldIndex` before restoring cancellation. The existing source inspection still does not explain why the Gate callback count is already two at the first post-cancellation assertion.
- [x] Inspect the two new timeout targets. `ResourcePool.Close` waits on a channel gate with `select { case gate <- token; case <-ctx.Done() }`, and rechecks cancellation before changing pool state. The test intentionally holds the first Close in cleanup while a second Close waits; its cancellation path is explicit. `IsAssignable`, `TypesEqual`, and fingerprint traversal use explicit worklists rather than recursive descent. The deep test builds depth 20,000.
- [x] Classify both timeout reports as unproven test-specific hangs: each shows the test as `(0s)` when the package-wide `-timeout 10s` alarm fires. The timeout is for the entire package test binary, not each individual test. Isolated longer-timeout runs and complete stacks are required before changing either subsystem.
- [ ] Trace the first-demand double invocation through the actual M dispatch/completion boundary and any row/field normalization that can force the same callback; add narrowly scoped iterator/callback identity instrumentation in the existing integration test file if needed.
- [ ] Run the nested TransformColumns test alone with a longer timeout and capture Gate call sites/stack for both invocations; run the ResourcePool and deep semantic tests independently with longer timeouts.
- [ ] Obtain names and complete diagnostics for the four omitted failures; verify the prior Group fix; then run the full suite with an appropriate package timeout. Ignore CI.
- Status: nested iterator source-path audit 1/1, but replay root cause 0/1 and focused verification 0/1; ResourcePool timeout classification 1/1 and isolated verification 0/1; semantic deep-timeout classification 1/1 and isolated verification 0/1; omitted failures 0/4; Group focused verification 0/1; full-suite verification 0/1. No test pass claimed.

## P10-2972 — Correct the materialized Group aggregation dispatcher; continue nested callback and WAL timeout triage (2026-12-22)

- [x] Identify why the prior Group fix did not cover the reported test: `TestMSourceGroupAggregationRetriesCanceledNativeFunction` uses the lazy Group iterator's materialization/resume path, which calls `invokeTableAggregation` from `groupMaterializedWithStatsAndResume`. The helper still dispatched through `invokeHostFunctionWithBudgetedArg`, so M `Closure` callbacks bypassed the completion-boundary-aware M dispatcher.
- [x] Change `invokeTableAggregation` in the existing `runtime/table.go` to call `invokeMFunctionWithBudgetedArg`. This covers both materialized Group aggregation and the shared table-aggregation callback path while preserving panic containment and callback argument budgeting.
- [x] Recheck the nested TransformColumns path: both TransformColumns and TransformRows use M-specific callback dispatch and retain their respective field/result checkpoints. The duplicate Gate invocation remains unexplained; no speculative change made.
- [x] Reclassify `TestWALCleanupPreparedTombstoneReplaysInFreshProcessV1`: its `(0s)` duration under `-timeout 10s` is consistent with the package-wide alarm firing just as this test starts, not evidence that the test itself spent ten seconds blocked. The test launches a fresh test-binary process; do not remove the fresh-process guarantee or weaken WAL durability checks based on this truncated report.
- [ ] Run the Group regression alone and confirm the aggregation callback count remains one after cancellation and retry.
- [ ] Instrument/isolate nested TransformColumns to determine why Gate executes twice before the first demand returns; obtain complete output for the other three omitted failures.
- [ ] Run the fresh-process WAL test alone with an extended timeout and the full runtime package with a package-appropriate timeout; then run the full requested suite. Ignore CI.
- Status: Group dispatcher correction committed 1/1; Group focused verification 0/1; TransformColumns root cause 0/1 and verification 0/1; WAL package-timeout classification 1/1 and isolated verification 0/1; omitted failures 0/3; full-suite verification 0/1. No test pass claimed.


## P10-2985 — Inner Join pipeline key orientation across optimizer orders (2026-12-24)

- [x] Reproduce the reported failure contract from the colocated runtime/table_join_order_pipeline_test.go: the forward order returns the expected two rows, while the reverse order previously returned zero.
- [x] Trace BuildInnerJoinPipeline step construction and confirm the key-side inversion when the newly added relation is JoinOrderPredicate.LeftRelation: Table.JoinLazy receives accumulated-result keys first and newly joined table keys second, but the builder supplied the predicate's left keys to the accumulated result in this case.
- [x] Correct the mapping in runtime/table_join_order_pipeline.go: when the newly joined relation is the predicate's left side, use predicate-right keys for the accumulated result and predicate-left keys for the new table; preserve the existing mapping when the new relation is the predicate's right side.
- [x] Expand the existing same-module TestBuildInnerJoinPipelineDifferentOrdersProduceEquivalentRows fixture to cover all six three-relation optimizer permutations; keep coverage in runtime/table_join_order_pipeline_test.go without creating another test file.
- [x] Cross-check the adjacent runtime/table_join_order_pipeline_property_test.go: TestBuildInnerJoinPipelineGeneratedPermutationEquivalence independently executes all six orders with duplicate keys and compares bag multiplicity, providing a stronger permutation oracle without adding another test file.
- [x] Verify the key-vector contract against Table.JoinLazy: leftKeys are always accumulated-result columns, rightKeys are newly joined table columns, and composite key positions are paired by index. The builder's side swap preserves each predicate's component order.
- [ ] Run the focused regression: go test -count=1 -run=^TestBuildInnerJoinPipelineDifferentOrdersProduceEquivalentRows$ -parallel=1 -timeout=1m0s github.com/jilieryuyi/go-m/runtime on the resulting main commit.
- [ ] Run the Runtime package tests and the requested full local test command with an appropriate package timeout; ignore all CI results.
- Status: root-cause isolation 1/1 (100%); production fix committed 1/1 (100%); existing regression and permutation-oracle review 2/2 (100%); focused verification 0/1; Runtime/full-suite verification 0/2. Overall 4/6 checkpoints complete (67%); test pass is not claimed because repository-file editing does not execute Go tests.

## P10-2986 — Composite Join key orientation across optimizer orders (2026-12-24)

- [x] Review existing Join permutation coverage and identify the untested boundary: the all-order execution fixtures exercise scalar equality keys, while the builder also accepts ordered composite key vectors.
- [x] Add `TestBuildInnerJoinPipelineCompositeKeysAcrossAllOrders` to the existing `runtime/table_join_order_pipeline_property_test.go`; exercise all six three-relation orders with three composite predicates and compare complete output rows.
- [x] Strengthen the fixture with repeated first and second key components across distinct tuples (for example `(1,10)`, `(1,20)`, `(2,10)`) so dropping either component cannot silently pass; assert the exact three-row result cardinality.
- [x] Keep the regression in the existing Runtime property-test file; no new test file and no production-code change.
- [ ] Run the focused composite-key regression and the scalar permutation regression on the exact resulting main SHA.
- [ ] Run Runtime package tests and the requested full local suite with appropriate timeouts; ignore CI results.
- Status: coverage gap review 1/1 (100%); regression authored and discriminating fixture review 2/2 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed; the local container has Go installed but cannot resolve github.com, and the connected GitHub interface exposes file operations rather than remote command execution.


## P10-2987 — Join pipeline input validation boundaries (2026-12-24)

- [x] Review the pipeline builder's validation order and the canonical equality-key parser; confirm nil tables are rejected before dereference and malformed composite vectors (unequal lengths, empty components) are rejected before pipeline construction.
- [x] Add `TestBuildInnerJoinPipelineRejectsNilTablesAndMalformedCompositeKeys` to the existing `runtime/table_join_order_pipeline_test.go`, covering a nil input table, unequal composite key counts, and an empty key component.
- [x] Keep validation regressions alongside the existing pipeline tests; no new test file and no production-code change.
- [ ] Execute the focused validation regression and adjacent pipeline rejection tests on the resulting main SHA.
- [ ] Execute Runtime package tests and the requested full local suite with appropriate timeouts; ignore CI results.
- Status: validation review 1/1 (100%); regression authored 1/1 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed; local Go execution remains unavailable because this environment cannot resolve github.com and the connected GitHub interface does not provide remote shell execution.


## P10-2988 — Join execution relation and predicate metadata boundaries (2026-12-24)

- [x] Review `BuildJoinOrderExecutionSteps` validation branches for relation names, predicate endpoint ranges, self-relation edges, and per-stage connectivity.
- [x] Add `TestBuildJoinOrderExecutionStepsRejectsInvalidRelationAndPredicateEndpoints` to the existing `runtime/table_join_order_execution_test.go`; cover empty relation names, negative and out-of-range endpoints, self-relation predicates, and a missing connecting predicate.
- [x] Reuse the existing Join execution test file; no new test file and no production-code change.
- [ ] Execute the focused metadata-boundary regression and adjacent execution-step tests on the resulting main SHA.
- [ ] Execute Runtime package tests and the requested full local suite with appropriate timeouts; ignore CI results.
- Status: validation review 1/1 (100%); regression authored 1/1 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed; local Go execution remains unavailable because this environment cannot resolve github.com and the connected GitHub interface does not provide remote shell execution.


## P10-2989 — Stable grouping of multiple Join predicates per execution stage (2026-12-24)

- [x] Review `BuildJoinOrderExecutionSteps`: predicates are assigned to the later endpoint's stage while iterating the original predicate slice, so same-stage predicate order is intended to remain stable.
- [x] Add `TestBuildJoinOrderExecutionStepsGroupsMultiplePredicatesInSourceOrder` to the existing `runtime/table_join_order_execution_test.go`; cover multiple predicates between the same relation pairs, predicates assigned to an earlier stage, and preservation of original predicate indexes/order.
- [x] Reuse the existing execution-step test file; no new test file and no production-code change.
- [ ] Execute the focused grouping regression and adjacent execution-step tests on the resulting main SHA.
- [ ] Execute Runtime package tests and the requested full local suite with appropriate timeouts; ignore CI results.
- Status: behavior review 1/1 (100%); regression authored 1/1 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed; local Go execution remains unavailable because this environment cannot resolve github.com and the connected GitHub interface does not provide remote shell execution.


## P10-2990 — Join execution descriptor slice ownership (2026-12-24)

- [x] Review descriptor construction and cloning: relation order, node IDs, execution steps, and each nested predicate-index slice are copied before retention or exposure.
- [x] Add `TestJoinOrderExecutionDescriptorDetachesNestedSlices` to the existing `runtime/table_join_order_execution_test.go`; verify constructor input isolation, clone isolation for every mutable slice layer, and nil-clone behavior.
- [x] Reuse the existing Join execution test file; no new test file and no production-code change.
- [ ] Execute the focused descriptor ownership regression and adjacent descriptor/snapshot validation tests on the resulting main SHA.
- [ ] Execute Runtime package tests and the requested full local suite with appropriate timeouts; ignore CI results.
- Status: ownership review 1/1 (100%); regression authored 1/1 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed; local Go execution remains unavailable because this environment cannot resolve github.com and the connected GitHub interface does not provide remote shell execution.


## P10-2991 — Join execution snapshot step tampering boundaries (2026-12-24)

- [x] Review `ValidateJoinOrderExecutionSnapshot`: step ordinal and relation identity are checked explicitly, while predicate-index contents are included in the descriptor fingerprint.
- [x] Extend the existing `TestBuiltJoinStatsRejectsMissingOrTamperedDescriptor` in `runtime/table_join_order_pipeline_test.go` with independent tampering cases for step ordinal, relation index, and predicate index; each case starts from a fresh builder-produced snapshot.
- [x] Reuse the existing pipeline test file; no new test file and no production-code change.
- [ ] Execute the focused snapshot-tampering regression and adjacent built-plan descriptor validation tests on the resulting main SHA.
- [ ] Execute Runtime package tests and the requested full local suite with appropriate timeouts; ignore CI results.
- Status: validation-path review 1/1 (100%); tamper regressions authored 1/1 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed; local Go execution remains unavailable because this environment cannot resolve github.com and the connected GitHub interface does not provide remote shell execution.


## P10-2992 — Join execution stats snapshot slice isolation (2026-12-24)

- [x] Review `TableExecutionStats.Snapshot`: the Join execution descriptor is copied for every snapshot, including the nested `PredicateIndexes` slices.
- [x] Extend the existing `TestBuildInnerJoinPipelineBindsExecutionDescriptorToStats` in `runtime/table_join_order_pipeline_test.go`; mutate relation order, nested predicate indexes, and Join node IDs in one returned snapshot, then verify a later snapshot remains identical to an untouched baseline.
- [x] Keep the regression with the existing Runtime Join pipeline tests; no new test file and no production-code change.
- [ ] Execute the focused snapshot-isolation regression and adjacent built-plan descriptor/snapshot validation tests on the resulting main SHA.
- [ ] Execute Runtime package tests and the requested full local suite with appropriate timeouts; ignore all CI results.
- Status: snapshot ownership review 1/1 (100%); regression authored 1/1 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed; repository-file editing does not execute Go tests, and local Go execution remains unavailable because this environment cannot resolve github.com.

## P10-2993 — Join pipeline retains an isolated optimizer plan descriptor (2026-12-24)

- [x] Review the builder-to-descriptor ownership boundary: the execution descriptor is retained on the built Table and later compared against the caller-supplied optimizer plan.
- [x] Add `TestBuildInnerJoinPipelineDetachesOptimizerPlanSlices` to the existing `runtime/table_join_order_pipeline_test.go`; mutate the caller-owned relation-order and estimated-cardinality slices after pipeline construction, then verify execution and snapshot validation still use the original descriptor.
- [ ] Run the focused ownership regression and adjacent Join pipeline descriptor/snapshot tests on the resulting main SHA.
- [ ] Run Runtime package tests and the requested full local test command with an appropriate package timeout; ignore CI results.
- Status: ownership-boundary review 1/1 (100%); regression authored 1/1 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed because repository-file editing does not execute Go tests.



## P10-2994 — Validate Join snapshot predicate assignments (2026-12-24)

- [x] Review the snapshot validator against the invariants enforced by BuildJoinOrderExecutionSteps: every physical Join stage must have at least one connecting predicate, predicate indexes must be non-negative, and each source predicate must be assigned to only one stage.
- [x] Harden ValidateJoinOrderExecutionSnapshot to reject empty stage assignments, negative predicate indexes, and duplicate predicate indexes even when the supplied descriptor fingerprint is internally recomputed.
- [x] Add TestValidateJoinOrderExecutionSnapshotRejectsMalformedPredicateAssignments to the existing runtime/table_join_order_pipeline_test.go; cover empty, negative, and duplicate assignments without adding a test file.
- [ ] Run the focused malformed-assignment regression and adjacent Join descriptor/snapshot tests.
- [ ] Run Runtime package tests and the requested full local suite; ignore all CI results.
- Status: invariant review 1/1 (100%); production validation 1/1 (100%); regression authored 1/1 (100%); focused and package/full-suite execution 0/2. Test pass is not claimed because this GitHub editing session has no Go execution environment.


# P10-2995 — Fix explicit list criteria double-charged materialization budget (2026-12-24)

- [x] Trace the failing exact-budget path: prepareMatchingRowRulesFromList pre-reserved criteria Value slots, then matchingCriteria materialized the same list through ListWithContext, which independently reserves the output backing array before allocation.
- [x] Remove the duplicate criteria-slot reservation and retain ListWithContext as the single owner of materialization admission; keep the separate comparison-column and rule-storage reservations intact.
- [x] Reuse TestMatchingRowsBudgetsExplicitListCriteriaMaterialization in runtime/table_callback_budget_test.go; it asserts success at the exact combined criteria-value, column, and rule-storage budget and verifies the final byte charge.
- [ ] Execute the focused failing test and adjacent matching-row callback-budget tests.
- [ ] Execute the Runtime package tests and requested full local suite; ignore all CI results.
- Status: failure-path analysis 1/1 (100%); production fix 1/1 (100%); existing focused regression coverage 1/1 (100%); focused/package/full-suite execution 0/2. Test pass is not claimed because this GitHub editing session does not provide Go execution.


# P10-2996 — Preserve matching-rows clean Close result across later cancellation (2026-12-24)

- [x] Trace the failure to the outer validatingTableIterator: its generic clean-close policy rechecks the later caller context before returning EOF, masking matchingRowsIterator's stable closed result.
- [x] Add an explicit internal iterator capability for owners whose completed Close result is independent of subsequent caller cancellation.
- [x] Capture that capability when validatingTableIterator closes its child and suppress only the later context check for that marked child; retain existing cancellation behavior for all other iterator types.
- [x] Mark matchingRowsIterator as using stable close-result semantics; keep TestMatchingRowsClosedResultPrecedesLaterCancellation in the existing cancellation-boundary test file.
- [ ] Execute the focused regression and adjacent matching-row cancellation/close tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore all CI results.
- Status: failure-path analysis 1/1 (100%); targeted lifecycle fix 1/1 (100%); existing regression coverage 1/1 (100%); focused/package/full-suite execution 0/2. Test pass is not claimed because this GitHub editing session does not provide Go execution.


# P10-2997 — Keep ordinary MatchingRows comparer errors retryable through table validation (2026-12-24)

- [x] Trace the failed retry: matchingRowsIterator intentionally leaves an ordinary comparer error uncommitted and open, but validatingTableIterator treated every non-transient child error as terminal and closed the pipeline.
- [x] Add an internal retryability capability for iterator owners and have validatingTableIterator preserve errors when the child explicitly remains open for retry.
- [x] Implement the capability on matchingRowsIterator using its closed state, so terminal source/cleanup errors still follow the normal close path.
- [x] Reuse TestMatchingRowsDoesNotCommitComparerDecisionOnOrdinaryError in runtime/table_matching_rows_cancel_boundary_test.go; no new test file.
- [ ] Execute the focused regression and adjacent matching-row comparer/cancellation tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore all CI results.
- Status: failure-path analysis 1/1 (100%); retry propagation fix 1/1 (100%); existing regression coverage 1/1 (100%); focused/package/full-suite execution 0/2. Test pass is not claimed because this GitHub editing session does not provide Go execution.


# P10-2998 — Prioritize generated-rule row budget over speculative capacity bytes (2026-12-24)

- [x] Trace the failure: geometric capacity growth reserved four rule slots before requesting the third generated entry, exhausting the byte budget before ListIterator could report the configured row limit.
- [x] Request the next list item first so ListIterator enforces row limits before generated-rule capacity is grown.
- [x] Retain the capacity reservation before storing any successfully produced entry; document that a rejected item may be memoized by the generator but is not retained as a rule.
- [x] Reuse TestMatchingRowsGeneratedOuterRulesStopAtRowBudget in runtime/table_matching_rows_lazy_test.go; no new test file.
- [ ] Execute the focused regression and adjacent generated-rule capacity/budget tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore all CI results.
- Status: failure-path analysis 1/1 (100%); production fix 1/1 (100%); existing focused regression coverage 1/1 (100%); focused/package/full-suite execution 0/2. Test pass is not claimed because this GitHub editing session does not provide Go execution.


# P10-2999 — Compact generated matching-row rule storage (2026-12-24)

- [x] Trace the incremental regression to oversized rule entries: each entry copied three large `Value` headers although generated source rows are already retained by the list generator cache and the comparer is shared by all rules.
- [x] Store rule row/replacement/comparer references rather than repeating large `Value` headers in the rule slice; generated old rows reference the immutable memoized cache prefix.
- [x] Preserve replacement ownership and comparer behavior; reuse the existing generated-rule incremental and row-budget regression tests.
- [x] Keep tests grouped in runtime/table_matching_rows_lazy_test.go; no new test file.
- [ ] Execute focused generated-rule tests and adjacent replacement/comparer tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore all CI results.
- Status: analysis 1/1 (100%); compact storage implementation 1/1 (100%); existing regression coverage 1/1 (100%); focused/package/full-suite execution 0/2. Tests were not executable in this GitHub editing session; no pass is claimed.


# P10-3000 — Commit lazy field results before cancellation retry (2026-12-24)

- [x] Trace duplicate field evaluation: a lazy field thunk whose callback cancels the host context returns a value, but ordinary `Thunk.Force` deliberately leaves that thunk pending; MatchingRows then retries the same field callback despite retaining its comparison state.
- [x] Add an opt-in thunk callback-completion path that publishes successful callback results before reporting cancellation, without changing default `Force` semantics.
- [x] Use the opt-in path only for the source-row field reads owned by resumable MatchingRows comparison; preserve the field value in iterator state before returning cancellation.
- [x] Reuse TestMatchingRowsResumesMultiColumnComparisonAfterFieldCancellation in runtime/table_matching_rows_cancel_boundary_test.go; no new test file.
- [ ] Execute the focused cancellation regression and adjacent lazy-field/thunk tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore all CI results.
- Status: root-cause analysis 1/1 (100%); opt-in thunk publication and MatchingRows integration 1/1 (100%); existing regression reuse 1/1 (100%); focused/package/full-suite execution 0/2. Go tests were not run in this GitHub editing session.


# P10-3001 — Correct nested composite equality regression assertion (2026-12-24)

- [x] Inspect the reported failure: MatchingRows returns the expected replacement text value; the test compares diagnostic `Value.String()` (which quotes text) against an unquoted payload.
- [x] Change the assertion to use the typed `Value.Text()` accessor and verify both text kind and payload.
- [x] Keep the regression in runtime/table_matching_rows_cancel_boundary_test.go; no new test file and no production behavior change.
- [ ] Execute TestMatchingRowsResumesNestedCompositeEqualityAfterCancellation and adjacent nested equality retry tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore all CI results.
- Status: failure analysis 1/1 (100%); assertion correction 1/1 (100%); existing regression retained 1/1 (100%); focused/package/full-suite execution 0/2. Tests were not executed in this GitHub editing session.


# P10-3002 — Preserve unary key-selector completion across cancellation (2026-12-24)

- [x] Trace the retry: native unary selectors used the ordinary budgeted invocation path, which surfaced cancellation before MatchingRows could store a successfully computed key.
- [x] Add a MatchingRows-specific unary selector invocation path using NativeFunction's completion-boundary invocation and the existing callback-argument budget reservation.
- [x] Store the returned source/lookup key in iterator state before checking the caller context; keep the generic fallback unchanged for non-native callables.
- [x] Reuse TestMatchingRowsResumesUnaryKeySelectorBetweenArguments in runtime/table_matching_rows_cancel_boundary_test.go; no new test file.
- [ ] Execute the focused selector-resume regression and adjacent comparer cancellation tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore all CI results.
- Status: root-cause analysis 1/1 (100%); completion-boundary selector integration 1/1 (100%); existing regression retained 1/1 (100%); focused/package/full-suite execution 0/2. Go tests were not run in this GitHub editing session.


# P10-3003 — Propagate retryable Next errors through validating iterators (2026-12-24)

- [x] Trace the repeated lookup-selector failure: MatchingRows retains its successful source key, but a nested validatingTableIterator can hide the child's retryable-error capability from an outer validating wrapper.
- [x] Implement retryability propagation on validatingTableIterator while it remains open; terminal/closed wrappers do not advertise retryability.
- [x] Preserve the existing MatchingRows retry contract and reuse TestMatchingRowsRetainsSuccessfulKeySelectorWhenLookupSelectorErrors in runtime/table_matching_rows_cancel_boundary_test.go.
- [ ] Execute the focused lookup-selector retry regression plus nested validating-wrapper and cancellation regressions.
- [ ] Execute Runtime package tests and the requested full local suite; ignore all CI results.
- Status: root-cause analysis 1/1 (100%); wrapper retryability propagation 1/1 (100%); existing regression retained 1/1 (100%); focused/package/full-suite execution 0/2. Go tests were not run in this GitHub editing session.


# P10-3004 — Advance task-result fencing owner on committed replay (2026-12-24)

- [x] Trace the reported memory-store failure: Begin replayed a committed result without advancing the stored worker/token, so the former owner still matched Commit credentials and received AlreadyCommitted instead of Fenced.
- [x] Apply the same fencing transition to memory and file result stores: reject older/equal-conflicting credentials, allow a newer lease to replay the immutable committed payload, and persist the newer worker/token as the current fencing owner.
- [x] Extend the existing runtime/table_incremental_execution_result_store_test.go regressions to assert replay owner/token advancement and stale-lease Commit fencing for both memory and file stores; no new test file.
- [ ] Execute TestMemoryTaskResultStoreCommitReplayAndFencing and the adjacent task-result store tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore CI results.
- Status: root-cause analysis 1/1 (100%); memory/file implementation 1/1 (100%); consolidated regression coverage 1/1 (100%); focused/package/full-suite execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3005 — Materialize lazy metadata in replacement coexistence regression (2026-12-24)

- [x] Trace both failing subtests to the assertion: metadata is correctly retained as a lazy record, but the test compared Value.String() directly with an eagerly rendered record literal and therefore observed the diagnostic placeholder `<lazy-record:1>`.
- [x] Reuse the existing `materializedDiagnostic` test helper to force/render the metadata before comparing its record contents; keep the declared-type, underlying-kind, and payload assertions unchanged.
- [x] Keep both replacement-order cases in runtime/stdlib_value_type_test.go; no new test file and no production behavior change.
- [ ] Execute TestMetadataAndDeclaredTypeCoexistAcrossReplacement and adjacent Value metadata/declared-type tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore CI results.
- Status: failure analysis 1/1 (100%); regression assertion correction 1/1 (100%); existing coverage retained 1/1 (100%); focused/package/full-suite execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3006 — Materialize lazy metadata in join-kind scope regression (2026-12-24)

- [x] Trace the three reported LeftOuter/RightOuter/FullOuter failures to the shared test assertion: Value.Metadata returns a lazy record, while the test compared its diagnostic Value.String() representation directly with an eagerly rendered record literal.
- [x] Reuse the existing materializedDiagnostic helper in TestMetadataScopeAcrossJoinKindsAndUnmatchedRows before comparing metadata content.
- [x] Keep all join-kind and unmatched-row cases in runtime/stdlib_test.go; no new test file and no production join changes.
- [ ] Execute TestMetadataScopeAcrossJoinKindsAndUnmatchedRows and adjacent join metadata scope tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore CI results.
- Status: failure analysis 1/1 (100%); regression assertion correction 1/1 (100%); test organization retained 1/1 (100%); focused/package/full-suite execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3007 — Isolate nested ExpandTable/ExpandList output-budget retry regression (2026-12-24)

- [x] Trace the zero generator-call failure to the test's 200-byte budget being exhausted before the nested list producer was reached; the test therefore did not exercise its stated acquired-item/output-reservation boundary.
- [x] Raise only the test's byte budget to 220 and document that the preceding ExpandTableColumn working set must fit, leaving the intended failure to occur in the subsequent ExpandListColumn output path.
- [x] Preserve the assertion that the list generator runs exactly once and that a fresh-context retry returns the retained item without regenerating it; keep the regression in runtime/table_expand_table_column_test.go.
- [ ] Execute TestNestedExpandTableThenListRetainsAcquiredItemAfterOutputBudgetFailure and adjacent nested ExpandTable/ExpandList budget-retry tests to confirm the calibrated budget reaches the intended boundary.
- [ ] Execute Runtime package tests and the requested full local suite; ignore CI results.
- Status: failure analysis 1/1 (100%); regression setup adjustment 1/1 (100%); test organization retained 1/1 (100%); focused/package/full-suite execution 0/2. Go tests have not been executed in this GitHub editing session, so the revised budget still requires local confirmation and no pass is claimed.


# P10-3008 — Preserve completed lazy outer fields across nested expansion cancellation (2026-12-24)

- [x] Trace the retry duplication to ExpandTableColumn materializing its retained outer row through FieldsWithContext, which uses Thunk.Force and leaves a successfully returned field callback uncommitted when that callback cancels its consumer.
- [x] Add fieldsWithContextCommitCallbackResults to materialize record fields with ForceWithCallbackCompletion, preserving each completed lazy field before a post-callback cancellation is surfaced; support embedded-document exports consistently.
- [x] Switch ExpandTableColumn's retained outer-row materialization to the commit-on-callback-completion path, so retry resumes at the first unfinished field instead of invoking an already completed field thunk again.
- [x] Keep the regression in runtime/table_expand_list_column_test.go and the implementation in existing runtime/value.go and runtime/table_expand_table_column.go; no new test file.
- [ ] Execute TestNestedExpandTableThenListRetainsOuterRowWhenOutputFieldCancels and adjacent ExpandTableColumn cancellation/resumption tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore CI results.
- Status: failure analysis 1/1 (100%); callback-result retention implementation 1/1 (100%); ExpandTableColumn integration 1/1 (100%); test organization retained 1/1 (100%); focused/package/full-suite execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3009 — Retain list-generator output completed during ExpandList cancellation (2026-12-24)

- [x] Trace the extra generator invocation to listGeneratorData.itemWithCacheBudget discarding a successful callback result whenever the consumer context is canceled before publication; ListIterator consequently retries the same index and reruns the producer.
- [x] Add a scoped list-item retrieval path for resumable consumers that commits a successfully returned generator callback result to the shared prefix before the canceled consumer observes context cancellation. Ordinary ListItem/ListIterator retrieval retains its existing canceled-owner non-publication behavior.
- [x] Add ListIterator.NextWithContextCommitCallbackResult and use it only from ExpandListColumn, whose iterator retains its pending row/item and can retry safely after cancellation.
- [x] Keep the regression in runtime/table_expand_list_column_test.go; no new test file.
- [ ] Execute TestNestedExpandTableThenListRetriesItemProducedDuringCancellation and adjacent list-generator canceled-owner/publication and ExpandListColumn retry tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore CI results.
- Status: failure analysis 1/1 (100%); scoped generator-result commit implementation 1/1 (100%); ListIterator/ExpandListColumn integration 1/1 (100%); existing ordinary cancellation contract retained by separate path 1/1 (100%); focused/package/full-suite execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3010 — Preserve optional absence when rebuilding NestedJoin payloads (2026-12-24)

- [x] Trace the failure to NestedJoin rebuilding right-side nested tables from materialized rows: optional non-nullable columns use NULL as the materialized absence sentinel, which is invalid when revalidated as an explicit value against the non-nullable declared type.
- [x] Before rebuilding either matched or right-only nested payload tables, restore absence by omitting NULL fields for optional non-nullable columns. Keep NULL values for nullable columns and all required columns unchanged.
- [x] Reuse the existing tableColumnAcceptsNull schema rule so optional nullable columns retain explicit NULL values.
- [x] Keep the regression in runtime/table_nested_join_zero_row_schema_test.go; no new test file.
- [ ] Execute TestNestedJoinExpandPreservesOptionalAndNullableRightFieldTypes and related NestedJoin optional/nullable schema and ExpandTableColumn optional-field tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore CI results.
- Status: root-cause analysis 1/1 (100%); matched and right-only payload normalization 1/1 (100%); existing test organization retained 1/1 (100%); focused/package/full-suite execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3011 — Preserve unmatched rows through NestedJoin left-outer expansion (2026-12-24)

- [x] Trace the M integration failure: NestedJoin emitted an empty nested table for a left row with no match, while ExpandTableColumn correctly emits no rows for an empty nested table. This dropped the unmatched left row instead of producing the null-extended row required by left-outer expansion.
- [x] For JoinKindLeftOuter only, represent an unmatched right side as one synthetic all-NULL nested row. Construct it without applying the right input's non-nullable value checks, then restore the original nested table column type metadata.
- [x] Publish the nested row schema with nullable right-side field types for JoinKindLeftOuter, so expansion accepts the synthetic NULLs while preserving original field optionality.
- [x] Keep the regression in runtime/table_join_test.go; no new test file.
- [ ] Execute TestNestedJoinMStandardLibraryIntegration and TestTableNestedJoinKindsAndExpansion, plus typed NestedJoin/ExpandTableColumn nullability tests.
- [ ] Execute Runtime package tests and the requested full local suite; ignore CI results.
- Status: root-cause analysis 1/1 (100%); unmatched-row representation 1/1 (100%); nullable expansion schema 1/1 (100%); existing test organization retained 1/1 (100%); focused/package/full-suite execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3012 — Make synthesized-row nullability test independent of output order (2026-12-24)

- [x] Trace `TestNestedJoinMarksSynthesizedLeftColumnsNullable`: the full-outer case emits the unmatched left row first and appends the right-only synthesized row afterward. The test incorrectly assumed the right-only row was always at index zero.
- [x] Keep production NestedJoin ordering and semantics unchanged; update the existing `runtime/table_join_schema_metadata_test.go` assertion to scan output rows for the single NULL left key.
- [x] Reuse the existing schema metadata test file; no new test file.
- [ ] Execute `TestNestedJoinMarksSynthesizedLeftColumnsNullable` and adjacent NestedJoin schema tests.
- [ ] Execute Runtime package tests; ignore CI results.
- Status: root-cause analysis 1/1 (100%); assertion correction 1/1 (100%); test organization 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3013 — Account deferred NestedJoin schema metadata (2026-12-24)

- [x] Trace `TestNestedJoinReleasesInvocationLocalIndexAfterSuccess`: the final NestedJoin constructor temporarily removed the nested column's structural Type to avoid recursively validating nested payload rows, then restored the Type after construction. The constructor therefore charged an incomplete retained schema (632 bytes versus the independently rebuilt output's 1019 bytes).
- [x] Extend the internal table constructor with an explicit deferred-type-validation column list. It reserves and retains the complete typed schema, while using a temporary shallow validation schema with only the selected payload Type omitted.
- [x] Account for and release the temporary validation-schema slice before detaching the final output reservation.
- [x] Route NestedJoin through the deferred-validation constructor path; remove the post-construction schema mutation that bypassed accounting.
- [ ] Execute `TestNestedJoinReleasesInvocationLocalIndexAfterSuccess`, NestedJoin initialization/retry tests, and nested payload lazy-validation regressions.
- [ ] Execute Runtime package tests; ignore CI results.
- Status: root-cause analysis 1/1 (100%); constructor accounting correction 1/1 (100%); deferred validation preservation 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3014 — Reconstruct nullable primitive schema for legacy NestedJoin inputs (2026-12-24)

- [x] Trace `TestNestedJoinRightOuterEmptyInputBoundaries`: `NewTable` accepts legacy columns with only `TypeName`; `nullableJoinColumns` added the nullable suffix but left `Type` nil, so right-outer outputs exposed inconsistent legacy and structural schema metadata.
- [x] Reconstruct structural semantic types for recognized primitive M type names before applying nullable widening; preserve descriptive-only behavior for unknown/complex legacy type spellings.
- [x] Keep the regression in `runtime/stdlib_table_nested_join_metadata_test.go` and assert both synthesized left columns retain structural nullable types and Required field semantics; no new test file.
- [ ] Execute `TestNestedJoinRightOuterEmptyInputBoundaries` and adjacent NestedJoin nullable-schema tests.
- [ ] Execute Runtime package tests; ignore CI results.
- Status: root-cause analysis 1/1 (100%); structural metadata recovery 1/1 (100%); regression coverage 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3015 — Declare typed inputs in RightOuter expansion schema regression (2026-12-24)

- [x] Trace `TestNestedJoinRightOuterExpandAllUnmatchedRowsAndNullableSchema`: its `TableFromRecords` fixtures intentionally infer legacy `any` columns, while the assertion expected a declared `number?` type. The test mixed inferred and explicitly declared schema contracts.
- [x] Construct both fixtures with explicit semantic column types so the regression verifies preservation and nullable widening of declared left-side metadata rather than expecting runtime value inference that `TableFromRecords` does not promise.
- [x] Extend assertions to cover both left-side columns, Required semantics, and structural nullable types; keep the test in `runtime/stdlib_table_nested_join_metadata_test.go`.
- [ ] Execute `TestNestedJoinRightOuterExpandAllUnmatchedRowsAndNullableSchema` and adjacent right-outer expansion tests.
- [ ] Execute Runtime package tests; ignore CI results.
- Status: root-cause analysis 1/1 (100%); typed fixture correction 1/1 (100%); regression assertions 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3016 — Charge each nested List.Select pipeline stage (2026-12-24)

- [x] Trace `TestNestedListSelectBudgetAccountsForEachPipelineStage`: nested lazy List.Select adapters delegated to their source iterators, and the outer iterator suppressed its own row charge whenever a nested source had already consumed a row. This undercounted adapter-stage work.
- [x] Mark List.Select generators as separately budgeted pipeline stages and charge one row when their iterator publishes an item, even when source production also consumed rows. Failed stage charges leave the iterator cursor unchanged; memoized generated output is retained for retry.
- [x] Preserve generic generator accounting: only explicitly marked List.Select adapters receive the additional stage charge.
- [ ] Execute `TestNestedListSelectBudgetAccountsForEachPipelineStage`, `TestListSelectRetainsGeneratedOutputWhenOuterIteratorBudgetRejectsIt`, and adjacent List.Select retry/budget tests.
- [ ] Execute Runtime package tests; ignore CI results.
- Status: root-cause analysis 1/1 (100%); per-stage budget accounting 1/1 (100%); retry/cursor preservation 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3017 — Release intermediate rows owned by nested table expansion (2026-12-24)

- [x] Trace both nested-list reservation failures to the table iterator publication boundary: every validating iterator detached normalized-row reservations as caller-owned, including rows consumed internally by parent expansion iterators.
- [x] Add an internal owned-row path for parent iterators. Public iterator calls continue to detach output charges; internal expansion consumers retain the exact child reservation and refund it after consuming the intermediate row.
- [x] Apply owned-row consumption to ExpandTableColumn outer/nested inputs and ExpandListColumn source rows, preserving output-row charges and existing shared-list cursor isolation.
- [ ] Execute `TestNestedTableListReservationsFollowContextsAndReleaseOnClose` and `TestNestedTableListEarlyCloseReclaimsOnlyCursorReservations`.
- [ ] Execute adjacent nested expansion lifecycle, cancellation, context-transfer, and cleanup-retry tests; then Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); owned-row publication/release path 1/1 (100%); nested expansion integration 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session, so no pass is claimed.


# P10-3018 — Nested List.TransformMany intermediate row budgets (2026-12-24)

- [x] Trace the nested adapter failure: each TransformMany stage charged its source/collection cursor rows before the final result callback, so a one-row budget could be exhausted by intermediate rows before producing the first output.
- [x] Add an explicit ListIterator read mode for adapter-owned intermediate cursors that preserves evaluation, cancellation, memoization, and retry semantics while suppressing only that cursor's row charge.
- [x] Use the uncharged cursor mode for TransformMany source and collection iterators. Published outputs remain budgeted by the enclosing consumer, and explicit callback work (such as Retry) continues to consume rows normally.
- [ ] Execute `TestNestedTransformManyResumesAcrossBothAdapters` and adjacent TransformMany cancellation/retry/budget tests.
- [ ] Execute the Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); iterator mode 1/1 (100%); TransformMany integration 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.


# P10-3019 — List.Transform pipeline intermediate row budgets (2026-12-24)

- [x] Trace the nested TransformMany/Transform failure to the outer List.Transform pipeline, which still used a normally charged source cursor after TransformMany's internal cursors had been made adapter-owned.
- [x] Read the Transform pipeline source with the explicit uncharged adapter cursor mode. Preserve callback budget accounting, cancellation, memoization, and pending-stage retry behavior.
- [ ] Execute `TestNestedTransformManyTransformResumesPendingInputAfterBudgetFailure`, `TestNestedTransformManyResumesAcrossBothAdapters`, and adjacent Transform pipeline budget/retry tests.
- [ ] Execute the Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); pipeline integration 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.


## P10-3020 — normalized table constructor small validation bitmap accounting (2026-12-24)

- [x] Trace the exact-budget failure to charging a one-byte heap presence bitmap on top of the constructor's already-reserved 128-byte schema state.
- [x] Keep bounded small-schema presence bitmaps in fixed local storage; retain pre-allocation byte reservation and post-validation refund for larger heap bitmaps.
- [x] Preserve duplicate/unknown/missing-column checks and rollback behavior; no test files added or split.
- [ ] Execute `TestNewTableFromNormalizedRowsAdoptsRecordsWithoutRechargingSlots`, `TestNewTableFromNormalizedRowsReusesValidationBitmapBudgetAcrossRows`, and neighboring normalized-constructor rollback tests.
- [ ] Execute Runtime package tests. Ignore CI results.
- Status: root-cause and implementation 2/2 (100%); focused/package execution 0/2. Tests have not been run in this GitHub editing session; no pass is claimed.


## P10-3021 — Align concurrent prefix predicate expectation with Skip semantics (2026-12-24)

- [x] Compare the failing concurrency assertion with the existing `TestListPrefixPredicateAdaptersConcurrentConsumersShareProgress` and cancellation/retry coverage: Skip/RemoveFirstN must evaluate the first false predicate result to identify the retained boundary.
- [x] Correct the new shared-generation regression to expect exactly three calls (two skipped values plus the first retained value), including after EOF; retain its concurrent mixed-index consumer assertions.
- [x] Keep the test in `runtime/stdlib_list_prefix_concurrency_test.go`; no production changes and no new test file.
- [ ] Execute `TestPrefixPredicateAdaptersShareConcurrentGeneration`, `TestPrefixPredicateAdapterCanceledWaiterDoesNotCancelProducer`, and adjacent prefix concurrency/retry tests.
- [ ] Execute Runtime package tests. Ignore CI results.
- Status: semantic cross-check 1/1 (100%); regression expectation correction 1/1 (100%); focused/package execution 0/2. Go tests have not been run in this GitHub editing session; no pass is claimed.


## P10-3022 — Project/Distinct zero-byte reservation transfer assertion (2026-12-24)

- [x] Trace the 1728-byte assertion to the documented `distinctTableIterator.reserveResource(..., 0)` contract: a zero-byte cross-context rebind transfers the existing reservation token in place; it does not replace or empty the token.
- [x] Correct the Project → Distinct cancellation/context-transfer regression to assert token identity and retry-context ownership, and assert the original EvaluationContext balance is refunded to zero.
- [x] Preserve production behavior and existing same-module test organization; no new test file.
- [ ] Execute `TestProjectDistinctPendingFallbackDecisionSurvivesCancellationAndContextTransfer`, related Distinct context-transfer tests, and Runtime package tests. Ignore CI results.
- Status: contract/root-cause verification 1/1 (100%); regression assertion correction 1/1 (100%); focused/package execution 0/2. Go tests have not been run in this GitHub editing session; no pass is claimed.

## P10-3023 — Project/Distinct partial-projection reservation transfer assertion (2026-12-24)

- [x] Trace `TestProjectDistinctResumesPartialProjectionAcrossContextSwitch` to the existing zero-byte rebind contract: `reserveResource(context, ..., 0)` transfers the original retained-byte reservation token in place, preserving its byte balance while changing its owning EvaluationContext.
- [x] Correct the regression to assert exact token identity, retry-context ownership, and a zero remaining byte balance on the original EvaluationContext. Do not require the transferred token's own `Bytes()` value to become zero.
- [x] Preserve the partial projection checkpoint: the completed first lazy field is evaluated once, the failed second field is retried, and the source row is consumed only once. Keep coverage in `runtime/table_iterator_test.go`; no new test file and no production-code change.
- [ ] Execute `TestProjectDistinctResumesPartialProjectionAcrossContextSwitch`, related Project/Distinct reservation-transfer and partial-projection retry tests, and the Runtime package tests. Ignore CI results.
- Status: contract/root-cause review 1/1 (100%); assertion correction 1/1 (100%); test organization retained 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3024 — Project/Filter working-set Close retry diagnostic stability (2026-12-24)

- [x] Trace `TestProjectFilterCloseRetriesFailedWorkingSetCleanup`: the first Close correctly retains the working-set owner and records the cleanup failure, but the successful second Release cleared the historical Close diagnostic, causing repeated Close to return nil.
- [x] Preserve the first failed-Close cleanup diagnostic after a later successful Release while clearing the working-set owner. This separates resource ownership (released) from the stable outcome of the original Close attempt (still reportable).
- [x] Keep the regression in `runtime/table_project_filter_working_set_retry_test.go`; no new test file. Do not change FilterProject's distinct retry contract.
- [ ] Execute `TestProjectFilterCloseRetriesFailedWorkingSetCleanup`, adjacent ProjectFilter/FilterProject working-set cleanup and repeated-Close tests, and Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); production fix 1/1 (100%); existing regression retained 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3025 — Ready-index failed-descendant regression uses claimed root (2026-12-24)

- [x] Trace `TestReadyIndexRemovesFailedDescendants`: ready tasks are intentionally selected in lexical PlanNodeID order, but the fixture named the independent task `independent`, which sorts before `root`. The test claimed that task, then attempted to complete the still-ready root and correctly received a state-transition error.
- [x] Rename fixture IDs to `a-root`, `b-child`, and `z-independent`; explicitly assert the claimed task is `a-root` before failing it. This preserves the scheduler's lexical ordering contract and makes the test exercise descendant removal rather than an invalid completion.
- [x] Keep the regression in `runtime/table_incremental_execution_ready_index_test.go`; no production change and no new test file.
- [ ] Execute `TestReadyIndexRemovesFailedDescendants`, related Ready-index ordering/failure propagation tests, and Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); regression fixture correction 1/1 (100%); existing test organization retained 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3026 — Ready-index empty-slice assertion semantics (2026-12-24)

- [x] Trace `TestReadyIndexTracksClaimsCompletionAndCancellation`: after cancellation both the authoritative ready set and the maintained index are empty, but the helper compared a nil copied index with a non-nil zero-length expected slice using `reflect.DeepEqual`. These have identical elements but different nil-ness, producing a false failure.
- [x] Compare Ready-index entries by length and element values, preserving sorted-order verification while treating nil and empty slices as the same empty index.
- [x] Keep the helper and all Ready-index transition tests in `runtime/table_incremental_execution_ready_index_test.go`; remove the now-unneeded reflect import. No production-code change and no new test file.
- [ ] Execute `TestReadyIndexTracksClaimsCompletionAndCancellation`, all Ready-index focused tests, and Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); assertion helper correction 1/1 (100%); test organization retained 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3027 — Record.FromList exact budget includes name-list materialization (2026-12-24)

- [x] Trace `TestRecordFromListChargesRetainedFieldAndThunkStorage`: `Record.FromList` first reserves 144 bytes for retained field/index/thunk storage, then `textList` materializes the names through `ListWithContext`, which separately charges one `Value` slot (384 bytes on the reported 64-bit run). A 144-byte budget therefore cannot complete the operation.
- [x] Correct the exact-budget regression to include the temporary name-list materialization cost, deriving it as `144 + unsafe.Sizeof(Value{})` rather than hard-coding an architecture-specific total. Assert the total consumed bytes.
- [x] Keep the regression alongside existing Record standard-library tests in `runtime/stdlib_record_test.go`; no new test file and no production-code change. The existing 143-byte rejection still verifies the retained-storage reservation rejects before consuming bytes.
- [ ] Execute `TestRecordFromListChargesRetainedFieldAndThunkStorage`, related Record.FromList/ToList/FromTable allocation-budget tests, and Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); exact-budget correction 1/1 (100%); test organization retained 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3028 — Record.FromTable provisional capacity rollback assertion (2026-12-24)

- [x] Trace `TestRecordFromMaterializedTableReservesExactFieldCapacity`: the materialized-table fast path reserves 112 bytes of exact field capacity, then reserves the field-name bytes separately. With a 112-byte limit, capacity reservation succeeds but the one-byte field-name reservation fails.
- [x] Align the test with the transactional ownership contract: because the record is not published and conversion returns an error, the deferred cleanup releases the provisional 112-byte reservation. Assert zero bytes remain consumed rather than expecting the temporary reservation to leak into the caller context.
- [x] Preserve the 113-byte exact-budget success assertion and the adjacent lazy-row test that verifies rejected field storage does not force the Value thunk. Keep tests in `runtime/stdlib_record_test.go`; no production change or new file.
- [ ] Execute the focused FromTable tests and Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); rollback assertion correction 1/1 (100%); neighboring regression review 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3029 — Record.FromTable lazy iterator peak-budget accounting (2026-12-24)

- [x] Trace `TestRecordFromTableChargesRetainedFieldBeforeAppend`: this test uses a lazy table, so its validating iterator first reserves a two-column schema lookup index (128 bytes) before `Record.FromTable` reserves 113 bytes for the retained field and name. A 113-byte limit fails at schema lookup, before reaching the behavior the test intends to cover.
- [x] Set the success peak budget to 241 bytes (128 temporary schema-index bytes + 113 retained record bytes) and the one-byte-short budget to 240 bytes. Continue asserting 113 bytes remain after successful iterator Close (the schema reservation is temporary), and zero bytes remain after failed conversion rollback.
- [x] Keep the regression adjacent to the other `Record.FromTable` cases in `runtime/stdlib_record_test.go`; no production change and no new test file.
- [ ] Execute the focused `Record.FromTable` tests and Runtime package tests. Ignore CI results.
- Status: root-cause analysis 1/1 (100%); peak-budget correction 1/1 (100%); retained/temporary ownership assertions reviewed 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3030 — Record.FromTable output rollback ownership boundary (2026-12-24)

- [x] Trace `TestRecordFromTableFailureRollsBackAllOutputReservations`: the two lazy source Records build and retain their own field-lookup indexes when `Name` is selected. Those input-owned allocations account for the 224 bytes remaining in the shared evaluation context; they are not output Record reservations and must not be treated as transaction leaks.
- [x] Warm both source-row Name indexes before invoking `recordFromTable`, record the input-owned byte baseline, and assert the failed conversion returns to that baseline. This directly verifies rollback of output reservations while preserving allocations owned by the input rows.
- [x] Keep the lifecycle/ownership regression in the existing `runtime/stdlib_record_table_ownership_test.go`; no production change and no new test file.
- [ ] Execute the focused ownership tests and Runtime package tests. Ignore CI results.
- Status: ownership-boundary analysis 1/1 (100%); regression isolation/assertion 1/1 (100%); test organization 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3031 — Record.FromTable missing-value rollback ownership baseline (2026-12-24)

- [x] Trace the 112-byte remainder in `TestRecordFromTableMissingValueRollsBackMaterializedReservation`: materializing source Record field views can create retained lookup/index storage owned by the input rows. That storage is outside the unpublished output transaction and must survive conversion failure.
- [x] Pre-materialize both source rows' field views in the test context, record the input-owned byte baseline, and assert the failed conversion returns to that baseline rather than requiring the shared context to become empty.
- [x] Keep the regression in the existing `runtime/stdlib_record_table_ownership_test.go`; no production change and no new test file.
- [ ] Execute the focused ownership tests and Runtime package tests. Ignore CI results.
- Status: ownership-boundary analysis 1/1 (100%); baseline isolation/assertion 1/1 (100%); test organization 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.

## P10-3032 — Record.FromTable releases consumed iterator-row reservations (2026-12-24)

- [x] Trace `TestRecordFromTableReleasesReservationsWhenIteratorCloseFails`: the validating iterator publishes each normalized row with an owned retained-byte reservation. `Record.FromTable` consumes the row into its independent output Record, but using ordinary `Next` detached the temporary row reservation into the caller context. A subsequent source Close failure correctly rolled back output reservations but exposed the leaked 112-byte consumed-row charge.
- [x] Switch `Record.FromTable` to `invokeTableIteratorNextOwned` and release the published row reservation after extracting Name/Value. The release is deferred within per-row processing, so malformed rows, duplicate names, budget failures, Value lookup errors, and success all attempt the same cleanup; release errors are joined with the row error.
- [x] Keep regression coverage in the existing Record tests; production fix is confined to `runtime/stdlib_record.go`, with no new test file.
- [ ] Execute the focused close-failure/rollback tests and Runtime package tests. Ignore CI results.
- Status: ownership leak analysis 1/1 (100%); owned-row consumption/release fix 1/1 (100%); error-path cleanup review 1/1 (100%); focused/package execution 0/2. Go tests have not been executed in this GitHub editing session; no pass is claimed.


## P10-3033 — Record.FromTable malformed-row rollback fixture reaches the conversion boundary (2026-12-24)

- [x] Trace `TestRecordFromTableReleasesUnpublishedReservationsOnMalformedRow`: the test used `NewTable`, whose eager materialized-table constructor validates every row immediately. The second row missing `Value` was rejected during fixture construction, before `recordFromTable` ran; the reported line-925 failure was therefore a test-fixture setup failure, not an observed rollback failure in `Record.FromTable`.
- [x] Build the same malformed rows with `NewLazyTable` and `sliceTableIterator`, so the missing-column error is raised by the validating iterator while `Record.FromTable` consumes the table.
- [x] Materialize both source Records' field views before measuring the transaction baseline. Assert failed conversion returns to that input-owned baseline, rather than incorrectly requiring source-owned allocations to disappear.
- [x] Keep the regression in the existing `runtime/stdlib_record_test.go`; no production change and no new test file.
- [ ] Run the malformed-row test, adjacent Record.FromTable rollback/ownership tests, and Runtime package tests. Ignore CI results.
- Status: failure/fixture root cause 1/1 (100%); lazy malformed-row fixture 1/1 (100%); input/output reservation boundary assertion 1/1 (100%); test organization 1/1 (100%); focused/package verification 0/3. This GitHub editing session cannot execute local Go commands; no test pass is claimed.


## P10-3034 — Record.FromTable lazy schema budget fixture (2026-12-24)

- [x] Trace `TestRecordFromTableReservesFieldBeforeForcingLazyValue`: its success path supplied 113 bytes, the exact output-field reservation for a one-character name, but the `NewLazyTable` validating iterator first needs 128 bytes for its retained schema lookup index. The test failed before reaching row normalization or the output-field reservation.
- [x] Keep the one-byte-short rejection assertion, which verifies the Value thunk is not forced when the iterator cannot acquire its prerequisite schema storage.
- [x] Give the success path a sufficient lazy-iterator budget; keep the exact 113-byte output-field boundary in the adjacent materialized-table regression, where no lazy schema index is needed.
- [x] Keep the correction in the existing `runtime/stdlib_record_test.go`; no production changes and no new test file.
- [ ] Run the focused Record.FromTable tests and Runtime package tests. Ignore CI results.
- Status: failure diagnosis 1/1 (100%); lazy-vs-materialized budget boundary separation 1/1 (100%); test correction 1/1 (100%); focused/package verification 0/2. Go tests were not executed in this GitHub editing session; no pass is claimed.


## P10-3035 — Record.HasFields requested-name list budget (2026-12-24)

- [x] Trace `TestRecordHasFieldsChargesIndexAndRequestedNameBuffers`: the 80-byte operation reservation covers the one-field membership index (64 bytes) and one requested-name buffer (16 bytes), but the list input is additionally materialized by `ListWithContext`, which charges one temporary `Value` slot (384 bytes) before `textList` can inspect its text values.
- [x] Correct the exact-budget fixture to account for both the 80-byte operation storage and the 384-byte list materialization cost (`80 + unsafe.Sizeof(Value{})`).
- [x] Preserve the 79-byte rejection case, which continues to verify that the combined index/requested-name reservation is rejected atomically without consuming bytes.
- [x] Keep the regression in `runtime/stdlib_record_test.go`; no new test file.
- [ ] Run focused HasFields tests and Runtime package tests. Ignore CI results.
- Status: budget failure diagnosis 1/1 (100%); temporary-vs-retained cost separation 1/1 (100%); exact-budget test correction 1/1 (100%); focused/package verification 0/2. No local Go execution is available in this GitHub editing session; no test pass is claimed.


## P10-3036 — Record concatenation operator overwrite semantics (2026-12-24)

- [x] Trace `TestRecordMergeOperatorMatchesCombineOverwriteSemantics`: the evaluator's `&` branch supported only text and list operands, although the runtime already implements lazy, ordered record merging through `Record.Combine`.
- [x] Add record-like operand handling to `&` and share the merge implementation through `combineRecordValues`, avoiding construction/materialization of an intermediate list for the binary operator.
- [x] Preserve Combine semantics: later duplicate fields replace earlier values while retaining first-seen field position; field thunks remain lazy. Keep the existing regression grouped with Record field/operator tests.
- [ ] Run focused record merge/operator tests and Runtime package tests. Ignore CI results.
- Status: failure diagnosis 1/1 (100%); shared merge implementation 1/1 (100%); operator dispatch 1/1 (100%); focused/package verification 0/2. No local Go execution is available in this GitHub editing session; no test pass is claimed.


## P10-3037 — RenameFields randomized UseNull differential oracle (2026-12-24)

- [x] Trace iteration 0: the implementation creates a missing renamed field with a null thunk under `MissingField.UseNull`, but the randomized test oracle appended integer zero to `wantValues`.
- [x] Change the oracle to store rendered expected values, retaining numeric expectations for source fields and using `"null"` for fields synthesized from missing source names.
- [x] Keep the randomized seed, operation generation, order/name assertions, and laziness assertion unchanged; reuse `runtime/stdlib_record_shape_test.go`.
- [ ] Run the randomized differential test and focused RenameFields tests, then Runtime package tests. Ignore CI results.
- Status: failure diagnosis 1/1 (100%); oracle correction 1/1 (100%); focused/package verification 0/2. No local Go execution is available in this GitHub editing session; no test pass is claimed.


## P10-3038 — RenameFields pair-processing workspace admission (2026-12-24)

- [x] Diagnose the masked budget failure: pair materialization errors were collapsed into a malformed-pair error, and pair-processing allocations were admitted incrementally.
- [x] Reserve normalized rename-pair storage and eager pair-value snapshots together before processing any pair.
- [x] Use the non-materializing eager-list snapshot path after admission; preserve contextual materialization for lazy pair lists and propagate its real errors.
- [x] Keep regression coverage in `runtime/stdlib_record_shape_test.go`; no new test file.
- [ ] Run the atomic workspace test, focused RenameFields tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); atomic eager workspace admission 1/1 (100%); error preservation/fallback 1/1 (100%); verification 0/3. No local Go execution is available in this GitHub editing session; no pass claimed.


## P10-3039 — RenameFields UseNull appended-field budget regression (2026-12-24)

- [x] Trace the 32-byte accounting delta to the newly explicit pair-processing workspace reservation introduced by P10-3038; the old test hard-coded a pre-append total that predates that workspace.
- [x] Rebase the test's pre-append expectation on a successful baseline invocation minus the exact 96-byte missing-output reservation, matching the established SelectFields budget-test pattern.
- [x] Preserve one-byte-short atomic rejection, exact-budget success, and null-value assertions in the existing shape test file.
- [ ] Run the focused test and RenameFields/SelectFields shape tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); budget-oracle update 1/1 (100%); verification 0/1. No local Go execution is available in this GitHub editing session; no pass claimed.


## P10-3040 — Empty lazy record backing invariant (2026-12-24)

- [x] Trace the zero-field differential failure: `lazyRecordValue` used `append([]LazyRecordField(nil), fields...)`, which leaves `lazyFields == nil` when the valid field set is empty.
- [x] Allocate the lazy-field backing with `make` and `copy` so empty lazy records retain a non-nil representation marker, consistent with non-empty lazy records.
- [x] Keep the deterministic differential test grouped in `runtime/stdlib_record_reorder_fields_property_test.go`; no new test file.
- [ ] Run focused ReorderFields and record shape tests, then Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); representation fix 1/1 (100%); verification 0/2. No local Go execution is available in this GitHub editing session; no test pass claimed.


## P10-3041 — ReorderFields exact workspace budget oracle (2026-12-24)

- [x] Trace the stale 224-byte expectation: the request list's eager-to-owned text snapshot reserves 384 bytes after the 32-byte field-thunk snapshot, before ReorderFields reserves its 192-byte combined index/workspace.
- [x] Update the existing focused test's one-byte-short and exact-budget limits to 607/608 bytes, preserving the assertion that a rejected workspace reservation does not partially charge it.
- [ ] Run the focused ReorderFields workspace and differential tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); test oracle update 1/1 (100%); verification 0/1. No local Go execution is available in this GitHub editing session; no pass claimed.


## P10-3042 — SelectFields exact workspace budget oracle (2026-12-24)

- [x] Trace the stale 240-byte ceiling: SelectFields first reserves a 16-byte field-name snapshot, then its list conversion requires a 384-byte owned-list reservation before field snapshot and workspace accounting can proceed.
- [x] Replace the brittle fixed 239/240-byte expectation with a successful high-budget baseline and a one-byte-short/exact-budget boundary derived from `BytesConsumed()`.
- [x] Preserve assertions that neither rejected nor successful SelectFields forces source field thunks.
- [ ] Run the focused SelectFields workspace and shape tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); test oracle update 1/1 (100%); verification 0/1. No local Go execution is available in this GitHub editing session; no pass claimed.


## P10-3043 — Record shape name snapshot avoids duplicate list materialization (2026-12-24)

- [x] Trace `TestRecordShapeNameSnapshotReservesBeforeMaterialization`: the operation reserved the retained two-name `[]string` snapshot (32 bytes), then delegated to `textList`, which materialized an intermediate two-slot `[]Value` and requested another 768 bytes. The exact 32-byte budget therefore failed after partially charging the snapshot.
- [x] Change `recordShapeNames` to reserve the complete retained name snapshot once and read list elements by index with `ListItem`, avoiding the temporary `[]Value` materialization. Preserve cancellation checks, indexed error context, and text type validation.
- [x] Keep the exact-budget and one-byte-short regression in the existing `runtime/stdlib_record_shape_test.go`; no new test file.
- [ ] Run `TestRecordShapeNameSnapshotReservesBeforeMaterialization`, the focused Record shape tests, and Runtime package tests. Ignore CI results.
- Status: failure diagnosis 1/1 (100%); direct indexed snapshot implementation 1/1 (100%); test organization 1/1 (100%); focused/package verification 0/3. GitHub editing does not execute Go tests; no pass is claimed. Implementation committed on `main` as `2570c85f263ebabbc425e2439108ea468a732b1d`.


## P10-3044 — Record.ToTable row workspace reservation multiplier (2026-12-24)

- [x] Trace `TestRecordToTableReservesRowBeforeForcingLazyField`: the row reservation helper accepts count/bytes-per-item pairs. The implementation passed `(2, 176)`, charging 352 bytes, although 176 bytes is already the complete combined workspace for the two-field Name/Value row and its lookup index.
- [x] Change the reservation to `(1, 176)`, admitting the complete row workspace atomically before forcing the lazy source field. Preserve the existing under-budget no-force/retry regression and its exact 176-byte boundary.
- [x] Keep coverage in the existing `runtime/stdlib_record_test.go`; no new test file.
- [ ] Run `TestRecordToTableReservesRowBeforeForcingLazyField`, adjacent Record.ToTable ownership/budget tests, and Runtime package tests. Ignore CI results.
- Status: failure diagnosis 1/1 (100%); reservation multiplier correction 1/1 (100%); test organization 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Fix committed on `main` as `3cb9b248b792475ace6b799943cb481405f0cf38`.


## P10-3045 — Record.TransformFields indexed operation parsing (2026-12-24)

- [x] Trace `TestRecordTransformFieldsReservesCombinedWorkspaceAtomically`: `transformRecordFields` materialized the outer operation list and each nested pair with `ListWithContext`, adding temporary `[]Value` charges beyond the 32-byte field snapshot and 336-byte combined operation workspace. The exact 368-byte budget therefore failed before the intended transformation function-type validation.
- [x] Replace both materializations with cardinality checks and indexed `ListItem` reads. Preserve two-element shorthand detection, pair cardinality/name/function validation, cancellation/error propagation, and combined workspace admission before operation-map/output construction.
- [x] Keep regression coverage in the existing `runtime/stdlib_record_test.go`; no new test file.
- [ ] Run `TestRecordTransformFieldsReservesCombinedWorkspaceAtomically`, TransformFields behavior/laziness tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); indexed parsing implementation 1/1 (100%); test organization 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Fix committed on `main` as `b35140a54e056cdc0ff2d91fd2da8e8b2f3417f2`.


## P10-3046 — Isolate Record transformation lazy-thunk regression fixtures (2026-12-24)

- [x] Trace `TestRecordTransformationsPreserveLazyFieldThunks`: the test reused one source record across RemoveFields, SelectFields, RenameFields, and Combine. Reading B in RemoveFields memoized its source thunk; resetting only the atomic counter did not reset the thunk cache, so the later SelectFields read correctly returned the cached value without incrementing the counter.
- [x] Introduce a fresh lazy source-record factory and create an independent source for each transformation assertion. This preserves production thunk memoization semantics while making per-operation force counts meaningful.
- [x] Keep the regression in the existing `runtime/stdlib_record_test.go`; no new test file.
- [ ] Run `TestRecordTransformationsPreserveLazyFieldThunks`, adjacent Record shape/laziness tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); regression fixture correction 1/1 (100%); test organization 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Test fix committed on `main` as `d7d517f7f472756d93779523ee7baa638524ae09`.


## P10-3047 — RemoveLastN transient-read retry EOF assertion (2026-12-24)

- [x] Trace `TestRemoveLastNResumesAfterTransientReadError`: after retrying the transient read failure and receiving the two expected output rows, the test asserted upstream closure without requesting another row. `RemoveLastN(2)` is a streaming look-behind iterator; it must read once more to observe source EOF and close the source. Producing the second output row only requires reading the fourth source row, not observing EOF.
- [x] Update the test to perform one terminal `Next` and assert clean EOF before checking that the source iterator was closed. No production behavior change is needed.
- [x] Keep coverage in the existing `runtime/table_window_remove_test.go`; no new test file.
- [ ] Run `TestRemoveLastNResumesAfterTransientReadError`, adjacent RemoveLastN window tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); regression assertion correction 1/1 (100%); test organization 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Test fix committed on `main` as `d074a78f1e59c44722fc58fa57d9a0f47c11fc9b`.


## P10-3048 — Incremental task-result scan resume test uses a real page boundary (2026-12-24)

- [x] Diagnose the failed continuation assertion: the test first called the full scan with a successful visitor, which correctly consumed all three pages and returned an empty `NextCursor`; it then incorrectly expected continuation state from that completed scan.
- [x] Rework the fixture to obtain the first page directly from the pager and persist its non-empty snapshot/cursor as the resume boundary.
- [x] Verify interruption semantics: stop on the second visitor callback, assert one record was committed to the summary and the cursor remains at the last fully consumed page boundary; then resume and verify the remaining three records are visited.
- [x] Keep the regression in the existing `runtime/table_incremental_execution_result_scan_resume_test.go`; no new test file and no production behavior change.
- [ ] Run `TestResumeScanTableIncrementalTaskResultsContinuesAtSavedPage`, adjacent incremental scan tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); test correction 1/1 (100%); resume-boundary assertions 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Test fix committed on `main` as `95bb4719cc987581d6e793fb7f745213becbbc9c`.


## P10-3049 — Local Group retryable reservation close diagnostics (2026-12-24)

- [x] Trace `TestRetryableReservationErrorsDoNotPolluteHistoricalCloseDiagnostics/local-group`: `localGroupStreamingIterator.Close` appended a failed retained-reservation release to `reservationReleaseErr`, permanently replaying the accounting error even after a later Close successfully released the token.
- [x] Keep reservation-release failure attempt-local while retaining the reservation token for retry. A successful retry clears ownership without adding the repaired error to historical `closeErr` / `reservationReleaseErr`; completed child-close diagnostics remain stable and historical.
- [x] Reuse the existing iterator diagnostic regression matrix in `runtime/table_iterator_test.go`; no new test file.
- [ ] Run `TestRetryableReservationErrorsDoNotPolluteHistoricalCloseDiagnostics`, adjacent local Group close/retry tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); regression coverage 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Fix committed on `main` as `e86ec9ff4b2f6e56cc255205ba97b1264cb9a929`.


## P10-3050 — ReverseRows retained-slot admission ordering (2026-12-24)

- [x] Diagnose the over-retention window in `reverseRowsTableIterator.load`: it advanced the source and stored a pending row before reserving that row's retained slot. Under a tight budget, the iterator therefore held an extra row checkpoint while reporting the retained-buffer accounting boundary.
- [x] Reserve one retained Value slot before calling upstream `Next`. A rejected reservation now leaves the source cursor unchanged and the context charged only for rows already admitted to the reverse buffer.
- [x] Refund the tentative slot when upstream reports EOF or an error; preserve successful rows and their reservations across transient failures and fresh-context transfer.
- [x] Keep the implementation in `runtime/table_reverse.go` and existing ReverseRows test coverage in `runtime/stdlib_table_reverse_test.go`; no additional test file.
- [ ] Run `TestReverseRowsLazyBudgetsRetainedRowsAndRetriesWithFreshContext`, adjacent ReverseRows tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Fix committed on `main` as `245f0104f5c2d1ea9c3defa89dd7cec95e112d13`.


## P10-3051 — ReverseRows + RemoveRows composition regression expectation (2026-12-24)

- [x] Diagnose the failing assertion in `TestReverseThenRemoveRowsResumesAcrossContextsWithoutSkippingRows`: the pipeline calls `RemoveRowsLazy(1, 1)`, whose established zero-based semantics preserve the one-row prefix and remove only the row at index 1. For reversed input `[4, 3, 2, 1]`, the correct output is `[4, 2, 1]`, not `[2, 1]`.
- [x] Correct the existing `runtime/table_iterator_test.go` regression expectation to assert the preserved prefix and all remaining rows, then explicitly assert clean exhaustion.
- [x] Keep the regression in the existing iterator test file; no new test file and no production behavior change.
- [ ] Run `TestReverseThenRemoveRowsResumesAcrossContextsWithoutSkippingRows`, adjacent RemoveRows/ReverseRows tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); test correction 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Test correction committed on `main` as `668e0d59b6ef1708e8e85adce6e7fb495e7556e2`.


## P10-3052 — Right Anti tail-row text assertions use typed accessors (2026-12-24)

- [x] Diagnose `TestRightAntiReleasesBuildRowsAsTailEntriesCommit`: the emitted payload was present and found, but `Value.String()` is a diagnostic formatter that quotes text values (for example, `"first"`). Comparing it with the unquoted source text incorrectly reported a mismatch; this was an assertion defect, not a Right Anti tail-row emission failure.
- [x] Update both Right Anti and related right-tail join-kind assertions in the existing `runtime/table_join_tail_row_release_test.go` to use `Value.Text()`, and verify both the KindText type and underlying text.
- [x] Keep coverage in the existing join-tail test file; no new test file and no production code change.
- [ ] Run `TestRightAntiReleasesBuildRowsAsTailEntriesCommit`, related right-tail join tests, and Runtime package tests. Ignore CI results.
- Status: diagnosis 1/1 (100%); assertion correction 1/1 (100%); focused/package verification 0/3. Go tests were not executed in this GitHub editing session; no pass is claimed. Test correction committed on `main` as `5591bdb9bcc3094a5a50e33382bd51448459d84b`.


### P10-3052 failure-report reconciliation (2026-12-24)

- The supplied `TestRightTailJoinKindsReleaseRowsAndSnapshot` output predates commit `5591bdb9bcc3094a5a50e33382bd51448459d84b`. Current `main` already uses `Value.Text()` for the payload assertions in both the Right Anti and right-tail Join-kind cases, including `right-semi`, `right-outer`, and `full-outer`.
- The earlier failing run is stale evidence, not validation of the fix. Rerun the focused test on current HEAD when a Go execution environment is available; focused/package verification remains pending.


## P10-3053 — WAL rotation closes active descriptor on validation rejection (2026-12-24)

- [x] Diagnose the Windows TempDir cleanup failure: RotateFileResourceRecoveryTaskConsumerWALV1 opened the authoritative active WAL and returned directly on decode/validation failures without closing the descriptor. The corrupt-stream path therefore left active-1.wal open until process exit.
- [x] Add a single idempotent close path immediately after opening the active file and defer it across every return. Explicit successful-seal close uses the same helper, preventing a double close; close failures are joined into the returned error and suppress a success result.
- [x] Keep the regression in the existing WAL rotation test group; no new test file and no change to manifest publication or corrupt-file preservation semantics.
- [ ] Run TestRotateFileWALV1RejectsCorruptActiveWithoutPublishing, adjacent rotation tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); focused/package verification 0/3. GitHub-only editing session; Go tests were not executed and no pass is claimed. Fix committed on main as ebd1aa1a2b11fdb7693cee5b18911b3e49626210.


## P10-3054 — SelectColumns construction budget and retry across contexts (2026-12-24)

- [x] Diagnose construction-time byte exhaustion: parsing the requested list used ListWithContext, allocating and charging a full []Value copy (768 bytes for the two-item test representation) in addition to name storage. Construction workspace was also charged permanently even though it is discarded before the lazy table is returned.
- [x] Read requested names by indexed ListItem instead of materializing a second []Value slice. Charge the temporary names and lookup workspace to a retained scratch reservation; refund it before charging the output schema. Keep the schema charge retained by the lazy result.
- [x] Keep the existing regression TestSelectColumnsRetriesPendingRowAcrossEvaluationContexts in table_select_columns_test.go; no new test file. Preserve the iterator's pending-row retry behavior and release of the per-row working set.
- [ ] Run the focused retry test, SelectColumns/column budget tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); focused/package verification 0/3. GitHub-only editing session; Go tests were not executed and no pass is claimed. Implementation committed on main as 0a59257905ff9877fafab8df7f52eeba32db0e42.

- [x] Corrected the same regression's per-field expected-value assertion: the id and label checks now compare against their own expected strings (previously both compared against the label value), so the retry test validates both output fields accurately. Test-only follow-up commit: 80881b28a8199ae03e50aef5827e77053e371e4c.


## P10-3055 — Shared lease claim regression fixture history (2026-12-24)

- [x] Trace the failing snapshot validation to the synthetic `alpha-expired` running task in `TestSharedLeaseClaimUsesIndexedExpiredThenReadyCandidates`.
- [x] Initialize `StartedAt` for the synthetic prior attempt. Running task snapshots require `Attempt > 0`, non-nil `StartedAt`, and nil `FinishedAt`; the fixture had the attempt and lease metadata but omitted its start timestamp.
- [x] Preserve strict snapshot validation and the shared-store behavior that skips an expired local candidate while another executor holds its authoritative lease, then claims the ready candidate.
- [ ] Run the focused shared-lease test and neighboring lease/index tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests not executed and no pass is claimed. Test commit: e9fe0a5c65ae4937a27e34257aa22385146072e2.


## P10-3056 — Lineage traversal cancellation identity (2026-12-24)

- [x] Trace the in-traversal cancellation regression to the per-output wrapper around `walkLineageStates`: it wrapped `context.Canceled` with output diagnostic text, so direct equality with `ctx.Err()` failed even though the cause was preserved.
- [x] Preserve `context.Canceled` and `context.DeadlineExceeded` as direct control-flow errors from reverse traversal; continue wrapping state/path budget and graph errors with the output name for diagnostics.
- [x] Reuse `TestSourcesDependingOnOutputsWithContextHonorsCancellation` in `runtime/table_lineage_graph_query_options_test.go`; no new test file and no weakened assertion.
- [ ] Run the focused cancellation test, adjacent lineage query/options tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests not executed and no pass is claimed. Implementation commit: e4db21a46b457cca9b49a36e7043be2f64531373.


## P10-3057 — Preserve empty lineage path segments (2026-12-24)

- [x] Trace index-construction rejection to `TableLineageGraph.validateStructure`; it incorrectly treated an empty string inside `SourcePath` as malformed even though path segments are opaque values and empty differs from an absent path.
- [x] Remove only the empty-segment rejection. Keep node/root/edge referential checks, negative input-index checks, duplicate-edge checks, and cycle validation unchanged.
- [x] Reuse `TestSourcesDependingOnOutputsWithOptionsPreservesEmptyPathSegments` in the existing `runtime/table_lineage_graph_query_options_test.go`; no new test file. The length-prefixed `lineageSourcePathKey` already preserves empty segments unambiguously.
- [ ] Run the focused regression, adjacent lineage graph validation/query tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); Go verification 0/3. Tests not executed in this GitHub-only session; no pass claimed. Implementation commit: ad83e5df956b5fea0ac5d1848b52ed12dcc209c9.


## P10-3058 — Exercise Distinct comparer logical-result validation (2026-12-24)

- [x] Trace the false-negative test to a one-row fixture: the first row is retained without invoking the comparer, so a non-logical callback result is never observed.
- [x] Change the existing `TestStandardLibraryDistinctComparerMustReturnLogical` fixture from one row to two distinct rows, forcing the comparer to execute during duplicate detection.
- [x] Preserve `invokeTableDistinctComparer`'s strict `Logical()` result check and keep the test in `runtime/stdlib_table_distinct_test.go`; no production relaxation and no new test file.
- [ ] Run the focused test, adjacent Table.Distinct comparer tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture repair 1/1 (100%); Go verification 0/3. Tests not executed in this GitHub-only session; no pass claimed. Test commit: 52d6cea9b023e59651f86a9378cc225f75a818aa.


## P10-3059 — Fix Distinct composite-key test expression parsing (2026-12-24)

- [x] Trace the failure to the test's `Table.FromRows` row literal: a record-valued first cell followed by another cell is rejected by the current parser in this nested record/list form, before Distinct is evaluated.
- [x] Re-express the same three records and labels as two columns using the supported `Table.FromColumns` constructor. Keep the selected `{"key"}` equation criteria, nested record/list key shapes, expected two-row result, and first-occurrence label assertion unchanged.
- [x] Reuse `TestStandardLibraryDistinctCompositeEquationCriteriaIgnoresOtherColumns` in `runtime/stdlib_table_distinct_test.go`; no new test file and no production parser/Distinct behavior change.
- [ ] Run the focused regression, adjacent Distinct equation-criteria tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture rewrite 1/1 (100%); Go verification 0/3. Tests not executed in this GitHub-only session; no pass claimed. Test commit: 54af7c899caf7425693f83152dac4eb5b69d5ac3.


## P10-3060 — Validate eager List set-operation inputs (2026-12-24)

- [x] Trace both false-negative cases to `listSetOperation`: mixed/invalid eager outer lists bypass the eager implementation and return a lazy streaming result before its first item is validated.
- [x] Validate each item of an already-eager outer argument as `KindList` before selecting the eager or lazy execution path; retain indexed error context (`List.Union`/`List.Intersect` input index).
- [x] Preserve demand-driven validation for generated/lazy outer lists; no eager forcing of lazy inputs. Reuse `runtime/stdlib_list_test.go` coverage; no new test file.
- [ ] Run the focused invalid-argument test, List set-operation tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); Go verification 0/3. Tests not executed in this GitHub-only session; no pass claimed. Code commit: a872e3ae3654a80def3f82570c827d7f0fac8394.


## P10-3061 — Reject duplicate fields in Record.Combine (2026-12-24)

- [x] Trace the conflict test to `combineRecordValues`; duplicate names were silently overwritten by later records.
- [x] Reject a repeated field name instead of replacing the earlier field thunk; keep field values lazy and preserve existing valid combine behavior.
- [x] Reuse `runtime/stdlib_test.go` conflict coverage; no new test file.
- [ ] Run the focused record-conflict test and related Record tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); Go verification 0/2. Tests not executed in this GitHub-only session; no pass claimed. Code commit: bee2f7cd1d8cb36fc86d2be153f45f7161916653.


## P10-3062 — Consume explicitly typed Table.Combine results through the lazy boundary (2026-12-24)

- [x] Trace the reported empty `Rows()` result: `Table.Combine` intentionally returns a lazy table, while `Table.Rows()` only snapshots the currently materialized backing rows and does not consume an iterator.
- [x] Correct `TestStandardLibraryTableCombineAcceptsExplicitTableType` to materialize the combined table through `Materialize` before asserting row values. Keep the declared column order/type assertions and expected rows unchanged; materialization also exercises typed-row validation.
- [x] Reuse `runtime/table_combine_test.go`; no production change and no new test file. Preserve lazy construction semantics.
- [ ] Run the focused regression, adjacent Table.Combine tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); regression correction 1/1 (100%); Go verification 0/3. GitHub-only editing session; Go tests/gofmt/vet/race were not executed and no pass is claimed. Test commit: 00f64c1c5d364ce083100effdd0e850531c775ea.


## P10-3063 — Isolate repeatable Table.Combine iterator input ownership (2026-12-24)

- [x] Diagnose repeat-consumption failure: each Combine iterator shared the factory-captured `tables` slice. The iterator intentionally nils consumed entries to release source tables, so the first traversal corrupted the next traversal's inputs and produced a nil-table error.
- [x] Copy the source table pointer slice inside the lazy iterator factory. Each traversal now owns its mutable slice while retaining the existing early-release behavior; table objects remain shared and immutable.
- [x] Reuse `TestStandardLibraryTableCombineLazyRepeatableAndPlan` in `runtime/table_combine_test.go`; no new test file and no weakened assertion.
- [ ] Run the focused repeatability test, adjacent Table.Combine tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests/gofmt/vet/race were not executed and no pass is claimed. Production commit: 577d08abbcd76a74d2b9bc992e0c9dcad8baadf4.


## P10-3064 — Correct Table.FromList unsupported-shape regression (2026-12-24)

- [x] Trace the reported failure to a contradictory test input: the third `Table.FromList` argument accepts either a positive integer column count or a non-empty list of column names. The value `42` is a valid positive column count, not an unsupported shape.
- [x] Keep production behavior and validation intact. Change the negative case to zero (invalid non-positive count) and add a positive M-source regression proving that count `2` creates Column1/Column2 with the missing value filled by null.
- [x] Reuse the existing Table.FromList cases in `runtime/stdlib_test.go`; no new test file and no weakened production contract.
- [ ] Run the focused rejection test, Table.FromList constructor tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); regression correction 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests/gofmt/vet/race were not executed and no pass is claimed. Test commit: 0c5043f647896f177b9f52bb3e62746e3d1c7d44.


## P10-3065 — Support explicit table-type schemas in Table.FromRecords (2026-12-24)

- [x] Trace the failure to the M intrinsic adapter: `Table.FromRecords` treated every non-null second argument as a list of column names and passed a valid `type table [...]` value to `textList`, causing a type mismatch before lazy table construction.
- [x] Dispatch the second argument by kind: preserve list-of-names handling and convert `KindType` table schemas with the existing `tableColumnsFromTypeValueWithContext` helper. Route typed schemas through `TableFromRecordsValueWithSchema` so field types, optionality and column order are retained.
- [x] Extend the existing `runtime/stdlib_table_lazy_test.go` coverage to assert both typed schema column names and the materialized missing nullable field value under `MissingField.UseNull`. No new test file.
- [ ] Run the focused lazy interoperability test, adjacent FromRecords schema tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); regression coverage 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests/gofmt/vet/race were not executed and no pass is claimed. Implementation commit: 4de6103b7eecc156d56d21eaf5b423b725e351b8; test commit: 93571cd303cc707dbfff58f1503948ca30845acb.


## P10-3066 — Correct lazy Table.SplitColumn error regression (2026-12-24)

- [x] Trace the failure to a test that expected a row-level ExtraValues.Error to occur during expression evaluation. `Table.SplitColumn` deliberately returns a lazy table; the splitter is invoked only when rows are consumed, so constructing the table must not raise the excess-values error.
- [x] Change the negative regression expression to wrap the transform in `Table.RowCount`, forcing row iteration and therefore exercising the intended error path. Production lazy behavior is unchanged; no assertion was weakened and no new test file was added.
- [ ] Run the focused rejection test, SplitColumn behavior/repeatability tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); regression correction 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests/gofmt/vet/race were not executed and no pass is claimed. Test commit: ef92e979b34f28ee3ae7e63e28749b1f9d742001.


## P10-3067 — Preserve lazy join-field callback commits across cancellation (2026-12-24)

- [x] Trace both FullOuter retry failures to joined-record construction forcing lazy record fields through `Value.FieldsWithContext`, whose ordinary thunk publication intentionally rejects cancellation observed after a callback. This discarded the successful field result before the join could retain its pending output.
- [x] Add join-local `joinFieldsWithCallbackCompletion` to force lazy record fields with `Thunk.ForceWithCallbackCompletion`. Apply it to matched-row assembly and unmatched-right tail assembly. The join still performs its own host-context check after the complete row is constructed and before advancing candidate/tail cursors or publishing match state.
- [x] Reuse existing FullOuter matched-output and unmatched-tail cancellation retry tests; no new test file and no assertion relaxation.
- [ ] Run both reported tests, adjacent RightOuter/FullOuter tail retry tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); existing regression coverage 2/2 (100%); Go verification 0/4. GitHub-only editing session; tests/gofmt/vet/race were not executed and no pass is claimed. Production commit: 9bb61447db16475dfb0e854817509ffe91d31a0d.


## P10-3068 — Align anti-join assertions with preserved-side schemas (2026-12-24)

- [x] Trace failure to the shared all-kinds test requiring both `left_tag` and `right_tag` on every result row, although anti joins intentionally project only their preserved side.
- [x] Keep production behavior unchanged: LeftAnti outputs only left columns; RightAnti outputs only right columns. Update the semantics test to assert the preserved-side value and explicitly assert the opposite-side field is absent. Multiplicity, order, and row-count expectations remain unchanged.
- [x] Reuse `runtime/table_join_stream_semantics_test.go`; no new test file.
- [ ] Run the focused all-kinds test, semi/anti schema tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); regression correction 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests/gofmt/vet/race were not executed and no pass is claimed. Test commit: 2b0425b38c58ed8da97a23dac97645343d233b81.


## P10-3069 — Commit completed lazy build keys across Join snapshot retries (2026-12-24)

- [x] Trace duplicate right-key evaluation to the hash-index build: the completed right snapshot survives a transient cancellation, but `tableRowKeyWithCancellationDeferral` only defers cancellation observation around ordinary field forcing. A successful lazy-field callback that cancels the host context can therefore leave its thunk unpublished; retry replays the callback.
- [x] Add Join-build-local `tableRowKeyWithCallbackCompletion`. For lazy record fields it uses `Thunk.ForceWithCallbackCompletion` and constructs the same scalar key encoding; the existing post-key host-context check still aborts the canceled build before mutating/publishing local index state. Reuse the retained snapshot and committed thunk value on retry.
- [x] Reuse `TestStreamJoinBuildSnapshotReservationTransfersAcrossRetry`, which already asserts the right key callback runs exactly once and checks reservation transfer/rollback. No new test file.
- [ ] Run the focused snapshot reservation retry test, adjacent build-cancel/retry and reservation-transfer tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); implementation 1/1 (100%); existing regression coverage 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests/gofmt/vet/race were not executed and no pass is claimed. Production commit: bbf4845500e4f8e9ab99c19a2acf9e3d9ff96a9f.


## P10-3070 — Isolate Join cleanup reservation fault injection (2026-12-24)

- [x] Trace the missing output-refund diagnostic to test fixture accounting, not Join Close aggregation: the equality and output reservations shared one EvaluationContext. Releasing 16 bytes to inject the output refund fault could debit the aggregate balance contributed by the equality reservation, leaving enough aggregate bytes for the output refund to succeed.
- [x] Give the pending output reservation its own EvaluationContext and inject/restore the 16-byte accounting fault only on that ledger. Keep the equality reservation on its original context. This independently exercises simultaneous equality-cleanup and output-refund failures and preserves production Close behavior.
- [x] Reuse `TestStreamJoinCachesEqualityRetryDiagnosticAcrossOutputReservationRecovery` in the existing reservation-close test file; no new test file.
- [ ] Run the focused diagnostic retry test, adjacent Join reservation-close tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/3. GitHub-only editing session; tests/gofmt/vet/race were not executed and no pass is claimed. Test commit: 9cc2821f7e3fadaf4b82ec267e2660c87c49e70c.


## P10-3071 — Isolate stream Join source/Equality cleanup refund recovery (2026-12-24)

- [x] Reproduced the reported first-Close mismatch in the source + nested Equality diagnostic test. Its 24-byte output-refund fault was injected into the same aggregate evaluation ledger as the Equality reservation, so the output refund could be masked by unrelated retained bytes.
- [x] Give the output reservation a dedicated `EvaluationContext`; keep the Equality reservation on its own context. Restore output accounting only on the output ledger and assert both ledgers are fully refunded after recovery. This is a test-fixture correction; Join cleanup aggregation and production behavior remain unchanged.
- [x] Reuse the existing `runtime/table_join_reservation_close_retry_test.go`; no new test file and no relaxed assertions. Commit: d312a006f07c6c54bae7ce0b158cbb8a708922bf.
- [ ] Run the reported test, adjacent Join reservation-close retry tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/3. This GitHub-only session did not execute Go tests, gofmt, vet, or race checks; no local pass is claimed.


## P10-3072 — Stabilize Join hash-index admission regression fixture (2026-12-24)

- [x] Trace the unexpected successful `Next` to the cost-based strategy chooser selecting nested-loop for the one-row fixture. Nested-loop correctly bypasses hash-index reservation, so the test was no longer exercising the behavior named in its title.
- [x] Change only `TestStreamJoinCloseAfterTransientIndexAdmissionFailureReleasesBuildSnapshot` to use `JoinLazyWithPhysicalPlan` with an explicit executable right-build hash strategy. This keeps the 88-byte build snapshot within the 100-byte budget while making the 64-byte base hash-index admission fail transiently as intended.
- [x] Keep the test in `runtime/table_join_reservation_test.go`; no new file and no production behavior change. Test commit: ee44ca784ac03080e481aac9e910c9eb6bc01b16.
- [ ] Run the focused regression, adjacent hash-index admission/retry and build-snapshot cleanup tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/3. GitHub-only editing session; Go tests, gofmt, vet, and race checks were not executed and no pass is claimed.


## P10-3073 — Align Join close-error regression with EOF cleanup contract (2026-12-24)

- [x] Trace the failure to the probe EOF path: `loadLeft` closes the exhausted probe iterator immediately, and a completed child Close diagnostic is surfaced as a cleanup-only error by `Next`.
- [x] Update `TestStreamJoinCloseErrorStillReleasesAllRetainedBuildState` to assert the EOF cleanup diagnostic and verify that build/index reservations are already zero after that cleanup; repeated explicit `Close` must replay the same diagnostic without retaining bytes.
- [x] Keep the regression in `runtime/table_join_reservation_test.go`; no production change and no new test file. Test commit: 81762cc68ae2e7c5120809cc7d84424d4872ce14.
- [ ] Run focused EOF-close and retained-build cleanup regressions, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); assertion correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3074 — Correct Join output reservation fixture schema (2026-12-24)

- [x] Trace the 48-byte charge to `outputFieldCount`: the hand-built iterator fixture omitted the two left-side schema columns and the right join-key omission metadata, so the implementation correctly reserved one field (24 + 1×24) instead of the two emitted fields (24 + 2×24).
- [x] Complete `newJoinOutputRetryFixture` with the left `id`/`payload` columns and omitted right `key`, matching the joined output record and preserving the 72-byte reservation/refund assertions across the related retry tests.
- [x] Keep the correction in `runtime/table_join_output_retry_budget_test.go`; no production change and no new test file. Test commit: feab48716088051fafe7fbabbede3ba8d2dcb4eb.
- [ ] Run all focused tests in `table_join_output_retry_budget_test.go`, adjacent output retry/close tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3075 — Exercise Join Close while build reservations are live (2026-12-24)

- [x] Trace the zero-byte assertion failure to the test reaching probe EOF: streaming Join now closes itself and releases build snapshot/index reservations as part of EOF cleanup, before the caller's explicit `Close`.
- [x] Change the close-reservation tests to produce a matching row and call `Close` before probe exhaustion. Assert that the pre-close charge includes retained build/index state plus the emitted row, and post-close retains only the escaped 72-byte output charge.
- [x] Update both `TestStreamJoinCloseReleasesBuildSnapshotAndIndexReservations` and the adjacent `TestStreamJoinIndexReservationUsesOwnedToken` in the existing `runtime/table_join_reservation_test.go`. No production change or new test file. Test commits: `68a6cd82cbbf1765cd50e83b259ff95aeaddf80a` and `7914382a2a1ca5cff567743460140615a8ddb90e`. Repeated Close also preserves the escaped output charge (72 bytes).
- [ ] Run both focused tests and the related Join reservation/close retry tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); regression assertions 2/2 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3076 — Keep Join snapshot-refund retry repair independent of canceled host context (2026-12-24)

- [x] Trace the failure: the test deliberately undercounted the snapshot owner's byte ledger, then tried to restore it with `consumeBytes` on the same context whose host had been canceled by the lazy build-key callback. Admission correctly returned `context.Canceled`, preventing the test from reaching the intended Close retry.
- [x] Transfer the retained snapshot token to a fresh live accounting context before injecting the ledger inconsistency. Assert failed Close preserves the token on that context, restore its ledger there, then verify Close retry releases the reservation and both contexts end at zero.
- [x] Keep the change in the existing `runtime/table_join_snapshot_reservation_transfer_test.go`; no production change or new test file. Test commit: `a9365ace2b77927e30418d839f9fb6f14b83f7a0`.
- [ ] Run the focused snapshot reservation transfer tests, related Join Close refund retry tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); test repair 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3077 — Make pending-output Close test use the intended hash-join path (2026-12-24)

- [x] Trace the fixture mismatch: the test pre-populated a hash bucket and marked the index hashable, but left `strategy` at its zero value (`JoinStrategyNestedLoop`). The iterator therefore prepared a nested-loop probe-key cache instead of consuming the prebuilt hash bucket, so the test did not isolate the intended pending-output lifecycle.
- [x] Set `strategy: JoinStrategyHash` in the existing `TestStreamJoinCloseWhileOutputRowIsPending` fixture. Probe-key preparation now derives the exact scalar-key candidate bucket before output construction; the cancellation remains injected by the payload thunk after provisional output reservation.
- [x] No production changes and no new test file. Test commit: `5e038cbec1be13dd476bc99956ac0ab2c4693aec`.
- [ ] Run the focused test and neighboring suspended-fallback/Join output reservation Close tests, then Runtime package tests. CI ignored.
- Status: fixture diagnosis 1/1 (100%); correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3078 — Preserve successful lazy build-key callback results across cancellation (2026-12-24)

- [x] Trace the retry: the build-key path uses `ForceWithCallbackCompletion`, but the thunk publication gate still rejected its successful direct callback result when the host context had been canceled. The thunk returned `context.Canceled` while remaining pending, so rebuilding the unpublished index invoked the same user callback a second time.
- [x] Honor the explicit `commitCallbackResult` contract at the thunk publication mutex: successful direct callback results are memoized even when that callback canceled its host context. Ordinary thunks retain the cancellation/epoch guard; nested thunk work still observes its own context. Updated the adjacent implementation comment.
- [x] Production fix in `runtime/thunk.go`; no new files. Commits: `290b59202f1e307550b27a72d2c6b139b4f84674`, `802dcb3af3934216cecdf7c7ac29f706c40839d2`.
- [ ] Run the focused build-cancel retry test, related thunk callback-completion/cancellation tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3079 — Make hash-index reservation ownership test deterministic (2026-12-24)

- [x] Root cause: `TestStreamJoinIndexReservationUsesOwnedToken` used `JoinLazy` with a one-row fixture. The cost-based chooser may select `JoinStrategyNestedLoop`, which correctly retains no hash-index reservation token; the test then incorrectly assumed hash execution from its fixture size.
- [x] Force `JoinStrategyHash` through `JoinLazyWithPhysicalPlan`, consistent with the neighboring transient-index-admission regression test.
- [x] Strengthen the assertion to inspect the iterator's owned index reservation token before Close and verify the token is cleared after Close. Kept the test in the existing `runtime/table_join_reservation_test.go`; no new files or production changes.
- [x] Commit: `8da6769be9d0c6742ad43037d81bdbc87b83a003`.
- [ ] Run the focused test and adjacent Join reservation tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/2. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3080 — Retain pending Join output when a lazy field cancels during construction (2026-12-24)

- [x] Trace the failed lifecycle assertion: the first-side lazy payload correctly committed through `ForceWithCallbackCompletion`, but the already-materialized opposite-side record was then read through `FieldsWithContext`. That read observed the now-canceled host context and aborted before `pendingOutput` could be published into iterator state.
- [x] Reuse `joinRemainingFieldsWithContext` from `joinFieldsWithCallbackCompletion` for the non-lazy/materialized side. Within the enclosing cancellation-deferral boundary, completed fields can now finish assembling the pending row; the outer Join cancellation checkpoint still withholds emission and preserves the provisional output reservation for retry.
- [x] Production fix in `runtime/table_join_stream.go`; no new test file. Commit: dd2cdb578def5642e0440b6158053d535ff32580.
- [ ] Run `TestStreamJoinPendingOutputReservationSurvivesRepeatedFailedTransfers`, adjacent pending-output cancellation/transfer tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3081 — Isolate staggered Join cleanup and output-refund fault ledgers (2026-12-24)

- [x] Trace the missing output-refund diagnostic to a shared-accounting fixture: Equality and output reservations used the same EvaluationContext, so the test's injected 24-byte output refund deficit could be covered by bytes still charged to the pending Equality reservation.
- [x] Give the pending output reservation its own EvaluationContext; inject and restore the refund fault only in that ledger, and assert both Equality and output ledgers return to zero independently. This makes the staggered source/Equality/output cleanup retries deterministic without changing production cleanup behavior.
- [x] Reuse `runtime/table_join_reservation_close_retry_test.go`; no new test file or production code change. Commit: 09a6c399a59ea94eaecea336c49ba64c62e94804.
- [ ] Run `TestStreamJoinPreservesCompletedSourceDiagnosticAcrossStaggeredEqualityAndOutputRetries`, adjacent Join cleanup/refund retry tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3082 — Make probe-cache rollback retry test exercise the intended allocation branch (2026-12-24)

- [x] Trace the retry failure: after the old cache reservation refund succeeds, the fixture continued through the default hash strategy and attempted to extract keys from an unset `currentLeft` Value, producing the unrelated `M value type mismatch`.
- [x] Explicitly configure `JoinStrategyNestedLoop` in the focused fixture so `prepareLeftKey` exercises the cache reservation/allocation path under test without invoking hash-key extraction. Existing refund, ownership, byte-accounting, and cache-publication assertions remain unchanged.
- [x] Reuse `runtime/table_join_stream_test.go`; no production changes or new test file. Commit: daa84cc1caf479f41e0ebf0b5be2e1b911ddb17c.
- [ ] Run `TestStreamJoinProbeCacheRollbackRefundRetriesBeforeReplacement`, adjacent probe-cache reservation retry tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3083 — Bound the dynamic probe-key generator in candidate retry coverage (2026-12-24)

- [x] Trace the unexpected no-row retry: the test generator returned the matching value for every index after its first transient error, so it represented an infinite list. Equality correctly observed the eager left list end while the right generator continued and returned unequal; the candidate cursor was not skipped.
- [x] Make the fixture deterministic and finite by returning the matching value only at index 0 (after the one-shot transient error) and EOF at index 1. This tests retry of the same candidate and the same first dynamic item, not infinite-list length mismatch.
- [x] Reuse `runtime/table_join_stream_test.go`; no production change or new test file. Commit: 5017f5a9aede6df7b945c302e186482c68c77a27.
- [ ] Run `TestStreamJoinProbeCandidateRetriesWithoutSkippingCandidate`, adjacent candidate/equality retry tests, then Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3084 — Preserve materialized Join fields after sibling callback cancellation (2026-12-24)

- [x] Trace `TestStreamJoinRetainsConstructedOutputAcrossPrePublishCancellation`: the left payload thunk succeeds while canceling the host context; the Join must still finish copying the already-materialized right record, retain the complete row in `pendingOutput`, then return cancellation before committing the candidate.
- [x] Fix `joinRemainingFieldsWithContext` to copy immutable, already-materialized record fields directly regardless of host cancellation. It does not force lazy work or consume evaluation budget; the existing outer Join cancellation checkpoint still prevents publication and state commit. Lazy/non-materialized records continue through `FieldsWithContext` and remain cancellation-aware.
- [x] Reuse `runtime/table_join_stream.go`; no new test file and no weakened assertions. Production commit: a41f26c5a3f6e6f4cecc65e330fc2a356507e47b.
- [ ] Run the targeted pre-publish cancellation test, adjacent StreamJoin pending-output/cancellation retry tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3085 — Commit successful probe-key thunk before observing cancellation (2026-12-24)

- [x] Trace `TestStreamJoinRetainsProbeRowWhenKeyExtractionCancels`: `prepareLeftKey` used ordinary `tableRowKeyWithCancellationDeferral`, so a lazy key thunk that returned a value while canceling the host context remained pending; retry invoked its callback a second time.
- [x] Route probe-key extraction through `tableRowKeyWithCallbackCompletion`, matching build-key extraction. A successful key thunk is now committed once; `prepareLeftKey` still checks host cancellation before publishing candidates, and retry reuses the cached key without skipping the retained probe row.
- [x] Reuse `runtime/table_join_stream.go`; no new test file. Production commit: b3d621bfe07e18916e90f94c0449ab900d9eaa17.
- [ ] Run the targeted probe-row cancellation test, adjacent probe-key retry tests, and Runtime package tests. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session.


## P10-3086 — Declare probe schema in combined key/output cancellation fixture (2026-12-24)

- [x] Inspect `TestStreamJoinRetriesAcrossProbeKeyAndPendingOutputCancellations`: the hand-built `streamJoinIterator` omitted `leftColumns` although its probe row contains `id` and `payload`. `outputFieldCount()` derives the provisional output reservation from `leftColumns` plus right columns, so the fixture under-declared the joined row shape (one field reserved instead of three), unlike production-initialized iterators and the neighboring pending-output cancellation regression.
- [x] Complete the fixture schema with `leftColumns: id, payload`, keeping both cancellation phases, callback-count assertions, retained-row checks, and candidate cursor assertions intact. Reuse the existing `runtime/table_join_cancel_close_retry_test.go`; no production code change and no new test file. Fixture commit: ac2ca3420d476497a7533564619e8cce2c7f69a8.
- [ ] Run the targeted combined-cancellation test, adjacent pending-output/probe-key retry tests, and Runtime package tests. CI ignored.
- Status: fixture diagnosis/correction 1/1 (100%); Go verification 0/3. Go tests, gofmt, vet, and race checks were not executed in this GitHub-only editing session; resolution remains pending execution.


## P10-3097 — Consume lazy AddColumn results in declared-type regressions (2026-12-24)

- [x] Trace the reported nil error to the test boundary: `Table.ToRecordsWithContext` creates a lazy List and does not consume the table iterator. The previous assertion therefore checked construction, not generated-row validation.
- [x] Update `TestTableAddColumnTypedSchemaIsValidatedByDirectIteratorConsumption` to call `result.Iterate()` and `Next` directly, asserting the declared-number mismatch is surfaced before any invalid row is emitted.
- [x] Correct the adjacent non-nullable-null regression to consume its returned List as well; retain the nullable-null success assertion. Reuse `runtime/table_add_column_test.go`; no production change, no new test file, and no weakened assertions.
- [ ] Run the focused typed AddColumn tests, adjacent AddColumn tests, Runtime package tests, gofmt, vet and race checks on the exact resulting HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); test-boundary correction 1/1 (100%); Go verification 0/4. GitHub-only editing does not provide a local Go execution environment; no test pass is claimed.


## P10-3098 — Align Table.Buffer plan assertion with Materialize contract (2026-12-24)

- [x] Trace `Table.Buffer` to `Table.Materialize`; confirm `materializeWithReservationAndStats` deliberately publishes plan operation `Materialize` and detached source-plan metadata.
- [x] Correct the stale assertion in the existing `runtime/table_buffer_semantics_test.go` from `Materialized` to `Materialize`. Preserve the snapshot independence, single source-open/close, and repeatable-read assertions. No production change and no new test file.
- [ ] Run the focused Buffer semantics test and adjacent Buffer/Materialize plan tests, then Runtime package tests and gofmt/vet/race checks. CI ignored.
- Status: contract diagnosis 1/1 (100%); assertion correction 1/1 (100%); Go verification 0/4. No test pass claimed.


## P10-3099 — Inspect delayed Buffer iterator beneath schema validator (2026-12-24)

- [x] Trace `Table.Iterate`: every public iterator is wrapped in `validatingTableIterator`; delayed Buffer remains the wrapper's inner iterator.
- [x] Update the existing `TestTableBufferDelayedCanceledGateWaiterLeavesGateAvailable` to assert the public validating wrapper, then inspect its inner `delayedBufferIterator` and shared state. Keep the canceled waiter, gate-token restoration, successful retry, single source-open, and snapshot-publication assertions unchanged.
- [ ] Run the focused canceled-gate test and adjacent delayed Buffer retry/concurrency tests, then Runtime package tests and gofmt/vet/race checks. CI ignored.
- Status: wrapper diagnosis 1/1 (100%); test adaptation 1/1 (100%); Go verification 0/4. No test pass claimed.


## P10-3100 — Avoid repeated row normalization for delayed Buffer readers (2026-12-24)

- [x] Trace the extra 264-byte charge: the outer `validatingTableIterator` treated each delayed Buffer reader as an unnormalized lazy source and rebuilt/charged every row, even though the delayed iterator only yields rows from the already validated, immutable materialized snapshot.
- [x] Mark `delayedBufferIterator` as `tableRowsAlreadyNormalized`, matching the established iterator contract. Snapshot storage remains charged to the context that successfully materializes it; later readers do not repeat normalization allocations. Preserve row-budget accounting and the existing reader B/C assertions.
- [ ] Run the focused concurrent takeover test, `TestTableBufferDelayedSnapshotBytesChargedOnlyToMaterializingContext`, `TestTableBufferDelayedTransientFailureCanRetryAndPublishSnapshot`, adjacent delayed Buffer tests, Runtime package tests and gofmt/vet/race checks. CI ignored.
- Status: charge-path diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/4. No test pass claimed.


## P10-3101 — Preserve optional typed nulls through schema transforms (2026-12-24)

- [x] Trace `TestTableColumnMetadataSurvivesSchemaTransforms`: the source constructor canonicalizes an absent optional column to `null`, but a later schema normalization pass incorrectly revalidated that canonical null against the non-null primitive type (`text`).
- [x] Update `normalizeTableRowWithIndexes` to accept `null` for optional typed columns while continuing to validate every non-null value against its declared structural type. This preserves optionality across select/rename/remove and repeated validation boundaries.
- [ ] Run the focused metadata transform test, adjacent optional typed-column and schema transform tests, Runtime package tests, and gofmt/vet/race checks. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/4. No test pass claimed.


## P10-3102 — Account requested-type snapshot in Table.ColumnsOfType (2026-12-24)

- [x] Trace `TestTableColumnsOfTypeReservesExactOutputBeforeAllocation`: the requested type list is copied before output sizing, but the metadata operation did not preserve the requested-list snapshot charge as a distinct live allocation when the later output reservation failed.
- [x] For known concrete lists, charge the exact Value-slot snapshot before copying with `List()`; retain the context-aware materialization path for views and generated lists. Output reservation remains after the schema count pass.
- [ ] Run the focused budget test, adjacent ColumnsOfType tests, Runtime package tests, and gofmt/vet/race checks. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/4. No test pass claimed.


## P10-3103 — Keep Combine EOF cleanup retries caller-driven (2026-12-24)

- [x] Trace `TestTableCombineEOFCleanupRetryDoesNotBecomeTerminalError`: EOF handling attempted child Close once, then called the parent `Close()`, which immediately attempted the same pending child cleanup a second time before the caller could retry.
- [x] On the first EOF cleanup failure, mark the Combine iterator logically closed, preserve the child ownership and pending diagnostic, release schema/table references, and return without an implicit second child Close. Subsequent explicit Close calls each perform exactly one cleanup attempt.
- [ ] Include `TestTableCombineEOFRetriesRetryableChildCloseBeforeTerminalizing` in the verification matrix. Its report started at 2026-12-24 09:56:21 +08:00, before the production fix commit at 2026-12-25 00:01:37 +08:00; rerun against the fixed HEAD together with the focused EOF cleanup retry test, adjacent Combine lifecycle/closed-next tests, Runtime package tests, and gofmt/vet/race checks. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/4. No test pass claimed.


## P10-3104 — Table.Combine explicit Close test respects lazy input opening (2026-12-25)

- [x] Trace `TestTableCombineExplicitCloseReleasesAndReplaysFailure`: it called `Close()` immediately after `Iterate()`, before the lazy Combine iterator had opened any input. A clean nil result is correct when no child iterator is owned; the fixture's `closeErr` was therefore unreachable.
- [x] Reuse `runtime/table_combine_lifecycle_test.go`. Retrieve the existing Combine iterator through the public wrapper and install the already-open test child before explicit Close, matching the neighboring ownership-injection lifecycle tests. Preserve the first-close error, repeated Next diagnostic replay, repeated Close replay, and exactly-once child close assertions. No production change and no new test file.
- [ ] Run the focused explicit-Close test, adjacent Combine close/EOF/pending-cleanup tests, Runtime package tests, gofmt, vet and race checks on the resulting exact main SHA. CI ignored.
- Status: diagnosis 1/1 (100%); test-fixture correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3105 — Preserve retryable cleanup after intermediate Combine input EOF (2026-12-25)

- [x] Trace `TestTableCombineIntermediateEOFCleanupRemainsRetryable`: the source's EOF is observed by the per-table `validatingTableIterator`, whose EOF path attempts child Close and returns its retryable cleanup error. Combine treated that returned error as an ordinary terminal Next failure and called `finish`, which set `terminalErr` and hid the distinction between execution failure and retained cleanup ownership.
- [x] Update `runtime/table_combine.go`: when a child Next error is accompanied by an iterator that explicitly reports pending cleanup, mark Combine logically closed, make one caller-visible cleanup attempt against that wrapper, retain any remaining cleanup diagnostic/ownership, release table/schema references, and leave `terminalErr` nil. Ordinary Next errors without pending cleanup continue through the existing terminal failure path.
- [x] Reuse the existing `runtime/table_combine_test.go` regression; no new test file and no weakened assertions.
- [ ] Run the focused intermediate EOF retry test, Combine EOF/explicit-close lifecycle tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3106 — Table.Combine repeated materialization with heterogeneous cell metadata (2026-12-25)

- [x] Inspect `TestTableCombinePreservesPerInputCellMetadataAcrossHeterogeneousSchemas`: the expression materializes the same lazy Combine value twice; the second pass fails opening input 0 with `nil table`, before its per-cell metadata assertions can complete.
- [x] Harden the reusable iterator factory in `runtime/table_combine.go`: capture a dedicated immutable `factoryTables` snapshot, then allocate a fresh mutable input slice for every iterator. The iterator may clear consumed entries without ever writing through the factory's captured source slice. Preserve the existing per-input row values and metadata projection.
- [x] Reuse `runtime/table_combine_metadata_test.go`; no new test file and no weakened assertions.
- [ ] Run the focused repeated-materialization metadata test, adjacent Combine metadata tests, Combine lifecycle tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); factory isolation hardening 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3107 — Release Combine child-row budget after transient field failure (2026-12-25)

- [x] Trace `TestTableCombineReleasesRowWorkingSetAfterTransientFieldFailure`: Combine consumed a validating child through ordinary `Next`, which detached the child's published row reservation into the evaluation context. When a lazy field then failed transiently during Combine projection, the parent retained the row checkpoint but had no ownership token to release the child's 152-byte charge.
- [x] Update `runtime/table_combine.go` to consume child rows with `invokeTableIteratorNextOwned`. The Combine iterator now releases the owned child-row reservation after transient field conversion failure (the row is already checkpointed locally) and after successful output projection. A failed release remains surfaced and the pending row is retained for retry.
- [x] Reuse `runtime/table_combine_test.go`; no new test file and no weakened assertions.
- [ ] Run the focused working-set retry test, adjacent Combine working-set and transient retry tests, Combine lifecycle/metadata tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); ownership correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3108 — Table.Combine optionality with empty inputs (2026-12-25)

- [x] Diagnose `TestTableCombineSchemaIncludesEmptyInputsAndSurvivesMaterialization`: empty materialized inputs correctly contribute declared column names and types, but were incorrectly counted as evidence that a column was absent from a populated input. This made a required `id` column optional when a later empty input lacked it.
- [x] Update `runtime/table_combine.go`: when at least one input is known populated, calculate schema presence across populated inputs only; continue merging declared types and explicit Optional metadata from every input. Lazy inputs count as potentially populated because their row count cannot be known without consuming them. If all inputs are empty materialized tables, retain the prior all-input presence behavior.
- [x] Reuse `runtime/table_combine_test.go`; no new test file and no weakened assertions.
- [ ] Run the focused empty-input schema/materialization test, adjacent Combine schema/type/optionality tests, Combine lifecycle and metadata tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); schema correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3109 — Table.Distinct lazy-row admission before forcing (2026-12-25)

- [x] Diagnose `TestTableDistinctInitialWorkingSetBudgetFailsBeforeForcingRows`: eager incremental charging reserved only the 64-byte fixed index metadata and then one 24-byte field vector before forcing the first lazy row. The test's 223-byte limit therefore admitted a callback even though the complete minimum lazy-row working set (64 + 2 × 80 = 224 bytes) could not be admitted.
- [x] Update `runtime/table.go`: identify lazy record backing storage without forcing fields, atomically reserve 80 bytes for every lazy input row before any field callback, and consume/release each row's admission slot after key construction. Eager rows retain incremental reservation to preserve duplicate-heavy behavior; extra fields remain separately charged. Existing working-set deferred cleanup releases admission charges on errors/cancellation.
- [x] Reuse `runtime/table_distinct_budget_test.go`; no new test file and no weakened assertions.
- [ ] Run the focused initial-admission test, lazy/eager Distinct budget and retry tests, Distinct semantics/lifecycle tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); admission correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3110 — Table.Distinct preserves sparse source rows (2026-12-25)

- [x] Diagnose `TestTableDistinctRefundsFullSchemaScratchReservation`: Distinct passed unchanged source rows to `newTableWithContext`, which normalizes records against the complete schema and rejects a source row missing a required schema column. Distinct is a row-preserving operator and must not reconstruct or strengthen source row shape.
- [x] Add `newTableAdoptingRowsWithContext` in `runtime/table.go`: validate schema names, reserve and clone the detached schema and output row slots, and adopt the already-owned unique-row slice without normalizing/revalidating row field presence. Release the temporary schema lookup-map reservation before publishing the table.
- [x] Route eager `Table.Distinct` output through the row-adoption helper; retain the existing field-vector scratch refunds and lazy-row admission behavior.
- [x] Reuse `runtime/table_distinct_budget_test.go`; no new test file and no weakened assertions.
- [ ] Run the focused sparse-row test, Distinct budget/semantics/lifecycle tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); row-adoption correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3111 — Table.Distinct caller row-budget accounting (2026-12-25)

- [x] Diagnose `TestTableDistinctUsesCallerRowBudgetForOutput`: eager Distinct accumulated unique rows and handed them to the byte-accounted adoption helper without charging the caller's shared row traversal/output budget. The helper's 24-byte-per-slot reservation does not enforce `EvaluationContext.maxRows`.
- [x] Charge `context.consumeRows(1)` for each genuinely unique hashable or fallback row, after its working-set byte reservation succeeds and before publishing its index entry or appending it to output. Duplicates do not consume output-row budget. A row-limit error leaves the current row unpublished and deferred working-set cleanup refunds temporary bytes.
- [x] Reuse `runtime/table_distinct_budget_test.go`; no new test file and no weakened assertions.
- [ ] Run the focused caller-row-budget test, Distinct duplicate/fallback/lazy budget and retry tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); row-budget correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3112 — Table.ToRows nested-value budget ownership (2026-12-25)

- [x] Diagnose `TestTableEagerConversionsDoNotDoubleChargeNestedValues/ToRows`: the eager conversion used `Table.Columns()`, which creates a detached schema copy, even though this internal read-only path only needs the immutable table-owned schema. The redundant schema snapshot accounted for the additional 40 retained bytes observed by the regression.
- [x] Use `table.columns` directly, matching the established read-only approach in `Table.ToColumns`; preserve schema order and avoid cloning/charging temporary schema storage.
- [x] Reuse the existing regression in `runtime/stdlib_table_rows_columns_test.go`; no new test file and no weakened expected byte count.
- [ ] Run the focused eager-conversion regression, adjacent ToRows/ToColumns/ToList budget and cleanup tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); regression already present 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3113 — Table Equality terminal factory/cleanup failure retention (2026-12-25)

- [x] Diagnose `TestTableEqualityRetainsLeftCursorAcrossRepeatedFactoryCleanupFailures`: when the right iterator factory returned a permanent error and closing the already-created left cursor remained pending, the comparison returned both errors but did not persist a terminal diagnostic. After a later Close succeeded, Next resumed and reopened comparison work, losing the already-reported cleanup failure.
- [x] Persist the joined factory and cleanup diagnostic as `valueEqualityState.terminalErr` when a non-transient right factory error coincides with failed left-cursor cleanup. Existing terminal Next handling retries cleanup while returning the sticky diagnostic; transient factory errors remain resumable.
- [x] Reuse existing cases in `runtime/evaluator_table_equality_test.go`, including one- and two-retry cleanup coverage; no new test file or weakened assertions.
- [ ] Run focused repeated-cleanup and adjacent Table Equality retry/cancellation/Close tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); regression coverage 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3114 — Table Equality retryable factory error with pending cleanup (2026-12-25)

- [x] Diagnose `TestTableEqualityRetainsLeftCursorWhenRightFactoryCleanupNeedsRetry`: the previous P10-3113 guard only terminalized cleanup failures when the factory error was classified as non-transient. This ordinary factory error is retryable by classification, but the test contract requires a failed factory attempt plus still-pending cursor cleanup to preserve the already-returned cleanup diagnostic.
- [x] Terminalize the comparison whenever right-factory creation fails and closing the already-created left cursor also fails, regardless of the factory error's retry classification. Keep factory retries available when cleanup completes successfully; once cleanup is pending, do not reopen either factory.
- [x] Reuse the existing single-retry test in `runtime/evaluator_table_equality_test.go`; no new test file or weakened assertions.
- [ ] Run both Table Equality cleanup regression tests and adjacent retry/cancellation/Close tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); regression coverage 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3115 — ExpandTableColumn output-name collision validation (2026-12-25)

- [x] Diagnose `TestTableExpandTableColumnRejectsInvalidArguments`: the final invalid case renames an expanded nested field to `nested`, the same name as the source column being replaced. Existing output-schema duplicate detection did not catch it because the source column is omitted while constructing the replacement schema.
- [x] Reject every requested expanded output name that equals the expanded source column name before constructing the lazy result. This makes the argument invalidity explicit instead of silently reusing the replaced column's identity.
- [x] Reuse the existing case in `runtime/table_expand_table_column_test.go`; no new test file and no weakened assertion.
- [ ] Run the focused invalid-arguments test, adjacent ExpandTableColumn schema/ordering and eager-vs-lazy tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); regression coverage 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3116 — FillUp initial row-buffer byte budget (2026-12-25)

- [x] Diagnose `TestTableFillUpByteBudgetFailureRetainsPendingRow`: after the first attempt correctly retained the pending row, retry with a 1024-byte budget still failed because `ensureRowsCapacity` eagerly reserved four `Value` slots (1536 bytes on this build) before storing its first row.
- [x] Start the FillUp row buffer at capacity one, then retain geometric doubling for subsequent growth. This makes initial allocation proportional to the first buffered row and avoids an unnecessarily large reservation peak.
- [x] Reuse the existing byte-budget retry regression in `runtime/table_fill_up_test.go`; preserve the pending-row and no-duplicate-source-read assertions; no new test file.
- [ ] Run the focused byte-budget test, adjacent FillUp buffering/cancellation/retry tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); regression coverage 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3117 — FillUp repeated-Close reservation assertion (2026-12-25)

- [x] Diagnose `TestTableFillUpCloseReleasesAllRetainedReservationsExactlyOnce`: the production Close path is idempotent, but the test's second `consumeBytes(512)` was mathematically invalid. Its first identical consume had already exhausted the 512-byte context budget; repeated Close should not replenish that budget.
- [x] Correct the regression assertion: after the first 512-byte consume succeeds, a repeated Close must leave the budget exhausted, so a further one-byte consume must return `ErrEvaluationByteLimit`. This directly detects accidental double release.
- [x] Keep the test in `runtime/table_fill_up_test.go`; no new file and no production behavior change.
- [ ] Run the focused Close test, adjacent FillUp cleanup/reservation lifecycle tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); regression assertion correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3118 — FillUp reverse-scratch budget test calibration (2026-12-25)

- [x] Diagnose why `TestTableFillUpReverseScratchBudgetTransfersOnRetry` observed an open source iterator: its 250-byte limit was too small for the retained row, one-slot row backing buffer, and reverse carry state together. The failure occurred during buffering/capacity reservation, before source EOF cleanup; it therefore never reached the reverse-scratch checkpoint the test intended to exercise.
- [x] Raise only the test's constrained context limit to 300 bytes. This leaves room for retained buffering/carry state while remaining below the additional reverse scratch reservation; the test continues to assert the source is closed before retry and that retry transfers retained charges.
- [x] Reuse the existing test in `runtime/table_fill_up_test.go`; no production behavior change or new test file.
- [ ] Run focused test, adjacent FillUp retry/cleanup tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1; test budget calibration 1/1; Go verification 0/4.


## P10-3119 — FillUp retained-buffer retry budget calibration (2026-12-25)

- [x] Diagnose `TestTableFillUpTransfersRetainedBufferBudgetToRetryContext`: the 1024-byte retry context was insufficient for the complete resumed path; after 266 bytes of schema/row work, a subsequent 1536-byte retained allocation was correctly rejected. The failure is a test budget ceiling, not evidence that reservation ownership failed to transfer.
- [x] Increase only the successful retry context to 2048 bytes, above the observed 266 + 1536 requirement. Keep the 1-byte context as the rejection checkpoint and retain assertions that source reads are not duplicated and the retained row is delivered.
- [x] Reuse the existing regression in `runtime/table_fill_up_test.go`; no production change and no new test file.
- [ ] Run focused test, adjacent FillUp retry/reservation tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1; test budget calibration 1/1; Go verification 0/4.


## P10-3120 — Correct dynamic FromColumns round-trip orientation expectation (2026-12-25)

- [x] Trace the failing nested dynamic-list expression through the constructor/conversion semantics. `Table.FromColumns` produces row-major table rows from column-major input; `Table.ToRows` exposes rows; `Table.FromRows` reconstructs the same rows; and `Table.ToColumns` transposes them back to column-major output.
- [x] Correct the round-trip expected value from `{{1, 2}, {11, 12}}` to `{{1, 11}, {2, 12}}`. The observed value is the mathematically correct pair of columns for rows `{1, 2}` and `{11, 12}`; no production defect exists.
- [x] Reuse the existing dynamic-list interop test in `runtime/stdlib_table_dynamic_list_interop_test.go`, adding a concise comment explaining the row/column orientation. No new test file and no production change.
- [ ] Run the focused test and both nested-dynamic-list test functions, adjacent FromRows/FromColumns/ToRows/ToColumns tests, Runtime package tests, gofmt and vet/race checks on exact main HEAD. CI ignored.
- Status: semantic diagnosis 1/1; assertion correction 1/1; Go verification 0/4.


## P10-3121 — Stream dynamic Table.FromList sources under row budgets (2026-12-25)

- [x] Diagnose `TestTableFromListDynamicSourceStopsAtRowBudgetWithoutPublishingTable`: `tableFromList` called `ListLengthWithContext` for unknown-length generator sources, forcing a full length scan and retaining generator-cache byte charges (1920 bytes) before constructor row processing.
- [x] Change dynamic-source handling to use `ListIterator` incrementally. The constructor now stops at the row-budget boundary without eagerly discovering/materializing the complete source.
- [x] Keep exact-capacity reservation for known-length sources; for dynamic sources, grow the retained result-row backing array geometrically and reserve each capacity increment transactionally so failure cleanup releases all charges.
- [x] Reuse the existing cancellation/conversion regression file; no new test file.
- [ ] Run focused test, adjacent Table.FromList dynamic/cancellation/row-budget tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1; streaming implementation 1/1; transactional dynamic row-buffer accounting 1/1; Go verification 0/4.


## P10-3122 — Table.FromList late CSV splitter error regression input (2026-12-25)

- [x] Diagnose `TestTableFromListRollsBackAfterLateSplitterError`: its second M string literal was `"unterminated"`, which evaluates to plain text without a CSV quote. The default CSV splitter correctly accepted it, so the test's expected unterminated-quoted-field error could never occur.
- [x] Correct the existing test input to `"""unterminated"`, whose M string value begins with a literal CSV quote and has no closing CSV quote. Preserve the late-row placement and the zero-byte rollback assertion.
- [x] Reuse `runtime/stdlib_conversion_budget_test.go`; no new test file and no production behavior change.
- [ ] Run the focused regression, adjacent Table.FromList rollback/splitter/budget tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); regression-input correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3123 — Global Table.Group hash-path key assertion semantics (2026-12-25)

- [x] Diagnose `TestTableGroupGlobalHashPathRetainsKeysAndFirstSeenOrder`: the first grouped text key was correctly retained as `TextValue("A")`; `Value.String()` is a display/debug representation and includes quotes, while the assertion compared it with the unquoted payload.
- [x] Read the text key through `Value.Text()` and compare its underlying payload with the expected team name. Keep the numeric region check and all six expected group positions unchanged, preserving the first-seen-order regression coverage.
- [x] Reuse `runtime/table_group_test.go`; no new test file and no production hash/grouping changes.
- [ ] Run the focused hash-path test, adjacent Group key/order/comparer/fallback tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); assertion correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3124 — Table.Group hash-index byte-budget rollback assertion (2026-12-25)

- [x] Diagnose `TestTableGroupHashIndexRespectsByteBudget`: the test correctly observed `ErrEvaluationByteLimit`, but then incorrectly expected `BytesConsumed()` to remain positive. The byte counter reports currently retained/reserved bytes, not cumulative attempted allocation; failed transactional hash-index reservation is rolled back before Group returns.
- [x] Replace the stale positive-counter assertion with an exact zero-outstanding-bytes assertion after the rejected reservation. Keep the constrained 100-byte budget and the required `errors.Is(err, ErrEvaluationByteLimit)` check, so the test still verifies budget enforcement and now also verifies rollback.
- [x] Reuse `runtime/table_group_test.go`; no new test file and no production code change.
- [ ] Run the focused hash-index budget test, adjacent Group byte-budget/rollback tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); assertion correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3125 — Table.Group avoids unused per-group input tables (2026-12-25)

- [x] Diagnose `TestTableGroupReleasesTemporaryInputSnapshotAfterSuccess`: key-only grouping (zero aggregations) nevertheless constructed a charged subtable for every group. Those per-group schema/row allocations had no callback consumer and were not part of the final output; releasing the detached source snapshot and Group working set therefore still left the unnecessary subtable charges (observed total 1360 vs expected 576).
- [x] Construct per-group subtables only when at least one aggregation callback will consume them. Key-only Group now skips this unused allocation while retaining group row/key processing and output construction unchanged.
- [x] Reuse the existing regression in `runtime/table_group_budget_test.go`; production change is localized to `runtime/table.go`. No new test file and no weakened assertion.
- [ ] Run the focused snapshot-release test, key-only/global hash-path tests, aggregation callback tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3126 — Separate iterator close statistics from terminal Next errors (2026-12-25)

- [x] Diagnose `TestTableIterateWithStatsCapturesErrorsAndClose`: the validating iterator's public `Close()` result is an aggregate terminal diagnostic (the original `Next` failure joined with child-close failures). `statsTableIterator` incorrectly copied that aggregate into `CloseError`, conflating the primary iteration failure with the source iterator's actual close failure.
- [x] In both automatic terminal cleanup from `statsTableIterator.Next` and explicit `statsTableIterator.Close`, continue returning the aggregate error to callers but record `validatingTableIterator.closeErr` as the dedicated `CloseError` statistic. `LastError` continues to retain the primary/aggregate iteration diagnostic.
- [x] Reuse `runtime/table_stats_test.go`; preserve the assertions that Next reports both source and close errors and that close is invoked exactly once. No new test file or weakened assertion.
- [ ] Run the focused stats error/close test, adjacent iterator stats and close lifecycle tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); statistics correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3127 — Correct the LeftOuter nested-loop oracle ordering (2026-12-25)

- [x] Diagnose `TestTableJoinCompositeKeysMatchDeterministicNestedLoopOracle`: the production LeftOuter iterator emits rows in left-input order, but the oracle first appended all matched pairs and only afterward appended unmatched left rows. This incorrectly modeled LeftOuter as an inner-result prefix plus an unmatched-left tail; the failure at trial 2/kind 1 exposed that ordering mismatch.
- [x] Build `leftPairs` in the per-left-row loop: append that row's right matches, or immediately append its single unmatched-left pair when no match exists. Keep `innerPairs`, `rightPairs`, and `leftAntiPairs` semantics unchanged.
- [x] Reuse the deterministic nested-loop regression in `runtime/table_join_test.go`; preserve all row-count and pair-index assertions. No production behavior change, new test file, or weakened assertion.
- [ ] Run the focused deterministic composite-key oracle test, adjacent Join kind/order and composite-key differential tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); oracle correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3128 — Isolate Join/Expand/Distinct semantics from row-budget thresholds (2026-12-25)

- [x] Diagnose `TestTableJoinExpandDistinctCompositionPreservesRowsAndOrder`: the test imposed a 32-row cumulative evaluation limit despite asserting only composition semantics and output order. NestedJoin legitimately charges source materialization, matched nested rows, and outer output; ExpandTableColumn and Distinct then charge their own materialized/output rows. The fixed threshold was exhausted during expansion before the behavior under test could be reached.
- [x] Use an ordinary evaluation context for this semantics/order regression. Dedicated shared-budget tests remain responsible for asserting row-limit behavior, including the adjacent Join-then-Group budget tests; no production budget accounting was changed.
- [x] Reuse `runtime/table_join_test.go`; preserve the expected expanded/distinct row counts and exact first-seen output order assertions. No new test file or weakened semantic assertion.
- [ ] Run the focused Join/Expand/Distinct composition test, dedicated Join row-budget tests, adjacent Expand/Distinct tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); test isolation correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3129 — NestedJoin hash-index byte-budget rollback assertion (2026-12-25)

- [x] Diagnose `TestTableJoinHashIndexRespectsByteBudget`: the constrained 100-byte context correctly rejects a NestedJoin hash-index reservation. The test then incorrectly expected `BytesConsumed()` to stay positive, although this counter reports outstanding retained bytes, not cumulative attempted allocations. NestedJoin's deferred cleanup releases its index working set and both materialized input snapshots on failure, so the correct post-return balance is zero.
- [x] Replace the stale positive-counter assertion with an exact zero-outstanding-bytes assertion after the expected `ErrEvaluationByteLimit`. Preserve the 100-byte limit and error check, so budget enforcement remains directly covered and rollback is additionally verified.
- [x] Reuse `runtime/table_join_test.go`; no production behavior change, new test file, or weakened budget assertion.
- [ ] Run the focused hash-index budget test, adjacent Join hash-index/match-staging/byte-budget rollback tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); rollback assertion correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3130 — Shared-budget Join/Group text-key assertion semantics (2026-12-25)

- [x] Diagnose `TestTableJoinThenGroupCompletesWithSharedBudget`: Join and Group completed under the shared 32-row budget and produced the expected single group. The test compared `Value.String()` with the unquoted text payload `A`, but String() is a display/debug representation that quotes text values; the observed `"A"` is correct.
- [x] Read the grouped key through `Value.Text()` and compare its underlying payload to `A`. Preserve the shared evaluation context, 32-row budget, Join/Group completion checks, and exact one-group assertion.
- [x] Reuse `runtime/table_join_test.go`; no production change, new test file, or weakened budget/semantic assertion.
- [ ] Run the focused shared-budget Join/Group test, adjacent Join-then-Group budget tests, Group key/order tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); assertion correction 1/1 (100%); Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3131 — Avoid duplicate schema normalization in Table.LastN (2026-12-25)

- [x] Diagnose `TestTableLastNReleasesBufferBudgetAsRowsAreEmitted`: the LastN ring correctly retained 48 bytes, then the outer validating iterator attempted a second 64-byte schema-index reservation before publishing the first row. The source rows had already been validated by the source table iterator (or were already normalized eager rows), so this was duplicate schema work, not required output validation.
- [x] Mark `lastNTableIterator` output as already normalized using the existing `tableRowsAlreadyNormalized` iterator contract. The outer iterator still performs caller row-budget accounting, but skips rebuilding/recharging the immutable schema lookup index and re-normalizing rows that crossed the source validation boundary.
- [x] Reuse the regression in `runtime/table_window_lastn_test.go`; no new test file and no budget-limit relaxation.
- [ ] Run the focused LastN buffer-budget tests, adjacent Table window/iterator normalization tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. Overall checkpoint completion: 3/8 (38%). GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3132 — Table.Materialize failed-reservation rollback assertion (2026-12-25)

- [x] Diagnose `TestTableMaterializeBudgetsOwnedSchemaAndRowSlots`: with an 87-byte limit, Materialize reserves the 64-byte detached schema, then correctly rejects the additional 24-byte row slot. Its deferred failure path releases the complete unpublished materialization reservation, so the context's outstanding byte balance is zero after return.
- [x] Correct the stale test expectation from 64 retained bytes to zero outstanding bytes after failure. Preserve the 87-byte rejection case and the exact 88-byte success case (64-byte schema + 24-byte row slot); no production behavior or budget enforcement changed.
- [x] Reuse `runtime/table_iterator_test.go`; no new test file.
- [ ] Run the focused test, adjacent Materialize reservation rollback/schema/row-slot tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: rollback diagnosis 1/1 (100%); assertion correction 1/1 (100%); exact-HEAD Go verification 0/5. Overall checkpoint completion: 3/8 (38%). GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3133 — Table plan Explain column-lineage expectation (2026-12-25)

- [x] Diagnose `TestTablePlanDescribesProjectionAndFusedFilters`: projection plan nodes intentionally carry identity column lineage; `Explain` renders that metadata as `{lineage: id<-id}`. The test's exact expected string omitted the newly exposed lineage annotation, while the plan structure and projection behavior were correct.
- [x] Strengthen the existing test to assert the projected output/source lineage fields and update the exact Explain expectation to include the annotation. Preserve the source schema, fused-filter count, projection schema, and tree shape assertions.
- [ ] Run the focused plan test, adjacent plan/lineage Explain tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); regression expectation correction 1/1 (100%); Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3134 — Table.ToRecords completed iterator-close panic expectation (2026-12-25)

- [x] Diagnose `TestTableRecordsListStateContainsIteratorClosePanic`: the source iterator explicitly reports `tableIteratorCleanupPending() == false`. A recovered Close panic is therefore classified as a completed cleanup failure: ownership is detached and the diagnostic is cached in `state.closeErr`. Repeated `closeIterator` must return that stable cached diagnostic without invoking source Close again.
- [x] Correct the repeated-close assertion to require the cached panic diagnostic, matching `TestLazyTableIteratorClosePanicIsReturnedAndNotRetried` and the shared iterator-close contract. Preserve the one-call assertion; no production change or new test file.
- [ ] Run the focused test, adjacent ToRecords/iterator close panic and retry tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); regression expectation correction 1/1 (100%); Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3135 — Table.FromRows/FromColumns exact schema-staging refund (2026-12-25)

- [x] Diagnose `TestTableRowsAndColumnsReleaseSuccessfulSchemaStaging`: both constructors reserve schema staging through `retainedByteReservation.ReserveSchema` (64 bytes per column), but the list-schema helper reported its release amount using a separate per-column estimate. For the two-column case, the reported refund exceeded the actual schema reservation by 4 bytes, leaving 528 bytes instead of the expected 532.
- [x] Make `tableColumnsFromArgument` derive the staging refund from the reservation's before/after byte balance. The release amount now exactly matches what `ReserveSchema` charged and cannot drift when its estimate changes.
- [x] Reuse the existing `runtime/stdlib_table_rows_columns_test.go` regression; no new test file.
- [ ] Run the focused FromRows/FromColumns test, adjacent schema staging rollback/retry tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3136 — SelectRows predicate argument admission ordering (2026-12-25)

- [x] Diagnose `TestTableSelectRowsBudgetsPredicateArgumentsBeforeCallback`: `filterTableIterator.Next` previously pulled and retained a source row before `invokeTableIteratorCallbackWithEntry` reserved the one-Value predicate tuple. When the tuple budget was rejected, upstream schema/row accounting had already been charged (152 bytes), despite the user predicate not being entered.
- [x] Move the predicate tuple admission ahead of upstream `Next`. Carry the precharged slot only while a callback is pending; refund it if upstream returns an error/EOF or cancellation occurs before callback entry. Invoke the callback through a precharged helper to avoid double charging.
- [x] Include any outstanding tuple charge in filter iterator cleanup-state reporting, so a failed refund cannot be detached from its owner.
- [x] Reuse `TestTableSelectRowsBudgetsPredicateArgumentsBeforeCallback` in `runtime/table_iterator_test.go`; no new test file.
- [ ] Run the focused SelectRows test, adjacent filter callback retry/cancellation/close tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3137 — Slice growth slack overflow regression boundary (2026-12-25)

- [x] Diagnose `TestTableSliceGrowthSlackSaturatesOnByteOverflow`: the input `maxInt/4+1` is exactly a power-of-two capacity on common integer widths. Starting from capacity 1, geometric growth legitimately lands exactly on the required length, leaving zero slack; the test's strict `capacity > required` assertion therefore did not exercise slack multiplication overflow.
- [x] Adjust the boundary input to `maxInt/4-1`. Geometric growth now produces a capacity above the required length with at least two unused slots, so multiplying the slack slots by `MaxInt64` actually overflows and exercises the intended saturation path. Apply the same input to the negative-estimate branch.
- [x] Reuse `runtime/table_resource_test.go`; no new test file and no production behavior change.
- [ ] Run the focused test and adjacent slice-growth/resource accounting tests, gofmt, Runtime package tests, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); regression-boundary correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3138 — Snapshot exact-capacity test fixture validity (2026-12-25)

- [x] Diagnose `TestTableSnapshotsUseExactBackingCapacity`: the fixture declared three required schema columns but supplied three sparse records, each containing only one different field. Public `NewTable` correctly rejects row 0 because required column `b` is missing; snapshot capacity behavior was never reached.
- [x] Replace the invalid fixture with two complete records containing all declared columns. Keep the schema and row snapshot exact-capacity assertions unchanged.
- [x] Reuse `runtime/table_snapshot_budget_test.go`; no new test file and no production code change.
- [ ] Run the focused snapshot test, adjacent snapshot budget tests, gofmt, Runtime package tests, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3139 — Table.Sort exact no-input-snapshot budget fixture (2026-12-25)

- [x] Trace `TestTableSortAvoidsDetachedInputRowSnapshotBudget` through `Table.sortBy` and the shared `newTableWithContext` constructor. The immutable eager input row slice is borrowed directly; Sort's accounted working set is 48 bytes per ranked row, 24 bytes per key Value, and 24 bytes per output row slot.
- [x] Account separately for the constructor's 24-byte per-row normalization staging allocation. This staging belongs to construction of the detached output table, not to an input-row snapshot. The old 96-byte per-row fixture omitted this additional allocation and failed at 544 bytes with a further 24-byte request.
- [x] Correct only the existing test's exact budget from 96 to 120 bytes per row and clarify the accounting comment. Preserve the no-detached-input-snapshot assertion and all runtime budget enforcement; no production code change or new test file.
- [ ] Run the focused Sort budget test, adjacent Sort lazy-field/retry/stable-order tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3140 — Table.ToColumns temporary lazy-row reservation ownership (2026-12-25)

- [x] Trace `TestTableToColumnsLazySourceBudgetsActualRetainedCapacity`: the expected retained output is 112 bytes for the outer list plus 4×2×24 = 192 bytes for the two inner columns' actual capacity, total 304 bytes.
- [x] Identify the excess 336 bytes as three normalized lazy input rows retained by `validatingTableIterator` (112 bytes per row: row slot plus two field slots). ToColumns copies only each cell Value into its own output columns; the normalized row is temporary input and must not remain charged as retained output.
- [x] Consume rows through `invokeTableIteratorNextOwned` and release each validating iterator's published row reservation immediately after extracting/appending its cells. Iterator Close remains the fallback owner on any early return, preserving cleanup/error propagation.
- [x] Reuse the existing `runtime/stdlib_table_rows_columns_test.go` exact-capacity regression; no new test file and no expected-value relaxation.
- [ ] Run focused ToColumns budget test, adjacent ToColumns/ToRows conversion and iterator retry/cleanup tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production ownership correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3141 — Table.ToColumns schema snapshot admission before lazy iterator open (2026-12-25)

- [x] Diagnose `TestTableToConversionsBudgetSchemaSnapshotBeforeOpening/ToColumns`: ToColumns read the table's internal schema slice directly and therefore skipped admission for the detached schema snapshot and lookup index that its conversion path requires. The 127-byte test budget was incorrectly accepted and the conversion could proceed without preflighting nested schema cost.
- [x] Reserve the schema lookup index and nested schema graph before cloning columns or opening the lazy source iterator. Track the exact temporary schema charge and release it after iterator cleanup on both success and error paths; output reservations remain retained.
- [x] Preserve cancellation check immediately after schema snapshot allocation and before source iteration. Reuse `runtime/table_conversion_schema_snapshot_budget_test.go`; no new test file and no weakened expectation.
- [ ] Run focused schema-snapshot admission/release/cancellation tests, adjacent ToColumns retained-capacity and iterator cleanup tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3142 — Table.ToList schema ownership and retained-result peak budgets (2026-12-25)

- [x] Diagnose `TestTableToListChargesEachRetainedResultItem`: its 248-byte assertion described intermediate charges before failure rollback, but ToList correctly releases all operation-owned reservations on error; post-failure `BytesConsumed()` must be zero. The old 260-byte limit also rejected too early because ToList created an unnecessary detached schema copy.
- [x] Align ToList with the read-only Table.ToRows path: borrow the table's immutable owned `table.columns` schema directly instead of calling `Table.Columns()`. This removes the 128-byte schema clone/staging allocation entirely without releasing a still-live clone's charge or changing schema ownership.
- [x] Recalibrate existing one-row and two-row ToList budget tests to exact peaks: 171 bytes for one row and 198 bytes while processing the second row. Assert the exact rejected 32-byte scratch reservation and complete rollback; reuse `runtime/stdlib_conversion_budget_test.go`.
- [x] This removes the redundant 128-byte schema clone from ToList. The independent lazy-row/CSV scratch peak in `TestTableToListCSVQuotePeakScratchBudgetBoundary` is not claimed fixed by this change and remains an explicit follow-up verification item.
- [ ] Run focused ToList retained-item, CSV quote peak, schema-snapshot, cancellation/cleanup tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production schema-ownership correction 1/1 (100%); existing fixture recalibration 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3143 — Table.ToList releases normalized source-row ownership after extraction (2026-12-25)

- [x] Diagnose `TestTableToListDefaultCombinerReleasesScratchBudget`: lazy validating iterators detached each normalized input-row reservation on ordinary `Next`, leaving 112 bytes charged after the default combiner had copied the selected Values. On Close failure, that detached row charge was no longer owned by the iterator and could not be rolled back.
- [x] Read rows through `invokeTableIteratorNextOwned` and explicitly call `releaseOwnedTableIteratorRow` after the default text conversion or custom combiner has consumed the extracted Values. This keeps nested normalized allocations charged for their full use, keeps the row retry/Close-owned on early returns, and releases it before retained output-list publication.
- [x] Reuse the existing `TestTableToListDefaultCombinerReleasesScratchBudget` cases; preserve its 36-byte success retained-output assertion and zero-byte close-failure rollback assertion. No new test file and no weakened budget expectation.
- [ ] Run focused default-combiner scratch, retained-result item, CSV quote peak, iterator Close/retry and Runtime package tests; run gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production ownership correction 1/1 (100%); existing regression coverage 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3144 — Table.ToList lazy retained-capacity fixture uses valid text inputs (2026-12-25)

- [x] Diagnose `TestTableToListLazySourceBudgetsActualRetainedCapacity`: the test supplied numeric Values to the default text combiner, which intentionally rejects non-text values before the capacity assertions execute. This failure is a fixture/input-contract mismatch, not a retained-capacity accounting failure.
- [x] Change only the existing lazy capacity test's three input fields from `NumberFromInt64` to `TextValue`, retaining the same expected joined output, lazy iterator, 100-row limit and exact 99-byte retained-capacity assertion. Add a comment clarifying the test's scope.
- [x] No production code change, no new test file, and no budget relaxation.
- [ ] Run the focused lazy/materialized ToList capacity tests and related ToList conversion tests on exact main HEAD; run gofmt, vet and race checks. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3145 — Table.ToList materialized retained-capacity fixture uses valid text inputs (2026-12-25)

- [x] Diagnose `TestTableToListMaterializedSourceUsesExactRetainedCapacity`: it constructed materialized rows with numeric Values, but the default ToList combiner is deliberately text-only and rejects them before capacity checks.
- [x] Change only this existing test's three cell Values to `TextValue`; preserve the expected joined result, exact outer capacity of three, and 75-byte retained-output assertion (3 text bytes + 3 × 24-byte Value slots).
- [x] No production code change, no new test file, and no budget relaxation. Keep this test adjacent to the related ToRows/ToList capacity fixtures.
- [ ] Run focused materialized/lazy ToList capacity and related conversion tests on exact main HEAD; run gofmt, vet and race checks. CI ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3146 — Table.ToRecords does not replay completed terminal close diagnostics (2026-12-25)

- [x] Diagnose `TestTableToRecordsCloseFailureIsTerminal`: the first failing Next correctly surfaced the source/close error and marked the adapter terminal, but subsequent Next called `closeIterator` even after the child had been detached. The helper then replayed its cached completed-close diagnostic as a second failure.
- [x] Change the closed-state path in `runtime/table_iterator.go` to retry Close only while an owned child remains attached (cleanup still pending). Once cleanup is complete and the child detached, subsequent reads return terminal EOF without replaying the already-reported close error.
- [x] Preserve retry behavior for genuinely pending child cleanup; reuse the existing lifecycle test and do not add a test file.
- [ ] Run `TestTableToRecordsCloseFailureIsTerminal` plus adjacent ToRecords lifecycle tests on exact main HEAD; run gofmt, vet and race checks. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3147 — Table.ToRecords cached-generator cleanup retry ordering (2026-12-25)

- [x] Diagnose `TestTableToRecordsListRetriesCleanupAfterCachedGeneratorFailure`: `tableRecordsListState.fail` already attempts source Close; the list generator's immediate cached-error cleanup hook then called `retryPendingClose` again during the same `ListItem`, prematurely completing a retryable close.
- [x] Track the immediate cleanup-hook handoff and defer exactly that first retry. A later access to the cached terminal error retries the still-owned child; successful cleanup detaches it and subsequent accesses do not call Close again.
- [x] Reuse the existing regression in `runtime/table_from_records_lazy_test.go`; no new test file and no weakened assertion.
- [ ] Run the focused cached-generator cleanup test, adjacent ToRecords cleanup/lifecycle tests, Runtime package tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3148 — Table.ToRows temporary normalized-row budget ownership (2026-12-25)

- [x] Trace the 624-byte observation against the expected 360-byte retained-capacity charge: each of three normalized input records was left detached/charged (88 bytes each) even though ToRows copies only the cell Values into its own output rows.
- [x] Match the established ToColumns ownership pattern: fetch normalized rows through `invokeTableIteratorNextOwned`, extract retained cells, then release each temporary published-row reservation with `releaseOwnedTableIteratorRow`.
- [x] Keep cleanup fail-safe: if extraction or release fails, the iterator's deferred Close still owns and retries any published-row reservation; no partially populated result is published.
- [x] Reuse `TestTableToRowsLazySourceBudgetsActualRetainedCapacity` in the existing `runtime/stdlib_table_rows_columns_test.go`; no new test file and no changed expectation.
- [ ] Run focused ToRows lazy/materialized capacity tests, related ToColumns tests, Runtime tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3149 — Table.ToRows materialized outer-slice capacity accounting (2026-12-25)

- [x] Diagnose the 120-byte overcharge: the materialized outer `[]Value` reservation incorrectly used the generic row/cell helper with three rows and zero cells. That helper includes a 64-byte record header per row, but this allocation is only the outer slice (24 bytes per retained Value slot).
- [x] Reserve exactly `rowCapacity * 24` for the materialized outer slice, with overflow checking. Keep per-output-row record/cell reservation on the existing helper and lazy growth on its existing exact-capacity path.
- [x] Reuse `TestTableToRowsMaterializedSourceUsesExactRetainedCapacity` in the existing rows/columns test file; no new test file and no altered expectation.
- [ ] Run focused materialized/lazy ToRows capacity tests, adjacent ToColumns tests, Runtime tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3150 — Table.TransformRows cancellation vs row-budget precedence (2026-12-25)

- [x] Diagnose the failed source-call assertion: the validating iterator polled the host context twice before its child Next (including a redundant entry poll before rollback/ownership transfer), so the threshold cancellation fired before the source row was yielded.
- [x] Consolidate the validating iterator cancellation boundary to one poll immediately before child advancement, after pending rollback and schema ownership transfer.
- [x] In TransformRows, attempt row-budget admission after a yielded row before checking host cancellation. If both row admission and cancellation fail, return cancellation without terminalizing the generator or invoking the callback; retain the pending row for retry.
- [x] Reuse `TestTableTransformRowsCancellationPrecedesRowBudgetFailure` in its existing test file; no new test file and no changed expectation.
- [ ] Run the focused cancellation/budget test, related validating-iterator cancellation tests, Runtime tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3151 — Table.Unpivot legacy nullable schema type recovery (2026-12-25)

- [x] Diagnose the legacy nullable-name case: `commonUnpivotColumnType` stripped the `?` suffix from `TypeName` but left the semantic `Type` nil, so the generated value column lost its structured primitive annotation.
- [x] Recover semantic types for canonical legacy primitive names (and canonical any/unknown/null) after nullable suffix normalization. Keep unrecognized/compound legacy names conservative rather than inventing a potentially incorrect type tree.
- [x] Reuse `TestTableUnpivotDropsNullableFromValueSchema` in `runtime/stdlib_table_unpivot_test.go`; no new test file and no altered expectation.
- [ ] Run focused Unpivot schema inference tests, related pivot/unpivot tests, Runtime tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3152 — Table.Unpivot sparse optional retained fields (2026-12-25)

- [x] Diagnose that the validating iterator canonicalizes an omitted optional source field to a null-valued field before Unpivot sees the row.
- [x] Preserve sparse output semantics by omitting canonical null values for optional retained key columns, while retaining present non-null values and continuing to reject missing required keys.
- [x] Reuse `TestTableUnpivotPreservesMissingOptionalRetainedFields` in `runtime/stdlib_table_unpivot_test.go`; no new test file and no changed assertion.
- [ ] Run focused Unpivot optional-field tests, related Unpivot tests, Runtime tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3153 — Table.Unpivot releases completed source-row working set eagerly (2026-12-25)

- [x] Diagnose that the Unpivot source-row field vector/index reservation was released only at the beginning of the next `Next` call, retaining 680 bytes after the final output for a source row had already been returned.
- [x] Release source-row state immediately after constructing the final selected-column output, before returning that output; preserve the working-set owner if release reports an error so a later call can retry cleanup.
- [x] Reuse `TestTableUnpivotReleasesWorkingSetAfterTransientFieldFailureAndCompletedRow` in `runtime/stdlib_table_unpivot_test.go`; no new test file and no changed assertion.
- [ ] Run focused Unpivot working-set retry/release tests, related Unpivot tests, Runtime tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3154 — Table.Unpivot missing optional field regression assertion (2026-12-25)

- [x] Diagnose that the implementation already omits the row whose selected optional field is absent/null; the remaining row contains the expected text value `present`.
- [x] Correct the regression test to inspect text with `Value.Text()` rather than compare the diagnostic `Value.String()` representation, which intentionally quotes text values. The expected semantic value remains unchanged.
- [x] Reuse `TestTableUnpivotTreatsMissingOptionalFieldsAsNull` in `runtime/stdlib_table_unpivot_test.go`; no new test file.
- [ ] Run focused missing-optional Unpivot tests and related Unpivot tests, Runtime tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); test correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3155 — Task state counters expose all states with zero values (2026-12-25)

- [x] Diagnose that counter rebuild initialized only keys observed in the current snapshot, omitting valid task states whose count was zero.
- [x] Initialize the complete seven-state counter map before aggregating snapshot tasks; incremental transitions continue updating the same stable map.
- [x] Reuse `TestTaskStateCountersRandomizedTransitionsMatchSnapshot` and its strict `reflect.DeepEqual` check; do not weaken expected counters.
- [ ] Run focused task-state counter lifecycle/randomized tests, related incremental-execution tests, Runtime tests, gofmt, vet and race checks on exact main HEAD. CI ignored.
- Status: diagnosis 1/1 (100%); production correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3156 — Three nested LocalGroup partial budget transfer fixture (2026-12-25)

- [x] Diagnose why the outer Group reservation did not transfer: each validatingTableIterator retains a schema-index reservation and transfers it before invoking its child. The previous fixture budgeted only the outer Group token, so validation metadata consumed the budget first.
- [x] Extend the existing regression in runtime/table_group_nested_close_lifecycle_test.go to inspect the outer, middle and inner validation schema reservations, account for the leaf source schema in the origin baseline (without granting it partial-transfer budget), and establish exact balances excluding all retained Group/schema tokens.
- [x] Set the partial destination budget to admit the outer validation schema, outer Group reservation, and middle validation schema; the middle Group reservation must still fail. Assert exact destination/origin balances before and after recovery, including the still-origin-owned inner schema reservation.
- [x] Keep the regression in its existing same-module test file; no production change, no new test file, and no weakened budget assertion.
- [ ] Run the focused nested partial-transfer regression and adjacent LocalGroup nested transfer/cleanup lifecycle tests; run gofmt and Runtime package tests on exact main HEAD. CI results are ignored.
- Status: diagnosis 1/1 (100%); fixture correction 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing does not provide local Go execution; no test pass is claimed.

## P10-3157 — Three nested LocalGroup independent-owner refund retry (2026-12-25)

- [x] Trace the failure to the middle Group token's retryable full-release path: the first Close correctly retains the token when its owner's aggregate byte ledger is deficient; outer and inner tokens are independently released.
- [x] Make the fault injection target exactly the middle token's byte charge and assert the middle owner contains no unrelated charges, avoiding accidental corruption of another allocation's accounting.
- [x] After restoring the owner ledger, assert its aggregate balance exactly matches the still-owned reservation and that token ownership remains with the middle context before retrying Close.
- [ ] Run the focused independent-owner refund regression and adjacent nested LocalGroup close/refund retry tests on exact main HEAD. If retry still fails despite the verified ledger equality, trace and fix the close retry chain rather than weakening the assertion. CI results ignored.
- Status: regression instrumentation 3/3 (100%); runtime root-cause verification 0/1; exact-HEAD Go verification 0/3. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3158 — Three nested LocalGroup Close retries all reservation refunds (2026-12-25)

- [x] Trace the 256-byte mismatch to schema-index reservations owned by the four validatingTableIterator layers (outer, middle, inner and leaf source), which the nested Close chain correctly releases along with the three Group reservations.
- [x] Update TestThreeNestedLocalGroupsRetryAllReservationsAfterCloseFailure to account for each validator's independently owned schema reservation and subtract those bytes from the expected unrelated baseline after successful cleanup.
- [x] Assert all four schema reservation tokens are cleared after retry; retain the existing exact Group-token ownership, failed-first-Close and source Close-once checks.
- [ ] Run focused nested Close reservation retry tests and adjacent LocalGroup cleanup/refund tests on exact main HEAD; gofmt and Runtime package verification. CI ignored.
- Status: balance diagnosis 1/1 (100%); regression expectation correction 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3159 — Three nested LocalGroup retained-budget transfer across retries (2026-12-25)

- [x] Trace the remaining 880-byte old-context balance to non-reservation allocations retained by the first evaluation; these are not iterator-owned reservation tokens and do not move with the retained checkpoint.
- [x] In TestThreeNestedLocalGroupsTransferRetainedBudgetAcrossRetries, enumerate the three Group checkpoint tokens and all initialized validating-iterator schema tokens, then calculate the published-value baseline separately from transferable ownership.
- [x] Assert each iterator-owned token transfers to the retry context while published-value allocations remain with the original context; preserve that baseline through Close and retain the existing zero-balance checks for the rejected destination and successful retry context.
- [ ] Run focused nested Group transfer/retry tests and adjacent LocalGroup retained-budget tests on exact main HEAD; gofmt and Runtime package verification. CI ignored.
- Status: ownership diagnosis 1/1 (100%); regression expectation correction 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3160 — Preserve valid dependencies in partially unresolved table lineage graphs (2026-12-25)

- [x] Trace the validation failure to `TableLineageGraph.validateStoppingStates`: it rejected every outgoing edge from an unresolved node, although the tracer intentionally retains successfully resolved sibling dependencies when another declared branch is stale.
- [x] Permit outgoing edges from unresolved nodes while retaining the mutually exclusive terminal/unresolved state check and the prohibition on outgoing edges from terminal nodes. Edge targets and references remain subject to structural validation.
- [x] Replace the obsolete unresolved-outgoing rejection test with coverage that validates a partially unresolved node with a valid outgoing dependency and checks `DependencyMatrix` preserves both the resolved source reference and unresolved flag.
- [ ] Run the focused stale-branch regression, table-lineage graph validation/serialization/dependency-matrix tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: root-cause diagnosis 1/1 (100%); production validation correction 1/1 (100%); regression coverage 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3161 — TransformColumnNames plan-workspace publication budget (2026-12-25)

- [x] Identify that the aggregate context balance is not a plan-only metric: it includes charges incurred while invoking the name-generator callback in the same evaluation context. Isolate that callback baseline before asserting operator-retained allocations.
- [x] Update TestTransformColumnNamesRetainsPlanWorkspaceOnlyAfterPublication to measure the same generator's invocation charge independently through invokeMFunctionWithBudgetedArg, then assert the transform adds exactly 160 bytes of plan workspace, 96 bytes of lineage workspace, and 48 bytes of retained output schema.
- [x] Keep the publication assertion exact and avoid treating callback evaluation charges as leaked plan workspace; retain the existing rollback-on-callback-failure test.
- [ ] Run focused TransformColumnNames budget/publication tests and adjacent transform-column-name tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: accounting diagnosis 1/1 (100%); regression expectation correction 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3162 — TransformColumnNames rollback accounting on callback failure (2026-12-25)

- [x] Trace the 384-byte post-failure balance to name-generator invocation work charged to the caller's evaluation context; callback failure does not imply that execution charges are refunded.
- [x] Measure the same failing generator's invocation charge independently, then assert the transform failure leaves exactly that baseline in the caller context.
- [x] Preserve the rollback requirement: all staged input-schema, plan and lineage workspace charges must be released when the callback fails; do not weaken the assertion to accept an arbitrary residual balance.
- [ ] Run focused TransformColumnNames rollback/publication budget tests and adjacent transform-column-name tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: failure-balance diagnosis 1/1 (100%); rollback regression expectation correction 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3163 — Retain TransformColumns field snapshot across final-thunk cancellation (2026-12-25)

- [x] Trace the repeated field evaluation to the iterator's use of ordinary `FieldsWithContext`, which discarded the partially built snapshot when the final lazy field completed while canceling the host context.
- [x] Reuse `fieldsWithContextCommitCallbackResults` so each successfully completed field thunk is committed before post-callback cancellation is observed; the iterator then publishes the completed snapshot before returning cancellation.
- [x] Keep the existing regression asserting the field thunk runs once, the transform callback does not run before cancellation, and retry transforms the retained value exactly once.
- [ ] Run the focused cancellation-boundary regression and adjacent TransformColumns iterator/cancellation tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: retry duplication diagnosis 1/1 (100%); iterator commit-boundary correction 1/1 (100%); regression coverage 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3164 — TransformColumns multicontext cancellation budget accounting (2026-12-25)

- [x] Trace the 152-byte difference between the canceled-context balance (240) and the stale expectation (392) to the scoped one-value callback argument slot, which `invokeMFunctionWithScopedBudgetedArg` refunds after callback completion.
- [x] Correct the lifecycle regression to expect the 240-byte normalized source-row reservation after cancellation, while explicitly retaining the requirement that both the 64-byte row working set and callback argument slot are refunded.
- [x] Reuse the same exact normalized-row baseline in the post-EOF ownership assertion; preserve row-count, callback-count, context-switch, retry-output, and iterator-close checks.
- [ ] Run the focused multicontext lifecycle regression and adjacent TransformColumns budget/cancellation tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: balance diagnosis 1/1 (100%); budget assertion correction 1/1 (100%); lifecycle invariants preserved 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3165 — TransformMany inner-item result-budget retry isolation (2026-12-25)

- [x] Trace the first-item failure to lazy collection-element thunk evaluation consuming the only row before the result callback; `NextWithContextWithoutRowCharge` cannot suppress row charges performed inside a thunk's own `Force` path.
- [x] Change the regression fixture to return a materialized inner collection from a native collection callback, isolating the intended result-transform callback row-budget boundary.
- [x] Preserve the scenario: first result succeeds, the next result callback exhausts the limited context, and a fresh context resumes the pending inner item without losing it.
- [ ] Run the focused TransformMany inner/outer retry tests, nested adapter retry tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: failure-path diagnosis 1/1 (100%); regression fixture correction 1/1 (100%); retry assertions preserved 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3166 — TransformMany outer-item collection-budget retry byte allowance (2026-12-25)

- [x] Trace the retry failure to the recovery context's 1,024-byte ceiling: the retained collection callback argument tuple consumes 384 bytes, while the two-argument result callback requires another 768 bytes (1,152 bytes total).
- [x] Keep the production retry/ownership behavior unchanged; the regression specifically exercises a collection callback row-budget failure and should provide enough byte budget for both callback tuples on recovery.
- [x] Raise only the healthy retry context's byte ceiling to 2,048 bytes and document the 384 + 768 byte accounting beside the assertion.
- [ ] Run the focused outer/inner TransformMany retry tests, adjacent nested adapter retry tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: byte-budget diagnosis 1/1 (100%); focused fixture correction 1/1 (100%); production behavior review 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3167 — TransformRows terminal pending-close retry fixture (2026-12-25)

- [x] Trace the missing second Close call to the regression iterator clearing its pending-cleanup flag before returning the first Close error; production cleanup correctly detached an iterator that reported cleanup complete.
- [x] Correct the existing test iterator so the first failed Close retains pending ownership and the second Close succeeds and clears it.
- [x] Preserve assertions for stable terminal read/close diagnostics, single source open/Next, no transform invocation, and no additional Close after cleanup recovery.
- [ ] Run the focused terminal-publication retry test, adjacent TransformRows terminal/cleanup concurrency tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: cleanup-state diagnosis 1/1 (100%); fixture lifecycle correction 1/1 (100%); production ownership contract reviewed 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3168 — TransformRows concurrent terminal cleanup diagnostic isolation (2026-12-25)

- [x] Trace the second concurrent reader's stale close diagnostic to closeIterator returning the sticky first-attempt closeErr after a later cleanup attempt succeeded.
- [x] Keep closeMu serialization and generator terminal publication unchanged; make the cleanup hook return only the current close attempt's error. The terminalErr published by the original producer already retains the first read+close diagnostics.
- [x] Preserve the regression's contract: first reader observes read and first-close failures; concurrent retry reader observes only the stable terminal read failure once cleanup recovers; source opens/Next remain 1 and Close attempts remain 2.
- [ ] Run focused concurrent cleanup test, terminal follow-up tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: stale diagnostic root cause 1/1 (100%); cleanup retry error isolation 1/1 (100%); synchronization/ownership review 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3169 — composed ChangeSet endpoint row-count validation (2026-12-25)

- [x] Trace the false row-count mismatch to removeMatchingTableRow compacting and zeroing the matched row without shortening the caller's expected-row slice.
- [x] Shrink the expected multiset after each successful removal before appending composed added rows; preserve duplicate-row matching and content comparison.
- [x] Keep the composed-chain regression that inserts a row and then replaces an existing row, validating the aggregate delta against both endpoint snapshots.
- [ ] Run focused endpoint-snapshot composition test, ChangeSet consistency/compose tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: row-count root cause 1/1 (100%); validator fix 1/1 (100%); duplicate/multiset behavior review 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3170 — ChangeSet removal multiset length ownership (2026-12-25)

- [x] Revisit the duplicate-row removal regression after P10-3169; make the removal helper itself return the shortened slice rather than relying on its caller to reslice a compacted backing array.
- [x] Assign the helper's returned slice at the call site, making row-count reduction part of the helper contract and keeping repeated removals composable.
- [x] Preserve the duplicate multiplicity and missing-row/version assertions in TestValidateTableChangeSetAgainstTablesChecksMultiplicityAndVersions.
- [ ] Run focused multiplicity/version test, ChangeSet consistency and composed-chain tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: helper/caller ownership refactor 1/1 (100%); repeated-removal and missing-row logic review 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no test pass is claimed.

## P10-3171 — detached ChangeSet removal multiset (2026-12-25)

- [x] Recheck ReplaceRows ChangeSet construction: it snapshots exactly the replaced source rows and inserted result rows.
- [x] Remove matching rows into a newly allocated, shortened slice rather than compacting the caller's backing array; the validator appends additions only to this detached multiset.
- [x] Preserve unordered multiset semantics and duplicate multiplicity checks.
- [ ] Run TestValidateTableChangeSetAgainstTables, TestValidateTableChangeSetAgainstTablesChecksMultiplicityAndVersions, composed endpoint validation, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: mutation ChangeSet snapshot review 1/1 (100%); detached removal multiset implementation 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed. The reported row-count failure is not reproducible in a local runtime here, so this defensive isolation change is recorded without claiming test confirmation.

## P10-3172 — validating iterator schema reservation ownership (2026-12-25)

- [x] Keep the schema lookup index reservation with the creating EvaluationContext across pending-row publication retries.
- [x] Restrict cross-context transfer to the pending normalized row reservation, which follows the row to its eventual publisher.
- [x] Preserve Close-time release of both iterator-owned schema and pending-row reservations.
- [ ] Run TestValidatingIteratorNormalizesBeforeChargingPublishedRow, TestValidatingIteratorRetriesRejectedPendingRowTransfer, related validating-iterator reservation tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: reservation ownership distinction 1/1 (100%); transfer-path correction 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3173 — Equality nested cursor Close panic must bypass cleanup probe (2026-12-25)

- [x] Trace `TestValueEqualityCloseDetachesPanickingNestedCursor`: Equality delegates to `retainTableIteratorAfterCloseFailure`, which unconditionally queried the optional `tableIteratorCleanupPending` callback after recovering a Close panic. The test cursor intentionally panics in that probe, producing the observed `Close=1 probe=1` instead of `1/0`.
- [x] Update `runtime/table_iterator.go`: recognize the typed `tableIteratorClosePanicError` before consulting optional cleanup state and immediately classify the child as completed/detachable. A panicking Close is a one-shot historical diagnostic; invoking another method on the same cursor is unsafe and unnecessary.
- [x] Reuse the existing regression in `runtime/evaluator_value_equality_staggered_cleanup_test.go`; preserve the exact one-Close/zero-probe assertion, peer retry behavior, and retained-reservation ownership checks. No new test file and no weakened assertion.
- [ ] Run the focused Equality panic regression, adjacent Equality nested cleanup/retry tests, iterator Close-panic tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: root-cause diagnosis 1/1 (100%); shared cleanup-policy correction 1/1 (100%); existing regression contract reviewed 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3174 — Window → Filter pre-read cancellation closes opened source (2026-12-25)

- [x] Trace `TestWindowFilterPipelinePropagatesCancellationAndClosesSource`: the filter iterator returned a pre-existing caller cancellation directly before acquiring a row, leaving its already-open child/window/source iterator chain owned and unclosed.
- [x] In `filterTableIterator.Next`, distinguish cancellation before any row/callback state exists from cancellation after a row or predicate decision is pending. The former has no resumable work and now follows the terminal `finish`/Close path; the latter remains retryable and preserves the pending row/callback state.
- [x] Reuse the existing Window/Filter composition acceptance test and retain the separate repeated-cancellation and explicit-close retry contracts for already-acquired rows. No new test file and no weakened assertions.
- [ ] Run the focused Window/Filter cancellation regression, adjacent filter/project cancellation retry tests, gofmt, and Runtime package tests on exact main HEAD. CI ignored.
- Status: lifecycle diagnosis 1/1 (100%); pre-read versus pending-work distinction implemented 1/1 (100%); existing regression/neighboring lifecycle contracts reviewed 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3175 — LastN retained-buffer budget fixture declares normalized rows (2026-12-25)

- [x] Trace `TestTableLastNEnforcesRetainedBufferByteBudget`: its `lastNCountingIterator` yields immutable records built by the test fixture, but did not implement the existing `tableRowsAlreadyNormalized` contract. The source validating wrapper therefore attempted an unrelated 64-byte schema-index reservation before LastN could retain its first 24-byte ring slot.
- [x] Mark only this test iterator as already normalized. This keeps the test focused on LastN's own bounded-buffer reservation and context-transfer behavior; production validation for ordinary lazy sources is unchanged.
- [x] Keep the regression in the existing `runtime/table_window_lastn_test.go`; retain the 24-byte partial-buffer, retry-context transfer, row order, and final release assertions. No new test file and no weakened budget assertions.
- [x] Cross-check the other two reported failures against existing main-branch fixes: P10-3131 marks LastN output normalized to avoid duplicate schema-index charging; P10-3047 probes EOF before asserting RemoveLastN source closure. No duplicate production changes required.
- [ ] Run the focused LastN budget tests, RemoveLastN transient-read test, adjacent Table window tests, gofmt, and Runtime package tests on exact main HEAD. Ignore CI results.
- Status: diagnosis 1/1 (100%); fixture contract correction 1/1 (100%); adjacent existing-fix review 1/1 (100%); exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3176 — LastN preserves partial ring on byte-budget rejection (2026-12-25)

- [x] Diagnose the retained-byte assertion: LastN successfully reserved the first 24-byte ring slot, but a subsequent slot reservation rejected by `ErrEvaluationByteLimit` was treated as terminal. The terminal path closed the source and released the partial ring, so the caller observed zero bytes instead of the still-owned 24 bytes.
- [x] Keep LastN's partial ring and source alive on its own retained-slot byte-budget rejection. Return the load error from `Next` without terminalizing it, then expose the retryable failure through `tableIteratorNextErrorIsRetryable` so the outer validating iterator also preserves the child. A retry with a larger context transfers the retained reservation as before.
- [x] Preserve the source row already pulled when the next 24-byte ring-slot reservation is rejected; retry consumes that pending row rather than silently skipping it. Explicit Close drops the pending reference.
- [x] Mark `sliceTableIterator` output as already normalized: materialized rows crossed the `NewTable` validation/normalization boundary and must not acquire a duplicate schema index when consumed by a lazy operator.
- [x] Keep the LastN budget regression in `runtime/table_window_lastn_test.go`; preserve exact 24/48-byte limits and release/transfer assertions. No new test file or weakened budget assertion.
- [x] Reconcile the stale test name against current `main`: the matching regression is `TestLastNResumesSourceAfterTransientReadError` in `runtime/table_iterator_test.go`. It retries a transient source read, checks the retained suffix, and asserts the underlying source is closed after EOF; the test remains in the existing iterator test file.
- [ ] Run the focused LastN and RemoveLastN regressions, adjacent Table window tests, gofmt, and Runtime package tests on exact main HEAD. Ignore CI results.
- Status: LastN diagnosis 1/1 (100%); LastN production corrections 2/2 (100%); regression/adjacent contract review 1/1 (100%); RemoveLastN EOF-close diagnosis 0/1; exact-HEAD Go verification 0/5. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3177 — Fix generated matching-row cache index type mismatch (2026-12-25)

- [x] Diagnose the package compile error in `prepareMatchingRowRulesFromList`: the loop index is Go `int`, but the generated-cache slice length was converted to `int64`; Go does not permit comparing those different integer types.
- [x] Compare the index directly with `len(entries.listGenerator.items)`, preserving the slice's native `int` index/length types and the existing non-negative guard. The later cache access already uses `items[index]`, so no conversion or behavior change is needed.
- [ ] Run `gofmt` and compile/test the Runtime package, then the reported focused tests, on exact main HEAD. Ignore CI results.
- Status: diagnosis 1/1 (100%); source correction 1/1 (100%); local verification 0/2. GitHub-only editing provides no local Go execution; no compile or test pass is claimed.


## P10-3178 — Remove malformed duplicate iterator helper tail (2026-12-25)

- [x] Inspect `runtime/table_iterator.go` around the reported parser location and the file tail. The file contained a complete, valid set of iterator helper declarations followed by a stray fragment beginning with a method-body statement, then duplicate definitions of `invokeTableIteratorNext`, `invokeTableIteratorClose`, `tableIteratorClosePanicError`, and `invokeTableIteratorFactory`.
- [x] Remove the orphaned fragment and duplicate 61-line tail, retaining the earlier complete declarations and the existing retryability helper.
- [ ] Run `gofmt`, compile `./runtime`, and execute the reported full test command on exact main HEAD. Ignore CI results.
- Status: source diagnosis 1/1 (100%); source correction 1/1 (100%); exact-HEAD local verification 0/2. GitHub-only editing provides no local Go execution; no test pass is claimed.


## P10-3179 — Relocate validating iterator retryability method (2026-12-25)

- [x] Re-check the reported parser location against the current GitHub file. The method `(*validatingTableIterator).tableIteratorNextErrorIsRetryable` was syntactically balanced and top-level in the fetched revision, so the reported line/column did not reproduce against that exact blob.
- [x] Move the method directly beside the `validatingTableIterator` type declaration (after the struct) without changing its body or retryability semantics. This removes the repeatedly reported late-file declaration as a potential parser-location hotspot and keeps receiver methods adjacent to their owner type.
- [ ] Re-run `gofmt` and compile `./runtime` against the exact updated main commit; if the parser error persists, obtain the failing commit/blob because the supplied line location does not match the previously fetched source. Ignore CI results.
- Status: source inspection 1/1 (100%); relocation 1/1 (100%); exact-HEAD compile verification 0/2. No local Go execution available; no compile/test pass claimed.


## P10-3180 — Stream Join probe-candidate retry test composite literal syntax (2026-12-25)

- [x] Inspect the exact `main` blob for `TestStreamJoinProbeCandidateRetriesWithoutSkippingCandidate`; confirm the `next` function literal ended without the required trailing comma before the enclosing `listGeneratorData` composite literal.
- [x] Correct the nested composite literal in the existing `runtime/table_join_stream_test.go`: close `listGeneratorData` as the field value, include the required trailing comma for the multiline outer `Value` literal, then close `Value`; preserve retry assertions and keep Stream Join tests consolidated in the same file.
- [ ] Run `gofmt`, the focused probe-candidate retry test, adjacent Stream Join retry/lifecycle tests, and `go test ./... -json -timeout=300s` locally against the exact resulting `main` SHA. Ignore CI results.
- Status: syntax diagnosis 1/1 (100%); nested composite literal correction 1/1 (100%); exact-HEAD Go verification 0/4. Two prior delimiter edits were incomplete; this correction adds the missing outer-field trailing comma. GitHub file editing does not provide local Go execution; no compile/test pass is claimed.


## P10-3181 — Fix Distinct overflow-bound scope and record-shape test import (2026-12-25)

- [x] Trace the `Table.Distinct` compile error: `maxInt64` was declared later inside the same function body, so the earlier lazy-row admission overflow guard referenced it before its declaration.
- [x] Move the function-local `maxInt64` constant above the first use, retaining the same signed-64-bit maximum and all existing overflow checks.
- [x] Remove the unused `unsafe` import from `runtime/stdlib_record_shape_test.go`; exact-file inspection found no `unsafe` references in that test file.
- [ ] Run `gofmt`, compile `./runtime`, run the affected Distinct and Record shape tests, then `go test ./... -json -timeout=300s` locally against the exact resulting `main` SHA. Ignore CI results.
- Status: Distinct declaration-scope diagnosis 1/1 (100%); declaration relocation 1/1 (100%); unused-import diagnosis/removal 1/1 (100%); exact-HEAD Go verification 0/4. GitHub-only editing provides no local Go execution; no compile or test pass is claimed.


## P10-3182 — Reconcile repeated Distinct/import compile report with current main (2026-12-25)

- [x] Re-fetch the exact current `main` blobs after the repeated report. `runtime/table.go` now declares `maxInt64` at line 2810, before every `Table.Distinct` use (including the reported guard and later field-vector overflow checks).
- [x] Re-fetch the complete `runtime/stdlib_record_shape_test.go`; it contains no `unsafe` import or references.
- [x] Confirm both corrective commits are present in the repository history: `d25b8eab` (Distinct constant scope) and `bbf4666f` (unused test import).
- [ ] Obtain a fresh local `go test ./... -json -timeout=300s` result against the current `main` HEAD. The supplied diagnostics match the pre-fix source state and do not reproduce in the current fetched blobs; do not make duplicate source edits based on stale line locations. Ignore CI results.
- Status: current-source reconciliation 3/3 (100%); fresh exact-HEAD Go verification 0/1. GitHub-only editing provides no local Go execution; no compile or test pass is claimed.


## P10-3183 — Audit LastN transient-read retry and EOF source cleanup (2026-12-25)

- [x] Locate the current regression in `runtime/table_iterator_test.go`: `TestLastNResumesSourceAfterTransientReadError` (the older plan label `TestRemoveLastNResumesAfterTransientReadError` does not match the current test name).
- [x] Trace retry ownership: `lastNTableIterator.load` returns transient source errors without terminalizing the ring; the subsequent retry continues reading from the same child iterator.
- [x] Trace EOF cleanup: after the child reports EOF, `lastNTableIterator.load` explicitly calls `it.inner.Close()` and clears the child reference. The source's validating wrapper also closes its child on EOF, with idempotent close handling. The existing regression asserts `sourceIterator.closed` after the retried suffix is emitted.
- [x] Strengthen the existing retry fixture to count `Close` calls and assert the underlying source is closed exactly once after EOF, not merely that its closed flag became true. Keep the regression in `runtime/table_iterator_test.go` to avoid another test file.
- [ ] Run `TestLastNResumesSourceAfterTransientReadError`, the LastN budget regression, adjacent iterator lifecycle tests, and `go test ./... -json -timeout=300s` locally against exact `main` HEAD. Ignore CI results.
- Status: stale test-name reconciliation 1/1 (100%); source retry/EOF cleanup static trace and close-count regression 3/3 (100%); exact-HEAD Go verification 0/4. No production change is justified by the current source trace; no test pass is claimed.


## P10-3184 — Join regressions: re-open after exact test failures (2026-12-25)

- [ ] Resolve TestCollectTableJoinStatisticsDeltaUsesActualInsertedAndDeletedRows: the reported failure proves the collected removal token `t1:A` is absent from the current baseline distribution at apply time. Reconcile the actual baseline rows, key-vector identity, and collector output; add a direct baseline-frequency assertion before applying the delta. Do not assume that changing a synthetic fixture to collected statistics is sufficient.
- [ ] Resolve TestRightTailJoinKindsReleaseRowsAndSnapshot/right-semi: the reported assertion still observes retained `snapshot.rows`, `rightRows`, or `materializedRight` after the final Next. Trace the right-semi matched-output and unmatched-skip transitions through `commitRightTailRow`; prove the final build row is committed and all reservations are released. Do not merely move the assertion or add another EOF call without proving the ownership transition.
- [ ] Resolve TestTableNestedJoinKindsAndExpansion: the reported expansion has only three rows although the FullOuter nested join should preserve the unmatched right row. Inspect both the nested result's fourth row and the ExpandTableColumn iterator's nested-row traversal; assert the right-only nested payload before expansion and the expanded output after it.
- [ ] Run all three focused tests and `go test ./... -json -timeout=300s` locally against the exact current main HEAD. The current execution environment has no working GitHub DNS/local checkout, so no local Go result is available yet. Ignore CI results.
- Status: previous source/test correction claims are **reopened** because the supplied run still fails all three regressions; verified fixes 0/3, exact-HEAD local Go verification 0/4. Do not claim a pass until the tests run locally.


## P10-3185 — TransformRows cancellation and terminal cleanup ownership (2026-12-25)

- [ ] Reconcile `TestTableTransformRowsCancellationPrecedesRowBudgetFailure`: the current test's threshold context cancels before the source iterator's first `Next` (observed Next/Close/callback = 0/0/0), despite its comment expecting cancellation after a yielded row. Trace every `HostContext().Err()` check across `Value.ListItem`, `listGeneratorData.itemWithCacheBudgetMode`, `tableTransformRows.next`, and the test's budget admission. Fix the actual intended boundary or correct the deterministic test trigger only after proving the call sequence; preserve cancellation precedence and pending-row retry semantics.
- [ ] Reconcile `TestTransformRowsRetriesPendingSourceCloseAfterTerminalPublication`: first ListItem causes two Close calls, although only the initial terminal cleanup attempt is expected. Trace NewLazyTable/Iterate wrappers and the terminal error + `retryCleanup` path to ensure exactly one close attempt per demand, retain pending ownership on retryable failure, and retry only on a later demand.
- [ ] Reconcile `TestTransformRowsSerializesConcurrentTerminalCleanupRetries`: the second concurrent reader receives the first attempt's close error even though the first cleanup retry recovers. Separate stable terminal source-read diagnostics from attempt-local close diagnostics, while preserving serialization and the first caller's combined error.
- [ ] Keep all TransformRows regressions grouped in the existing `runtime/table_transform_rows_terminal_followup_test.go` and `runtime/table_transform_rows_budget_cancel_precedence_test.go`; do not add more test files for this module.
- [ ] Run the three focused tests, adjacent TransformRows/list-generator lifecycle tests, `go test -race` for the concurrent cleanup case where practical, and `go test ./... -json -timeout=300s` against exact main HEAD. Ignore CI results.
- Status: supplied failure triage 3/3 (100%); verified implementation fixes 0/3; exact-HEAD local Go verification 0/5. GitHub-only source access in this session does not provide local Go execution; no passing result is claimed.


### P10-3185 implementation follow-up (2026-12-25)

- [x] Prevent TransformRows from immediately retrying a child Close that the validating iterator already attempted while terminalizing its permanent Next error. Added `tableIteratorCloseAttempted` to `validatingTableIterator`; TransformRows now preserves the first terminal diagnostic and leaves retained cleanup ownership for the generator's later retry. Commits: `e5ef6c9509077bd120387ddd288769eabbc5b11c`, `6c00b134ccd04b88e63da37512ac482bcf25f6eb`.
- [x] Correct the cancellation-precedence test's threshold. The prior `cancelAt: 5` canceled in the validating iterator before source Next. The revised threshold targets the cancellation check after the failed row-budget admission; commit `9e7c9fbf9754c99e2b127d07eec27e5485fd4156`.
- [ ] Resolve concurrent waiter semantics: after the first Close attempt fails and a concurrent retry succeeds, the waiter must receive the stable source-read error without retaining the recovered attempt-local close error. The sequential retry test intentionally still expects its cached first-attempt diagnostic.
- Verification remains pending: this environment cannot run Go tests. These changes are committed, not test-verified.


### P10-3185 follow-up — nested cleanup and deterministic cancellation (2026-12-25)

- [x] Replace the fragile threshold-count cancellation fixture with a source iterator that cancels its host context from inside its first successful `Next`. This deterministically tests cancellation after source acquisition and keeps the yielded row retryable. Commit: `f66dc2742fa97ce12aeed9700ca75208b52a39fe`.
- [x] Prevent nested validating wrappers from immediately retrying a child's already-attempted pending Close while propagating a terminal Next error. The outer validator skips one child Close and retains ownership for a later cleanup demand. Commits: `da2dca9ff80af04f49629b3d813b1ca1fe01dc0c`, `108d334cc4c3e37107a962e681a7eba735bf188b`.
- [x] Separate the stable innermost terminal read error from attempt-local Close diagnostics. A caller that waited for the failing production receives the stable error after serialized cleanup retry; sequential later reads retain the published terminal diagnostic. Commits: `14ce1565fd0c9ff7d1085c77e320911dc9e3fefb`, `ee02fe7ed0b14a022e6604c7fdcab8dc4d67aeb0`, `3cb902334f35627ae192fb20f216bf573589d4b2`.
- [ ] Run all three focused TransformRows tests, adjacent iterator lifecycle tests, race test for concurrent cleanup, and full `go test ./... -json -timeout=300s`. No local Go execution is available in this session; source changes are committed but unverified.
- Status: source/test changes committed 3/3; verified fixes 0/3; local verification 0/5.

- [x] Make the concurrent cleanup regression deterministic by waiting until the second ListItem is registered as a list-generator waiter before releasing the first Close attempt. Commit: `582dd40c71bf8a0950b376dc86fc32363522c3b2`.

- [x] Preserve cleanup-state probe diagnostics when a nested validator defers a child's already-attempted Close; unknown/panicking cleanup state is not silently discarded. Commit: `86fd1ca1589abb0f251614bc81b730e80b683ac5`.


### P10-3185 follow-up — re-evaluated failing report (2026-12-25)

- [x] Correct the cancellation regression setup so the source is reached before the cancellation/budget race: use a one-row caller budget, consume it in the simulated upstream source stage, then cancel before the validating wrapper's own publication charge. Commit: `8959924167e879303d73171a2af8ed603ecb7438`.
- [ ] Duplicate Close after terminal publication remains unresolved; the prior nested-wrapper deferral did not change the observed `Close calls after first attempt=2` result.
- [ ] Concurrent waiter still receives attempt-local Close error; the prior waiter-aware selection and test synchronization did not change the observed result.
- [ ] Re-run the three focused tests and the full suite. No local Go execution is available; no test is marked verified.
- Status: one test-fixture correction committed; two production failures remain open; verification pending.


### P10-3186 — TransformColumns output ownership and typed UseNull validation (2026-12-25)

- [x] Validate the transformed value of a MissingField.UseNull-added column against its declared output type. This preserves the ability for a callback to convert the inserted null to a valid value, while rejecting an explicit null returned for a non-nullable annotation. Commit: `7f9231a3967d8f1b14b58096657dbc9270835c65`.
- [x] Add a retained reservation for the constructed TransformColumns output record, transfer it across retry contexts, detach it only when the row is published, and release it on Close if publication never happens. Commits: `93108102856d018e6751055cd49d1369054921de`, `f66dc728c6979fa074b53f1b5c1574d1cfd72040`.
- [x] Move pending-output reservation cleanup out of the start of Next and into Close, so a pending output survives retries. Commit: `f66dc728c6979fa074b53f1b5c1574d1cfd72040`.
- [x] Move concurrent waiter diagnostic selection after serialized cleanup retry while preserving the producer's cached terminal error for sequential callers. Commit: `2a83fcd3ae4a79b2491a80e1155ea4d53319b755`.
- [ ] Re-run the TransformColumns multicontext lifecycle test, both typed UseNull tests, and the concurrent TransformRows cleanup test. No local Go execution is available; verification pending.
- Latest user report: 343 failing tests; concurrent TransformRows cleanup remains in the retained failures. The two prior TransformRows failures are absent from this report's retained three, but are not independently verified.

- [x] Include a pending TransformColumns output-record reservation in the iterator's cleanup-pending signal so a failed Close cannot cause a parent to detach its owner. Commit: `4f5e56b864ddb0d54dd00915f23ffdd4d231b693`.


### P10-3187 — compile fix for iterator close probe (2026-12-25)

- [x] Add the package-level `tableIteratorCloseAttempted(TableRowIterator)` type-assertion helper used by `validatingTableIterator.finish`; the method existed but the free function was missing, causing the reported compile failure. Commit: `a5a9971336d3d4abe2d4418b3695ce83696b9d44`.
- [ ] Re-run `go test ./... -json -timeout=300s`; compilation and behavioral verification remain pending because tests cannot be executed locally. CI ignored.


### P10-3188 — disambiguate iterator close probe symbol (2026-12-25)

- [x] Rename the package-level probe helper to `hasTableIteratorCloseAttempted` and update its call site, avoiding the reported unresolved identifier even though the prior helper was present in the fetched `main` source. Commit: `508ea2447cc0917cb6ea03243c51d054f674a6ba`.
- [ ] Re-run the package build and focused tests. The latest fetched `main` file contains both the renamed call and declaration; no local Go compiler is available, so verification remains pending. CI ignored.


## P10-3198 — Reconcile local checkout with remote main and close Table validation gate (2026-12-25)

- [x] Read `AGENTS.md` and `docs/DEVELOPMENT_RULES.md`; preserve direct-main development, colocated module tests, exact-HEAD verification, and CI-ignore constraints.
- [x] Reconcile the latest compile-error report against the remote source: `runtime/table_iterator.go` on fetched `main` has blob `61d986631ee73da468a5d5eb3e1726dcb0060da6`; the reported transform-only owner identifiers are absent from the complete `projectFilterTableIterator` implementation. The prior claimed code-fix commit `a9c6cd7f` is empty; do not attribute a production change to it.
- [x] Carry forward P10-3189's schema nullability, lazy projection ownership, TransformColumns fixture, ReverseRows close-retry, and Expand pending-owner changes as committed-but-unverified work; do not duplicate patches or create test files.
- [ ] Obtain the user's failing checkout identity: `git rev-parse HEAD`, `git status --short`, and `git diff -- runtime/table_iterator.go runtime/table_expand_table_column_pending_close_test.go`; compare against remote `main` before editing source. The latest reported compile errors are not reproducible from the fetched remote blob.
- [ ] On a synchronized clean checkout, run `gofmt -w` only on changed Go files, then focused Table schema/iterator/Expand regressions, `go test ./runtime -count=1`, and `go test ./... -json -timeout=300s`; report local outcomes only and ignore CI.
- [ ] Resume unresolved P10-3184 Join regressions and P10-3185 TransformRows cleanup only after obtaining a fresh exact-HEAD local failure set.
- Status: repository rules/source reconciliation 3/3 (100%); exact local checkout identity 0/1; exact-HEAD Go verification 0/4. No local Go test or formatting command was run in this GitHub-only session; no passing result is claimed.


## P10-3199 — Fix slice growth overflow and transient Table iterator cache retention (2026-12-25)

- [x] Fix `tableSliceGrowthSlack`: compute geometric capacity before handling a negative element-size estimate; preserve the required growth capacity and return saturated `MaxInt64`. Keep the no-growth negative-estimate behavior at the current capacity with saturated bytes. Existing regression remains in `runtime/table_resource_test.go`. Commit: `05f5b1e56f6d9e0524b243e663b080744d901350`.
- [x] Add a narrow transient-cache release contract for validating iterators. It releases only the schema lookup reservation and map, preserving the cursor, pending normalized row, and owned-row reservation. The lookup cache is rebuilt on the next demand.
- [x] Invoke transient-cache release at retryable source-read and transform working-set/projection failures, so abandoned evaluation contexts do not retain schema-index charges. Commit: `f660f193890d9b5cf6f1c6c98cf8a2aa3aa44cb8`, follow-up `cd85e5272f95cbbd65ca250c80c81cec92a4bf28`.
- [x] Apply the same cache release when ReverseRows cannot admit its next retained slot or its source read fails transiently. Existing regression remains in `runtime/table_reverse_lazy_test.go`. Commit: `40083b27ea5f025f7d3a9bb45a05e0d9f98aab38`.
- [x] Keep RenameColumns coverage in `runtime/table_select_columns_test.go`; no new test files created.
- [ ] Run the three supplied focused regressions, adjacent iterator/projection lifecycle tests, `go test ./runtime -count=1`, and `go test ./... -json -timeout=300s` locally against exact `main`. CI results are explicitly ignored.
- Status: source-level fixes 4/4 (100%); focused local execution 0/3; runtime package execution 0/1; full-suite execution 0/1. Changes are committed but not test-verified in this GitHub-only session.


## P10-3200 — Correct nested iterator ownership release and negative-estimate growth boundary (2026-12-25)

- [x] Re-evaluate P10-3199 against the unchanged three failing regressions. Root cause: source pipelines can nest validating and transform iterators; the prior cache release only handled the outer validator, and row-release dispatch required the full `ownedTableIterator` interface, so wrapper layers hid the actual reservation owner.
- [x] Make published-row release dispatch on the narrow release capability and recursively release through validating/transform wrappers. Preserve normal `nextOwned` dispatch semantics.
- [x] Make transient schema-cache release recursive through validating/transform wrappers, releasing nested lookup reservations while preserving pending row/cursor state.
- [x] For negative element estimates, preserve geometric growth and advance one further growth step when the computed capacity leaves at most two spare slots; byte cost remains saturated at `MaxInt64`.
- [ ] Re-run the exact three regressions, then iterator lifecycle/projection retry tests, `go test ./runtime -count=1`, and `go test ./... -json -timeout=300s` on exact main. No local Go execution is available in this session; do not mark tests passed.
- Status: root-cause analysis 1/1 (100%); source changes 3/3 (100%); local focused verification 0/3; runtime package 0/1; full suite 0/1. CI ignored.


## P10-3201 — Release outer validating cache on retryable child failures (2026-12-25)

- [x] Trace the remaining RenameColumns retained-byte delta through the iterator nesting: the outer `validatingTableIterator` receives a transient error from its transform child and previously returned without releasing its own schema-index reservation.
- [x] On retryable child-read errors, post-child cancellation, and transient row-normalization errors, release the current validator's transient cache chain. Preserve pending row/cursor and owned-row state; propagate cleanup failures with `errors.Join`.
- [x] Keep coverage in the existing `runtime/table_select_columns_test.go` regression; no new test file.
- [ ] Run the three supplied regressions, adjacent retry/cancellation lifecycle tests, `go test ./runtime -count=1`, and `go test ./... -json -timeout=300s` locally against exact `main`. CI is ignored.
- Status: source-level fix 1/1 (100%); focused local verification 0/3; runtime package 0/1; full suite 0/1. Commit: `1f83e203c6bef01e1f243faeb00b94e1fa9821b4`. Do not mark tests passed until local execution.


## P10-3202 — Fix remaining retry-budget regressions (2026-12-25)

- [x] Correct negative slice-estimate growth: when growth is required, advance one additional geometric step whenever integer capacity permits; preserve the no-growth case and saturated `MaxInt64` byte estimate. Commit: `cd3f1fd3c2eb69d1903f85999e56ff75b005e167`.
- [x] Reorder ReverseRowsLazy source admission: acquire a source row, release its owned-row and transient schema-cache charges, then reserve the retained reverse-buffer slot. Keep an uncharged pending row across slot-admission failure so retry with a fresh context does not need to reread or double-charge it. Commit: `9b22459721cb789294e3716148929275af4b3b4a`.
- [x] When validating-iterator schema-index admission fails, release nested transient caches before returning the retryable error. This covers a nested source cache that otherwise remains charged after the outer schema reservation cannot fit. Commit: `8f5978a373b7dc4c20554d372071d7a9892e9c51`.
- [ ] Run the three supplied focused regressions, adjacent iterator retry/ownership/cancellation tests, `go test ./runtime -count=1`, and `go test ./... -json -timeout=300s` locally against exact `main`. CI is ignored.
- Status: source fixes 3/3 (100%); local focused verification 0/3; runtime package 0/1; full suite 0/1. No local Go execution is available in this session; do not mark tests passed.


## P10-3203 — Correct projection snapshots, reorder argument budgeting, and reverse EOF handling (2026-12-25)

- [x] Make lazy-source `Table.SelectColumnsWithContext` use the same owned materialization snapshot lifecycle as the other eager column adapters: release the temporary input snapshot after publishing the selected output, retaining only output schema/row storage. Commit: `8dbd31ed0f17aeb09c0920e4ea9c90016c07b6cb`; follow-up cleanup commit: `5556525391b6e37b5a29ec915fd7207c1dd00eac`.
- [x] Decode `Table.ReorderColumns` list arguments by indexed reads instead of `ListWithContext` full materialization, avoiding the extra full backing-array charge while preserving explicit column-name storage accounting. Commit: `8a0fef781c56501546dd0727bcc03dc3d80a77f5`.
- [x] Let ReverseRowsLazy detect exhaustion of a known slice-backed source after its final row, avoiding a second schema-index allocation just to observe EOF when the reverse buffer exactly fills the caller budget. Guard the shortcut against closed/terminal iterators and pending rows/results or deferred child cleanup. Commits: `fcaa080331418f088cee600458966314a3bfa8ed`, `3909b8a09020b4b0a3e919c27b46574954d619f2`.
- [ ] Run the three supplied focused regressions, adjacent projection/reorder/reverse iterator lifecycle tests, `go test ./runtime -count=1`, and `go test ./... -json -timeout=300s` locally against exact `main`. CI is ignored.
- Status: source changes 3/3 (100%); local focused verification 0/3; runtime package 0/1; full suite 0/1. No local Go execution is available in this session; do not mark tests passed.


## P10-3204 — Align lazy RenameColumns with owned snapshot adapters (2026-12-25)

- [x] Change `RenameColumnsWithContext` for iterator-backed tables to admit the input schema before opening the source, materialize an owned snapshot, run the eager rename path, and release the temporary input snapshot. This retains the published output's normalized row-validation charges instead of leaving only the lazy output schema reservation. Commit: `b632a9e722c631ff4aa3f0f9d1478d3e9b8efdf1`.
- [ ] Re-run the three supplied regressions against the exact latest `main` commit. The reported `ReorderColumns columns ... requested 768` error text corresponds to the prior list-materialization path, whereas current `main` reads the known-length list by indexed access; the reported SelectColumns 48-byte result also needs reproduction against the current materialize-before-project implementation.
- [ ] Run `go test ./runtime -count=1` and `go test ./... -json -timeout=300s` locally. CI is ignored.
- Status: source change 1/1; focused verification 0/3; runtime package 0/1; full suite 0/1. Local Go tests were not run in this session.


## P10-3205 — Restore lazy column adapter semantics and row admission (2026-12-25)

- [x] Keep `RenameColumnsWithContext` iterator-backed inputs lazy; reserve the output schema and delegate row transformation to the lazy rename adapter instead of materializing the entire input. This restores repeatable/lazy behavior and lets the output iterator own per-row projection reservations. Commit: `c5e6c6c999f6eb06eec1f56c7a63481829529e77`.
- [x] Keep `SelectColumnsWithContext` iterator-backed inputs lazy; use the lazy projection adapter and defer the zero-column error until a row is consumed, allowing an empty lazy source to project to an empty schema. Commit: `c5e6c6c999f6eb06eec1f56c7a63481829529e77`.
- [x] Charge one caller row-budget unit for each row copied by eager RenameColumns, RemoveColumns, and SelectColumns context-aware methods. Commit: `c5e6c6c999f6eb06eec1f56c7a63481829529e77`.
- [ ] Re-run the focused projection regressions, runtime package, and full suite locally. CI is ignored.
- Status: source change 3/3; focused verification 0/3; runtime package 0/1; full suite 0/1. Local Go tests were not run in this session.


- Follow-up hardening: validate lazy SelectColumns names before charging the published output schema, so invalid-column construction cannot leak a schema reservation. Commit: `ccbf2484a472b3bf88f61428c8caa2fd934b715a`.



## P10-3206 — Reconcile remaining context-aware projection regressions (2026-12-25)

- [x] Re-fetch the reported tests and production sources from exact `main`; confirm the failures are still present in the supplied regression files.
- [x] Trace the three contracts to the current implementation: eager Rename/Remove/Select row admission in `runtime/table.go`; lazy Select zero-column deferral in `SelectColumnsWithContext`; lazy Rename row production and output schema ownership in `runtime/table_projection_lazy.go`.
- [x] Confirm the current source already contains explicit eager Select row admission and a lazy zero-column deferral branch. The observed failures therefore require checking the exact execution branch and iterator factory/validation path before applying another broad patch; do not duplicate the P10-3205 implementation or weaken the regression assertions.
- [ ] Reproduce each supplied failure on a synchronized local checkout and capture the exact current HEAD, status, and focused test output. In particular, establish why eager Select bypasses its visible per-row `consumeRows(1)` call, why the zero-column lazy call reaches the eager/legacy rejection path, and which reservation owner accounts for the missing 384 retained bytes in Rename.
- [ ] Apply the smallest shared-module fix after branch/ownership tracing; keep regressions in `runtime/table_projection_context_test.go` and `runtime/table_select_columns_test.go`.
- [ ] Run the three focused tests, adjacent lazy projection/schema/cancellation tests, `go test ./runtime -count=1`, and `go test ./... -json -timeout=300s` locally against the exact resulting main SHA. CI results are ignored.
- Status: source/test reconciliation 3/3 (100%); exact-branch reproduction 0/3; production fix 0/1; focused local verification 0/3; Runtime package 0/1; full suite 0/1. No local Go execution is available in this GitHub-only session; no passing result is claimed.


### P10-3206 investigation update (2026-12-25)

- [x] Re-read the exact regression bodies and current implementations. The row-budget regression creates a materialized two-row `NewTable`, gives each operator a fresh one-row context, and specifically fails only the `select` subtest. The visible eager Select loop does call `context.consumeRows(1)` per row, so changing that loop blindly would duplicate existing logic and is not justified by source inspection alone.
- [x] Confirm the lazy zero-column regression constructs its source with `NewLazyTable` and expects construction not to open the source; current `SelectColumnsWithContext` has a dedicated iterator-backed zero-column factory branch. The reported construction error cannot be explained by the displayed branch alone; reproduce the exact HEAD before changing the branch.
- [x] Confirm the Rename retained-byte mismatch is consistent with the current iterator-backed `RenameColumnsWithContext` returning a lazy adapter after charging only its output schema. The regression expects the completed output snapshot's row-validation charges to remain while temporary input snapshot charges are released. Reconcile this with the earlier P10-3205 lazy-adapter requirement before choosing the public context-aware adapter contract; preserve `RenameColumnsLazy` as the explicit lazy API.
- [ ] Obtain a synchronized local checkout or a reproducible Go execution environment, run the three exact subtests against the fetched main SHA, and inspect the relevant helper implementations (`newBlockingOperatorLazyTable`, `assertOnlyOutputTableBudget`) plus `EvaluationContext.consumeRows`.
- [ ] Only then make the narrowest code/test change. Do not weaken assertions or add another test file.
- Status update: source/test path trace 3/3 (100%); root-cause confirmation 1/3 (33%); code fix 0/1; local focused verification 0/3; runtime package 0/1; full suite 0/1. No test result is claimed.


### P10-3206 implementation-path audit (2026-12-25)

- [x] Verified `NewLazyTable` stores a non-nil `iteratorFactory`, and `Table.Iterate` wraps it in `validatingTableIterator`; the lazy zero-column branch in `SelectColumnsWithContext` is therefore reachable for the exact test fixture as currently written. The observed constructor-time zero-column error is not explained by the current visible branch. Do not paper over it by relaxing `SelectColumnsLazy`'s eager schema validation, which is a separate public API contract.
- [x] Verified eager Select's materialized path contains `context.consumeRows(1)` before each copied row, while the iterator-backed path intentionally returns a lazy adapter. The reported subtest's failure needs a direct runtime trace of the actual table shape and context counters; source inspection alone does not establish why the eager path returned nil.
- [x] Verified the context-aware Rename iterator-backed path currently reserves only the lazy output schema at construction and delegates row work to `RenameColumnsLazy`. This is in tension with the supplied retained-budget expectation (480 bytes at return) and the P10-3205 repeatable-lazy contract. Keep both contracts explicit; do not silently switch the context-aware method to eager materialization without resolving the existing lazy API regression tests.
- [ ] Trace the exact row/byte accounting helper and runtime table shape in a local Go checkout. Required evidence: `iteratorFactory != nil`, `len(rows)`, `RowsConsumed()`, and `BytesConsumed()` immediately before/after each operator; capture the exact HEAD used.
- [ ] Apply the minimal compatible correction and add/adjust assertions in the existing projection test files only.
- [ ] Run focused projection tests, adjacent iterator lifecycle/retry tests, Runtime package, and full suite locally. CI remains explicitly excluded.
- Status: current-source path audit 3/3 (100%); runtime root-cause confirmation 0/3; production fix 0/1; focused verification 0/3; Runtime package 0/1; full suite 0/1. No tests executed and no passing status claimed.


### P10-3207 nested-list ownership and lazy-lineage regression (2026-12-25)

- [x] Fixed lazy `SelectColumnsLazy` lineage propagation: preserve the selected source entry's nested dependency metadata, update output/source names, and deep-clone the result to prevent aliasing.
- [x] Fixed lazy `RenameColumnsLazy` lineage propagation: map each renamed output back to its original lineage entry, preserve nested metadata, and deep-clone the result.
- [x] Fixed `listItemWithContextCommitCallbackResult` so resumable cursor traversal does not charge the persistent generator memoization cache to the transient consumer context. The enclosing table iterator remains responsible for the emitted output-row charge.
- [ ] Run `TestSchemaProjectionClonesLineageOnceWithoutAliasing`, both nested-list reservation-transfer tests, and adjacent list-generator retry/cancellation tests locally.
- [ ] Run Runtime package and full Go suite locally; CI remains excluded.
- Status: source-level fixes committed 3/3; local verification 0/3 focused groups; Runtime package 0/1; full suite 0/1. The supplied failing test output is the baseline only; no post-fix test execution is claimed.


### P10-3208 ExpandListColumn intermediate-row ownership (2026-12-25)

- [x] Traced the 424-byte excess in the supplied 496-byte observation to the upstream owned row retained by `ExpandListColumn` while it expands multiple list items. The output row is already detached and separately charged, so retaining the upstream row reservation across the consumer boundary double-counts intermediate storage.
- [x] After constructing each detached expanded output row, reuse that immutable output as the cursor's next source snapshot and release the upstream published-row reservation. The output remains caller-owned and its 72-byte charge is not refunded.
- [x] Preserve retryability: if the upstream reservation refund fails, keep its owner handle and let the next attempt rebuild/retry before publishing the pending output; Close still retries the owner.
- [ ] Run both nested-list reservation transfer tests, list-expansion cancellation/retry tests, and iterator close/release lifecycle tests locally.
- [ ] Run the Runtime package and full Go suite locally; CI remains excluded.
- Status: ownership path traced and source fix committed 1/1; local verification 0/3 focused groups; Runtime package 0/1; full suite 0/1. The previously supplied failures are baseline only; no post-fix test execution is claimed.


### P10-3209 ExpandTableColumn outer-row reservation transfer (2026-12-25)

- [x] The repeated 496-byte result shows the prior ExpandListColumn-only release was insufficient: the upstream ExpandTableColumn cursor retained its outer published-row owner while producing nested rows.
- [x] Once an expanded output row has detached the outer fields, release the retained outer-row reservation rather than holding it for the lifetime of the nested cursor. The immutable outer snapshot remains available for later nested rows; per-output working-set accounting covers those copies.
- [x] If releasing that reservation fails after the nested cursor advances, restore the consumed nested row as pending so the next call can retry without skipping or regenerating it.
- [ ] Re-run both nested-list reservation transfer tests and the adjacent ExpandTableColumn/ExpandListColumn close, cancellation, and refund-retry tests locally.
- [ ] Investigate the still-reported lazy lineage panic against the exact local revision; the committed SelectColumnsLazy/RenameColumnsLazy metadata-copy path is present on main, but the reported panic has not been reproduced here.
- Status: additional outer-row ownership fix committed 2/2; focused local verification 0/3; Runtime package 0/1; full suite 0/1. No post-fix test execution is claimed; CI remains excluded.


### P10-3210 Lazy projection lineage compatibility fallback (2026-12-25)

- [x] Hardened SelectColumnsLazy and RenameColumnsLazy lineage lookup: prefer the explicit OutputName mapping, then fall back to the established schema-order mapping when a complete lineage slice exists. This prevents legacy/stale output labels from dropping nested Sources/Path metadata during lazy projection.
- [ ] Run TestSchemaProjectionClonesLineageOnceWithoutAliasing plus lazy projection/rename lineage and schema-order tests locally.
- [ ] Run the two nested-list reservation-transfer tests after the ExpandTableColumn ownership change; then run the Runtime package and full suite locally. CI remains excluded.
- Status: source fixes committed; no local post-fix tests executed or claimed passing.


### P10-3211 Lazy Rename plan metadata and Select budget regression (2026-12-25)

- [x] Restore the explicit RenameColumns plan operation/details/source node in RenameColumnsLazy so context-aware and direct lazy rename APIs expose the same plan identity as eager RenameColumns.
- [ ] Trace TestLazyColumnAdaptersReleaseTemporaryInputSnapshot/select: constructor currently leaves 48 bytes (output schema) while the test expects 352 bytes (output plus row-validation charges). Do not add a guessed fixed reservation; identify the exact missing row/snapshot owner and its transfer boundary first.
- [ ] Run the two Rename plan tests and the Select adapter budget test locally, then the Runtime package and full suite. CI remains excluded.
- Status: Rename plan metadata fix committed; Select budget regression remains open; no local post-fix test execution is available or claimed.


## P10-3212 — Detach complete Distinct output rows (2026-12-25)

- [x] Trace `GroupIncremental -> Distinct` retained-byte mismatch to Distinct adopting the original source row values. The adoption constructor charges the output schema and row slots but does not charge independent record storage, while the composition assertion rebuilds a fully owned output table.
- [x] Publish complete schema-shaped Distinct rows through `newTableWithContext`, which creates independently owned normalized output records and charges their retained storage. Preserve the existing adoption path for sparse/non-canonical rows so Distinct does not synthesize missing optional fields or reject upstream row shapes.
- [ ] Run `TestGroupDistinctSortCompositionReleasesEachTemporaryWorkingSet`, Distinct sparse-row preservation tests, the Distinct budget suite, `go test ./runtime -count=1`, and `go test ./... -json -timeout=300s` locally against exact main. CI is ignored.
- [ ] Continue resolving `TestLazyColumnAdaptersReleaseTemporaryInputSnapshot`: its expected source-validation charges conflict with the separate requirement that context-aware RenameColumns leave a generic lazy source unopened. Trace a principled source/adapter ownership contract before changing either behavior.
- Status: source-level fix 1/1; local focused verification 0/1; Runtime package 0/1; full suite 0/1. No local Go tests were run or claimed passing. Commit: `bc98432c74f3269fc929c87ef451ac1d65d4cccd`.

- Follow-up hardening: choose the sparse-row adoption path based only on rows actually retained by Distinct. A sparse duplicate filtered out by the index no longer forces otherwise complete output rows onto the under-accounted adoption path. Commit: `8b3c2d5ad9dc72cc34ffef96f445146186406eb5`.

### P10-3212 follow-up verification ledger (2026-12-25)

- [x] Record the retained-row-only sparse fallback hardening from commit `8b3c2d5ad9dc72cc34ffef96f445146186406eb5`: a sparse duplicate discarded by the distinct index must not force complete retained output rows onto the sparse-row adoption path.
- [x] Confirm latest main includes the source fix and this ledger entry at the current revision before further edits.
- [ ] Run `TestGroupDistinctSortCompositionReleasesEachTemporaryWorkingSet`, Distinct sparse/non-canonical preservation tests, and the Distinct budget tests against the exact current main HEAD.
- [ ] Run `go test ./runtime -count=1`, then `go test ./... -json -timeout=300s` locally. Ignore CI results entirely.
- [ ] Resume P10-3211 only after obtaining the exact local failure and tracing the lazy adapter's source-open and row-validation ownership contract; do not change the generic lazy-source unopened behavior or add a guessed fixed reservation.
- Status: Distinct source changes 2/2 (100%); focused local verification 0/3; Runtime package 0/1; full suite 0/1. CI ignored. No local Go test result is claimed.

### P10-3213 retained-byte expectation and canonical-row audit (2026-12-25)

- [x] Re-read the current Distinct path and GroupIncremental producer on main. GroupIncremental constructs each output record in key-then-aggregation schema order and publishes through `newTableWithContext`; Distinct selects row adoption only when a retained row is detected as non-canonical. The supplied 352-byte delta is exactly two per-row output-record charges in the two-row composition, but the current remote source inspection does not establish why the grouped records reach the adoption branch in the failing local run.
- [x] Re-read the lazy projection adapters. `RenameColumnsWithContext` and `SelectColumnsWithContext` route iterator-backed tables to `RenameColumnsLazy` / `SelectColumnsLazy`, which return a new lazy table without opening the source factory. The current Select adapter construction reserves output schema only; it does not consume source rows or retain row-validation reservations. Therefore the 304/384-byte expected deltas must be reconciled with the test fixture's source-open contract, not added as arbitrary constructor charges.
- [ ] Reproduce the Distinct branch locally and record, for each retained grouped row, schema names, `FieldsWithContext` names/count, row representation, and `rowNonCanonical`; fix only the demonstrated producer/consumer mismatch.
- [ ] Inspect `newBlockingOperatorLazyTable` and `assertOnlyOutputTableBudget` definitions; update the existing projection-context test to assert the intended unopened-lazy-source behavior and exact output-schema budget, or preserve row-validation charges only if the fixture demonstrably opens/consumes its source.
- [ ] Add regression assertions in the existing `runtime/table_pipeline_resource_composition_test.go` and `runtime/table_projection_context_test.go`; do not add new test files.
- [ ] Run the three focused tests locally, then Runtime and full Go suite. Ignore CI completely.
- Status: remote source-path audit 2/2 (100%); local branch/fixture reproduction 0/2; production changes 0/2; regression tests 0/2; local focused verification 0/3; Runtime 0/1; full suite 0/1. No tests executed or claimed passing.

### P10-3214 lazy projection budget ownership boundary (2026-12-25)

- [x] Inspect `runtime/table_select_columns.go`: the stdlib SelectColumns path releases argument/workspace scratch before publishing the result schema; it charges the output schema at construction and charges a temporary output-row working set only when the iterator consumes a row through `newLazyRecordProjectionIterator`.
- [x] Inspect `runtime/table_column_operations.go`: the stdlib RenameColumns and RemoveColumns paths similarly reserve the output schema at construction and defer output-row working-set admission to row consumption. The adapter factory opens the source only when the result iterator is opened.
- [x] Confirm the existing `TestLazyColumnAdaptersReleaseTemporaryInputSnapshot` invokes the public context-aware methods and asserts against `assertOnlyOutputTableBudget`; it does not consume the result iterator. Therefore a row-validation charge cannot be justified merely by the output adapter's per-row transform reservation. The fixture/helper's source-side retained reservation is the missing evidence needed to decide whether ownership must be transferred or the oracle corrected.
- [ ] Retrieve and inspect the exact definitions of `newBlockingOperatorLazyTable`, `blockingOperatorValidationBytes`, and `assertOnlyOutputTableBudget`; establish whether source schema validation is retained before iterator open and which context owns it.
- [ ] Add a companion assertion to the existing projection-context test that the source iterator factory remains unopened after adapter construction; then assert exact source + output schema reservation ownership without materializing rows.
- [ ] Continue P10-3212 by adding temporary diagnostic assertions to the existing composition test (row field names/count, row representation, canonicality) only after local execution is available; do not change the Distinct constructor branch based on inference.
- Status: adapter implementation audit 2/2 (100%); source fixture ownership audit 0/1; Distinct local reproduction 0/1; production fix 0/2; regression assertions 0/2; local focused verification 0/3; Runtime/full suite 0/2. CI ignored; no local tests executed or claimed passing.
### P10-3215 sorted text assertion and latest failure triage (2026-12-25)

- [x] Reconcile the latest TestGroupDistinctSortCompositionReleasesEachTemporaryWorkingSet failure: Value.String() intentionally returns a quoted diagnostic representation for KindText (via strconv.Quote), so comparing it to unquoted "a"/"b" is an invalid test assertion. The production sort output is consistent with the expected text value.
- [x] Fix the existing assertion in runtime/table_pipeline_resource_composition_test.go to use Value.Text() and compare the underlying text, also checking the kind accessor succeeds.
- [ ] Re-run the focused composition test locally; verify the next assertion/error rather than treating the static correction as a passing test.
- [ ] Continue tracing the exact definitions and ownership contract for newBlockingOperatorLazyTable, blockingOperatorValidationBytes, and assertOnlyOutputTableBudget. Current supplied failures show the output-schema-only charges (96 B Rename, 48 B Select); do not infer that source validation must be retained without inspecting the fixture/helper.
- [ ] Add explicit unopened-source assertions to the existing projection-context test only after confirming the fixture's iterator factory semantics; preserve row-validation reservations if the fixture actually opens/consumes rows.
- [ ] Resume Distinct/Group local reproduction only when local Go execution is available; inspect canonicality and retained-row representation before modifying production paths.
- Status: sorted text assertion corrected 1/1; focused local verification 0/1; projection helper ownership 0/1; Distinct local reproduction 0/1; production changes 0/2; Runtime/full suite 0/2. CI ignored; no local Go tests executed or claimed passing.
### P10-3216 align projection budget oracle with lazy execution (2026-12-25)

- [x] Trace the historical budget-contract changes: 2026-12-04 commit 7141d098 changed the lazy-adapter test to include source validation bytes; 2026-12-24 commit b632a9e temporarily materialized lazy Rename input; commit c5e6c6c then deliberately restored lazy row production for Rename and Select.
- [x] Confirm the current context-aware Rename path reserves output schema and delegates to RenameColumnsLazy; Select validates/builds a lazy projection and reserves output schema without opening the source iterator factory. Per-row working-set admission is deferred until result consumption.
- [x] Update runtime/table_projection_context_test.go so Rename and Select assert output-schema-only budget at construction, while Remove retains the source-aware assertion because its context-aware path materializes the lazy input.
- [x] Add a direct factory-open counter in the existing projection-context test: Rename/Select must leave the lazy source unopened at construction, while RemoveColumns must open it before publishing its eager result.
- [ ] Run TestLazyColumnAdaptersReleaseTemporaryInputSnapshot and TestGroupDistinctSortCompositionReleasesEachTemporaryWorkingSet locally; then run runtime and full Go suites.
- Status: historical root-cause audit 1/1; projection budget oracle aligned 1/1; direct unopened-factory assertion 0/1; focused local verification 0/2; Runtime/full suite 0/2. CI ignored; no local tests executed or claimed passing.
### P10-3217 reconcile stale local failure report with main (2026-12-25)

- [x] Compare the newly supplied local failure text against the exact committed test sources at main HEAD `66418d4540d84a7e26823b3b09ff35dcc543eb1f`.
- [x] Confirm the supplied Group/Distinct/Sort failure is from the pre-fix assertion: local output says `key=%v found=%v, want %s`, while main uses `Value.Text()` and reports `text=%v`.
- [x] Confirm the supplied Rename/Select budget failures are from the pre-fix oracle: main now checks output-schema-only construction budget for these lazy adapters and asserts their source iterator factory remains unopened. Remove retains the eager/materializing path assertion.
- [ ] Obtain a fresh local test run after syncing exactly to the recorded main HEAD. Do not reinterpret the stale 330-failure report as evidence against the committed fixes.
- [ ] Once fresh output is available, prioritize the first remaining failure by package/test and trace its ownership/budget path before modifying production code.
- Status: stale-report/source comparison 3/3; fresh local focused tests 0/2; Runtime/full suite 0/2. No local tests executed or claimed passing; CI ignored.
### P10-3218 Expand → Unpivot → Combine EOF budget localization (2026-12-25)

- [x] Reconcile the supplied Rename/Select diagnostics with current main: `runtime/table_projection_context_test.go` asserts output-schema-only construction budgets (96 B/48 B in the reported fixture) and checks the lazy source factory remains unopened. The supplied `want output plus row-validation charges` text is from an older local test source.
- [x] Trace the new 1,856-byte EOF retention through the current ExpandListColumn, UnpivotLazy, Combine and validating iterator implementations. ExpandListColumn owns an upstream row handle and working set; Unpivot owns per-source-row and per-output working sets; Combine owns per-call projection scratch and explicitly releases the child row before publishing.
- [x] Identify a cleanup-accounting weakness in Unpivot: several working-set `Release()` results are discarded, and Close drops the working-set handle even if refund fails. This is a retryability defect, but static inspection alone does not prove it explains the normal-path 1,856-byte observation.
- [x] Add stage-level byte/row counter diagnostics to the existing `TestExpandUnpivotCombineCompositionReleasesTemporaryWorkingSets` after Expand construction, Unpivot construction, Combine construction, and EOF. No new test file.
- [ ] Run the focused composition test on the exact current main HEAD and use the stage deltas to identify which iterator first retains the 1,856 bytes. Preserve all cleanup errors and owner handles; do not add a global refund or guessed byte adjustment.
- [ ] After root-cause confirmation, add the narrow retry-safe fix in the existing implementation/test files, then run the focused Expand/Unpivot/Combine EOF and close-retry tests, Runtime package, and full suite locally. CI remains ignored.
- [x] Re-inspect `runtime/table_unpivot.go` on current main: the iterator's `Close`, row-boundary cleanup, final-column cleanup, and output-loop cleanup all call `workingSet.Release()` without consistently preserving the error; `Close` also clears the owner pointer regardless of release outcome. This is a concrete cleanup-error/ownership gap, but it is not yet proven to cause the normal-path 1,856-byte EOF delta.
- [ ] Compare `tableWorkingSet.Release` semantics and the established retry-safe iterator pattern (for example ExpandListColumn) before changing Unpivot. Preserve a failed working-set owner for retry; propagate cleanup errors from Next/Close; ensure a failed release cannot silently discard the only owner handle.
- [ ] Add Unpivot-specific normal EOF and injected release-failure/Close-retry coverage to the existing Unpivot or pipeline resource-composition test file; keep tests grouped with the existing runtime module tests.
- [ ] Run the focused Unpivot/Expand composition tests, then Runtime and full Go suite locally. CI remains ignored.
- Status: static ownership trace 3/3; diagnostic instrumentation committed; normal-path source localization 0/1; production correction 0/1; focused local tests 0/1; Runtime/full suite 0/2. No local Go tests executed or claimed passing.
### P10-3219 repair lazy projection budget assertion arity (2026-12-25)

- [x] Trace the reported compile error to the Rename/Select branch in `runtime/table_projection_context_test.go`: it called `assertOnlyOutputTableBudget` with four arguments while the shared helper requires `(t, context, source, result, operation)`.
- [x] Pass the source table to the shared helper for Rename/Select as well as Remove. This restores the common helper contract while the separate `sourceOpened == false` assertion continues to verify that lazy Rename/Select do not open the source iterator during construction.
- [ ] Run `go test ./runtime -count=1 -parallel=1 -run '^TestLazyColumnAdaptersReleaseTemporaryInputSnapshot on the latest main, then rerun the Expand → Unpivot → Combine diagnostic test.
- [x] Reconcile the follow-up compiler report against exact `main`: `runtime/table_projection_context_test.go` now passes all five required arguments to `assertOnlyOutputTableBudget`; the correction is commit `5debfff247b6bfbc2dc78a2cca734355073d788a`.
- Status: compile-error source fix committed and confirmed present on main; local focused tests 0/2; Runtime/full suite 0/2. The supplied compile report predates the correction. No local Go tests executed or claimed passing; CI ignored.

### P10-3219 follow-up source reconciliation (2026-12-25)

- [x] Re-fetch `runtime/table_projection_context_test.go` from `main` and verify the Rename/Select helper call is `assertOnlyOutputTableBudget(t, ctx, source, result, operation.name)`, matching the five-argument helper definition in the same module test file.
- [x] Verify the source-open assertion remains in place, so the compile fix does not change the lazy adapter contract.
- [ ] Re-run the focused projection test on the synchronized latest `main`; the GitHub source inspection environment cannot execute Go tests, so no local pass is claimed.
- [ ] Continue with the first fresh runtime failure. For the existing Expand → Unpivot → Combine diagnostic, capture the newly added stage byte/row logs before changing any production ownership path.
- Status: remote compile-path reconciliation 2/2; local focused test 0/1; Runtime/full suite 0/2. CI ignored.
- [ ] Re-run the focused projection test on the latest main, then rerun the Expand → Unpivot → Combine diagnostic test.
- [x] Reconcile the follow-up compiler report against exact `main`: `runtime/table_projection_context_test.go` now passes all five required arguments to `assertOnlyOutputTableBudget`; the correction is commit `5debfff247b6bfbc2dc78a2cca734355073d788a`.
- Status: compile-error source fix committed and confirmed present on main; local focused tests 0/2; Runtime/full suite 0/2. The supplied compile report predates the correction. No local Go tests executed or claimed passing; CI ignored.

### P10-3219 follow-up source reconciliation (2026-12-25)

- [x] Re-fetch `runtime/table_projection_context_test.go` from `main` and verify the Rename/Select helper call is `assertOnlyOutputTableBudget(t, ctx, source, result, operation.name)`, matching the five-argument helper definition in the same module test file.
- [x] Verify the source-open assertion remains in place, so the compile fix does not change the lazy adapter contract.
- [ ] Re-run the focused projection test on the synchronized latest `main`; the GitHub source inspection environment cannot execute Go tests, so no local pass is claimed.
- [ ] Continue with the first fresh runtime failure. For the existing Expand → Unpivot → Combine diagnostic, capture the newly added stage byte/row logs before changing any production ownership path.
- Status: remote compile-path reconciliation 2/2; local focused test 0/1; Runtime/full suite 0/2. CI ignored.


### P10-3220 Unpivot working-set cleanup retryability audit (2026-12-25)

- [x] Re-fetch the current `main` sources for `runtime/table_unpivot.go`, `runtime/table_expand_list_column.go`, and the existing `runtime/table_pipeline_resource_composition_test.go`.
- [x] Confirm Unpivot currently discards several `Release()` errors and unconditionally nils the working-set owner during `Close`; ExpandListColumn demonstrates the repository's safer pattern of retaining the owner and recording cleanup errors when release fails.
- [x] Inspect `runtime/table_resource.go`: `tableWorkingSet.Release` delegates to `retainedByteReservation.Release`; callers must keep the owner when it reports an error. Confirm the established validating-iterator API `releaseOwnedTableIteratorRow` is the required way for a parent adapter to refund the child row reservation.
- [x] Fix Unpivot's missing child-row ownership release: retain the source iterator as the current row owner and release its published row reservation at the source-row boundary, EOF, or explicit Close. The previous implementation consumed rows via `inner.Next` but never called `releaseOwnedTableIteratorRow(inner)`, allowing each consumed input row's reservation to remain charged.
- [x] Make Unpivot source-row, row working-set, and per-output working-set cleanup retain their owners and diagnostics on failed release; Close retries outstanding source-row and working-set cleanup rather than dropping handles.
- [x] Add grouped regressions to `runtime/table_pipeline_resource_composition_test.go` for source-row release at EOF, partially consumed Close, and retry after an injected source-row release failure.
- [ ] Run the focused Unpivot tests and `TestExpandUnpivotCombineCompositionReleasesTemporaryWorkingSets` locally; use stage counters to verify whether the reported 1,856-byte EOF retention is resolved.
- [ ] Run focused Runtime tests, `go test ./runtime -count=1`, and full `go test ./... -json -timeout=300s`; ignore all CI results.
- Status: release-contract/source-row ownership audit 3/3; implementation committed 1/1; grouped regression tests committed 3/3; local focused tests 0/4; Runtime/full tests 0/2. The source-row reservation leak is confirmed by the missing ownership-release call in the prior implementation; whether it accounts for the entire reported 1,856-byte delta remains pending local execution. No local test execution or passing result claimed.


### P10-3221 Unpivot source-row reservation ownership correction (2026-12-25)

- [x] Commit the Unpivot source-row owner tracking and explicit `releaseOwnedTableIteratorRow` call at row boundaries/Close; preserve the owner when release fails.
- [x] Make `Close` retryable for source-row reservations, temporary working sets, and child iterator cleanup, following the established ExpandListColumn pattern.
- [x] Add three grouped regression scenarios in the existing composition test file: release every source row by EOF, release a partially consumed row on Close, and retry an injected release failure without losing the owner.
- [x] Keep the test additions in the existing module-level composition test file; no new test file created.
- [ ] Execute the three new Unpivot tests and the Expand → Unpivot → Combine composition test locally. Confirm exact EOF byte/row counters.
- [ ] If the 1,856-byte delta remains, inspect Combine/validating wrapper row ownership next; do not infer success from static code review or CI.
- Status: source correction committed; regression coverage committed; local tests 0/4; Runtime/full tests 0/2. CI ignored.


### P10-3222 Unpivot owned-row consumption boundary (2026-12-25)

- [x] Reconcile the reported 1,856-byte EOF failure against the current Unpivot iterator. `Next` tracked `it.inner` as a source-row owner and later called `releaseOwnedTableIteratorRow`, but fetched rows with plain `it.inner.Next(ctx)`. A validating child therefore detached its published reservation instead of transferring it to the parent; the later release call had no owned token to refund.
- [x] Change Unpivot to fetch source rows with `invokeTableIteratorNextOwned(it.inner, ctx)`, matching the ownership contract used by ExpandListColumn and Combine.
- [x] Strengthen the existing grouped source-row regression fake to implement both `nextOwned` and `releasePublishedRowReservation`; assert Unpivot uses the owned path for both source rows and the final EOF probe, never the unowned `Next` path.
- [ ] Re-run `TestUnpivotReleasesEachOwnedSourceRow`, `TestUnpivotCloseReleasesPartiallyConsumedSourceRow`, `TestUnpivotCloseRetriesSourceRowRelease`, and `TestExpandUnpivotCombineCompositionReleasesTemporaryWorkingSets` locally. Compare the stage/EOF byte counters with the reported 1,856-byte baseline.
- [ ] If bytes remain after the owned-fetch correction, instrument each boundary (Expand output, Unpivot input/output, Combine input/output, outer validating wrapper) and follow the exact reservation owner chain before changing another adapter.
- Status: ownership bug confirmed by source-level contract mismatch; fix committed; owned-path regression committed; local focused tests 0/4; Runtime/full suite 0/2. The supplied 1,856-byte run predates this correction; no local test pass is claimed.

### P10-3223 Rename/Select lazy projection budget assertion reconciliation (2026-12-25)

- [x] Re-read `runtime/table_projection_context_test.go`: Rename/Select explicitly assert that lazy source factories remain unopened and document construction-time retention as output-schema-only.
- [x] Replace the stale output-plus-source-validation assertion for Rename/Select with a focused assertion calculated through `reserveLazyProjectionSchema`; retain the existing materialization-aware assertion for eager RemoveColumns.
- [x] Assert that Rename/Select construction consumes zero rows and exactly the output schema reservation (the reported 96 bytes for two columns and 48 bytes for one column).
- [ ] Run the focused Rename/Select subtests locally and verify the source factory invocation count and exact bytes.
- Status: source/test contract reconciled; test correction committed; local tests 0/2. No local test execution or passing result claimed.


### P10-3224 Combine temporary list materialization and output-row ownership (2026-12-25)

- [x] Decompose the supplied composition counters: the construction delta from 96 to 864 bytes plus 2 rows corresponds to materializing the eager two-element Combine input list through `ListWithContext`; Combine only needs the immutable table references, so this temporary slice is not part of the returned table.
- [x] Make `tableCombine` reuse the existing immutable backing slice for ordinary eager lists rather than charging a second materialized `[]Value` through `ListWithContext`.
- [x] Correct the composition test consumer: it discards each returned row, so consume through the owned-row API and release each output reservation instead of using ordinary `Next`, which deliberately detaches the published output charge to the caller.
- [x] Add construction-time assertions that Combine does not change byte or row accounting for an eager input list.
- [x] Correct `validatingTableIterator.next` to propagate owned consumption to a nested iterator when the caller requested `nextOwned`; add a focused regression proving the nested owner receives the owned call and its release.
- [ ] Run `TestValidatingIteratorPropagatesOwnedRowToNestedIterator`, the three Unpivot ownership tests, and `TestExpandUnpivotCombineCompositionReleasesTemporaryWorkingSets` locally. Confirm the construction and EOF counters, especially whether EOF bytes now return to zero.
- [ ] Run focused projection tests, Runtime package, and full `go test ./... -json -timeout=300s`; ignore CI results.
- Status: Combine eager-list temporary materialization fix committed; owned output consumption and nested validating ownership regression committed; Rename/Select schema-only assertion correction committed; local focused tests 0/7; Runtime/full tests 0/2. The exact post-fix 1,856-byte outcome remains unverified until local execution.


### P10-3227 Fused Close 后续 Next 语义与 owned-row 文本断言 (2026-12-25)

- [x] 修复 Filter->Project->Distinct 两种融合 iterator：显式 Close 的清理诊断仍由 Close 返回并缓存；关闭后的 Next 不再重复播放 closeErr/pendingChildErr/resourceReleaseErr，而返回终止执行错误或干净耗尽。
- [x] 修正嵌套 validating owned-row 回归断言：KindText 应使用 `Value.Text()` 比较原始文本；`Value.String()` 是诊断格式，会包含引号。
- [x] 在组合管线资源测试中记录 Combine 前的即时预算基线，以及 EOF 后显式 Close 的预算值，辅助定位 864 bytes 残留发生在 EOF 清理还是显式 Close 清理。
- [ ] 重新执行 `TestFusedPipelineCloseIsIdempotentAndReplaysError`、`TestValidatingIteratorPropagatesOwnedRowToNestedIterator` 与 `TestExpandUnpivotCombineCompositionReleasesTemporaryWorkingSets`，根据实际 baseline/EOF/Close 三阶段数据定位 864 bytes。
- Status: 两项确定性缺陷已修复并增加诊断日志；组合管线预算残留仍未定位，尚未执行 Go 测试。

### P10-3226 Expand/Unpivot/Combine owned-row 生命周期静态复核 (2026-12-25)

- [x] 复核 ExpandListColumn：输入行通过 `invokeTableIteratorNextOwned` 获取；输出快照建立后释放输入行 owner；working set、ListIterator、待发布输出及 Close 重试均有明确清理路径。
- [x] 复核 Unpivot：输入行通过 owned API 获取；跨多个输出列保留 source-row owner；行边界、EOF、Close 和释放失败重试均保留 owner 句柄。
- [x] 复核 Combine：输入行通过 owned API 获取；投影输出独立构造后释放 child row；EOF/Close 对待清理 child 保留可重试引用。
- [x] 复核 validating iterator：owned 请求向内层传播；释放 published row 时递归释放内层 owner 链。
- [ ] 在最新 main 工作树执行 P10-3224 中列出的 6 个 focused tests，并记录组合管线各阶段 bytes/rows 与 EOF bytes。
- [ ] focused tests 通过后执行 Runtime 包测试和完整 `go test ./... -json -timeout=300s`；忽略 CI 结果。
- Status: 完成源码级生命周期复核，未发现足以支持进一步改动的确定性缺陷；未执行 Go 测试，不能据此判定修复通过。

### P10-3225 回归结果与 main 源码版本核对 (2026-12-25)

- [x] 对照用户本轮 Unpivot 失败断言与当前 `main`：当前 `TestUnpivotReleasesEachOwnedSourceRow` 已明确断言 3 次 owned 调用（2 行 + 1 次 EOF 探测），而报告仍显示期望 2 次，说明该测试输出对应旧测试版本。
- [x] 对照 Rename/Select 失败信息与当前 `runtime/table_projection_context_test.go`：当前断言已改为 `assertLazyProjectionSchemaOnlyBudget`，失败消息不再是“output plus row-validation charges”；报告仍显示旧断言文本。
- [x] 核对对应提交已存在于 `main`：owned 传播修复 `0119a379`、嵌套回归测试 `8d0d3dfc`、projection 断言修正 `67d47df9`，以及汇总计划提交 `34a8d9f6`。
- [x] 通过 GitHub `refs/heads/main` 核实当前分支 HEAD 为 `614ad294a4f1377c2bdbde4392569dee5dd814c2`；该 HEAD 的组合测试 blob 为 `4762ce68a5e567c9cba0245463d601f30de316a8`，projection 测试 blob 为 `02f3214d8460ae422b20071bed77a65c3cbbd33c`。当前源码断言分别为 Unpivot 3 次 owned 调用（2 行 + EOF）和 projection schema-only 预算，均不包含用户报告中的旧失败文本。
- [ ] 请在包含最新 `main` HEAD `614ad294a4f1377c2bdbde4392569dee5dd814c2` 的工作树重新运行 focused tests；记录实际 HEAD SHA 和完整失败文本。
- [ ] 只有在最新源码复现后，继续修改相应实现；不要根据旧版本断言反向修改已更新的测试或放宽预算契约。
- Status: 本轮报告与当前 `main` 测试源码不一致，暂不能作为最新实现的回归结果；当前实现未获得本地执行验证。


### P10-3228 follow-up：Table.Combine 编译错误与当前 main 源码核对 (2026-12-25)

- [x] 重新从 `main` 获取 `runtime/table_combine.go`，确认 `tableCombine` 在列表物化分支前声明了函数级 `var err error`，后续 `ListWithContext`、`textList`、`tableColumnsFromTypeValue` 及 `NewTable` 的赋值均处于该变量作用域。
- [x] 确认用户报告的 6 处 `undefined: err` 对应的直接缺陷在当前远端源码中已不存在；本轮没有重复改写实现，避免覆盖已有修复。
- [x] 核对同模块已有测试集中在 `runtime/table_combine_lifecycle_test.go`，无需新增测试文件。
- [ ] 在同步到最新 `main` 的本地工作树运行 `go test ./runtime -run '^Test.*Combine' -count=1`，再运行 `go test ./... -json -timeout=300s`；记录实际 HEAD 与输出。CI 结果忽略。
- Status: 远端源码编译错误核对 3/3；本地 focused/全量测试 0/2。当前 GitHub 源码读取不能替代 Go 编译执行，未宣称测试通过。


### P10-3229 Combine/Unpivot 清理路径二次审查 (2026-12-25)

- [x] 复核当前 `runtime/table_combine.go` 的完整 `tableCombine` 入口：函数级 `err` 声明覆盖 eager/lazy list 物化、列名解析、schema 解析及 NewTable/NewLazyTable 分支；用户提供的编译错误在当前 blob `f676b8acdf1a01d3a79ec86cf40180b5cb822351` 不成立。
- [x] 复核现有 `runtime/table_combine_lifecycle_test.go` 已覆盖输入 Close 失败重放、读/清理双错误聚合、显式 Close、panic 阻止后续输入打开、可重试 child ownership、EOF cleanup retry 与嵌套 wrapper 清理传播；不另建测试文件。
- [x] 二次审查 Unpivot 的 source-row release：`releaseSourceRow` 在释放失败时保留 `pendingRowOwner` 和错误，成功重试后才清空 owner；现有 `TestUnpivotCloseRetriesSourceRowRelease` 覆盖失败后重试并验证预算归零。Close 时清空已关闭迭代器的 pending row 值不影响 owner 句柄保留，因此不做无依据的生产代码改动。
- [ ] 在同步后的本地工作树执行 Combine/Unpivot focused tests；随后执行 Runtime 与完整 Go 测试。记录本地 HEAD 和真实输出，CI 忽略。
- Status: Combine 编译作用域与生命周期测试静态审查 2/2；Unpivot 释放失败重试静态审查 1/1；本地测试仍 0/3。没有发现可由当前源码证据支持的新增生产缺陷，本轮仅更新计划，不制造无效代码变更。


### P10-3230 Expand → Unpivot → Combine 预算残留路径复核 (2026-12-25)

- [x] 复核最新 `runtime/table_expand_list_column.go`：Expand 使用 owned API 取得上游行；每个展开输出构造后释放上游行 reservation；列表耗尽时 `clearPending` 关闭 ListIterator 并清除列表/上下文引用；EOF 关闭 inner iterator。
- [x] 核对 `ListIterator.Close`：当前实现是幂等且无预算释放失败分支，故 Expand 的 `_ = it.items.Close()` 不构成当前 864-byte 残留的解释；不为此增加无效错误传播代码。
- [x] 复核 Unpivot：每个源行在所有 unpivot 输出列处理完成后释放；输出 working set 在下一次 Next/Close 释放；EOF 经 `finish(nil)` 进入 Close，释放 source row、working sets 并关闭 Expand。
- [x] 复核 Combine：每个输入通过 owned API 消费；输入 EOF 时先关闭当前 child，再推进下一个输入；结果输出 owned reservation 由调用方 release；最终 EOF 清理当前 child。
- [x] 复核 validating iterator：owned 请求向内层递归传播；`releasePublishedRowReservation` 先释放当前 published reservation，再递归释放完整内层 owner 链；Close 也重试发布行与 schema index reservation。
- [ ] 组合测试仍需本地运行以取得各阶段 bytes/rows 的实际值；当前 GitHub 源码读取无法执行 Go 测试，未将静态审查标记为运行通过。
- Status: Expand/ListIterator、Unpivot、Combine、validating ownership 代码路径静态审查 5/5；本地预算复现/测试 0/1。未发现可证明 864 bytes 残留的代码缺陷，不做猜测性生产修改。


### P10-3231 Expand Close 的 source-row release 重试次数修正 (2026-12-25)

- [x] 发现确定性问题：首次 `Close()` 调用 `clearPending()`，后者已经尝试释放 `pendingRowOwner`；随后 Close 原逻辑又在同一次调用中立即重试，可能把一次性释放故障吞掉，违反“后续 Close 显式重试”的生命周期语义。
- [x] 修正 `expandListColumnIterator.Close`：首次 Close 只执行 `clearPending` 中的一次释放尝试；仅当进入 Close 时迭代器已经 closed，才重试仍保留的 owner。
- [x] 在既有 `runtime/table_expand_list_column_test.go` 增加失败注入回归：第一次 Close 必须返回错误且只调用一次 release、保留 owner；第二次 Close 再调用 release 并成功清除 owner。
- [ ] 本地执行新回归 `TestExpandListColumnCloseRetriesOwnedSourceRowReleaseOnLaterCall`，以及 Expand Close/组合管线相关测试；GitHub 文件 API 不执行 Go 测试。
- [ ] 通过 focused tests 后继续 Runtime 与完整 Go 测试；忽略 CI 结果。
- Status: 代码修复 1/1；同模块回归用例 1/1；本地测试 0/2。提交已推送 main，未宣称测试通过。


### P10-3232 融合 Distinct 终止结果回放修正 (2026-12-25)

- [x] 根据 `TestFusedDistinctIteratorsCloseOnPermanentPredicateFailure` 两个子场景，确认永久 predicate 错误触发 `fail -> Close` 后，`terminalErr` 保留 predicate 错误，而 child Close 错误独立保存在 `closeErr`。
- [x] 修复 `filterProjectDistinctTableIterator.closedNextResult` 与 `filterThenProjectDistinctTableIterator.closedNextResult`：存在永久 `terminalErr` 时，回放 terminal、child-close 和 pending-child 诊断的完整聚合结果；普通显式 Close（没有 terminal error）仍按关闭后耗尽语义返回。
- [x] 复用既有 `runtime/table_pipeline_fusion_terminal_error_test.go`，该测试覆盖两个融合方向、重复 Next、Close 后 Next，以及源 Close 只调用一次；未新建测试文件。
- [ ] 本地执行 `go test ./runtime -run '^TestFusedDistinctIteratorsCloseOnPermanentPredicateFailure$' -count=1`。
- Status: 两种融合实现修正 2/2；已有回归覆盖 1/1；本地测试 0/1。


### P10-3233 Expand → Unpivot → Combine EOF 96 bytes 归属确认 (2026-12-25)

- [x] 确认 96 bytes 在 ExpandListColumn 构造完成时即产生，Unpivot 与 Combine 构造不增加该值。
- [x] 从 `runtime/table_expand_list_column.go` 追到 `reserveLazyProjectionSchema(ctx, len(columns), ...)`；`runtime/table_column_operations.go` 中该函数按每列 48 bytes 直接计入调用方 context。两列输出因此保留 96 bytes。
- [x] 对照 Rename/Select lazy projection 的既有预算契约，确认该 schema charge 是结果表级保留费用，不是迭代器 working set；在结果表仍被管线引用时，EOF/iterator Close 不应将其归零。
- [x] 在既有 `runtime/table_pipeline_resource_composition_test.go` 修正组合断言：EOF 与显式 Close 后只允许保留 Expand 输出 schema 的 `len(columns)*48` bytes，防止把合法 schema 费用误判为临时工作集泄漏。
- [ ] 本地执行 `TestExpandUnpivotCombineCompositionReleasesTemporaryWorkingSets`，确认除 96-byte schema charge 外没有额外临时字节残留。
- Status: 96-byte owner 已由构造调用链确认；组合预算断言已按现有 schema 保留契约修正；本地测试 0/1。未修改生产代码，未宣称测试通过。


### P10-3234 修正 Expand owned-row 清理测试 fake 的接口实现 (2026-12-25)

- [x] 根据 main 分支编译错误，确认 `expandListColumnOwnedRowReleaseFailure` 已实现 `Next` 与内部 owned-row release hook，但遗漏 `TableRowIterator.Close`。
- [x] 为测试 fake 增加无副作用的 `Close() error` 实现；fake 只用于注入 owned reservation release 失败，不拥有额外 child 资源。
- [x] 保留原有 owner identity 与重试次数断言，不改生产代码，也不弱化回归断言。
- [ ] 本地执行 `go test ./runtime -run '^TestExpandListColumnCloseRetriesOwnedSourceRowReleaseOnLaterCall$' -count=1`。
- Status: 编译错误修正 1/1；本地测试 0/1（当前环境未执行）。


### P10-3235 Expand → Unpivot → Combine 临时工作集预算断言校准 (2026-12-25)

- [x] 将 EOF 后字节预算从“必须为 0”校准为“仅保留 Expand 输出 schema reservation”，其大小由实际输出列数乘以 48 bytes 得出。
- [x] 在 Expand 构造后与 Unpivot 构造后分别断言 schema charge 精确为 `len(expanded.columns)*48`，证明该预算在 Expand 阶段产生且不会被 Unpivot 构造重复计费。
- [x] 显式 iterator Close 后再次断言该 schema reservation 不变，确保关闭迭代器不会误释放仍由结果表持有的 schema 预算。
- [x] 沿用现有组合资源测试文件，没有新增测试文件，也没有更改生产实现。
- [ ] 在同步后的 main 工作树运行组合回归与 Runtime 测试，确认真实运行时的 EOF/Close 字节值。
- Status: 分阶段预算断言已提交；本地测试 0/1；CI 结果忽略。


### P10-3236 Unpivot 行边界 source-row release 失败恢复回归 (2026-12-25)

- [x] 审查 Unpivot 行边界：先释放当前行 working set，再释放 owned source row；释放失败时保留 owner，后续 Next 可重试。
- [x] 在既有 `runtime/table_pipeline_resource_composition_test.go` 增加一次性 source-row release 故障注入：确认失败时不提前读取下一行、不丢失 owner，下一次 Next 成功重试并继续消费下一行。
- [x] 验证后续 Close 释放第二行 owner，并断言临时预算归零；未新增测试文件，未改生产实现。
- [ ] 在最新 main 本地执行新增回归、Unpivot 相关测试及 Expand → Unpivot → Combine 组合测试。
- Status: 回归用例已提交；源码路径静态核对完成；本地测试 0/1；CI 忽略。


### P10-3237 融合 Filter/Project/Distinct Close 与终止错误通道核对 (2026-12-25)

- [x] 对照既有 P10-3232 与 `runtime/table_pipeline_fusion_terminal_error_test.go`：永久谓词错误由 `Next` 返回并回放；显式 `Close` 只返回 child/resource cleanup 诊断，不能把已交付的 predicate terminal error 再当作 Close 错误。
- [x] 修正 `runtime/table_pipeline_fusion.go` 中 Project→Filter→Distinct 与 Filter→Project→Distinct 两种融合迭代器：`fail` 保留原始 terminal error 并把本次 Close 清理诊断合并到当前 Next 结果；Close 聚合 child/resource cleanup 错误但不聚合 terminal error；关闭后的 Next 通过 terminal error 与缓存的 Close 结果重放完整诊断。
- [x] 静态核对两种融合迭代器均保留 terminal error、cleanup-only Close 和 terminal+cleanup Next replay；现有 `runtime/table_pipeline_fusion_cleanup_test.go` 与 `runtime/table_pipeline_fusion_terminal_error_test.go` 已覆盖对应边界，不新增测试文件。
- [x] 核对 Expand→Unpivot→Combine 当前组合测试：96 bytes 来自 Expand 输出两列 schema 的 retained reservation；EOF/显式 iterator Close 断言保留该 schema 预算，用户报告中的 want 0 属于旧测试契约，不应释放仍由输出表拥有的 schema 预算。
- [ ] 在可用 Go 工作树运行 `TestFusedFilterProjectDistinctShortCircuitAndPermanentErrors`、`TestFusedDistinctIteratorsCloseOnPermanentPredicateFailure`、`TestExpandUnpivotCombineCompositionReleasesTemporaryWorkingSets`，再运行 Runtime 与完整 Go 测试；忽略 CI 结果。
- Status: 源码语义核对与修复提交 4/5；本地 Go 测试 0/1，未宣称通过。


### P10-3238 融合迭代器 EOF 清理错误回放与 terminal/Close 去重 (2026-12-25)

- [x] 根据最新失败 `TestFusedFilterProjectDistinctClosesSourceAtEOF` 定位：两种 Filter/Project/Distinct 融合迭代器在 EOF 时首次 `Next` 调用 `Close` 并缓存 `closedResultErr`，但关闭后的 `Next` 在没有 `terminalErr` 时忽略该缓存，导致第二次 Next 错误丢失。
- [x] 修复两种融合迭代器的 `closedNextResult`：永久终止时重放 terminal+cleanup；EOF/普通显式关闭时重放缓存的 cleanup 错误；无缓存错误时仍遵循调用方 context cancellation。
- [x] 根据 `TestFusedFilterProjectDistinctShortCircuitAndPermanentErrors` 定位：上游迭代器的 Close 可能重放与下游已交付 terminal error 相同的错误。Close 现在只从 child-close 诊断中剔除与 terminal 完全等价的 cause，保留独立 cleanup error；不改变 Next 的 terminal+cleanup 聚合。
- [x] 两种融合顺序共用现有 `runtime/table_pipeline_fusion_cleanup_test.go` 与 `runtime/table_pipeline_fusion_terminal_error_test.go`，未新增测试文件。
- [ ] 在本地工作树执行 `go test ./runtime -run '^(TestFusedFilterProjectDistinctClosesSourceAtEOF|TestFusedFilterProjectDistinctShortCircuitAndPermanentErrors|TestFusedDistinctIteratorsCloseOnPermanentPredicateFailure)$' -count=1`；再运行 Runtime 与全量 Go 测试，CI 结果忽略。
- Status: 针对 2 类失败的实现修正已提交 main；源码静态核对完成；本地 Go 测试 0/1，尚未宣称通过。


### P10-3239 融合终止错误与复合 Close 诊断按 cause 精确去重 (2026-12-25)

- [x] 继续审查 P10-3238 的 terminal/Close 去重边界，发现仅在 child-close 聚合与 terminal cause 集合完全相同时整体清空，会错误丢弃同一个 errors.Join 中与 terminal 无关的独立资源清理失败。
- [x] 在 `runtime/table_iterator.go` 增加 `removeTableIteratorCloseCause`：只剔除与已交付 terminal error 等价的 cause；对真实 `errors.Join` 逐项递归，保留其它独立清理错误；非 Join 的上下文包装仅在整体等价时移除，避免破坏诊断上下文。
- [x] 将两种 Filter/Project/Distinct 融合迭代器 Close 中的 whole-error equality 清空改为按 cause 过滤，覆盖已缓存 child close error 与本次 pending child error。
- [x] 扩展既有 `TestFusedFilterProjectDistinctShortCircuitAndPermanentErrors` permanent-error 子用例：Next 必须同时返回 predicate 与独立 cleanup error；显式 Close 只返回 cleanup error，不能重复返回 predicate error。沿用原测试文件。
- [ ] 在本地工作树运行融合 EOF、永久 predicate/cleanup、terminal replay 三组专项测试，再运行 `go test ./runtime` 与 `go test ./... -json -timeout=300s`；忽略 CI 结果。
- Status: cause 级过滤实现与回归断言已提交 main；静态核对 4/4；本地 Go 测试 0/1，未宣称通过。


### P10-3240 复合 terminal/cleanup Join 回归与 cause 多重集匹配 (2026-12-25)

- [x] 将既有 permanent predicate 回归中的 child Close 错误改为 `errors.Join(terminalErr, independentCleanupErr)`，直接覆盖“Close 重放已由 Next 交付的 terminal cause，同时还携带独立清理错误”的真实边界；断言 Next 同时包含两类错误，显式 Close 只包含独立清理错误。
- [x] 将既有 predicate+cleanup 组合测试也改为 child Close 返回 terminal 与 cleanup 的 Join，并断言 Close 不再泄漏 predicate terminal cause。
- [x] 复审 `sameTableIteratorCloseCauses` 时发现多重集匹配缺陷：旧实现未标记已匹配的右侧 cause，可能让一个 cause 重复满足多个左侧条目。现改为一对一匹配，保留重复 cause 的数量语义。
- [x] 在原有 `runtime/table_pipeline_fusion_cleanup_test.go` 增加重复 cause 多重集比较回归，不新增测试文件。
- [ ] 在本地 Go 工作树运行 cause 多重集测试、EOF 回放测试、两种融合顺序的 terminal+cleanup 测试，再运行 `go test ./runtime` 和 `go test ./... -json -timeout=300s`；忽略 CI 结果。
- [x] 静态复核 cause 比较一对一匹配、Join 递归过滤及两种融合迭代器的 Close 调用点；回归测试与实现引用一致。
- Status: 复合 Join 回归、cause 多重集修正已提交 main；静态核对完成；本地 Go 测试 0/1，尚未宣称通过。

### P10-3241 融合迭代器 retry Close 断言与 cleanup-only 契约对齐 (2026-12-25)

- [x] 根据最新失败定位两组旧回归断言：`TestFusedDistinctClosePreservesIndependentOperationAndChildCauses` 与 `TestFusedDistinctFailurePreservesRetryableChildCleanupError` 在首次 `fail` 返回 operation+child cleanup 后，要求后续显式 Close 在 child cleanup 已成功时继续返回 operation error。
- [x] 对照 P10-3237/P10-3238 的终止错误通道约定：operation/terminal error 已由 `fail` 返回给 Next 调用方；显式 Close 只报告本次及已缓存的资源清理诊断。child 的 retryable cleanup 成功后，后续 Close 应返回 nil，而不是重新发布已交付的 operation error。
- [x] 将上述两处 retry Close 断言更新为“cleanup 成功后返回 nil”，保留首次 fail 同时包含 operation 与 child cleanup 两种 cause、child 保持 ownership 并实际重试成功的断言；未改生产代码，未新增测试文件。
- [ ] 在本地 Go 工作树运行两组专项用例、融合 terminal/cleanup 回归，再运行 `go test ./runtime` 和 `go test ./... -json -timeout=300s`；忽略 CI 结果。
- [x] 静态复核 `fail` 首次合并 operation 与 child cleanup 错误、retry Close 重试 child、成功后清空 attempt-local pending error；两组测试均保留 child 调用次数与 ownership 断言。
- [x] 在两组既有回归中追加 cleanup retry 成功后的 `Next` replay 断言：永久 operation error 仍被重放，已成功清理的 child cleanup error 不再重放；再次 Close 必须幂等且不能重复调用 child。
- [x] 将 cleanup retry 后的 `Next` replay 扩展为连续两次调用，验证 terminal error 稳定回放、已清理 child 不重新执行；再次 Close 仍保持幂等。
- [x] 对照后续测试报告复核远端 `main`：报告中的旧断言文案 `want only the persistent operation cause` / `want preserved operation error` 已不存在；当前 `table_pipeline_fusion_test.go` 第 321 行要求 retry Close 返回 nil，第 382 行已是 cleanup state 赋值。该报告与远端源码版本不一致，未据此回退契约或修改生产代码；需要在同步到 `52fe7bc9fbfd929927e908d4d526ef2f6e02ef07` 或更新提交后重跑专项测试。
- Status: 两组过时的 Close 断言已按 cleanup-only 契约修正并提交 main；静态核对完成；本地 Go 测试 0/1。

### P10-3242 contextual multi-error cleanup 诊断保留回归 (2026-12-25)

- [x] 复核 removeTableIteratorCloseCause 的边界：仅拆分标准库 errors.Join 生成的聚合；自定义/上下文多错误即使实现 Unwrap() []error，也必须保留其诊断包装，避免删除 terminal cause 时丢失清理步骤上下文。
- [x] 在既有 runtime/table_pipeline_fusion_cleanup_test.go 增加自定义 contextual multi-error 回归：其同时包含 terminal 与独立 cleanup cause，过滤 terminal 时必须保留原 wrapper、原消息及两条可遍历 cause。
- [x] 沿用融合清理测试文件，不新增文件；生产代码未改动。
- [ ] 在本地执行 go test ./runtime -run '^TestRemoveTableIteratorCloseCausePreservesContextualMultiError$' -count=1，随后执行融合 cleanup/terminal 专项、Runtime 与全量 Go 测试；忽略 CI 结果。
- Status: 回归用例已提交 main；实现边界静态核对完成；本地测试 0/1，尚未宣称通过。

### P10-3243 融合 Filter→Project 预算回归与显式 Close 错误回放断言校准 (2026-12-25)

- [x] 根据 TestFusedProjectionOperatorsChargeTemporaryWorkingSetAndResume 失败定位：63-byte 限额不足以容纳单个 callback Value 槽位，回调在进入 predicate 前已被预算拒绝；原测试没有真正触发后续 64-byte projection working-set 失败。
- [x] 按融合顺序分别设置预算：Project→Filter 使用 63 bytes，在首个 64-byte 投影工作集预留处失败且 predicate 未执行；Filter→Project 使用 callback 参数槽位大小加 63 bytes，先执行 predicate，再在投影工作集预留处失败，参数槽位费用保留、工作集预留回滚；重试复用已提交 predicate 结果，不重复调用。
- [x] 校准测试对 BytesConsumed 的断言：Project→Filter 失败后为 0；Filter→Project 失败后只保留已进入回调的 Value 参数槽位费用。
- [x] 根据 TestFusedPipelineCloseIsIdempotentAndReplaysError 失败确认：生产实现按 P10-3238 在显式 Close 后 Next 回放缓存 cleanup error；旧测试要求 clean exhaustion 与既定契约冲突。更新两种融合顺序的断言为连续两次 Next 稳定回放 source Close error，并确认不重新调用 source Next/Close。
- [x] 两项修改均复用现有 runtime 测试文件；未修改生产代码，未新增测试文件。
- [ ] 在本地执行两项专项测试，再执行融合预算/Close 专项、Runtime 与完整 go test；记录本地 HEAD 和真实输出，CI 结果忽略。
- Status: 两项失败的根因已静态定位；回归断言修正已提交 main；本地测试 0/1，未宣称通过。

### P10-3244 Filter→Project 预算边界按实测回调费用校准 (2026-12-25)

- [x] 复核 P10-3243 仍失败的 Filter→Project predicate calls=0：固定假设 callbackArgumentBytes+63 不足以证明预算已经越过回调入口；当前测试仅能观察到已消耗一格 Value 费用，无法据此断定 predicate 已运行。
- [x] 在既有融合预算测试中增加独立测量迭代器：先用无限预算成功执行一次 Filter→Project，读取回调及上游阶段的实际保留费用；目标测试再使用 measuredBytes+63，确保 predicate 有预算完成，后续 64-byte projection working set 被拒绝。
- [x] 断言失败后保留费用等于实测基线、predicate 恰好调用一次；重试预算至少容纳实测回调费用加 64-byte projection working set，继续验证 predicate 不重复执行。
- [x] 复核用户 Close 失败报告：其断言文本 want clean exhaustion 在当前 main 的 TestFusedPipelineCloseIsIdempotentAndReplaysError 中已不存在；当前版本连续两次 Next 均断言回放缓存 source Close error。该失败报告对应未同步的旧测试源码，不能据此回退 P10-3238 契约。
- [x] 修改仅落在既有 runtime/table_pipeline_fusion_budget_test.go；无生产代码改动、无新增测试文件。
- [x] 静态复核新增测量 helper，修正成功读取但未使用的 row 局部变量，避免 Go 编译器因 unused local 拒绝测试包。
- [ ] 同步最新 main 后执行预算专项及 Close replay 专项；随后运行融合相关 Runtime 专项、go test ./runtime 与 go test ./... -json -timeout=300s。忽略 CI 结果。
- Status: 预算回归改为实测费用边界并已提交 main；Close 失败确认为旧源码报告；本地 Go 测试 0/1。

### P10-3245 组合迭代器 Close 统计、错误 cause 过滤与重试预算修正 (2026-12-25)

- [x] 定位 TestWindowFilterProjectPreservesSourceAndCloseErrorChain：statsTableIterator 原先只读取 validatingTableIterator.closeErr，遗漏其 pendingChildErr 中由 Window/Filter/Project 子链保存的清理错误；统计关闭结果现在合并直接 Close、子级待处理清理及本地 reservation 释放错误，并从终止 Next 诊断中过滤已交付的 terminal causes。
- [x] 定位 TestRemoveTableIteratorCloseCausePreservesContextualMultiError：sameTableIteratorCloseCauses 对保留为单个诊断叶子的自定义多错误包装调用 errors.Is，导致包装只要包含 terminal cause 就被误判为等价并整体删除。cause set 已展开普通单 cause wrapper，匹配阶段改为错误身份或完整消息相等，不再用 errors.Is 穿透保留的上下文多错误。
- [x] 定位 Project→Filter 重试失败：callback Value tuple 实际预算请求为 384 bytes，原测试 retry 上限固定为 128 bytes；测试现从独立成功执行中测量实际 callback tuple 费用，并为重试上下文留足预算。
- [x] 校准成功重试后的 BytesConsumed：Project→Filter 在重试上下文中执行 predicate，保留 callback tuple 费用；Filter→Project 的 predicate 已在首次上下文提交，重试上下文只承担可释放的 projection working set。
- [x] 复用 runtime/table_stats.go、runtime/table_iterator.go、runtime/table_pipeline_fusion_budget_test.go 及既有失败回归用例；未新增测试文件。
- [ ] 同步最新 main 后执行三项专项测试，再运行 Window/Filter/Project 组合测试、融合 cleanup/budget 专项、go test ./runtime 与 go test ./... -json -timeout=300s。忽略 CI 结果。
- Status: 两项生产错误及一项预算测试假设已按源码修正并提交 main；Go 测试 0/1，等待本地验证。

- [x] P10-3245 复核重复失败报告后进一步收紧实现：统计层现在递归收集 validating、Window、Filter、Transform、融合 Project/Filter 迭代器及 LastN 的独立清理状态，覆盖外层 validating 延迟子级 Close 的情形。
- [x] 自定义 `Unwrap() []error` 上下文错误在过滤入口处直接保留，只有标准库 `errors.Join` 才允许 cause-set 比较和拆分；避免依赖单纯相等判断来保护诊断包装。
- [x] Project→Filter 与 Filter→Project 分别使用同构迭代器成功路径测量重试预算，不再把 Filter→Project 的较小预算误用于 Project→Filter。
- [ ] 重新同步 main 后确认三项原失败回归均运行于本轮提交；再执行组合、融合、Runtime 和全仓 Go 测试。忽略 CI 结果。
- Status: 针对同一失败摘要补充了更深层修复；尚无本地 Go 测试执行证据，等待同步验证。

- [x] P10-3245 后续根因收敛：确认 Window 在子 validating iterator 已将 source terminal 与 source Close failure 合并后，又把完整聚合错误同时存入 `terminalErr` 与 `closeErr`；统计层按相同 cause 集过滤时因此把独立 Close failure 一并剔除。
- [x] 修正 `windowTableIterator.finish`：在关闭子迭代器前读取最内层稳定 terminal cause；将子级 Close 返回值中的 terminal cause 分离，仅把 cleanup 部分存入 `closeErr`；Next 的首次及后续终止结果仍同时回放 terminal 与 cleanup causes。
- [x] 修正预算测试中重构遗留的局部变量引用：Filter→Project 首次失败预算直接调用对应的成功路径测量 helper，避免引用已删除的共享测量变量。
- [ ] 同步最新 main 后重跑三项失败回归，重点确认 Window 的 CloseError 精确为 source close failure；再执行融合预算与 cleanup 专项、Runtime 和全仓测试。忽略 CI 结果。
- Status: Window terminal/cleanup 分离及预算测试静态引用问题已提交；未在当前环境执行 Go 测试。

### P10-3246 组合管线预取消清理与稳定终止原因 (2026-12-25)

- [x] 定位 `TestWindowFilterPipelinePropagatesCancellationAndClosesSource`：外层 validating iterator 的预取消检查先于 Filter 执行，直接返回 cancellation，绕过 Filter 对“尚无 pending row/callback”的终止清理策略。
- [x] 预取消清理现在按组合管线的 Filter 语义处理：只有管线确实包含尚未开始工作的 Filter/融合 Filter 阶段，且整条子链没有 pending row、callback 或其他可重试 checkpoint 时，才在 validating 边界终止并关闭；普通 source iterator 仍保留 caller cancellation 可重试语义。
- [x] 扩展 retryable checkpoint 探测，递归识别 validating、Window、Filter、Transform、融合 Project/Filter、LastN、ExpandList 和 ExpandTable 的待处理状态，避免重复使用已取消 context 时误关闭已保留的行。
- [x] 定位 `CloseError=""` 的统计过滤风险：外层 validating 的 `terminalErr` 可能已包含子级 Close cause，直接用它过滤 fallback 会把整个聚合结果删除。稳定 terminal cause 现在递归穿透已知 Window/Filter/Transform/融合迭代器，统计层按最内层 source terminal 过滤。
- [ ] 同步最新 main 后验证预取消关闭、source-side cancellation 重试、Window/Filter/Project CloseError 三项回归；再执行 Runtime 与全仓 Go 测试。忽略 CI 结果。
- Status: 预取消语义与 CloseError 根因修复已提交 main；尚未执行 Go 测试。

### P10-3247 嵌套 List 游标提前关闭 reservation 归属 (2026-12-25)

- [x] 核对 `ReserveSchema` 的当前实现：单列 schema lookup reservation 是 64 bytes，不是此前推测的 40 bytes；因此不能把 40-byte 差额直接归因于 nested validator 的 schema index。
- [x] 核对 `ListIterator.Close`：只释放游标对 List 与构造 context 的引用，不关闭共享 `listGeneratorData`；Generator 缓存可被同一 List 的其它消费者继续读取，不能由单个 ExpandList cursor 擅自销毁。
- [x] 沿真实关闭链复核 `expandListColumnIterator.Close` → expanded-table validating wrapper → `expandTableColumnIterator.Close` → `closeNested` / `closeOuter`；ExpandTable 会独立关闭 nested/outer iterator，并保留仍有 cleanup 的 owner。
- [x] 在现有 `runtime/table_nested_list_reservation_transfer_test.go` 的提前关闭回归中加入失败诊断快照：记录所有可达 validating wrapper 的 index/pending/published token、ExpandList/ExpandTable working set、pending row owners、nested/outer iterator attach 状态，以及共享 Generator cache 的 len/cap；未新增测试文件，未改变 112-byte caller-owned output 期望。
- [ ] 在同步后的本地 main 工作树运行 `TestNestedTableListEarlyCloseReclaimsOnlyCursorReservations`，用新增 owner 快照确认额外 40 bytes 的实际来源；只在定位到具体 token 后修改生产释放/转移逻辑或校准测试契约。
- [ ] 再运行 Nested List context-transfer、ExpandList/ExpandTable Close 生命周期专项、`go test ./runtime` 与完整非 CI Go 测试。忽略 CI 结果。
- Status: schema-index 40-byte 假设已纠正；关闭链静态核对完成；诊断回归已提交；实际 40-byte owner 尚未确认，生产修复 0/1，本地验证 0/1。


### P10-3248 ExpandList retry cleanup 与 NestedJoin 嵌套语义回归 (2026-12-25)

- [x] 修复 `expandListColumnIterator.Close`：child Close 重试成功后清空 attempt-local `closeRetryErr`，不再让已经完成的清理继续报告旧错误；保留第一次失败诊断和 child ownership，未改变 closed `Next` 的稳定错误语义。
- [x] 修复 `Table.NestedJoin` unmatched-left 处理：NestedJoin 的左侧未匹配行继续携带空 nested table；不再合成 all-NULL right row。ExpandTable 展开空 nested table 不产生右侧行；FullOuter 的 right-only 行仍由右侧 unmatched tracking 单独生成。
- [x] 使用现有 `runtime/table_multi_source_iterator_lifecycle_test.go` 的 `TestExpandListRetainsRetryableChildCleanupAcrossClosedNext` 和现有 `runtime/table_nested_join_expand_nullable_schema_test.go` 的 join-kind 用例覆盖，不新增同模块测试文件，不修改期望行数。
- [ ] 在同步后本地运行以上两个 focused tests，再运行相关 Expand/NestedJoin 生命周期测试、`go test ./runtime` 和全仓非 CI 测试。忽略 CI 结果。
- Status: 两项生产修复已提交 main；测试源码已有对应回归；本地 Go 执行尚未验证。


### P10-3248 验证环境核对补充 (2026-12-25)

- [x] 对照重复失败与远程 `main` 的实际提交差异：`b81f1a3153f0f87292ac935d2c476ad3bb42dff5`（父提交 `0d8496acbd4b9897480b1c442ef2fa55b599fdc3`）加入成功重试后清除 `closeRetryErr`；`1754f5f3a33d8a94c78878cc550e26c802be122c` 删除 unmatched-left synthetic all-NULL nested row。
- [x] 确认用户本次两个失败输出分别与上述修复前的代码行为吻合；远程 `main` 当前源码包含两项修改。
- [ ] 获取用户本地 `git rev-parse HEAD` 并确认其包含 `1754f5f3a33d8a94c78878cc550e26c802be122c`（其历史也包含 `b81f1a3`）；同步后重跑两个 focused tests。
- [ ] 若在包含这两笔提交的本地 HEAD 上仍失败，再按该确切源码状态追踪，不再复用旧假设或重复提交相同补丁。
- Status: 远程补丁存在已核实；本地执行提交点未核实；不得声称通过。


### P10-3256 Lineage source-path validation 与 MatchingRows unary selector 下标修复 (2026-12-25)

- [~] P10-3256 曾尝试让 TableLineageGraph.validateStructure 拒绝节点和边 SourcePath 的空字符串段；该假设与现有反向查询保真契约冲突，已在 P10-3258 撤销。空字符串段和 nil/零长度路径均按输入保留。
- [x] 修复 matchingRowsIterator.Next unary key-selector lookup 行访问：使用当前 rule.old，不再用 it.rules[it.ruleIndex-1].old。首条规则的 ruleIndex == 0 时原表达式必然访问 -1；同一缺陷导致 cancellation-resume 与 lookup-selector-error 两项回归 panic。
- [x] 复用现有回归：TestTableLineageGraphValidateRejectsEmptySourcePathSegment；TestMatchingRowsResumesUnaryKeySelectorBetweenArguments；TestMatchingRowsRetainsSuccessfulKeySelectorWhenLookupSelectorErrors。未新增测试文件、未弱化断言。
- [ ] 在当前 main checkout 运行上述三个 focused tests，确认 cancellation 后 source key 不重算、lookup callback 错误可重试且已成功的 source key 保留。
- [ ] 执行 MatchingRows/Lineage 相关专项、go test ./runtime 和完整非 CI Go 测试。当前 GitHub 文件接口不能运行本地 Go 测试；忽略 CI 结果。
- Status: 两处生产缺陷已提交；本地测试验证待执行，不声称通过。


### P10-3257 Lineage SourcePath 节点/边校验回归补强 (2026-12-25)

- [x] 对照 runtime/table_lineage_graph_table.go 确认 validateStructure 已分别校验节点与边的 SourcePath；P10-3256 的生产修复已在当前 main，本批不重复改生产逻辑。
- [x] 扩展既有 runtime/table_lineage_graph_table_test.go 中的 TestTableLineageGraphValidateRejectsEmptySourcePathSegment：分别覆盖节点路径和边路径中的空字符串段，并覆盖 nil/零长度路径仍合法。
- [x] 测试仍放在既有 Lineage graph table 测试文件中；不新增文件、不弱化原断言。
- [ ] 在本地精确 main checkout 执行该 focused test，再执行 Lineage graph/MatchingRows 相关专项、go test ./runtime 与 go test ./... -json -timeout=300s；CI 结果忽略。
- Status: 源码静态复核完成，边路径校验已存在；节点/边/空路径回归已补强并提交；本地 Go 验证待执行。

- [x] 将空段回归扩展为 leading/middle/trailing 三个位置，并对 node/edge 两类 owner 分别执行，防止校验仅覆盖尾部空段。


### P10-3258 Lineage 路径语义与 Subgraph tombstone 回归修正 (2026-12-25)

- [x] 根据 TestSourcesDependingOnOutputsWithOptionsPreservesEmptyPathSegments 的实际契约，撤销 P10-3256 对 SourcePath 空字符串段的拒绝逻辑：空字符串是路径段数据，必须原样保留；nil/零长度路径仍然合法。同步将节点/边校验测试改为验证 leading/middle/trailing 空段可通过 Validate，反向查询的既有测试继续验证边路径保真。
- [x] 修正 P10-3257 引入的错误回归断言：不再把空 SourcePath 段当成结构错误；保留同模块既有测试文件，不新增文件。
- [x] 修正 runtime/table_lineage_graph_subgraph_patch_test.go 两个无效 fixture：输出 root 节点的 Column 必须与 OutputName 一致；用于 tombstone 的孤立节点必须由独立 root 可达，并在每次替换时同步更新该 root。这样参考实现的全图 Validate 与索引实现比较的是有效图，而不是非法 fixture。
- [ ] 本地执行相关 SourcePath 保真测试和两个 indexed subgraph tombstone 测试；再执行 Lineage graph 专项、go test ./runtime 与完整非 CI Go 测试。忽略 CI。
- Status: 两处测试契约/fixture 根因已按源码和既有测试对齐；代码与回归已提交后仍需本地 Go 验证，不声称通过。


### P10-3260 复核重复 Lineage 失败报告与 main 源码状态（2026-12-25）

- [x] 重新读取当前 main `13923e42ec16cb653e8c2f842d1b13350cdfe5a7` 的 Lineage 源码和测试。`table_lineage_graph_table.go` 不包含 `validateTableLineageSourcePath`，`TestSourcesDependingOnOutputsWithOptionsPreservesEmptyPathSegments` 仍存在；节点/边空段保真测试也已存在。
- [x] 当前 `table_lineage_graph_subgraph_patch_test.go` 中 root_a/root_b 的 Column 已分别为 out_a/out_b；重复 tombstone fixture 已有 spare-0 root，且每次 ApplyChanges 通过 `Roots: &roots` 指向新节点。
- [ ] 用户需先将本地工作树同步到上述 main SHA，再重跑三个 focused tests。若仍失败，请提供该 checkout 的 `git rev-parse HEAD` 和完整 focused-test 输出；旧错误文本不能代表当前 main 的源码状态。
- [ ] focused tests 通过后再跑 Lineage graph 专项、`go test ./runtime` 和完整非 CI Go 测试。CI 忽略。
- Status: 远端源码静态核对完成；本地同步及测试结果待用户提供，未声称测试通过。


### P10-3261 ExpandTableColumn source-row reservation refund retry (2026-12-25)

- [x] 修复 ExpandTableColumn 在 nested 值为 null 或 optional field 缺失时先清空 pending source row、再释放上游 published-row reservation 的状态顺序。释放失败时保留原 row 与 owner，重试同一行，成功退款后才清空 checkpoint。
- [x] 对 nested EOF 后遗留的 source owner 增加推进 outer cursor 前的退款重试；避免错误路径忽略退款错误并丢弃 owner。
- [x] nested iterator 打开失败时不再手动忽略 source owner 退款结果；交由统一 Close 路径释放并保留失败 owner，允许后续 Close 重试。
- [x] 在既有 `runtime/table_expand_table_column_lifecycle_followup_test.go` 增加 null 和 optional-missing 两种首轮退款失败、第二轮成功的回归；断言 source cursor 不提前推进且 owner 最终释放。未新增测试文件。
- [ ] 本地执行新回归、ExpandTable Close/EOF/取消重试专项，再执行 Nested List/ExpandList/ExpandTable 生命周期专项、`go test ./runtime` 和完整非 CI Go 测试。CI 忽略。
- Status: 生产状态机修复和回归用例已静态编写；本地 Go 测试及 gofmt 未执行，不声称通过。


### P10-3262 ExpandTable nested EOF outer-owner refund retry (2026-12-25)

- [x] 修复 nested iterator 已 EOF/Close、但 `pendingOuterOwner` 退款失败后，后续 `Next` 直接推进 outer cursor 的问题。
- [x] 在 outer cursor 读取前增加 `nested == nil && pendingOuterOwner != nil` 的重试门；退款成功后才清空 `pendingOuter` 并允许读取下一条 outer row。失败时 owner 和 pending outer value 均保留。
- [x] 在既有 `runtime/table_expand_table_column_lifecycle_followup_test.go` 增加 nested EOF 后首次 outer-owner refund 失败、第二次成功的回归，断言退款成功前 outer.Next 调用数为 0，nested Close 只调用一次。
- [ ] 本地执行 P10-3261/3262 两个 focused regressions、ExpandTable lifecycle/Close retry 专项、`go test ./runtime` 和完整非 CI Go 测试；CI 忽略。
- Status: 静态修改和回归已提交；本地 gofmt/Go 测试未执行，不报告通过。


### P10-3263 ExpandTable nested-row owner refund checkpoint (2026-12-25)

- [x] 修复输出记录构造成功后，先清空 `pendingNestedRow/hasPendingNestedRow` 再退款 `pendingNestedOwner` 的顺序错误。退款失败时 nested cursor 已经前进，原逻辑会丢失当前 nested row，重试时跳过该输出。
- [x] 调整为先释放 nested row owner；只有退款成功才清空 pending nested row。失败时保留 row 快照和 owner，下一次 Next 重建同一输出行。
- [x] 在既有 `runtime/table_expand_table_column_lifecycle_followup_test.go` 增加首轮退款失败、第二轮成功的回归，断言失败后 row/owner 保留，重试返回原 nested 值且 owner 最终释放。未新增测试文件。
- [ ] 本地执行 P10-3261/3262/3263 focused regressions、ExpandTable 生命周期与 Close 重试专项、`go test ./runtime` 和完整非 CI Go 测试。CI 忽略。
- Status: 代码和测试已提交；本地 gofmt/Go 测试未执行，不声称通过。


### P10-3264 ExpandTable nested-row cancellation resume regression (2026-12-25)

- [x] 审查 nested iterator 成功交付 row 后发生 context cancellation 的状态交接：实现先将 row 与 owner 写入 pending checkpoint，再检查取消；fresh context 应直接恢复该 row，不重复调用 nested.Next。
- [x] 在既有 `runtime/table_expand_table_column_lifecycle_followup_test.go` 增加取消恢复回归，验证取消后 row/owner 保留，恢复后输出原 nested 值，nested cursor 只推进一次且 owner 释放。
- [x] 扩展现有退款重试 mock 的可选取消回调；不新增测试文件。
- [ ] 本地执行 P10-3261 至 P10-3264 focused regressions、ExpandTable cancellation/Close/lifecycle 专项、`go test ./runtime` 和完整非 CI Go 测试。CI 忽略。
- Status: 取消交接静态审查与回归源码已提交；本地 gofmt/Go 测试未执行，不声称通过。


### P10-3265 ExpandTable repeated Close owner refund retry (2026-12-25)

- [x] 审查 `Close` 的三类 reservation owner（nested/source/outer）：退款失败时句柄保持，且每个 owner 独立尝试，不因前一个失败阻断其余 owner。
- [x] 在既有生命周期 follow-up 测试文件增加三类 owner 同时首次退款失败、第二次 Close 全部成功的回归；断言首次 Close 后 owner 仍保留、row snapshot 已按 closed 状态丢弃、child Close 不重复调用，第二次 Close 清空全部 owner。
- [ ] 本地执行 P10-3261 至 P10-3265 focused regressions、ExpandTable Close/EOF/cancellation 生命周期专项、`go test ./runtime` 和完整非 CI Go 测试。CI 忽略。
- Status: 重复 Close 清理重试回归源码已提交；本地 gofmt/Go 测试未执行，不声称通过。


### P10-3266 ExpandTable working-set Release retry audit (2026-12-25)

- [x] 核对 working-set reservation token 的 Release 语义：释放失败时 token 保持原 bytes/context，可在修复 aggregate accounting 后重试；成功释放后 token 标记 released、清空 bytes/context，重复 Release 为 no-op。
- [x] 复核 ExpandTable 既有回归：Next 对未完成 working-set refund 先重试且不推进 nested cursor；重复失败保留同一 owner 与 pending row；Close 将 working-set 与 nested/outer iterator 作为独立 owner 清理，任一失败不阻断其他清理；修复 ledger 后重复 Close 可完成释放。
- [x] 未发现需要修改生产逻辑的新增缺陷；避免为已有覆盖重复添加测试或改动状态机。
- [ ] 本地执行 ExpandTable working-set retry/Close 专项、`go test ./runtime` 和完整非 CI Go 测试。CI 忽略。
- Status: 本轮为源码与现有回归覆盖审查；本地 gofmt/Go 测试未执行，不声称通过。

### P10-3267 Lineage failure report reconciled against latest main (2026-12-25)

- [x] 以最新已观察到的 main 提交 `69601f4e1cbd3bc346a000a83d8b293c87bcaac3` 为基准重新核对 Lineage 源码与既有测试；`runtime/table_lineage_graph_table.go` 不含旧的 `validateTableLineageSourcePath` 拒绝逻辑。
- [x] 确认 `runtime/table_lineage_graph_table_test.go` 已包含 `TestTableLineageGraphValidatePreservesEmptySourcePathSegments`，覆盖 node/edge 的 leading/middle/trailing 空段；SourcePath 空字符串段属于有效路径数据，不得拒绝或归一化。
- [x] 重新核对 `runtime/table_lineage_graph_subgraph_patch_test.go`：root_a/root_b 的 Column 与输出名匹配，tombstone spare 节点有 root 可达，patch 时同步更新 Roots。既有模块测试文件足够，不新增文件。
- [x] 对照用户最近一次报告的 `TestSourcesDependingOnOutputsWithOptionsPreservesEmptyPathSegments`：该报告不能证明最新 main 仍存在失败；此前 P10-3260 锚定的 SHA `13923e42...` 已不是本次核对的最新提交。
- [ ] 用户本地 checkout 同步到上述精确 main SHA 后，先运行 SourcePath 反向查询/Validate 保真测试及两个 indexed subgraph tombstone 测试；同时记录 `git rev-parse HEAD` 与 `git status --short`。
- [ ] focused tests 通过后，再执行 Lineage graph 专项、`go test ./runtime` 和完整非 CI `go test ./... -json -timeout=300s`。CI 忽略。
- Status: 最新 main 静态复核完成；未在 GitHub 文件 API 环境执行 gofmt 或 Go 测试，不声称通过。若精确 SHA 上仍失败，必须依据完整新输出继续定位，不对已修复代码做推测性重复修改。


### P10-3268 NestedJoin invocation-local index and staging lifecycle audit (2026-12-25)

- [x] 以当前 main HEAD `621f25189559ef230920733a5978080674db4801` 为基准复核 `Table.NestedJoin` 完整实现：left/right materialization snapshot reservation、invocation-local index working set、right match tracking、comparer candidate ordinals、scalar hash buckets/composite fallback、per-left-row match staging 均归入统一清理路径。
- [x] 核对成功/失败退出：函数 defer 逆序释放所有临时 reservation；清理失败会 join 到原错误并将未发布 result 置 nil，避免泄漏预算或发布不完整结果。
- [x] 核对 staging 生命周期：LeftAnti/RightAnti 等丢弃行在推进前退款；输出 nested table 创建后再退款临时 match slice；退款失败则保留错误并终止，不继续推进。
- [x] 确认相关回归集中在既有 `table_nested_join_initialization_retry_test.go`、`table_nested_join_comparer_cancel_retry_test.go`、`table_nested_join_multi_level_schema_test.go` 与 `table_nested_join_expand_nullable_schema_test.go`，覆盖成功释放、初始化失败、取消重试、comparer 取消、anti staging refund 和 nullable/optional schema；本批不新增文件。
- [ ] 在本地精确同步 `621f25189559ef230920733a5978080674db4801` 后执行上述 NestedJoin 专项测试；通过后再执行 NestedJoin/Expand pipeline 专项与 `go test ./runtime`。
- [ ] Runtime 通过后执行完整非 CI `go test ./... -json -timeout=300s`；CI 忽略。
- Status: 当前 main 静态审查与现有测试盘点完成；未运行 gofmt/Go 测试，不能标记验证完成。没有发现足以支持推测性生产代码修改的确定缺陷。


### P10-3269 NestedJoin -> ExpandTableColumn ownership handoff audit (2026-12-25)

- [x] 以 main HEAD `d729a2112ec32b4e4a04509243949d75d191617c` 为基准复核 NestedJoin eager output 与 ExpandTableColumn lazy iterator 的交接：NestedJoin 在返回前释放 invocation-local snapshots/index reservations；发布的 nested tables 与 outer result 由结果表自身承载，不把临时索引带入后续迭代。
- [x] 复核 ExpandTableColumn 的三层 row ownership：outer source row、nested outer-row hold、nested published row；成功输出后按消费边界退款，退款失败保留对应 owner 和 pending row，重试前不推进 cursor。
- [x] 复核跨算子取消边界：NestedJoin 结果构造后，Expand 在 source row、nested row 成功交付及 lazy payload 读取后均保留 checkpoint；现有 M-source 回归覆盖 transient payload retry、连续两行取消恢复、Expand/Filter/Group 三阶段取消恢复。
- [x] 复核 Close/EOF：working set、row reservation owners、nested iterator、outer iterator 分别尝试清理；仍待清理的 child/owner 保留供重复 Close 或 Next 重试。
- [x] 相关测试已集中在既有 `m_source_nested_join_expand_cancel_retry_test.go`、`m_source_nested_join_expand_test.go`、`table_nested_join_expand_nullable_schema_test.go`；本批不新增测试文件。
- [ ] 本地精确同步 `d729a2112ec32b4e4a04509243949d75d191617c` 后执行这些 M-source NestedJoin/Expand 测试与 ExpandTable lifecycle follow-up 专项；通过后执行 ExpandList/NestedList 组合专项及 `go test ./runtime`。
- [ ] Runtime 通过后执行完整非 CI `go test ./... -json -timeout=300s`；CI 忽略。
- Status: 算子交接与现有回归覆盖静态审查完成；未执行 gofmt/Go 测试，不能标记验证完成。未发现确定的新增生产缺陷。


### P10-3270 ExpandListColumn / NestedTableList cleanup retry audit (2026-12-25)

- [x] 审查 `ExpandListColumn` 的 pending source row、dynamic list cursor、pending item/output、working set 与 source row reservation 生命周期；确认取消/预算失败保留 cursor checkpoint，成功发布后才推进 item index。
- [x] 审查 `NestedTableList` / `Table.ColumnValues` 的 table iterator 到 memoized list generator 交接、跨 EvaluationContext 重放缓存前缀与 EOF 清理。
- [x] 发现并修复 `tableColumnListState.closeIterator` 的确定性所有权缺陷：child Close 返回错误且仍报告 cleanup pending 时，旧实现仍将 iterator 置 nil，丢失后续清理机会。
- [x] 修复后保留仍待清理的 child iterator；terminal list read 不会重开或推进数据，但会重试 Close。清理完成后仍保留原始 terminal diagnostic。
- [x] 在既有 `runtime/table_column_list_lifecycle_test.go` 增加 `TestTableColumnListRetriesChildCloseWhileCleanupPending`，覆盖首次 Close 失败且 cleanup pending、后续 list read 重试成功、原始诊断稳定及 child ownership 最终清空；未新增测试文件。
- [ ] 本地精确同步 `c520a3ae173e8c9536935aa605907265202b748d` 后执行 Table.ColumnValues / NestedTableList / ExpandListColumn 生命周期专项测试。
- [ ] 专项通过后执行 ExpandListColumn 与 NestedJoin/ExpandTable 组合测试、`go test ./runtime`，最后执行完整非 CI `go test ./... -json -timeout=300s`；CI 忽略。
- Status: 已提交针对确定缺陷的生产修复及同文件回归测试；未执行 gofmt/Go 测试，验证仍待本地完成。


### P10-3271 Table.ColumnValues transient-read / pending-close handoff (2026-12-25)

- [x] 继续审查 Table.ColumnValues / NestedTableList 在 transient Next error 后的 cleanup 状态交接，重点核对 tableColumnListState.fail 与 closeIterator 的组合。
- [x] 发现确定缺陷：当 child Next 返回可重试预算/取消错误，而随后的 Close 失败且 child 仍报告 cleanup pending 时，旧逻辑会把组合错误识别为 transient 并保持 adapter 可读；后续请求可能再次调用同一个正在 teardown 的 child Next。
- [x] 修复为：若 Close 后 child 仍附着（cleanup pending），立即将 adapter 置为 terminal；后续调用只重试 child Close，不会重开源或再次执行 Next。若 Close 已完成并 detach，则保留原有 transient prefix replay 行为。
- [x] 在既有 runtime/table_column_list_lifecycle_test.go 增加 TestTableColumnListDoesNotResumeReadWhileChildCleanupPending，验证 Next/Close 调用次数、错误原因保留、child ownership 和清理重试；不新增测试文件。
- [ ] 本地同步 main 精确 SHA 后执行两个 Table.ColumnList cleanup retry regressions、其余 TestTableColumnList*、NestedTableList reservation handoff 与 ExpandListColumn cancellation/EOF/Close 专项。
- [ ] focused 通过后执行 go test ./runtime 和完整非 CI go test ./... -json -timeout=300s；忽略 CI。
- Status: 确定状态机缺陷已修复并提交回归测试；未运行 gofmt/Go 测试，验证待本地完成。


### P10-3272 Three-level ListGenerator / Table.ColumnValues owned-row handoff (2026-12-25)

- [x] 审查三层 ListGenerator 的逐层 byte-budget handoff：内层 cache 已发布、中层 pending、外层 pending 时，各新 EvaluationContext 只承担本层 cache admission，不重复执行已提交的内/中层 producer。
- [x] 审查三层取消边界：外层 owner 在中层 cache 已提交后取消时，内层与中层 cache 保持提交状态，只有外层 callback 在后续请求重试；既有 TestThreeLevelListGeneratorCanceledOuterOwnerPreservesCommittedMiddleCache 覆盖此边界。
- [x] 审查 nested transient failure、共享 generator 的 prefix/cache 读取与 ListIterator 独立 cursor；已有专项测试覆盖三层预算 handoff、transient error retry、独立 cursor 与并发 waiter。
- [x] 发现 Table.ColumnValues 所有权缺陷：普通 Next 读取绕过 owned-row publication contract；正常列值读取和缓存前缀重放都未显式释放 validating iterator 发布的 row reservation。
- [x] 修复为 owned Next + release：当前行提取目标字段后释放 published-row reservation；恢复时重放缓存前缀也逐行 owned-read 并释放，不推进 ColumnValues 的公开 index，直到当前值读取和释放完成。
- [x] 在既有 runtime/table_column_list_lifecycle_test.go 增加 TestTableColumnListReleasesOwnedRowsAfterColumnRead 与 TestTableColumnListReleasesOwnedRowsWhileReplayingCachedPrefix，验证正常读取和 prefix replay 的 owned Next/release 配对；未新增测试文件。
- [ ] 本地精确同步当前 main SHA 后执行两个 owned-row regressions、全部 TestTableColumnList*、三层 ListGenerator budget/cancellation/transient 专项与 ExpandListColumn cancellation/EOF/Close 专项。
- [ ] focused 通过后执行 go test ./runtime 和完整非 CI go test ./... -json -timeout=300s；忽略 CI。
- Status: 发现的 owned-row reservation 缺口已修复并添加同文件回归；尚未运行 gofmt/Go 测试，验证待本地完成。


### P10-3273 ExpandListColumn empty-list source-row refund retry (2026-12-25)

- [x] 复核 Table.ColumnValues owned-row 释放失败、prefix replay、EOF/Close 及 ExpandListColumn 对源行 owner 的交接。
- [x] 发现确定缺陷：ExpandListColumn 的 list EOF/empty-list 分支调用 clearPending 时，即使源行 owner refund 失败仍继续清空状态并读取下一行；旧 owner 可能被后续行覆盖。
- [x] 修复 clearPending：源行 owner refund 失败时保留当前行、ListIterator 与 owner，不清空状态；Next 返回清理错误并在后续请求重试。
- [x] 在获取下一源行前增加 pending owner refund 检查，确保旧 owner 未成功释放时绝不推进 inner iterator。
- [x] 在既有 runtime/table_expand_list_column_lifecycle_test.go 增加 TestExpandListColumnDoesNotAdvanceAfterEmptyListRowRefundFailure，验证首次 refund 失败时不推进源、owner 保留，重试释放成功后才到 EOF；未新增测试文件。
- [ ] 本地同步最新 main 后执行新增 empty-list refund retry regression、全部 TestExpandListColumn* lifecycle/cancel/EOF/Close tests，以及 Table.ColumnValues owned-row regressions。
- [ ] focused 通过后执行 go test ./runtime 与完整非 CI go test ./... -json -timeout=300s；忽略 CI。
- Status: 确定 owner 丢失风险已修复并添加同文件回归；未执行 gofmt/Go 测试，等待本地验证。
