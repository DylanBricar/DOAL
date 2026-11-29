package torrent

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestImportRejectsInvalidMetainfoBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWatcher(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.fsw.Close()

	if err := w.Import("incomplete.torrent", []byte("incomplete metadata")); !errors.Is(err, ErrInvalidMetainfo) {
		t.Fatalf("Import error = %v, want invalid metainfo", err)
	}
	if err := w.Import(filepath.Join("folder", "file.torrent"), nil); !errors.Is(err, ErrInvalidTorrentName) {
		t.Fatalf("Import error = %v, want a plain filename", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 || len(w.GetTorrents()) != 0 {
		t.Fatal("rejected import created files or catalogue entries")
	}
}

func TestImportPreservesExistingFilename(t *testing.T) {
	dir := t.TempDir()
	path := buildMinimalTorrent(t, dir, "same.torrent")
	original := readImportFile(t, path)
	other := readImportFile(t, buildMinimalTorrent(t, t.TempDir(), "different.torrent"))
	w, err := NewWatcher(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.fsw.Close()
	if err := w.ScanExisting(); err != nil {
		t.Fatal(err)
	}

	if err := w.Import("same.torrent", other); !errors.Is(err, os.ErrExist) {
		t.Fatalf("Import error = %v, want file exists", err)
	}
	if !bytes.Equal(readImportFile(t, path), original) || len(w.GetTorrents()) != 1 {
		t.Fatal("existing file or catalogue entry changed")
	}
}

func TestConcurrentImportsKeepOneCopyOfTorrent(t *testing.T) {
	dir := t.TempDir()
	data := readImportFile(t, buildMinimalTorrent(t, t.TempDir(), "same-content.torrent"))
	w, err := NewWatcher(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.fsw.Close()

	var additions atomic.Int32
	w.OnAdd = func(*Torrent) { additions.Add(1) }
	results := make(chan error, 2)
	for _, name := range []string{"first.torrent", "second.torrent"} {
		go func() { results <- w.Import(name, data) }()
	}
	first, second := <-results, <-results
	if !(first == nil && errors.Is(second, ErrDuplicateTorrent)) &&
		!(second == nil && errors.Is(first, ErrDuplicateTorrent)) {
		t.Fatalf("parallel imports returned %v and %v", first, second)
	}
	torrents := w.GetTorrents()
	if len(torrents) != 1 || additions.Load() != 1 {
		t.Fatalf("catalogue has %d torrents and %d notifications", len(torrents), additions.Load())
	}
	if !bytes.Equal(readImportFile(t, torrents[0].FilePath), data) {
		t.Fatal("stored metainfo differs from accepted input")
	}
}

func readImportFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
