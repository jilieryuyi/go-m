package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindJoinAdaptiveDecisionLastNewlineScansBoundedChunkBoundaries(t *testing.T) {
	chunk := joinAdaptiveDecisionRecoveryScanChunkBytes
	tests := []struct {
		name   string
		size   int
		offsets []int
		want   int64
	}{
		{name: "empty", size: 0, want: -1},
		{name: "no newline across multiple chunks", size: 2*chunk + 19, want: -1},
		{name: "newline immediately before chunk boundary", size: 2*chunk + 19, offsets: []int{chunk - 1}, want: int64(chunk - 1)},
		{name: "newline exactly at chunk boundary", size: 2*chunk + 19, offsets: []int{chunk}, want: int64(chunk)},
		{name: "newline immediately after chunk boundary", size: 2*chunk + 19, offsets: []int{chunk + 1}, want: int64(chunk + 1)},
		{name: "last newline wins across chunks", size: 2*chunk + 19, offsets: []int{chunk - 1, chunk + 1, 2*chunk + 7}, want: int64(2*chunk + 7)},
		{name: "newline at final byte", size: chunk + 3, offsets: []int{chunk + 2}, want: int64(chunk + 2)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "journal.jsonl")
			contents := make([]byte, test.size)
			for i := range contents {
				contents[i] = 'x'
			}
			for _, offset := range test.offsets {
				contents[offset] = '\n'
			}
			if err := os.WriteFile(path, contents, 0600); err != nil {
				t.Fatal(err)
			}
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()

			got, err := findJoinAdaptiveDecisionLastNewline(file, int64(len(contents)))
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("last newline offset=%d, want %d", got, test.want)
			}
		})
	}
}
