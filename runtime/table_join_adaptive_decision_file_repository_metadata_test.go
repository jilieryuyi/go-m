package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func assertJoinAdaptiveDecisionLoadedMetadataCurrent(t *testing.T, repository *FileJoinAdaptiveDecisionRepository) {
	t.Helper()
	if !repository.loaded || repository.loadedFileInfo == nil {
		t.Fatal("repository cache metadata was not retained after successful mutation")
	}
	pathInfo, err := os.Lstat(repository.path)
	if err != nil {
		t.Fatal(err)
	}
	if pathInfo.Mode()&os.ModeSymlink != 0 || !pathInfo.Mode().IsRegular() {
		t.Fatalf("journal path is not a regular file: %v", pathInfo.Mode())
	}
	if !os.SameFile(repository.loadedFileInfo, pathInfo) {
		t.Fatal("cached journal metadata refers to a different file identity")
	}
	if repository.loadedFileInfo.Size() != pathInfo.Size() {
		t.Fatalf("cached journal size=%d, actual size=%d", repository.loadedFileInfo.Size(), pathInfo.Size())
	}
	if !repository.loadedFileInfo.ModTime().Equal(pathInfo.ModTime()) {
		t.Fatalf("cached journal modtime=%v, actual=%v", repository.loadedFileInfo.ModTime(), pathInfo.ModTime())
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendRefreshesLoadedMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "append-metadata.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "metadata-append", 2)
	for _, record := range records {
		if err := repository.Append(record); err != nil {
			t.Fatal(err)
		}
		assertJoinAdaptiveDecisionLoadedMetadataCurrent(t, repository)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryCompactRefreshesLoadedMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compact-metadata.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "metadata-compact", 3)
	for _, record := range records {
		if err := repository.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	if dropped, err := repository.Compact(1); err != nil || dropped != 2 {
		t.Fatalf("compact dropped=%d, err=%v; want 2 dropped", dropped, err)
	}
	assertJoinAdaptiveDecisionLoadedMetadataCurrent(t, repository)
}
