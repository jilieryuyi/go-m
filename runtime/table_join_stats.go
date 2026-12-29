package runtime

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// TableJoinStatistics describes statistics collected from actual table rows.
// Exact value frequencies are emitted only for key vectors whose every row
// can be represented by the same scalar key encoding used by Table.Join.
type TableJoinStatistics struct {
	Relation JoinOrderRelation
	// CompleteKeyVectors lists key vectors for which exact value frequencies
	// cover every row in the scanned table.
	CompleteKeyVectors [][]string
}

// CollectTableJoinStatistics scans a table and derives join-order metadata
// directly from its rows. The scan is repeatable for lazy tables because it
// uses the table iterator contract; it does not mutate or materialize the
// source table. Key vectors use the same ordered framing and scalar encoding
// as the hash Join implementation.
//
// A key vector containing any unsupported composite value is omitted from
// exact NDV/frequency output rather than publishing a partial histogram.
// The caller should collect only the key vectors relevant to its join graph.
func CollectTableJoinStatistics(table *Table, relationName string, keyVectors [][]string, context *EvaluationContext) (TableJoinStatistics, error) {
	var result TableJoinStatistics
	if table == nil {
		return result, fmt.Errorf("CollectTableJoinStatistics requires a table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return result, err
	}

	vectors := make([][]string, len(keyVectors))
	keys := make([]string, len(keyVectors))
	seenVectors := make(map[string]struct{}, len(keyVectors))
	for i, vector := range keyVectors {
		if len(vector) == 0 {
			return result, fmt.Errorf("join key vector %d must not be empty", i)
		}
		vectors[i] = append([]string(nil), vector...)
		for _, name := range vector {
			if name == "" {
				return result, fmt.Errorf("join key vector %d contains an empty column name", i)
			}
			if strings.Contains(name, "\x1f") {
				return result, fmt.Errorf("join key vector %d column %q contains the reserved composite-key separator", i, name)
			}
			if tableColumnIndex(table.columns, name) < 0 {
				return result, fmt.Errorf("unknown join key column %q", name)
			}
		}
		keys[i] = joinOrderKeyName(vector)
		if _, exists := seenVectors[keys[i]]; exists {
			return result, fmt.Errorf("duplicate join key vector %q", keys[i])
		}
		seenVectors[keys[i]] = struct{}{}
	}

	frequencies := make([]map[string]uint64, len(vectors))
	complete := make([]bool, len(vectors))
	for i := range vectors {
		frequencies[i] = make(map[string]uint64)
		complete[i] = true
	}

	iterator, err := table.Iterate()
	if err != nil {
		return result, fmt.Errorf("open table statistics scan: %w", err)
	}
	var rows uint64
	var scanErr error
	scanEOF := false
	cleanupRetries := 0
	for {
		if err := context.HostContext().Err(); err != nil {
			scanErr = err
			break
		}
		row, ok, nextErr := iterator.Next(context)
		if nextErr != nil {
			var cleanupOnly joinCleanupOnlyError
			if errors.As(nextErr, &cleanupOnly) || errors.Is(nextErr, ErrTableRetainedResourceCleanup) {
				cleanupRetries++
				if cleanupRetries > 64 {
					scanErr = fmt.Errorf("table statistics EOF cleanup did not settle after %d retries: %w", cleanupRetries-1, nextErr)
					break
				}
				// Cleanup-only EOF can coexist with a committed output tail
				// (notably an outer Join's unmatched build rows). Continue
				// reading that tail before attempting to finalize the cursor.
				if tableIteratorHasPendingOutput(iterator) {
					continue
				}
				if cleanupErr := retryTableIteratorEOFCleanup(iterator, nextErr); cleanupErr != nil {
					scanErr = fmt.Errorf("table statistics EOF cleanup: %w", cleanupErr)
				}
				break
			}
			scanErr = nextErr
			break
		}
		if !ok {
			scanEOF = true
			break
		}
		cleanupRetries = 0
		if rows == ^uint64(0) {
			scanErr = fmt.Errorf("table statistics row count overflow")
			break
		}
		rows++
		for i, vector := range vectors {
			if !complete[i] {
				continue
			}
			token, hashable, keyErr := tableRowKey(row, vector, context)
			if keyErr != nil {
				scanErr = fmt.Errorf("statistics key vector %q row %d: %w", keys[i], rows-1, keyErr)
				break
			}
			if !hashable {
				complete[i] = false
				frequencies[i] = nil
				continue
			}
			if frequencies[i][token] == ^uint64(0) {
				scanErr = fmt.Errorf("statistics frequency overflow for key vector %q", keys[i])
				break
			}
			frequencies[i][token]++
		}
		if scanErr != nil {
			break
		}
	}
	closeErr := iterator.Close()
	if scanEOF && closeErr != nil {
		var cleanupOnly joinCleanupOnlyError
		pending, stateErr := tableIteratorCleanupPendingSafely(iterator)
		if pending || stateErr != nil || errors.As(closeErr, &cleanupOnly) || errors.Is(closeErr, ErrTableRetainedResourceCleanup) {
			// Some validators publish EOF before their final child Close retry
			// is observable at the caller's explicit Close boundary. EOF is
			// durable here, so advance retained cleanup even when the adapter
			// exposes only its cleanup-state contract and a plain Close error.
			// A completed diagnostic with no pending ownership remains visible.
			closeErr = retryTableIteratorEOFCleanup(iterator, closeErr)
		}
	}
	if scanErr != nil {
		if closeErr != nil {
			return result, fmt.Errorf("%w (statistics iterator close: %v)", scanErr, closeErr)
		}
		return result, scanErr
	}
	if closeErr != nil {
		return result, fmt.Errorf("close table statistics scan: %w", closeErr)
	}

	relation := JoinOrderRelation{
		Name: relationName,
		Rows: rows,
		DistinctKeys: make(map[string]uint64, len(vectors)),
		MaxKeyFrequency: make(map[string]uint64, len(vectors)),
		KeyFrequencyHistogram: make(map[string][]uint64, len(vectors)),
		KeyFrequencyByValue: make(map[string]map[string]uint64, len(vectors)),
	}
	for i, vector := range vectors {
		if !complete[i] {
			continue
		}
		buckets := frequencies[i]
		relation.DistinctKeys[keys[i]] = uint64(len(buckets))
		histogram := make([]uint64, 0, len(buckets))
		var maximum uint64
		for _, frequency := range buckets {
			histogram = append(histogram, frequency)
			if frequency > maximum {
				maximum = frequency
			}
		}
		sort.Slice(histogram, func(i, j int) bool { return histogram[i] > histogram[j] })
		relation.MaxKeyFrequency[keys[i]] = maximum
		relation.KeyFrequencyHistogram[keys[i]] = histogram
		relation.KeyFrequencyByValue[keys[i]] = buckets
		result.CompleteKeyVectors = append(result.CompleteKeyVectors, append([]string(nil), vector...))
	}
	result.Relation = relation
	return result, nil
}
