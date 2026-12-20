package apps

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreSourceRescansWhenSignalsChange(t *testing.T) {
	scans := 0
	sig := ChangeSignals{"dir:start": 1}
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	src := &StoreSource{
		Scan:    func() ([]InstalledApp, error) { scans++; return []InstalledApp{{Name: "A", ID: "a!b"}}, nil },
		Signals: func() ChangeSignals { return sig },
		Now:     func() time.Time { return now },
	}
	for i := 0; i < 3; i++ {
		if apps, err := src.Apps(context.Background()); err != nil || len(apps) != 1 {
			t.Fatalf("call %d: %+v, %v", i, apps, err)
		}
	}
	if scans != 1 {
		t.Fatalf("scanned %d times with unchanged signals, want 1", scans)
	}
	sig = ChangeSignals{"dir:start": 2}
	src.Apps(context.Background())
	if scans != 2 {
		t.Fatalf("scanned %d times after a signal changed, want 2", scans)
	}
	now = now.Add(catalogMaxAge)
	src.Apps(context.Background())
	if scans != 3 {
		t.Fatalf("scanned %d times after the catalog aged out, want 3", scans)
	}
}

func TestStoreSourcePersistsAcrossHelpers(t *testing.T) {
	file := filepath.Join(t.TempDir(), "app-catalog.json")
	sig := func() ChangeSignals { return ChangeSignals{"reg:x": 5} }
	first := &StoreSource{File: file, Signals: sig, Scan: func() ([]InstalledApp, error) {
		return []InstalledApp{{Name: "Paint", ID: "Microsoft.Paint_8wekyb3d8bbwe!App", Kind: IDAppUserModelID}}, nil
	}}
	if _, err := first.Apps(context.Background()); err != nil {
		t.Fatal(err)
	}
	second := &StoreSource{File: file, Signals: sig, Scan: func() ([]InstalledApp, error) {
		t.Fatal("a fresh helper with the same signals must reuse the saved catalog")
		return nil, nil
	}}
	apps, err := second.Apps(context.Background())
	if err != nil || len(apps) != 1 || apps[0].Name != "Paint" || apps[0].Kind != IDAppUserModelID {
		t.Fatalf("loaded %+v, %v", apps, err)
	}
}

func TestStoreSourceRetriesFailure(t *testing.T) {
	calls := 0
	src := &StoreSource{Scan: func() ([]InstalledApp, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("COM unavailable")
		}
		return []InstalledApp{{Name: "A", ID: "a!b"}}, nil
	}}
	if _, err := src.Apps(context.Background()); err == nil {
		t.Fatal("first call must fail")
	}
	if apps, err := src.Apps(context.Background()); err != nil || len(apps) != 1 {
		t.Fatalf("second call: %+v, %v", apps, err)
	}
}
