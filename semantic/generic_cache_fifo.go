package semantic

// popGenericCacheFIFO advances a FIFO queue using a head index. Deleted
// entries are tombstones and are skipped without shifting the remaining keys.
func popGenericCacheFIFO(order *[]string, head, tombstones *int, positions map[string]int) (string, bool) {
	for *head < len(*order) {
		index := *head
		key := (*order)[index]
		(*order)[index] = ""
		*head++
		if key == "" {
			*tombstones--
			continue
		}
		delete(positions, key)
		compactGenericCacheFIFO(order, head, tombstones, positions)
		return key, true
	}
	compactGenericCacheFIFO(order, head, tombstones, positions)
	return "", false
}

// deleteGenericCacheFIFO marks an entry as deleted in O(1) time.
func deleteGenericCacheFIFO(order *[]string, head, tombstones *int, positions map[string]int, key string) {
	index, ok := positions[key]
	if !ok {
		return
	}
	(*order)[index] = ""
	delete(positions, key)
	*tombstones++
	compactGenericCacheFIFO(order, head, tombstones, positions)
}

// compactGenericCacheFIFO bounds retained queue storage after a substantial
// consumed prefix or tombstone population has accumulated.
func compactGenericCacheFIFO(order *[]string, head, tombstones *int, positions map[string]int) {
	length := len(*order)
	if len(positions) == 0 {
		*order = nil
		*head = 0
		*tombstones = 0
		return
	}
	if *head >= length {
		// An exhausted queue must be reset even when it never accumulated
		// enough tombstones to cross the normal compaction threshold.
	} else {
		consumedPrefixIsLarge := *head >= 64 && *head*2 >= length
		tombstonesAreLarge := *tombstones >= 64 && *tombstones*2 >= length
		if !consumedPrefixIsLarge && !tombstonesAreLarge {
			return
		}
	}
	old := (*order)[*head:]
	kept := old[:0]
	for _, key := range old {
		if key == "" {
			continue
		}
		positions[key] = len(kept)
		kept = append(kept, key)
	}
	for index := *head + len(kept); index < length; index++ {
		(*order)[index] = ""
	}
	*order = kept
	*head = 0
	*tombstones = 0
}
