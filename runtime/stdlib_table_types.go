package runtime

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/jilieryuyi/go-m/semantic"
)

// TableColumnTypeTransform declares the target M type for one table column.
type TableColumnTypeTransform struct {
	Column string
	Type   semantic.Type
}

// TransformColumnTypesLazy converts selected columns while preserving lazy row
// consumption. The resulting schema carries the requested structured types.
func (t *Table) TransformColumnTypesLazy(operations []TableColumnTypeTransform) (*Table, error) {
	return t.TransformColumnTypesWithCultureLazy(operations, "")
}

// TransformColumnTypesLazyWithContext is the context-aware counterpart of
// TransformColumnTypesLazy. The legacy method remains source-compatible.
func (t *Table) TransformColumnTypesLazyWithContext(context *EvaluationContext, operations []TableColumnTypeTransform) (*Table, error) {
	return t.TransformColumnTypesWithCultureLazyWithContext(context, operations, "")
}

// TransformColumnTypesWithCultureLazy applies the requested culture when parsing
// textual numeric values. Culture is validated before any source iterator opens.
func (t *Table) TransformColumnTypesWithCultureLazy(operations []TableColumnTypeTransform, culture string) (*Table, error) {
	return t.TransformColumnTypesWithCultureLazyWithContext(NewEvaluationContext(), operations, culture)
}

// TransformColumnTypesWithCultureLazyWithContext preserves the legacy API while
// allowing callers to account for the detached schema snapshot in their evaluation.
func (t *Table) TransformColumnTypesWithCultureLazyWithContext(context *EvaluationContext, operations []TableColumnTypeTransform, culture string) (*Table, error) {
	return t.TransformColumnTypesWithCultureAndTemporalContextLazyWithContext(context, operations, culture, DefaultTemporalConversionContext())
}

// TransformColumnTypesWithCultureAndTemporalContextLazy applies an explicit
// temporal conversion policy while preserving lazy row evaluation.
func (t *Table) TransformColumnTypesWithCultureAndTemporalContextLazy(operations []TableColumnTypeTransform, culture string, temporalContext TemporalConversionContext) (*Table, error) {
	return t.TransformColumnTypesWithCultureAndTemporalContextLazyWithContext(NewEvaluationContext(), operations, culture, temporalContext)
}

// TransformColumnTypesWithCultureAndTemporalContextLazyWithContext converts
// selected columns with explicit culture and local-zone semantics.
func (t *Table) TransformColumnTypesWithCultureAndTemporalContextLazyWithContext(context *EvaluationContext, operations []TableColumnTypeTransform, culture string, temporalContext TemporalConversionContext) (*Table, error) {
	return t.transformColumnTypesWithPolicy(context, operations, culture, temporalContext, 0)
}

func (t *Table) transformColumnTypesWithPolicy(context *EvaluationContext, operations []TableColumnTypeTransform, culture string, temporalContext TemporalConversionContext, missingMode int64) (*Table, error) {
	decimalSeparator, groupingSeparator, err := numberCultureSeparators(culture)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	staging := newRetainedByteReservation(context)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, t.columns, "Table.TransformColumnTypes input schema snapshot"); err != nil {
		return nil, err
	}
	columns := t.Columns()
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	targets := make(map[string]semantic.Type, len(operations))
	missingNames := make([]string, 0)
	for _, operation := range operations {
		if operation.Column == "" {
			return nil, fmt.Errorf("Table.TransformColumnTypes column name must not be empty")
		}
		if _, exists := targets[operation.Column]; exists {
			return nil, fmt.Errorf("Table.TransformColumnTypes duplicate column %q", operation.Column)
		}
		index := tableColumnIndex(columns, operation.Column)
		if index < 0 {
			if missingMode == 0 {
				return nil, fmt.Errorf("Table.TransformColumnTypes unknown column %q", operation.Column)
			}
			if missingMode == 2 {
				if !supportedColumnConversionType(operation.Type) {
					return nil, fmt.Errorf("Table.TransformColumnTypes column %q: unsupported target type %s", operation.Column, operation.Type.String())
				}
				if operation.Type.Kind == semantic.TypeUnknown || operation.Type.Kind == semantic.TypeNull {
					return nil, fmt.Errorf("Table.TransformColumnTypes column %q: target type %s cannot be used for a missing column", operation.Column, operation.Type.String())
				}
				target := cloneType(operation.Type)
				targets[operation.Column] = target
				nullableTarget := semantic.NullableType(target)
				columns = append(columns, TableColumn{Name: operation.Column, TypeName: nullableTarget.String(), Type: &nullableTarget})
				missingNames = append(missingNames, operation.Column)
			}
			continue
		}
		if !supportedColumnConversionType(operation.Type) {
			return nil, fmt.Errorf("Table.TransformColumnTypes column %q: unsupported target type %s", operation.Column, operation.Type.String())
		}
		target := cloneType(operation.Type)
		targets[operation.Column] = target
		columns[index].Type = &target
		columns[index].TypeName = target.String()
	}
	if err := reserveLazyProjectionSchema(context, len(columns), "Table.TransformColumnTypes"); err != nil {
		return nil, err
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		source, err := t.Iterate()
		if err != nil {
			return nil, err
		}
		return &transformTableIterator{inner: source, label: "Table.TransformColumnTypes", transform: func(row Value, context *EvaluationContext) (Value, error) {
			fields, err := row.FieldsWithContext(context)
			if err != nil {
				return Value{}, err
			}
			for i := range fields {
				// A record can contain many converted columns. Observe cancellation
				// between cells so one row cannot monopolize an evaluation after
				// its host context has been cancelled.
				if context != nil {
					if cancelErr := context.HostContext().Err(); cancelErr != nil {
						return Value{}, cancelErr
					}
				}
				target, selected := targets[fields[i].Name]
				if !selected {
					continue
				}
				converted, convertErr := convertColumnValueWithContext(fields[i].Value, target, culture, decimalSeparator, groupingSeparator, temporalContext, context)
				if convertErr != nil {
					return Value{}, fmt.Errorf("column %q: %w", fields[i].Name, convertErr)
				}
				fields[i].Value = converted
			}
			for _, name := range missingNames {
				fields = append(fields, RecordField{Name: name, Value: NullValue()})
			}
			return RecordValue(fields...)
		}}, nil
	})
	if err != nil {
		return nil, err
	}
	// Type conversion preserves column identity and order. Expose that fact
	// in the same inspectable plan/lineage model used by other table operators.
	result.planOperation = "TransformColumnTypes"
	result.planDetails = fmt.Sprintf("%v", operations)
	result.planSources = []*Table{t}
	sourceOperation := t.planNode().Operation
	result.columnLineage = make([]ColumnLineage, len(columns))
	for i, column := range columns {
		result.columnLineage[i] = ColumnLineage{
			OutputName:      column.Name,
			SourceName:      column.Name,
			SourceOperation: sourceOperation,
		}
	}
	return result, nil
}

func tableTransformColumnTypes(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("%w: Table.TransformColumnTypes requires a table and operations", ErrInvalidArity)
	}
	if args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.TransformColumnTypes: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	culture := ""
	if len(args) > 2 && args[2].Kind() != KindNull {
		var ok bool
		culture, ok = args[2].Text()
		if !ok {
			return Value{}, fmt.Errorf("Table.TransformColumnTypes culture must be text or null")
		}
	}
	missingMode := int64(0)
	if len(args) > 3 {
		var missingErr error
		missingMode, missingErr = tableMissingFieldMode(args[3], "Table.TransformColumnTypes missingField")
		if missingErr != nil {
			return Value{}, missingErr
		}
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	// Cancellation must be observed before inspecting or snapshotting the
	// caller-owned operation list. Otherwise a cancelled evaluation can still
	// force a large lazy argument graph and consume its byte budget.
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	operationCount, err := args[1].ListLengthWithContext(ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.TransformColumnTypes operations: %w", err)
	}
	if operationCount > int64(int(^uint(0)>>1)) {
		return Value{}, ErrListTooLarge
	}
	if err := reserveTableColumnWorkspace(ctx, "Table.TransformColumnTypes operations", operationCount, 64, int64(len(table.columns)), 96); err != nil {
		return Value{}, err
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	items, err := args[1].ListWithContext(ctx)
	if err != nil {
		return Value{}, err
	}
	operations := make([]TableColumnTypeTransform, len(items))
	for i, item := range items {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, err
		}
		pairLength, pairErr := item.ListLengthWithContext(ctx)
		if pairErr != nil || pairLength != 2 {
			return Value{}, fmt.Errorf("Table.TransformColumnTypes operation %d must contain a column name and type", i)
		}
		if err := reserveTableColumnWorkspace(ctx, "Table.TransformColumnTypes operation pair", 1, 48); err != nil {
			return Value{}, err
		}
		pair, pairErr := item.ListWithContext(ctx)
		if pairErr != nil || len(pair) != 2 {
			return Value{}, fmt.Errorf("Table.TransformColumnTypes operation %d must contain a column name and type", i)
		}
		name, nameOK := pair[0].Text()
		typeInfo, typeOK := pair[1].TypeInfo()
		if !nameOK || !typeOK {
			return Value{}, fmt.Errorf("Table.TransformColumnTypes operation %d requires a text column name and type value", i)
		}
		operations[i] = TableColumnTypeTransform{Column: name, Type: typeInfo}
	}
	result, err := table.transformColumnTypesWithPolicy(ctx, operations, culture, DefaultTemporalConversionContext(), missingMode)
	if err != nil {
		return Value{}, err
	}
	return TableValue(result), nil
}

func supportedColumnConversionType(target semantic.Type) bool {
	// NullableType canonicalizes wrappers, but host callers can construct
	// semantic.Type values directly. Unwrap iteratively to avoid stack growth
	// on adversarially deep type metadata.
	for target.Kind == semantic.TypeNullable {
		if target.Item == nil {
			return false
		}
		target = *target.Item
	}
	return target.Kind == semantic.TypeAny || target.Kind == semantic.TypeUnknown || target.Kind == semantic.TypeNull || (target.Kind == semantic.TypeList && target.Item != nil) || (target.Kind == semantic.TypeRecord) || (target.Kind == semantic.TypeTable && target.Row != nil && target.Row.Kind == semantic.TypeRecord) || (target.Kind == semantic.TypePrimitive && (target.Name == "number" || target.Name == "text" || target.Name == "logical" || target.Name == "date" || target.Name == "time" || target.Name == "datetime" || target.Name == "datetimezone" || target.Name == "duration"))
}

func convertColumnValue(value Value, target semantic.Type) (Value, error) {
	return convertColumnValueWithCulture(value, target, '.', ',')
}

func convertColumnValueWithCulture(value Value, target semantic.Type, decimalSeparator, groupingSeparator rune) (Value, error) {
	return convertColumnValueWithCultureAndLocale(value, target, "", decimalSeparator, groupingSeparator)
}

func convertColumnValueWithCultureAndLocale(value Value, target semantic.Type, culture string, decimalSeparator, groupingSeparator rune) (Value, error) {
	return convertColumnValueWithTemporalContext(value, target, culture, decimalSeparator, groupingSeparator, DefaultTemporalConversionContext())
}

// convertColumnValueWithTemporalContext applies the caller's explicit time-zone
// policy. A nil context intentionally means the deterministic UTC default.
func convertColumnValueWithTemporalContext(value Value, target semantic.Type, culture string, decimalSeparator, groupingSeparator rune, temporalContext TemporalConversionContext) (Value, error) {
	return convertColumnValueWithContext(value, target, culture, decimalSeparator, groupingSeparator, temporalContext, NewEvaluationContext())
}

func convertColumnValueWithContext(value Value, target semantic.Type, culture string, decimalSeparator, groupingSeparator rune, temporalContext TemporalConversionContext, context *EvaluationContext) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// any and unknown are non-restrictive domains; null is a singleton type.
	// Handle these before the generic null rejection so their semantics remain
	// distinct from non-nullable primitive targets.
	switch target.Kind {
	case semantic.TypeAny, semantic.TypeUnknown:
		return value, nil
	case semantic.TypeNull:
		if value.Kind() == KindNull {
			return value, nil
		}
		return Value{}, fmt.Errorf("cannot convert non-null value to null: %w", ErrTypeMismatch)
	}
	// Flatten nullable wrappers without recursive calls. Public callers may
	// supply nested semantic.Type values rather than using NullableType.
	nullable := false
	for target.Kind == semantic.TypeNullable {
		nullable = true
		if target.Item == nil {
			return Value{}, fmt.Errorf("invalid nullable target type: missing underlying type")
		}
		target = *target.Item
	}
	if nullable && value.Kind() == KindNull {
		return value, nil
	}
	if value.Kind() == KindNull {
		return Value{}, fmt.Errorf("null does not conform to %s: non-nullable type %s: %w", target.String(), target.String(), ErrTypeMismatch)
	}
	if target.Kind == semantic.TypeList || target.Kind == semantic.TypeRecord || target.Kind == semantic.TypeTable {
		if err := validateColumnValueStructure(value, target, context); err != nil {
			return Value{}, err
		}
		return value, nil
	}
	switch target.Name {
	case "date", "time", "datetime", "datetimezone", "duration":
		if target.Name == "duration" {
			duration, err := durationFromValue(value)
			if err != nil {
				return Value{}, fmt.Errorf("cannot convert kind %d to duration: %w", value.Kind(), err)
			}
			return DurationValue(duration)
		}
		if temporal, ok := value.Temporal(); ok {
			// DateTimeZone attachment is not equivalent to constructing a Go
			// time.Time in a Location: the latter silently chooses one side of
			// a DST overlap and normalizes nonexistent wall-clock times. Reuse
			// the explicit conversion policy, which rejects both cases.
			if target.Name == "datetimezone" {
				converted, err := DateTimeZoneFromTemporal(temporal, temporalContext)
				if err != nil {
					return Value{}, err
				}
				return TemporalValue(converted)
			}
			source, _ := temporal.Time()
			if temporal.Kind() == TemporalDateTimeZone {
				source = source.In(temporalContext.location())
			}
			if temporal.Kind() == TemporalTime && target.Name != "time" {
				source = time.Date(1899, time.December, 30, source.Hour(), source.Minute(), source.Second(), source.Nanosecond(), temporalContext.location())
			}
			switch target.Name {
			case "date":
				converted, err := NewDate(source.Year(), source.Month(), source.Day())
				if err != nil {
					return Value{}, err
				}
				return TemporalValue(converted)
			case "time":
				converted, err := NewTime(source.Hour(), source.Minute(), source.Second(), source.Nanosecond())
				if err != nil {
					return Value{}, err
				}
				return TemporalValue(converted)
			case "datetime":
				converted, err := NewDateTime(source)
				if err != nil {
					return Value{}, err
				}
				return TemporalValue(converted)
			}
		}
		// M date/time values accept numeric serials measured in days from
		// 1899-12-30. Keep the rational representation exact until the
		// temporal helpers validate nanosecond precision and calendar range.
		if number, ok := value.Number(); ok {
			var converted Temporal
			var err error
			switch target.Name {
			case "date":
				converted, err = temporalDateFromNumber(number)
			case "time":
				converted, err = temporalTimeFromNumberDays(number)
			case "datetime":
				converted, err = temporalDateTimeFromNumber(number)
			case "datetimezone":
				var local Temporal
				local, err = temporalDateTimeFromNumber(number)
				if err == nil {
					converted, err = DateTimeZoneFromTemporal(local, temporalContext)
				}
			}
			if err != nil {
				return Value{}, err
			}
			return TemporalValue(converted)
		}
		text, ok := value.Text()
		if !ok {
			return Value{}, fmt.Errorf("cannot convert %v to %s: %w", value.Kind(), target.Name, ErrTypeMismatch)
		}
		var converted Temporal
		var err error
		switch target.Name {
		case "date":
			converted, err = ParseDateText(text, culture)
		case "time":
			converted, err = ParseTimeText(text)
		case "datetime":
			converted, err = ParseDateTimeText(text, culture)
		case "datetimezone":
			converted, err = ParseDateTimeZoneTextWithCultureAndContext(text, culture, temporalContext)
		}
		if err != nil {
			return Value{}, err
		}
		return TemporalValue(converted)
	case "number":
		if value.Kind() == KindNumber {
			return value, nil
		}
		if value.Kind() != KindText {
			return Value{}, fmt.Errorf("cannot convert %v to number: %w", value.Kind(), ErrTypeMismatch)
		}
		text, _ := value.Text()
		parsed, parseErr := parseCultureNumber(text, decimalSeparator, groupingSeparator)
		if parseErr != nil {
			return Value{}, parseErr
		}
		return NumberValue(parsed), nil
	case "text":
		if value.Kind() == KindText {
			return value, nil
		}
		return TextValue(value.String()), nil
	case "logical":
		if value.Kind() == KindLogical {
			return value, nil
		}
		if value.Kind() == KindNumber {
			n, _ := value.Number()
			if n.Cmp(new(big.Rat)) == 0 {
				return LogicalValue(false), nil
			}
			if n.Cmp(new(big.Rat).SetInt64(1)) == 0 {
				return LogicalValue(true), nil
			}
			return Value{}, fmt.Errorf("numeric logical conversion accepts only 0 or 1")
		}
		if value.Kind() == KindText {
			text, _ := value.Text()
			switch strings.ToLower(strings.TrimSpace(text)) {
			case "true":
				return LogicalValue(true), nil
			case "false":
				return LogicalValue(false), nil
			}
		}
		return Value{}, fmt.Errorf("cannot convert %q to logical: %w", value.String(), ErrTypeMismatch)
	default:
		return Value{}, fmt.Errorf("unsupported target type %s", target.String())
	}
}

// numberCultureSeparators maps a deliberately supported subset of common
// cultures to their decimal and grouping separators. Unknown cultures fail
// explicitly rather than silently parsing with the wrong locale.
func numberCultureSeparators(culture string) (rune, rune, error) {
	culture = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(culture, "_", "-")))
	if culture == "" || culture == "iv" || culture == "invariant" || culture == "en-us" || culture == "en-gb" || culture == "en-au" || culture == "en-ca" || culture == "en-ie" || culture == "en-za" || culture == "zh-cn" || culture == "zh-tw" || culture == "ja-jp" || culture == "ko-kr" {
		return '.', ',', nil
	}
	switch culture {
	case "de", "de-de", "es", "es-es", "it", "it-it", "pt", "pt-pt", "pt-br", "nl", "nl-nl", "tr", "tr-tr", "da", "da-dk", "pl", "pl-pl", "cs", "cs-cz":
		return ',', '.', nil
	case "ru", "ru-ru", "fi", "fi-fi", "sv", "sv-se", "fr", "fr-fr", "fr-ca":
		return ',', '\u202f', nil
	default:
		return 0, 0, fmt.Errorf("Table.TransformColumnTypes: unsupported culture %q", culture)
	}
}

func parseCultureNumber(input string, decimalSeparator, groupingSeparator rune) (*big.Rat, error) {
	text := strings.TrimSpace(input)
	if groupingSeparator == '\u202f' {
		text = strings.ReplaceAll(text, "\u00a0", "\u202f")
	}
	if text == "" {
		return nil, fmt.Errorf("cannot parse an empty string as number")
	}

	// Rational literals use a single "/"; each side is parsed as a decimal
	// number with the active culture separators.
	if strings.Contains(text, "/") {
		if strings.Count(text, "/") != 1 {
			return nil, fmt.Errorf("invalid rational value %q", input)
		}
		numeratorText, denominatorText, _ := strings.Cut(text, "/")
		if numeratorText == "" || denominatorText == "" {
			return nil, fmt.Errorf("invalid rational value %q", input)
		}
		numerator, err := parseCultureNumber(numeratorText, decimalSeparator, groupingSeparator)
		if err != nil {
			return nil, fmt.Errorf("invalid rational value %q", input)
		}
		denominator, err := parseCultureNumber(denominatorText, decimalSeparator, groupingSeparator)
		if err != nil || denominator.Sign() == 0 {
			return nil, fmt.Errorf("invalid rational value %q", input)
		}
		return new(big.Rat).Quo(numerator, denominator), nil
	}

	// Parse the exponent independently from the locale-specific mantissa.
	// M's numeric text conversion accepts scientific notation regardless of
	// whether the culture uses a comma or period as its decimal separator.
	exponent := ""
	if index := strings.IndexAny(text, "eE"); index >= 0 {
		if strings.IndexAny(text[index+1:], "eE") >= 0 {
			return nil, fmt.Errorf("invalid numeric exponent in %q", input)
		}
		exponentText := text[index+1:]
		if exponentText == "" || exponentText == "+" || exponentText == "-" {
			return nil, fmt.Errorf("invalid numeric exponent in %q", input)
		}
		for _, digit := range strings.TrimPrefix(strings.TrimPrefix(exponentText, "+"), "-") {
			if digit < '0' || digit > '9' {
				return nil, fmt.Errorf("invalid numeric exponent in %q", input)
			}
		}
		parsedExponent, err := strconv.ParseInt(exponentText, 10, 32)
		if err != nil || parsedExponent < -10000 || parsedExponent > 10000 {
			return nil, fmt.Errorf("numeric exponent out of supported range in %q", input)
		}
		exponent = "e" + strconv.FormatInt(parsedExponent, 10)
		text = text[:index]
	}

	// Accept a leading sign, but do not accept signs embedded in the magnitude.
	sign := ""
	if text[0] == '+' || text[0] == '-' {
		sign, text = text[:1], text[1:]
	}
	if text == "" {
		return nil, fmt.Errorf("invalid numeric value %q", input)
	}
	parts := strings.Split(text, string(decimalSeparator))
	if len(parts) > 2 {
		return nil, fmt.Errorf("invalid decimal separator placement in %q", input)
	}
	integerPart := parts[0]
	fractionPart := ""
	if len(parts) == 2 {
		fractionPart = parts[1]
	}
	if integerPart == "" {
		integerPart = "0"
	}
	if strings.ContainsRune(integerPart, groupingSeparator) {
		groups := strings.Split(integerPart, string(groupingSeparator))
		if len(groups) < 2 || len(groups[0]) < 1 || len(groups[0]) > 3 {
			return nil, fmt.Errorf("invalid digit grouping in %q", input)
		}
		for i := 1; i < len(groups); i++ {
			if len(groups[i]) != 3 {
				return nil, fmt.Errorf("invalid digit grouping in %q", input)
			}
		}
		integerPart = strings.Join(groups, "")
	}
	if strings.ContainsAny(integerPart, " +-") || strings.ContainsAny(fractionPart, " +-") {
		return nil, fmt.Errorf("invalid numeric value %q", input)
	}
	for _, r := range integerPart + fractionPart {
		if r < '0' || r > '9' {
			return nil, fmt.Errorf("invalid numeric value %q", input)
		}
	}
	normalized := sign + integerPart
	if len(parts) == 2 {
		normalized += "." + fractionPart
	}
	normalized += exponent
	parsed, ok := new(big.Rat).SetString(normalized)
	if !ok {
		return nil, fmt.Errorf("cannot parse %q as number", input)
	}
	return parsed, nil
}

// validateColumnValueStructure checks structural M types without coercing the
// contained values. It uses the active evaluation context for cancellation,
// lazy list/record forcing, and resource accounting.
type structuralValidationFrame struct {
	value      Value
	target     semantic.Type
	path       string
	depth      int
	list       *ListIterator
	table      TableRowIterator
	index      int64
	children   []structuralValidationChild
	childIndex int
}

type structuralValidationChild struct {
	value  Value
	target semantic.Type
	path   string
}

// validateColumnValueStructure uses an explicit depth-first work stack. Nested
// Lists and Tables retain live iterators in their frames, so validation never
// materializes their complete contents and Go call-stack depth is bounded.
func validateColumnValueStructure(value Value, target semantic.Type, context *EvaluationContext) (resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	const maxStructuralDepth = 4096
	const initialStructuralStackCapacity = 16
	reservation := newRetainedByteReservation(context)
	defer func() {
		if cleanupErr := reservation.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("structural validation scratch release: %w", cleanupErr))
		}
	}()
	reserveScratch := func(bytes int64, operation string) error {
		if err := reservation.Reserve(bytes); err != nil {
			return fmt.Errorf("%s: %w", operation, err)
		}
		return nil
	}
	stack := make([]structuralValidationFrame, 0, initialStructuralStackCapacity)
	if err := reserveScratch(int64(cap(stack))*int64(unsafe.Sizeof(structuralValidationFrame{})), "structural validation stack"); err != nil {
		return err
	}
	pushFrame := func(frame structuralValidationFrame) error {
		if len(stack) == cap(stack) {
			newCapacity := cap(stack) * 2
			if newCapacity == 0 {
				newCapacity = initialStructuralStackCapacity
			}
			delta := int64(newCapacity-cap(stack)) * int64(unsafe.Sizeof(structuralValidationFrame{}))
			if err := reservation.Reserve(delta); err != nil {
				return fmt.Errorf("structural validation stack: %w", err)
			}
			grown := make([]structuralValidationFrame, len(stack), newCapacity)
			copy(grown, stack)
			stack = grown
		}
		stack = append(stack, frame)
		return nil
	}
	if err := pushFrame(structuralValidationFrame{value: value, target: target}); err != nil {
		return err
	}
	defer func() {
		var cleanupErr error
		for i := range stack {
			if stack[i].list != nil {
				if err := stack[i].list.Close(); err != nil {
					cleanupErr = errors.Join(cleanupErr, fmt.Errorf("%s list iterator close: %w", stack[i].path, err))
				}
				stack[i].list = nil
			}
			if stack[i].table != nil {
				if err := stack[i].table.Close(); err != nil {
					cleanupErr = errors.Join(cleanupErr, fmt.Errorf("%s table iterator close: %w", stack[i].path, err))
				}
				stack[i].table = nil
			}
		}
		resultErr = errors.Join(resultErr, cleanupErr)
	}()
	for len(stack) > 0 {
		if err := context.HostContext().Err(); err != nil {
			return err
		}
		top := &stack[len(stack)-1]
		if top.depth > maxStructuralDepth {
			return fmt.Errorf("structural type nesting exceeds maximum depth %d at %s: %w", maxStructuralDepth, top.path, ErrTypeMismatch)
		}
		if err := reservation.Reserve(32); err != nil {
			return fmt.Errorf("structural validation at %s: %w", top.path, err)
		}

		// Iterator frames are resumed one item at a time. Their parent stays on
		// the stack while the child is checked, preserving depth-first order.
		if top.list != nil {
			item, ok, err := top.list.NextWithContext(context)
			if err != nil {
				return fmt.Errorf("%s list item %d: %w", top.path, top.index, err)
			}
			if !ok {
				closeErr := top.list.Close()
				top.list = nil
				if closeErr != nil {
					return fmt.Errorf("%s list iterator close: %w", top.path, closeErr)
				}
				stack = stack[:len(stack)-1]
				continue
			}
			index := top.index
			top.index++
			childType := *top.target.Item
			if err := pushFrame(structuralValidationFrame{value: item, target: childType, path: fmt.Sprintf("%s[%d]", top.path, index), depth: top.depth + 1}); err != nil {
				return err
			}
			continue
		}
		if top.table != nil {
			row, ok, err := top.table.Next(context)
			if err != nil {
				return fmt.Errorf("%s table row %d: %w", top.path, top.index, err)
			}
			if !ok {
				closeErr := top.table.Close()
				top.table = nil
				if closeErr != nil {
					return fmt.Errorf("%s table iterator close: %w", top.path, closeErr)
				}
				stack = stack[:len(stack)-1]
				continue
			}
			index := top.index
			top.index++
			if err := pushFrame(structuralValidationFrame{value: row, target: *top.target.Row, path: fmt.Sprintf("%s row %d", top.path, index), depth: top.depth + 1}); err != nil {
				return err
			}
			continue
		}
		if top.childIndex < len(top.children) {
			child := top.children[top.childIndex]
			top.childIndex++
			if err := pushFrame(structuralValidationFrame{value: child.value, target: child.target, path: child.path, depth: top.depth + 1}); err != nil {
				return err
			}
			continue
		}
		if top.children != nil {
			stack = stack[:len(stack)-1]
			continue
		}

		if top.target.Kind == semantic.TypeNullable {
			if top.target.Item == nil {
				return fmt.Errorf("invalid nullable type at %s: %w", top.path, ErrTypeMismatch)
			}
			if top.value.Kind() == KindNull {
				stack = stack[:len(stack)-1]
				continue
			}
			top.target = *top.target.Item
			continue
		}
		if top.target.Kind == semantic.TypeAny || top.target.Kind == semantic.TypeUnknown {
			stack = stack[:len(stack)-1]
			continue
		}
		if top.target.Kind == semantic.TypeNull {
			if top.value.Kind() != KindNull {
				return fmt.Errorf("expected null at %s: %w", top.path, ErrTypeMismatch)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		if top.value.Kind() == KindNull {
			return fmt.Errorf("null does not conform to %s at %s: %w", top.target.String(), top.path, ErrTypeMismatch)
		}

		switch top.target.Kind {
		case semantic.TypeList:
			if top.value.Kind() != KindList || top.target.Item == nil {
				return fmt.Errorf("value at %s does not conform to %s: %w", top.path, top.target.String(), ErrTypeMismatch)
			}
			it, err := NewListIterator(top.value, context)
			if err != nil {
				return fmt.Errorf("%s: %w", top.path, err)
			}
			top.list = it
		case semantic.TypeRecord:
			if !top.value.IsRecordLike() {
				return fmt.Errorf("value at %s does not conform to %s: %w", top.path, top.target.String(), ErrTypeMismatch)
			}
			// Open records need only the declared fields: request them individually
			// so unrelated lazy fields are neither forced nor copied into a map.
			var actualFields []RecordField
			if !top.target.Open {
				if fields, ok := top.value.recordFieldsView(); ok {
					actualFields = fields
				} else {
					fields, err := top.value.FieldsWithContext(context)
					if err != nil {
						return fmt.Errorf("%s: %w", top.path, err)
					}
					actualFields = fields
				}
				if err := reservation.Reserve(int64(len(actualFields)) * int64(unsafe.Sizeof(RecordField{}))); err != nil {
					return fmt.Errorf("%s record fields: %w", top.path, err)
				}
				for _, actual := range actualFields {
					found := false
					for _, expected := range top.target.Fields {
						if actual.Name == expected.Name {
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("%s contains unexpected field %q: %w", top.path, actual.Name, ErrTypeMismatch)
					}
				}
			}
			if err := reservation.Reserve(int64(len(top.target.Fields)) * int64(unsafe.Sizeof(structuralValidationChild{}))); err != nil {
				return fmt.Errorf("%s expected fields: %w", top.path, err)
			}
			children := make([]structuralValidationChild, 0, len(top.target.Fields))
			for _, field := range top.target.Fields {
				item, exists, err := top.value.FieldWithContext(field.Name, context)
				if err != nil {
					return fmt.Errorf("%s.%s: %w", top.path, field.Name, err)
				}
				if !exists {
					if field.Optional {
						continue
					}
					return fmt.Errorf("%s missing required field %q: %w", top.path, field.Name, ErrTypeMismatch)
				}
				children = append(children, structuralValidationChild{value: item, target: field.Type, path: top.path + "." + field.Name})
			}
			top.children = children
		case semantic.TypeTable:
			table, ok := top.value.Table()
			if !ok || table == nil || top.target.Row == nil || top.target.Row.Kind != semantic.TypeRecord {
				return fmt.Errorf("value at %s does not conform to %s: %w", top.path, top.target.String(), ErrTypeMismatch)
			}
			columns := table.Columns()
			sourceFields := make([]semantic.TypeField, 0, len(columns))
			for _, column := range columns {
				fieldType := semantic.UnknownType()
				if column.Type != nil {
					fieldType = cloneType(*column.Type)
				}
				sourceFields = append(sourceFields, semantic.TypeField{Name: column.Name, Type: fieldType, Optional: column.Optional})
			}
			sourceRow := semantic.Type{Kind: semantic.TypeRecord, Fields: sourceFields, Open: false}
			if !semantic.IsAssignable(sourceRow, *top.target.Row) {
				return fmt.Errorf("table row schema %s at %s does not conform to %s: %w", sourceRow.String(), top.path, top.target.Row.String(), ErrTypeMismatch)
			}
			it, err := table.Iterate()
			if err != nil {
				return fmt.Errorf("%s: %w", top.path, err)
			}
			top.table = it
		case semantic.TypePrimitive:
			valid := false
			switch top.target.Name {
			case "any":
				valid = true
			case "number":
				valid = top.value.Kind() == KindNumber
			case "text":
				valid = top.value.Kind() == KindText
			case "logical":
				valid = top.value.Kind() == KindLogical
			case "date", "time", "datetime", "datetimezone":
				valid = top.value.Kind() == KindTemporal
			case "duration":
				valid = top.value.Kind() == KindDuration
			}
			if !valid {
				return fmt.Errorf("value kind %d at %s does not conform to %s: %w", top.value.Kind(), top.path, top.target.String(), ErrTypeMismatch)
			}
		default:
			return fmt.Errorf("unsupported structural type %s at %s: %w", top.target.String(), top.path, ErrTypeMismatch)
		}
		if top.list == nil && top.table == nil && top.children == nil {
			stack = stack[:len(stack)-1]
		}
	}
	return nil
}
