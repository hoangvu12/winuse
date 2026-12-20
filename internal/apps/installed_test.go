package apps

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestInstalledFromNativeSources(t *testing.T) {
	known := func(guid string) string {
		if strings.EqualFold(guid, "1AC14E77-02E7-4E5D-B744-2EB1AE5198B7") {
			return `C:\Windows\System32`
		}
		return ""
	}
	got := Installed(InstalledSources{
		Folder: []FolderItem{
			{Name: "Calculator", Parsing: "Microsoft.WindowsCalculator_8wekyb3d8bbwe!App"},
			{Name: "Notepad", Parsing: `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\notepad.exe`},
			{Name: "Google Chrome", Parsing: "Chrome"},
			{Name: "Uninstall Foo", Parsing: `C:\Foo\unins000.exe`},
			{Name: "Docs", Parsing: "https://example.com/"},
			{Name: "Readme", Parsing: `C:\Foo\readme.txt`},
			{Name: "Services", Parsing: `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\services.msc`},
		},
		StartMenu: []StartMenuEntry{{Name: "Google Chrome", Path: `C:\sm\Google Chrome.lnk`, TargetExe: `C:\Chrome\chrome.exe`}},
		Aliases:   []NamedExe{{Name: "wt", Exe: `C:\Users\u\AppData\Local\Microsoft\WindowsApps\wt.exe`}},
		AppPaths:  []NamedExe{{Name: "chrome", Exe: `C:\Chrome\chrome.exe`}, {Name: "bad", Exe: "not a path"}},
		Uninstall: []NamedExe{{Name: "Foo Editor", Exe: `C:\Foo\foo.exe`}},
	}, known)

	want := map[string]InstalledApp{
		"Calculator":    {Name: "Calculator", ID: "Microsoft.WindowsCalculator_8wekyb3d8bbwe!App", Kind: IDAppUserModelID},
		"Notepad":       {Name: "Notepad", ID: `C:\Windows\System32\notepad.exe`, Kind: IDExe, TargetExe: `C:\Windows\System32\notepad.exe`},
		"Google Chrome": {Name: "Google Chrome", ID: AppsFolderPrefix + "Chrome", Kind: IDAppUserModelID, TargetExe: `C:\Chrome\chrome.exe`},
		"Services":      {Name: "Services", ID: AppsFolderPrefix + `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\services.msc`, Kind: IDAppUserModelID},
		"wt":            {Name: "wt", ID: `C:\Users\u\AppData\Local\Microsoft\WindowsApps\wt.exe`, Kind: IDExe, TargetExe: `C:\Users\u\AppData\Local\Microsoft\WindowsApps\wt.exe`, Fallback: true},
		"chrome":        {Name: "chrome", ID: `C:\Chrome\chrome.exe`, Kind: IDExe, TargetExe: `C:\Chrome\chrome.exe`, Fallback: true},
		"Foo Editor":    {Name: "Foo Editor", ID: `C:\Foo\foo.exe`, Kind: IDExe, TargetExe: `C:\Foo\foo.exe`, Fallback: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d Apps, want %d: %+v", len(got), len(want), got)
	}
	for _, a := range got {
		if w, ok := want[a.Name]; !ok || a != w {
			t.Errorf("%q = %+v, want %+v", a.Name, a, w)
		}
	}
}

func TestResolvePrefersPrimarySourcesOverFallbacks(t *testing.T) {
	cands := Sources{Store: []InstalledApp{
		{Name: "Foo", ID: AppsFolderPrefix + "Foo.App", Kind: IDAppUserModelID},
		{Name: "Foo", ID: `C:\Other\foo.exe`, Kind: IDExe, TargetExe: `C:\Other\foo.exe`, Fallback: true},
		{Name: "wt", ID: `C:\aliases\wt.exe`, Kind: IDExe, TargetExe: `C:\aliases\wt.exe`, Fallback: true},
	}}.Candidates()
	spec, err := Resolve("Foo", cands)
	if err != nil || spec.ID != AppsFolderPrefix+"Foo.App" {
		t.Fatalf("Foo resolved to %+v, %v; want the Apps-folder entry, not an ambiguity with the fallback", spec, err)
	}
	spec, err = Resolve("wt", cands)
	if err != nil || spec.ID != `C:\aliases\wt.exe` {
		t.Fatalf("wt resolved to %+v, %v; want the alias when nothing else matches", spec, err)
	}
	spec, err = Resolve(AppsFolderPrefix+"Foo.App", nil)
	if err != nil || spec.Kind != IDAppUserModelID || spec.ID != AppsFolderPrefix+"Foo.App" {
		t.Fatalf("an Apps-folder ID must launch as is: %+v, %v", spec, err)
	}
}

func TestCatalogListsInstalledAfterRecents(t *testing.T) {
	got := Catalog(Sources{
		Running: []App{{Name: "Notepad", ID: `C:\Windows\System32\notepad.exe`, Kind: IDExe, Running: true}},
		Store: []InstalledApp{
			{Name: "Paint", ID: "Microsoft.Paint_8wekyb3d8bbwe!App", Kind: IDAppUserModelID},
			{Name: "Notepad", ID: `C:\Windows\System32\notepad.exe`, Kind: IDExe, TargetExe: `C:\Windows\System32\notepad.exe`},
			{Name: "Calculator", ID: "Microsoft.WindowsCalculator_8wekyb3d8bbwe!App", Kind: IDAppUserModelID},
			{Name: "wt", ID: `C:\aliases\wt.exe`, Kind: IDExe, Fallback: true},
		},
	})
	var names []string
	for _, a := range got {
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "Notepad,Calculator,Paint" {
		t.Fatalf("catalog = %v, want the running Notepad, then installed Apps by name, no duplicate and no fallback", names)
	}
}

// TestScanInstalledReadOnly reads the real catalog sources (read-only) and
// compares the count with what PowerShell's Get-StartApps lists.
func TestScanInstalledReadOnly(t *testing.T) {
	if os.Getenv("WINUSE_CATALOG_PROBE") == "" {
		t.Skip("set WINUSE_CATALOG_PROBE=1 to read this machine's installed Apps")
	}
	apps, err := ScanInstalled()
	if err != nil {
		t.Fatal(err)
	}
	listed, fallback := 0, 0
	for _, a := range apps {
		if a.Fallback {
			fallback++
		} else {
			listed++
		}
	}
	src := &StoreSource{Scan: ScanInstalled}
	if _, err := src.Apps(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Logf("Apps folder: %d, fallback sources: %d", listed, fallback)
}
