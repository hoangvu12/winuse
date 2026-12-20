package apps

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// StoreSource caches the installed Apps. A scan (the Apps folder over
// COM, the Start menu, the aliases and the registry) costs a few hundred
// milliseconds, so its result is kept in memory and in a file, together
// with the change signals read before it. It is reused while the signals
// are the same and it is younger than catalogMaxAge; otherwise the next
// call scans again. A failed scan is not cached.
type StoreSource struct {
	// Scan reads the installed Apps (ScanInstalled by default; tests stub
	// it). Signals reads the change signals (ReadChangeSignals).
	Scan    func() ([]InstalledApp, error)
	Signals func() ChangeSignals
	// File is where the catalog persists across helpers; "" keeps it in
	// memory only.
	File string
	Now  func() time.Time

	mu     sync.Mutex
	cached *catalogFile
}

// catalogFile is the persisted catalog.
type catalogFile struct {
	Version int            `json:"version"`
	At      time.Time      `json:"at"`
	Signals ChangeSignals  `json:"signals"`
	Apps    []InstalledApp `json:"apps"`
}

const catalogVersion = 1

// NewStoreSource is the helper's catalog: the native scan, cached in
// %LOCALAPPDATA%\winuse\app-catalog.json (in memory only inside a test
// binary, which must not write the user's cache).
func NewStoreSource() *StoreSource {
	s := &StoreSource{Scan: ScanInstalled, Signals: ReadChangeSignals}
	if d := os.Getenv("LOCALAPPDATA"); d != "" && !testing.Testing() {
		s.File = filepath.Join(d, "winuse", "app-catalog.json")
	}
	return s
}

func (s *StoreSource) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Apps returns the installed Apps, scanning when the cache is missing,
// stale or its signals changed. Errors mean the catalog is unavailable;
// callers carry on without installed Apps.
func (s *StoreSource) Apps(ctx context.Context) ([]InstalledApp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Scan == nil {
		return nil, nil
	}
	var sig ChangeSignals
	if s.Signals != nil {
		sig = s.Signals()
	}
	if s.cached == nil {
		s.cached = s.load()
	}
	if c := s.cached; c != nil && c.Signals.Same(sig) && s.now().Sub(c.At) < catalogMaxAge {
		return c.Apps, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	apps, err := s.Scan()
	if err != nil {
		return nil, err
	}
	s.cached = &catalogFile{Version: catalogVersion, At: s.now(), Signals: sig, Apps: apps}
	s.save(s.cached)
	return apps, nil
}

func (s *StoreSource) load() *catalogFile {
	if s.File == "" {
		return nil
	}
	data, err := os.ReadFile(s.File)
	if err != nil {
		return nil
	}
	var c catalogFile
	if json.Unmarshal(data, &c) != nil || c.Version != catalogVersion {
		return nil
	}
	return &c
}

func (s *StoreSource) save(c *catalogFile) {
	if s.File == "" {
		return
	}
	data, err := json.Marshal(c)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(s.File), 0o755) != nil {
		return
	}
	tmp := s.File + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, s.File)
	}
}
