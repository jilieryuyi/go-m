package semantic

// popGenericCacheFIFO advances a FIFO queue using a head index. Deleted
// entries are tombstones and are skipped without shifting the remaining keys.
func popGenericCacheFIFO(order *[]string, head *int, positions map[string]int) (string, bool) {
	for *head < len(*order) {
		index := *head
		key := (*order)[index]
		(*order)[index] = ""
		*head++
		if key == "" {
			continue
		}
		delete(positions, key)
		return key, true
	}
	compactGenericCacheFIFO(order, head, positions)
	return "", false
}

// deleteGenericCacheFIFO marks an entry as deleted in O(1) time.
func deleteGenericCacheFIFO(order *[]string, head *int, positions map[string]int, key string) {
	index, ok := positions[key]
	if !ok {
		return
	}
	(*order)[index] = ""
	delete(positions, key)
	compactGenericCacheFIFO(order, head, positions)
}

// compactGenericCacheFIFO bounds retained queue storage and refreshes indexes
// after enough entries have been consumed.
func compactGenericCacheFIFO(order *[]string, head *int, positions map[string]int) {
	if *head == 0 {
		return
	}
	if *head < 64 && *head*2 < len(*order) {
		return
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
	for index := len(kept); index < len(*order); index++ {
		(*order)[index] = ""
	}
	*order = kept
	*head = 0
}
