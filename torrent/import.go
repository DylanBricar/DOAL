package torrent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var (
	ErrInvalidTorrentName = errors.New("invalid torrent filename")
	ErrInvalidMetainfo    = errors.New("invalid torrent metainfo")
	ErrDuplicateTorrent   = errors.New("torrent already loaded")
)

// Import validates a torrent before writing and registers a successful import
// immediately, so parallel imports cannot miss duplicates pending a disk event.
func (w *Watcher) Import(name string, data []byte) error {
	if name == "." || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return ErrInvalidTorrentName
	}
	if !isTorrentFile(name) {
		name += ".torrent"
	}
	// Check the final name as well for platform-reserved names.
	if !filepath.IsLocal(name) {
		return ErrInvalidTorrentName
	}

	t, err := parseMetainfo(data)
	if err != nil {
		return ErrInvalidMetainfo
	}
	t.FilePath = filepath.Join(w.dir, name)

	w.mu.Lock()
	for _, current := range w.torrents {
		if current.InfoHash == t.InfoHash {
			w.mu.Unlock()
			return ErrDuplicateTorrent
		}
	}
	if err := writeNewTorrentFile(w.dir, name, data); err != nil {
		w.mu.Unlock()
		return err
	}
	w.torrents[t.FilePath] = t
	w.mu.Unlock()

	if w.OnAdd != nil {
		w.OnAdd(t)
	}
	return nil
}

func writeNewTorrentFile(dir, name string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("opening torrent directory: %w", err)
	}
	defer root.Close()
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("creating torrent file: %w", err)
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("writing torrent file: %w", errors.Join(err, root.Remove(name)))
	}
	return nil
}
