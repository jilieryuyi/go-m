package semantic

// popGenericCacheFIFO advances a FIFO queue using a head index. Deleted
// entries remain as tombstones and are skipped by the eviction loop.
func popGenericCacheFIFO(order *[]string, head *int) (string, bool) {
	for *head < len(*order) {
		key := (*order)[*head]
		(*order)[*head] = ""
		*head++
		if key != "" {
			return key, true
		}
	}
	compactGenericCacheFIFO(order, head)
	return "", false
}

// compactGenericCacheFIFO bounds retained queue storage after enough entries
// have been consumed. Small prefixes are left alone to avoid frequent copies.
func compactGenericCacheFIFO(order *[]string, head *int) {
	if *head == 0 {
		return
	}
	if *head < 64 && *head*2 < len(*order) {
		return
	}
	remaining := copy(*order, (*order)[*head:])
	newLength := len(*order) - *head
	for index := newLength; index < len(*order); index++ {
		(*order)[index] = ""
	}
	*order = (*order)[:remaining]
	*head = 0
}
