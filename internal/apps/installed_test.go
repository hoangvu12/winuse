package apps

import (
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

func TestResolveNotepadSeenByEverySource(t *testing.T) {
	const aumid = "Microsoft.WindowsNotepad_8wekyb3d8bbwe!App"
	versioned := func(v string) string {
		return `C:\Program Files\WindowsApps\Microsoft.WindowsNotepad_` + v + `_x64__8wekyb3d8bbwe\Notepad\Notepad.exe`
	}
	s := Sources{
		Recent: []App{
			{Name: "Notepad", ID: aumid, Kind: IDAppUserModelID},
			{Name: "Notepad", ID: versioned("11.2510.14.0"), Kind: IDExe},
			{Name: "Notepad", ID: versioned("11.2604.5.0"), Kind: IDExe},
			{Name: "Notepad", ID: `C:\WINDOWS\system32\NOTEPAD.EXE`, Kind: IDExe},
		},
		Store: []InstalledApp{
			{Name: "Notepad", ID: aumid, Kind: IDAppUserModelID},
			{Name: "notepad", ID: `C:\Users\u\AppData\Local\Microsoft\WindowsApps\notepad.exe`, Kind: IDExe, Fallback: true},
		},
	}
	spec, err := Resolve("Notepad", s.Candidates())
	if err != nil || spec.ID != aumid {
		t.Fatalf("Notepad resolved to %+v, %v; want the installed App %s", spec, err, aumid)
	}

	s.Running = []App{{Name: "Notepad", ID: versioned("11.2609.11.0"), Kind: IDExe, Running: true}}
	spec, err = Resolve("Notepad", s.Candidates())
	if err != nil || spec.ID != aumid || !strings.EqualFold(spec.TargetExe, versioned("11.2609.11.0")) {
		t.Fatalf("a running Notepad resolved to %+v, %v; want its AUMID recognizing the running exe", spec, err)
	}

	s.Running, s.Store = nil, nil
	_, err = Resolve("Notepad", s.Candidates())
	want := `app identifier "Notepad" is ambiguous; use the identifier shown by winuse list-apps; matches: Notepad (` + aumid + `), Notepad (C:\WINDOWS\system32\NOTEPAD.EXE)`
	if err == nil || err.Error() != want {
		t.Fatalf("from history alone:\n got %v\nwant %s", err, want)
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
