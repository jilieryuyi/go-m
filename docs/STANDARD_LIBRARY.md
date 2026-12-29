# Initial M standard library

The first standard-library slice is implemented in pure Go and installed as qualified module records. It is deliberately a foundation, not a claim of complete Power Query compatibility.

## Install

```go
environment := runtime.NewEnvironment(nil)
if err := runtime.InstallStandardLibrary(environment); err != nil {
    return err
}
```

M expressions can then call module members such as `Number.Abs(-12)`, `Text.Trim(" value ")`, or `List.Transform({1, 2, 3}, each _ * 2)`.

## Initial inventory

| Module | Functions |
|---|---|
| Number | Abs, Sign, Min, Max, FromText, Round, RoundDown, RoundUp, Floor, Ceiling, Mod, IntegerDivide, IsEven, IsOdd, Factorial, Combinations, Permutations |
| Logical | Not, From, ToText |
| Text | Length, Upper, Lower, Trim, Contains, StartsWith, EndsWith, Combine, Start, End, Range, Insert, Remove, Replace, PadStart, PadEnd, ToList, Reverse |
| List | Buffer, Count, IsEmpty, First, Last, Reverse, Transform, Select, Accumulate, Contains, PositionOf, Distinct, RemoveNulls, Sum, Average, FirstN, LastN, InsertRange, RemoveRange, ReplaceRange, Union, Intersect, Difference, Split, Repeat, Zip |
| Record | Field, HasFields, FieldNames, AddField, RemoveFields, SelectFields, RenameFields, Combine |
| Error | Record, Reason, Message, Detail |
| Value | Is, As, Metadata, ReplaceMetadata, RemoveMetadata, ReplaceType |
| Type | Is |
| Combiner | CombineTextByDelimiter |
| Table | FromList, ToList, FromRecords, RowCount, ColumnCount, IsEmpty, Buffer, ColumnNames, HasColumns, ColumnsOfType, Schema, ToRecords, SelectRows, AddColumn, TransformColumns, TransformColumnTypes, Group, AggregateTableColumn, NestedJoin, ExpandTableColumn, Sort, SelectColumns, RemoveColumns, RenameColumns, Distinct, Transpose, InsertRows, ReplaceRows, RemoveRows, SplitAt |
| Splitter | SplitByNothing, SplitByDelimiter, SplitTextByDelimiter |
| QuoteStyle | Csv, None |
| ExtraValues | List, Error, Ignore |
| Order | Ascending, Descending |
| JoinKind | Inner, LeftOuter, RightOuter, FullOuter, LeftAnti, RightAnti |
| GroupKind | Global, Local |

## Semantics and boundaries

- `Table.TransformColumnTypes` plans a lazy schema-preserving conversion pipeline. The initial conversion set is `number`, `text`, and `logical` (including nullable forms); text-to-number parsing is culture-invariant and exact. Null values are retained only for nullable target types; converting null to a non-nullable target fails when the affected row is consumed. Non-empty culture arguments and date/time, binary, and structured conversions are explicitly unsupported rather than silently approximated. Conversion failures identify the source row and column.

- Numeric values remain exact `big.Rat` values. `Number.FromText` parses exact integer, decimal and fraction forms accepted by Go's rational parser; culture-specific number formats are not implemented.
- `Text.Length` counts Unicode code points (not grapheme clusters). Start/End/Insert/Remove/Replace offsets and counts also use Unicode code points, not UTF-8 bytes. Locale-sensitive casing and culture-aware comparisons are not implemented.
- `Text.Start` and `Text.End` return at most the requested non-negative number of code points. `Text.Range` extracts from a zero-based offset and accepts an optional count; an offset beyond the end is an error and a count extending past the end is clamped. `Text.Insert` uses a zero-based insertion offset. `Text.Remove` removes a set of characters (provided as text or a list of text values), while `Text.Replace` replaces all occurrences of a literal substring.
- `Text.PadStart` and `Text.PadEnd` extend to a target code-point length using one Unicode code point as the padding character (defaulting to a space). `Text.ToList` returns one text value per Unicode code point; `Text.Reverse` reverses code points, not grapheme clusters.
- `Text.Combine` accepts a list of text values and an optional text separator.
- `List.Transform`, `List.Select` and `List.Accumulate` invoke runtime callables through the active evaluation context. The current list functions materialize finite lists and return eager results.
- `List.Contains` and `List.PositionOf` use the runtime's structural equality semantics; `List.PositionOf` returns the zero-based first match or `-1`.
- `List.Distinct` preserves first-occurrence order and uses structural equality for nested list/record values. This initial implementation uses a linear scan and is O(n²) in the worst case.
- `List.RemoveNulls` removes null elements while preserving order.
- `List.Union`, `List.Intersect` and `List.Difference` accept a list of lists, remove duplicates by structural equality, and preserve the first list's encounter order; Union appends unseen values from later lists in input order.
- `List.Split` partitions a finite list into consecutive pages of the requested positive integer size; the final page may be shorter. It currently materializes its input.

- `List.FirstN` and `List.LastN` accept either a non-negative integer count or a predicate function. FirstN predicate mode returns the leading consecutive values satisfying the predicate; LastN returns the trailing consecutive values satisfying it. FirstN is lazy and short-circuits at the first false result; LastN determines the end of the input before scanning backward.
- `List.MaxN` and `List.MinN` return up to N values in descending/ascending order, respectively. They use stable ordering, support number, text, logical and null values, and accept an optional comparison function returning -1, 0 or 1. The current default comparator rejects heterogeneous non-null value kinds and does not implement culture-sensitive text comparison.
- `List.InsertRange`, `List.RemoveRange` and `List.ReplaceRange` use zero-based offsets, validate the entire requested range, preserve source order, and return new lists without mutating inputs. Counts and offsets must be non-negative integers.
- `List.Sum` and `List.Average` use exact rational arithmetic and ignore nulls. Sum of an empty/all-null list is zero; Average of an empty/all-null list is null. Non-null non-numeric elements are rejected.
- `Record.Field`, `Record.HasFields` and `Record.FieldNames` preserve record declaration order where order is observable. `Record.AddField` appends a new field and rejects an existing name; `Record.RemoveFields` removes one or more named fields; `Record.SelectFields` emits fields in the requested order; `Record.RenameFields` applies old/new-name pairs and rejects missing sources or duplicate output names. `Record.Combine` concatenates fields from a list of records in list order and currently rejects duplicate names rather than silently overwriting values. The shape-changing operations retain lazy source field thunks and do not force unselected fields during construction; reading a resulting field forces only its retained source thunk.
- Functions reject incompatible value kinds rather than applying implicit conversions.
- This inventory is intentionally small. It does not yet implement the full M standard library, culture/format options, error-record conventions for every function, or the full specification's optional-argument behavior.

## Versioning

The initial module inventory is exposed by `NewStandardLibrary` and `InstallStandardLibrary`. Additions must be accompanied by focused runtime tests and specification-derived compatibility cases. Functions remain ordinary runtime `NativeFunction` values; no external process is needed.

## Table runtime boundary

Tables are first-class runtime values with an ordered column schema and either materialized rows or a repeatable lazy row-iterator factory. `NewTable` validates unique column names, rejects unknown row fields, enforces required columns, and fills missing optional columns with null. `Table.FromRecords` now infers the schema from the first record's field names and streams records one at a time; it does not materialize the full input list or force the first record's field values during schema discovery. Each consumed record is materialized and validated against the inferred schema. The existing Go `TableFromRecords([]Value)` helper remains eager for source compatibility. `Table.SelectRows`, `Table.AddColumn`, `Table.Sort`, `Table.SelectColumns`, `Table.RemoveColumns`, `Table.RenameColumns` and `Table.Distinct` return new table snapshots; the input is not mutated. `Table.Distinct` accepts an optional list of column names as `equationCriteria`; only those columns participate in equality, and the first matching row is retained. A comparer function is also accepted; it receives two row records and must return a logical value. Comparer-based execution uses structural row comparisons and therefore a linear retained index rather than scalar-key hashing.

`Table.Sort` accepts a list of column names or `{columnName, Order.Ascending|Order.Descending}` pairs, with an optional comparison function. The initial implementation supports multi-key stable ordering and number/text default comparisons.

`Table.AddColumn` accepts an optional fourth `columnType` type value. When supplied, the declared type is retained in the appended schema column and generated values are checked against it as rows are consumed; the original three-argument call remains supported.

The runtime now exposes a repeatable row-iterator contract and `NewLazyTable`. `Table.SelectRows`, `Table.AddColumn`, and `Table.TransformColumns` use lazy iterator pipelines: callbacks run only as rows are consumed, and `Table.RowCount`, `Table.ToRecords`, explicit materialization, and HostValue encoding are consumption boundaries. `CountRows` is the context-aware row-count API; the legacy `RowCount` accessor reports only already-materialized rows.

The iterator contract is synchronous and finite, not yet a full streaming connector protocol: there is no asynchronous back-pressure, paging token, or external source lifecycle policy. `Table.NestedJoin` currently materializes both inputs and performs a multi-key match; it supports Inner, LeftOuter, RightOuter, FullOuter, LeftAnti and RightAnti kinds. Its optional seventh `keyEqualityComparers` argument accepts one two-argument numeric comparer per key column; zero means equal. This is an explicit compatibility subset of the documented internal-use parameter. Supplying comparers switches to budget-accounted pairwise matching rather than hash indexing. `Table.ExpandTableColumn` expands nested results; null or empty nested tables contribute no output rows. If the nested-table source column is declared optional, rows omitting that field are skipped like null values; omission of a required source column remains an error. `Table.Buffer` eagerly materializes a repeatable table into an independent snapshot. `Table.Group` supports multiple key columns, global grouping and contiguous local grouping; aggregation functions receive a table containing the group's rows. Its fifth optional comparer receives scalar keys or composite-key lists and returns a numeric comparison result (zero means equal). Custom comparer execution uses pairwise matching instead of hash indexing; the default path retains hash acceleration. `Table.AggregateTableColumn` replaces a nested table column with one or more aggregate values. These are initial relational operations; hash acceleration is limited to the documented scalar key domain and does not imply full M compatibility. Column `TypeName` remains descriptive metadata; full M table type enforcement, full column transform options, and the `#table` literal remain unimplemented. Empty `Table.FromRecords({})` currently yields a zero-column empty table.


### Number rounding and modulo

- `Number.Round` uses exact rational arithmetic, defaults to two-nearest with ties to even, accepts optional decimal digits (including negative digits) and the five `RoundingMode` values.
- `Number.RoundDown` and `Number.RoundUp` implement mathematical floor and ceiling at the requested decimal precision; `Number.Floor` and `Number.Ceiling` expose integer floor/ceiling.
- `Number.Mod` computes an exact rational remainder using a quotient truncated toward zero. A zero divisor is an error.
- To bound resource use, decimal precision is currently limited to +/-10,000 digits. The M `Number.Mod` precision selector and floating-point precision modes are not implemented yet; this runtime currently uses exact rational arithmetic.


### Exact integer Number operations

- `Number.IntegerDivide` returns the integer portion of the exact rational quotient (truncation toward zero); either null operand returns null and a zero divisor is an error.
- `Number.IsEven` and `Number.IsOdd` return false for non-integral numeric values and propagate null.
- `Number.Factorial` accepts non-negative integers. `Number.Combinations` and `Number.Permutations` accept a set size and an explicit nullable selection size; a null operand returns null.
- These functions use `math/big.Int` and return exact integer-valued rational numbers. To bound CPU and memory use, factorial/combinatoric inputs are limited to 10,000. This is an implementation resource limit, not an M language numeric limit.
- The optional precision selector on `Number.IntegerDivide` is not implemented; the runtime's current numeric model is exact rational arithmetic.


### Text splitting and delimiter extraction

- `Text.Split(text, separator)` splits on the exact separator sequence and preserves empty leading, trailing, and adjacent fields.
- `Text.BeforeDelimiter` and `Text.AfterDelimiter` accept an optional zero-based occurrence selector. The selector may be a number (from the start) or `{index, RelativePosition.FromStart/FromEnd}`.
- `Text.BetweenDelimiters` supports independent optional occurrence selectors for the start and end delimiters.
- The current implementation rejects empty delimiters for delimiter extraction and reports missing requested occurrences as errors. The optional index selector currently supports the documented numeric and RelativePosition forms; additional M-specific edge cases remain under conformance review.


### Record transformation and table conversion

- `Record.ReorderFields(record, fieldOrder, optional missingField)` moves the fields named in `fieldOrder` into the corresponding occupied field positions; fields not named in the list retain their original positions. Missing names follow `MissingField.Error` (default), `MissingField.Ignore`, or `MissingField.UseNull`.
- `Record.TransformFields(record, transformOperations, optional missingField)` accepts either one `{fieldName, transformation}` pair or a list of such pairs. Each transformation is invoked as an M function with the current field value. Missing fields follow the same `MissingField` policy. This implementation does not yet support every M error-record and laziness edge case.
- `Record.ToTable(record)` returns a two-column table with `Name` and `Value`, preserving record field order.
- `Record.FromTable(table)` requires `Name` and `Value` columns, requires text field names, preserves row order, and rejects duplicate field names.
- The `MissingField` module exposes the M numeric constants `Error = 0`, `Ignore = 1`, and `UseNull = 2`.


### Record field inspection and list conversion

- `Record.FieldCount(record)` returns the number of declared fields without forcing lazy field values.
- `Record.FieldNames(record)` returns field names in declaration order without forcing lazy field values.
- `Record.HasFields(record, fieldNames)` accepts a text name or list of text names and checks whether all requested fields exist, without forcing field values.
- `Record.FieldValues(record)` and `Record.ToList(record)` return field values in declaration order.
- `Record.FromList(list, fields)` constructs a record from a value list and either a list of unique text field names or a closed/open record type. The value and field counts must match.
- Record-type field names are taken in type declaration order. Duplicate names are rejected by the shared record constructor.


### List repetition and positional zipping

- `List.Repeat(item, count)` returns a list containing the same M value `count` times. A zero count returns an empty list; null is a valid repeated item. The count must be a non-negative integer.
- `List.Zip(lists)` accepts a list of lists and combines values at matching zero-based positions into rows. The result length is the length of the shortest input list; an empty input collection or any empty member list produces an empty result.
- Both functions preserve input order and use the runtime's existing value/list semantics. To bound accidental allocations, `List.Repeat` currently rejects counts above 10,000,000; this is an implementation resource limit, not an M language limit. `List.Zip` currently materializes its finite inputs and result.


### List slicing operations

- `List.Take(list, count)` returns up to the first `count` elements. Counts greater than the list length are clamped to the list length.
- `List.Skip(list, count)` removes up to the first `count` elements; counts greater than the list length produce an empty list.
- `List.Range(list, offset, optional count)` returns a zero-based slice beginning at `offset`. When count is omitted or null, the remainder of the list is returned. An offset beyond the list length yields an empty list.
- This implementation batch covers the count-based overloads. Predicate-based overloads are not yet implemented and are not claimed as supported.


### Bounded higher-order list and text operations

- `List.TransformMany(list, collectionTransform, resultTransform)` applies a collection transform to each source item, requires each result to be a list, then invokes the result transform with the source item and each nested item. Results are flattened in encounter order.
- `List.Generate(initial, condition, next, optional selector)` calls the initial function once, tests each state with condition, emits either the state or selector result, and advances with next. The first state failing condition is not emitted.
- Both functions invoke M closures through the current evaluation context and annotate callback failures with the item position.
- This implementation materializes finite output and caps List.Generate at 1,000,000 emitted items. The cap prevents accidental infinite generation; it is an implementation resource limit, not an M language limit.
- `Text.Repeat(text, count)` repeats a text value a non-negative integer number of times. It applies a 1,000,000 repetition cap and checks result-size overflow before allocation.


## Error module

- `Error.Record(reason, message, optional detail)` constructs the structured error record `[Reason = ..., Message = ..., Detail = ...]`; it returns a record and does not raise the error by itself.
- Raise that record with the language error expression, for example `error Error.Record("DataFormat.Error", "Invalid row", [Index = 3])`.
- `Error.Reason` and `Error.Message` read the required text fields from an error record. `Error.Detail` reads the optional detail field and returns null when it is absent.
- These accessors evaluate only the requested field of a lazy record. Missing required fields, non-record arguments, and non-text Reason/Message fields produce explicit runtime errors.
- The `try` expression continues to convert raised M errors and host/runtime failures into the standard `[HasError, Value]` or `[HasError, Error]` result shape; `otherwise` and `catch` remain error-only handlers.


## Value and Type modules

- `Value.Is(value, type)` checks a value against primitive, nullable, list, record, function, and table type shapes. List items and table rows are checked in order; lazy record fields are forced only when they are part of the requested type.
- `Value.As(value, type)` performs the same validation and returns the original value on success; a mismatch raises a runtime error.
- `Value.ReplaceType(value, type)` validates conformance and attaches a declared-type annotation without coercing or rewriting the underlying value. Hosts can inspect it with `Value.DeclaredType()`.
- `Value.Metadata(value)` returns the attached metadata record, or an empty record when none is attached. `Value.ReplaceMetadata(value, metadata)` replaces the metadata and requires a record; `Value.RemoveMetadata(value)` clears it.
- `Type.Is(type1, type2)` reports whether the first normalized type is assignable to the second, using the semantic type compatibility rules.
- Primitive runtime checks currently cover null, logical, number, text, function, type, table, record, and list. Unsupported primitive names return false rather than being coerced.


### Value.ReplaceType metadata

`Value.ReplaceType(value, type)` validates that the value conforms to the supplied type and returns the same underlying value with a declared type annotation. The annotation can be inspected by Go hosts through `Value.DeclaredType()`. It does not coerce or rewrite the value. `Value.Metadata`, `Value.ReplaceMetadata`, and `Value.RemoveMetadata` operate on the separate M metadata record. Replacing or removing metadata does not discard the declared-type annotation. Metadata and declared-type annotations are immutable snapshots; transformations that create new values do not automatically inherit either annotation unless the operation explicitly preserves it. Table column value enforcement and complete annotation propagation remain incomplete.


### Type.Is compatibility notes

`Type.Is(sourceType, targetType)` follows the runtime's structural assignability relation. Record openness and optional fields affect compatibility; function parameters are contravariant and return types covariant, with optional target parameters requiring the source function to accept omission. `unknown` remains permissive for now to avoid cascading inference failures and is not semantically identical to `any`.


### Typed Table columns

Host-created `TableColumn` values may carry a structured `Type` annotation in addition to the legacy descriptive `TypeName` field. Materialized rows are checked at table construction; lazy rows are checked as they are consumed. `Value.Is` validates typed table rows incrementally rather than materializing the complete table. Optional missing columns are normalized to `null` by the current row representation; the synthesized null is treated as an absent optional value. M-expression-driven schema inference and automatic output-type inference across all transformations are not yet implemented.


### Typed column transformations

The host runtime API exposes `Table.AddColumnTypedLazy` and the `Type` field on `TableColumnTransform`. Declared output types are enforced by the table's normal validating iterator when generated rows are consumed. The M standard-library call signatures for `Table.AddColumn` and `Table.TransformColumns` remain unchanged in this milestone; callers that need explicit annotations can use the typed host APIs.


### Table.Group execution strategy

- `GroupKind.Local` is exposed through a streaming iterator. It consumes contiguous equal-key runs and retains only the active run plus one lookahead row; output order follows the first occurrence of each run.
- `GroupKind.Global` remains a blocking grouping operation. It is deferred until the first output row is requested, but still retains global group state and should not be described as bounded-memory streaming.
- Both modes invoke aggregation functions with a table containing the rows of the corresponding group. The local streaming path still requires memory proportional to the largest individual run.


### Incremental Table.Group host accumulators

The Go runtime API `Table.GroupIncremental` accepts host-defined `TableAccumulator` factories, allowing aggregation state to be updated one row at a time without materializing each subgroup. Built-in accumulator implementations include `CountRowsAccumulator`, `CountNonNullColumnAccumulator`, `SumColumnAccumulator`, `AverageColumnAccumulator`, `MinNumberColumnAccumulator`, and `MaxNumberColumnAccumulator`. Numeric sum, average, minimum, and maximum use exact rational values; null numeric cells are ignored, and empty/all-null numeric groups return null. `CountNonNullColumnAccumulator` counts any present non-null value, while a missing field is an error. Accumulators with growing retained state can implement `TableAccumulatorMemory` so the evaluation context can enforce its byte budget. This is a Go host API and does not change the M `Table.Group` callback signature or claim that arbitrary M aggregations are automatically rewritten into incremental accumulators.


### Streaming join execution

The host runtime's `Table.JoinLazy` uses a right/build-side snapshot and probes the left side on demand. Hashable keys are retained in hash buckets; keys containing composite values use a separate semantic-comparison fallback index. The two paths coexist, so a composite key does not disable hash lookup for unrelated scalar keys. Left, right, full outer, and anti join modes preserve duplicate-key multiplicity and the documented unmatched-side behavior. `EstimateJoinBuildMemory` reports the budget-accounted hash and composite fallback indexes separately; it is an estimate of retained execution state, not an exact Go heap measurement. The M `Table.NestedJoin` API remains a distinct operation that produces nested tables and should not be conflated with this flattened host `JoinLazy` operator.


`Table.NestedJoin` uses the same mixed-key indexing principle: scalar key rows stay hash-indexed while composite-key rows use a separate semantic fallback list. A composite key no longer disables scalar-key hash lookup in either the nested M operation or the flattened host `Table.JoinLazy` API. `NestedJoin` still returns nested tables; it is not interchangeable with the flat host join.


### Consecutive lazy filter execution

Adjacent host SelectRowsLazy operations are fused into one iterator over the original source. Predicates execute in their original order and short-circuit for each row; per-predicate row counters preserve the error positions of the equivalent nested filters. The plan remains lazy and repeatable. This first fusion boundary applies only to adjacent filters; it does not reorder predicates or fuse across projections, column transformations, grouping, or joins.


### Lazy column projection

The host runtime exposes SelectColumnsLazy for non-materializing projection of lazy tables. Adjacent projections are composed into a single projection while retaining the requested output-column order and column metadata. Projection does not open the source iterator until consumption. The optimizer does not push projections through filters or transformations; such movement requires dependency analysis to preserve predicate inputs, evaluation order, and errors.


### Projection followed by row filtering

The lazy table pipeline combines a projection immediately followed by row filtering into one iterator. It first constructs the projected record and then evaluates predicates against that record, so predicates cannot observe columns removed by the projection. Adjacent filters retain their source order and short-circuit behavior. This optimization does not move filters ahead of projections or across arbitrary transformations.


### Table execution plan diagnostics

The host runtime exposes `Table.Plan()` for a structured operator tree and `Table.Explain()` for a stable indented text representation. Current nodes describe materialized or lazy sources, lazy projections, and fused row-filter stages, including each node's output columns. Predicate functions are opaque host values: the plan reports the number of fused predicates but does not guess which columns their closures access. These diagnostics describe the implemented pipeline and do not imply general dead-column elimination or arbitrary predicate pushdown.


The execution plan preserves schema information at each operator boundary. For example, a Project node may expose only `[id]`, while its LazySource child still exposes `[id, name]`; this records the input schema and the projection output separately. The presence of an input-only column on the source node does not mean it is visible to predicates downstream of that projection.


### Lazy table row windows (Go host API)

The Go runtime exposes `Table.SliceRowsLazy(offset, limit)`, `Table.TakeRowsLazy(count)`, and `Table.SkipRowsLazy(count)`. These operators preserve the table schema and defer source traversal until consumption. A finite limit stops requesting upstream rows as soon as the requested window has been produced; an empty take does not open the upstream iterator. Each traversal opens a fresh iterator, so the returned window is repeatable when its source factory is repeatable. Negative offsets/counts are rejected; `SliceRowsLazy` uses `limit = -1` for an unbounded remainder. These are host APIs and do not change or claim additional M standard-library signatures.


### Adjacent window composition

Chained host calls to `SliceRowsLazy`, `TakeRowsLazy`, and `SkipRowsLazy` are composed into one lazy offset/limit stage. The effective offset is the sum of offsets; the effective limit is the intersection of all finite bounds after accounting for skipped rows. A window that is already exhausted remains empty and does not open its source. The execution-plan diagnostic reports the resulting `Window` node. This optimization applies only to adjacent row windows and does not reorder windows across filters, projections, or transformations.


### Incremental distinct aggregation

The Go host API `CountDistinctColumnAccumulator` uses the same exact scalar key encoding as the Table grouping engine for hashable M scalar values, including null. Composite values such as lists and records continue through evaluation-context-aware M equality rather than an unsafe Go hash. The accumulator reports deterministic retained-state estimates for both the scalar index and composite fallback. This is an implementation detail of the incremental grouping host API; it does not add or imply a new M standard-library function signature.


### List cardinality

- `List.Count(list)` returns the number of elements, including nulls. For lists with known length it reads metadata without forcing elements; dynamically generated lists are consumed through the context-aware list iterator.
- `List.NonNullCount(list)` counts elements other than null and traverses generated lists lazily through the supplied evaluation context.


### List predicates

- `List.Buffer(list)` consumes the outer list and returns an eager, repeatable snapshot. Buffering is shallow: nested list/record values are retained without recursively forcing their contents. Source errors and evaluation-context cancellation/budget failures propagate while the source is consumed.
- `List.IsEmpty(list)` returns whether the list has no elements. For known-length lists it reads length metadata without evaluating elements; generated lists require at most the first item.
- `List.IsDistinct(list)` returns true when no two elements are equal under M list/record structural equality. It stops as soon as a duplicate is found.


### List ordering and extrema

- `List.Max` and `List.Min` return the greatest/least item, or the supplied default when no eligible item exists. Their optional comparison criteria is a one-argument key selector; `includeNulls` defaults to true.
- `List.MaxN` and `List.MinN` accept a count, a predicate, or null (one item). Numeric counts return up to N values in descending/ascending order. Predicate mode sorts candidates and returns the initial consecutive values satisfying the predicate. Comparison criteria is a one-argument key selector; `includeNulls` defaults to true.
- Default ordering currently supports homogeneous numbers, text, logical values and null. Date/time and duration values are not yet represented by the runtime value model.

### List prefix and suffix selection

- `List.FirstN(list, countOrCondition)` accepts either a non-negative integer count or a predicate. With a predicate, it returns the initial consecutive items for which the predicate returns true, stopping at the first false result. The predicate form is lazy and preserves retryability after transient evaluation failures.
- `List.LastN(list, countOrCondition)` accepts either a non-negative integer count or a predicate. With a predicate, it returns the trailing consecutive items for which the predicate returns true, scanning backward from the end. A dynamic source must be completed to establish its end.


## List.Sort

`List.Sort(list, optional comparisonCriteria)` performs a stable ascending sort by default. The comparison criteria may be omitted, a one-argument key selector, a two-argument three-way comparer returning exactly -1, 0 or 1, or a pair `{keySelector, Order.Ascending|Order.Descending}`. Key selectors are evaluated once per input item and cached. The current default comparer supports homogeneous number, text, logical and null keys; null sorts before non-null values in ascending order. Sorting is a blocking operation and materializes the source list under the active evaluation context. Unsupported comparison kinds, invalid comparer results, callback errors and cancellation are propagated.


### P7-66 — Shared scalar ordering for List and Table
- List.Sort, List.Max/Min and List.MaxN/MinN now share one scalar ordering implementation for null, number, text and logical keys. Null sorts before non-null values; logical false sorts before true.
- Table.Sort uses the same default scalar ordering, preserving stable row order for equal keys. Heterogeneous non-null key kinds and unsupported structured/temporal kinds remain explicit errors.
- Table.Sort now checks cancellation during comparison, rejects duplicate sort columns, and includes row/column context in comparer failures. This does not change the separate relational-operator comparison rules.


## Value.Compare

`Value.Compare(value1, value2)` returns the three-way ordering result `-1`, `0`, or `1` for the scalar sort domain shared by `List.Sort`, `List.Min/Max`, and `Table.Sort`. Null sorts before every non-null value; numbers compare exactly, text uses ordinal lexicographic ordering, and logical values order false before true. Heterogeneous non-null kinds and unsupported structured/temporal values return a type error. This deliberately exposes the runtime's current common scalar ordering; culture-sensitive text and temporal comparison remain compatibility work.


### List logical aggregation

- `List.AllTrue(list)` returns true for an empty list and otherwise requires every consumed item to be logical true. It stops at the first false value.
- `List.AnyTrue(list)` returns false for an empty list and stops at the first true value.
- Both functions consume generated lists incrementally under the active EvaluationContext, preserve item-indexed source errors, and reject non-logical items when those items are demanded.


### Table.FromList

- `Table.FromList(list)` converts text items by splitting on commas (CSV quote handling); non-text items become one-column rows named `Column1`.
- The optional `columns` argument accepts a positive column count or a list of text names. Short split rows are padded with `default` (null when omitted); excess values follow `ExtraValues.Error`, `ExtraValues.Ignore`, or `ExtraValues.List`. Null items are preserved as cell values.
- This initial implementation eagerly consumes the finite input list under the active `EvaluationContext`; source errors and resource-budget failures propagate.
- Custom splitters are ordinary M functions; delimiter splitter variants are documented below. Multiple output columns are supported when the splitter returns a list with the matching width.


### Splitter

- `Splitter.SplitByNothing()` returns a splitter function that wraps each input value in a one-item list.
- Splitter values are ordinary M functions and can also be supplied as lambdas to `Table.FromList`.

### Table.FromList — splitter pipeline

- `Table.FromList(list, splitter, columns)` invokes the supplied splitter once per source item and requires a list result.
- When `columns` is omitted, names are generated as `Column1`, `Column2`, and so on from the first split row. An explicit columns list must match every row's split width.
- Rows with inconsistent widths, non-list splitter results, duplicate/empty names, callback errors, and evaluation-context failures are reported with row context.
- The current implementation eagerly materializes the finite source list and split rows. `columns` accepts a positive count or a list of names. Short rows are padded with `default` (null when omitted); `ExtraValues.Error`, `Ignore`, and `List` control excess splitter output.


### Splitter delimiter functions

- `Splitter.SplitByDelimiter(delimiter, optional quoteStyle)` and `Splitter.SplitTextByDelimiter` return M functions suitable for `Table.FromList`.
- The delimiter must be non-empty text and may contain multiple characters. The default quote style is `QuoteStyle.Csv`; CSV mode recognizes quoted fields and doubled quote escapes. `QuoteStyle.None` performs literal splitting without quote processing.
- Empty fields, adjacent delimiters and trailing delimiters are preserved. An unterminated quoted field, invalid quote style or non-text input is an error.
- This is a focused CSV/delimiter implementation; full Power Query quote-style edge-case conformance remains open.


### Table.ToList and Combiner

- `Table.ToList(table, optional combiner)` traverses rows in schema order and returns one list item per row.
- A supplied combiner receives the row's values as a list. Errors are annotated with the row index; iterator close errors are propagated.
- Without a combiner, the current implementation joins text values with commas and applies CSV quoting to values containing the delimiter, quotes or line breaks. Non-text values return a type error.
- `Combiner.CombineTextByDelimiter(delimiter, optional quoteStyle)` creates a combiner for text lists; `QuoteStyle.Csv` quotes/escapes fields and `QuoteStyle.None` joins literally.


### Table row and column conversions

- `Table.ToRows(table)` returns one list per row, with values in schema column order.
- `Table.ToColumns(table)` returns one list per column, preserving schema order and row order.
- `Table.FromRows(rows, optional columns)` accepts a list of row lists and an optional list of column names or table type. Without a schema, names are inferred as `Column1`, `Column2`, and so on from the first row.
- `Table.FromColumns(columns, optional tableType)` accepts a list of column lists and an optional list of names or table type. Unequal column lengths are padded with null; inferred/name-list schemas allow the synthesized nulls, while an explicit typed schema is validated.
- The current conversions materialize finite nested lists under the active EvaluationContext. Row-width mismatches, invalid row/column shapes, schema-width mismatches, duplicate names, type violations, cancellation, and iterator errors are surfaced rather than silently discarded.


#### Typed table construction

- `Table.FromRows(rows, type table [...])` and `Table.FromColumns(columns, type table [...])` retain the declared column types and optional-field metadata.
- Constructed values are checked against the declared schema by the shared table constructor. Invalid values, missing required fields, and incompatible synthesized nulls in non-nullable required columns fail rather than being silently coerced.
- Optional typed columns may be absent; this runtime's table row representation normalizes absent optional fields to null.


## Table schema inspection

- `Table.HasColumns(table, columns)` checks one or more names against the declared schema without opening the row iterator.
- `Table.ColumnsOfType(table, listOfTypes)` returns names whose declared type exactly matches one of the supplied M type values. It does not infer types by scanning rows.
- `Table.Schema(table)` returns one metadata row per declared column, including name, zero-based position, type name, kind and nullability. Precision, length and native-provider metadata remain null until a source connector can supply them.
- These operations are schema-only and preserve lazy source behavior.


### Culture-aware table type conversion

- `Table.TransformColumnTypes(table, operations, optional culture)` now applies a culture when parsing text into `type number`.
- The initial supported culture set includes invariant / English-style decimal-dot formats and common decimal-comma formats (German, French, Spanish, Italian, Portuguese, Dutch, Russian, Turkish, Nordic, Polish, Czech). Grouping is validated in three-digit groups; malformed grouping is rejected.
- Culture affects textual numeric parsing only in this increment. Date/time/datetime values are not claimed as supported until dedicated temporal runtime value kinds and parsing semantics are implemented.
- Unknown culture identifiers fail during query planning, before the lazy source is opened.


### Table.FillDown

- `Table.FillDown(table, columns)` fills null cells in the selected columns with the most recent preceding non-null value in that same column.
- Each selected column maintains independent state. Leading nulls remain null; values in unselected columns are unchanged.
- The operation is lazy and repeatable. Each traversal gets fresh fill state, and planning does not open the source iterator.
- The selected column names must be non-empty, unique, and present in the table schema.


### Table.ExpandRecordColumn

- `Table.ExpandRecordColumn(table, column, fieldNames, optional newColumnNames)` replaces the selected record column with the requested fields, keeping the expanded columns at the original column position.
- When `newColumnNames` is omitted, the requested record field names are used. A supplied name list must have the same length as `fieldNames`; output names must not collide with remaining table columns or one another.
- Null record values expand to null in every selected output field. Other values must be records, and each requested field must exist in every non-null record.
- The operator is lazy and repeatable; schema validation happens before source traversal, and each traversal opens an independent source iterator.


### Table.ExpandListColumn

- `Table.ExpandListColumn(table, column)` expands each list value in the selected column into multiple rows. Other columns are repeated for each resulting row, and the expanded column remains at its original position.
- Empty lists produce zero rows for that source row. A null cell produces one row containing null. A non-null cell that is not a list is an error.
- The operator is lazy and repeatable. It uses an incremental list iterator and retains pending source rows and list items across transient failures so retries do not skip output values.


### Table.FillUp

- `Table.FillUp(table, columns)` fills null cells in selected columns with the next following non-null value in that column. Each selected column is independent; leading nulls are filled and trailing nulls remain null.
- Since future values are needed, the operator buffers each traversal on first demand, then processes rows backwards and emits them in original order. Constructing the result does not open the source.
- Buffering consumes the evaluation row budget and reserves estimated retained bytes. The operator retains a pending row when a byte-budget reservation fails, allowing a later evaluation context to retry without skipping source data.


### Table.TransformColumnNames options

- The optional third argument accepts a record with `MaxLength` and/or `Comparer`.
- `MaxLength` must be a positive integer and truncates generated names by Unicode code point before collision checks.
- `Comparer` must be a function taking two text values and returning a number: negative, zero, or positive for less-than, equal, or greater-than. Duplicate detection treats a zero result as equality. Without a comparer, names use ordinal case-sensitive equality.
- The standard library exposes `Comparer.Ordinal` and `Comparer.OrdinalIgnoreCase`.


### Table.PromoteHeaders

- `Table.PromoteHeaders(table, optional options)` promotes the first row to column names and removes that row from the data.
- The optional options record supports `PromoteAllScalars` (logical, default false) and `Culture` (text). Text values are promoted by default; when PromoteAllScalars is true, numeric and logical values are also converted to text. Numeric formatting uses the selected supported culture's decimal and grouping separators.
- The first row is inspected when the function is evaluated because output schema names must be known. Subsequent traversals open a fresh source iterator and skip their own header row. Empty input retains its original schema.
- Duplicate or blank promoted names are rejected rather than silently renamed.

### Table.DemoteHeaders

- `Table.DemoteHeaders(table)` inserts the current column names as the first data row and renames the output columns to `Column1`, `Column2`, and so on.
- The operation is lazy after schema construction and repeatable across traversals.

### Table.ExpandRecordColumn type metadata

- When the source record column declares a semantic record type, expanded fields retain their declared types. Each expanded field is represented as nullable because a null parent record expands to null cells.

- Header adapters retain pending rows when downstream row transformation fails transiently, so a retry does not silently skip a source row.


### Table.Combine execution guarantees

- Inputs are traversed sequentially and lazily. The output schema uses the stable union of input column names unless an explicit column list is supplied; absent fields are represented by null.
- Each yielded source row remains pending until it has been normalized to the combined output schema. If lazy field access or output record construction fails transiently, a subsequent iterator retry can retry that same row instead of silently advancing.


### Table.Combine schema argument

- The optional second argument accepts either a list of column names or a semantic type table value.
- When a table type is supplied, its field order and declared field types define the output schema; source columns not present in that schema are omitted.
- If an input table lacks a declared output column, the corresponding row value is null and the output field is marked optional.


### Table transpose and schema inspection

- `Table.ColumnCount(table)` returns the declared schema width without opening a row iterator.
- `Table.IsEmpty(table)` consumes at most the first row and closes the iterator immediately; it does not materialize the full table.
- `Table.Transpose(table, optional columns)` swaps rows and columns and intentionally discards the input column headers. By default, output columns are named `Column1`, `Column2`, and so on.
- The optional `columns` argument accepts a non-negative output column count, a list of output column names, or a closed table type. Counts and name/type field counts must match the number of rows in the input. Table-type field types and optionality are retained and validated against the transposed values.
- Transpose is a materializing operation because its output schema depends on the input row count. It consumes the source through the active evaluation context and charges output rows and estimated retained bytes to the same resource budget. Empty input produces an empty zero-column table.
### Table row range selection

- `Table.Range(table, offset, optional count)` returns rows beginning at the zero-based offset. When count is omitted or null, all remaining rows are exposed; offsets beyond the end produce an empty table.
- Range is implemented on the shared lazy row-window operator. It preserves the input schema, composes with adjacent row windows, and stops upstream traversal as soon as a finite count has been emitted.
- `Table.AlternateRows(table, offset, count, repeatInterval)` skips the initial offset, emits up to count rows, skips repeatInterval rows, and repeats that pattern until the source ends.
- AlternateRows is a repeatable streaming operator with constant per-iterator state; it does not buffer the source. The offset and repeat interval must be non-negative and count must be positive.
- Both operations preserve source errors and cancellation and close their upstream iterator when exhausted or explicitly closed.



### Table unpivot operations

- `Table.Unpivot(table, pivotColumns, attributeColumn, valueColumn)` converts the named columns into attribute/value rows and retains all other columns as keys.
- `Table.UnpivotOtherColumns(table, pivotColumns, attributeColumn, valueColumn)` retains the named columns as keys and unpivots every other column.
- Both operations preserve source column order, emit rows in source-row then source-column order, and omit rows whose unpivoted value is null, matching the documented Power Query examples.
- Both are lazy, repeatable streaming operators. They retain at most the current source row and close their upstream iterator on exhaustion, explicit close, or terminal failure.
- The output attribute column is text; the value column is any. Retained columns preserve their source type metadata. The two output names must be distinct and must not collide with retained columns.


### Table.ReverseRows

- `Table.ReverseRows(table)` returns the rows in reverse source order while preserving the declared schema and row values.
- Reversal is a blocking operation: the source must be fully consumed before the first output row can be returned. Materialization uses the caller's evaluation context, so cancellation and row/byte limits remain active.
- The input table is not mutated. The result exposes a `ReverseRows` plan node; repeated use of the source remains independent.


### Table.SplitAt

- `Table.SplitAt(table, count)` returns a two-item list: item 0 is the first `count` rows and item 1 is the remaining rows, splitting at the zero-based row position.
- Both outputs are lazy row windows over the same source; creating the split does not eagerly materialize either side. Counts must be non-negative integers; positions beyond the end yield the full source in `Before` and an empty `After`.


### Table.RemoveRows

- `Table.RemoveRows(table, offset, optional count)` removes rows beginning at the zero-based offset; omitted or null count defaults to one.
- Offset and count must be non-negative integers. A count extending past the table end is clamped; an offset at or beyond the end removes no rows.
- This is a blocking operation. Source materialization and output row accounting use the caller's evaluation context; schema metadata is preserved and the source table is not mutated.


### Table.RemoveMatchingRows and Table.ReplaceMatchingRows

- `Table.RemoveMatchingRows(table, rows, optional equationCriteria)` removes every source row matching one of the supplied records. Without criteria, the fields present in each match record form its comparison key; a text column name or list of column names can select the key explicitly.
- `Table.ReplaceMatchingRows(table, replacements, optional equationCriteria)` accepts `{old, new}` pairs and replaces every matching source row. The first matching replacement rule wins when rules overlap.
- Both operations preserve source order and schema metadata, leave the input unchanged, and materialize under the caller's evaluation context. `equationCriteria` accepts a binary row-comparer function `(sourceRow, lookupRow) => logical`; function criteria are comparers, not unary key selectors. The comparer must return a logical value.


### Table.InsertRows and Table.ReplaceRows

- `Table.InsertRows(table, offset, rows)` inserts a list of record rows at the zero-based offset. `Table.ReplaceRows(table, offset, count, rows)` replaces up to count rows beginning at that offset with the supplied records.
- Both operations validate inserted records against the existing table schema, including required/optional columns and declared column types. Unknown fields and non-record list items are rejected.
- Both are blocking operations because the output is materialized. Source traversal and output row accounting use the caller's evaluation context; schema metadata is preserved and the input table is not mutated.
- Offsets must be between zero and the source row count. ReplaceRows truncates the replacement count at the source end, allowing replacement through the final row.


### Table.Pivot

- `Table.Pivot(table, pivotValues, attributeColumn, valueColumn, optional aggregationFunction)` converts the selected text values in an attribute column into output column names. All remaining columns define the row keys; key groups retain first-seen order.
- Missing key/attribute combinations are filled with null. A cell with one value is copied directly. Multiple values for one key/attribute pair require an aggregation function, which receives the list of cell values; without one, evaluation returns an error.
- This is a blocking operation and uses the caller's evaluation context. Current compatibility boundary: pivot values and attribute cells must be text; unlisted attribute values are errors; comparer-based/custom header naming and preservation of inferred pivot-column types are not yet implemented.

### Table.Contains, Table.ContainsAny and Table.ContainsAll

- `Table.Contains(table, record, optional equationCriteria)` checks whether a record occurs in the table. `Table.ContainsAny` and `Table.ContainsAll` perform the corresponding any/all checks for a list of records.
- Without explicit criteria, the fields present in each lookup record define the comparison key. A text column name or list of column names may be supplied explicitly. Empty lookup lists return false for ContainsAny and true for ContainsAll.
- These operations materialize the source using the caller's evaluation context. A binary row-comparer function `(sourceRow, lookupRow) => logical` is also supported; function criteria are comparers, not unary key selectors.


### Table membership and matching-row comparers

- `Table.Contains`, `Table.ContainsAny`, `Table.ContainsAll`, `Table.RemoveMatchingRows`, and `Table.ReplaceMatchingRows` accept a binary row-comparer function as `equationCriteria`. The function receives the source row first and the lookup/replacement key second, and must return a logical value.
- Native functions and interpreted M closures are invoked with the caller's `EvaluationContext`, preserving cancellation, lazy evaluation dependencies, and Go error propagation. A non-logical comparer result is an explicit error.
- Text and list-of-column-name criteria retain their existing behavior. Function-based comparers are distinct from column-name selectors; they are not converted into hash keys.
- This implementation remains an initial compatibility slice. Exact Microsoft behavior for all comparer edge cases and all supported M function forms still requires specification-derived fixtures and validation.


### Pivot aggregation and value behavior

- `Table.Pivot` preserves the encounter order of duplicate cell values when building the list passed to the aggregation function. Aggregators such as `List.First` and `List.Last` therefore observe source order.
- A single null cell remains a present null value; it is distinct from a missing key/attribute combination, which is also represented as null in the output but has no source cell.
- Attribute values must be text and must occur in the explicit `pivotValues` list. Null and non-text attributes are rejected by the current implementation.
- The output pivot columns follow the supplied `pivotValues` order. Broader Microsoft conformance for type inference and null/duplicate edge cases remains under P7-116.

- Pivot output columns now inherit the source value column's `TypeName` and structural M type. They are marked optional in the table schema because key/attribute combinations can be absent and are represented as null.
- Empty input retains the declared key and pivot output schema while producing zero rows. Resource-budget exhaustion during source materialization is propagated rather than returning a partial pivot.


`Table.NestedJoin` custom per-key comparer support is exercised against all six exposed `JoinKind` values by runtime and M-source regression tests. Because `keyEqualityComparers` is documented as internal-use-only, this remains an implementation compatibility subset rather than a stable public contract.
