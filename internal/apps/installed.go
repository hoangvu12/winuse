package apps

import (
	"path/filepath"
	"sort"
	"strings"
)

// AppsFolderPrefix opens an Apps-folder item through the shell. A catalog
// ID that starts with it launches that item, whatever its kind.
const AppsFolderPrefix = `shell:AppsFolder\`

// InstalledApp is one installed App the native sources found.
type InstalledApp struct {
	Name      string
	ID        string // the launch identifier, as launch-app takes it
	Kind      IDKind
	TargetExe string // the exe behind it when known
	// Fallback marks a source that only widens what a name can mean (App
	// execution aliases, App Paths, uninstall entries): a name resolves
	// through them only when no Apps-folder, Start-menu, running or recent
	// App matches it. They are not listed.
	Fallback bool
}

// FolderItem is one item of the shell's Apps folder: its display name and
// its parsing name (an AUMID, or a known-folder-relative path).
type FolderItem struct {
	Name    string
	Parsing string
}

// NamedExe is an App name with the executable behind it: an App Paths
// entry, an App execution alias or an uninstall entry.
type NamedExe struct {
	Name string
	Exe  string
}

// InstalledSources are the native catalog inputs, read by the caller.
type InstalledSources struct {
	Folder    []FolderItem
	StartMenu []StartMenuEntry
	Aliases   []NamedExe
	AppPaths  []NamedExe
	Uninstall []NamedExe
}

// Installed builds the installed Apps from the native sources (pure):
// the Apps folder first, each item named by its display name and launched
// by its AUMID, its executable, or through the Apps folder, and given the
// target of the Start-menu shortcut of the same name; then the fallback
// sources. Uninstallers and web links are left out; duplicates collapse.
// knownFolder resolves a known folder's GUID to its path.
func Installed(src InstalledSources, knownFolder func(guid string) string) []InstalledApp {
	menuTarget := map[string]string{}
	for _, m := range src.StartMenu {
		if m.TargetExe != "" {
			menuTarget[strings.ToLower(m.Name)] = m.TargetExe
		}
	}
	var out []InstalledApp
	seen := map[string]bool{}
	add := func(a InstalledApp) {
		if a.Name == "" || a.ID == "" || strings.Contains(strings.ToLower(a.Name), "uninstall") {
			return
		}
		key := strings.ToLower(a.ID)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, a)
	}
	for _, it := range src.Folder {
		if it.Parsing == "" || strings.Contains(it.Parsing, "://") {
			continue
		}
		a := InstalledApp{Name: it.Name, TargetExe: menuTarget[strings.ToLower(it.Name)]}
		switch path := MapKnownFolderPrefix(it.Parsing, knownFolder); {
		case strings.Contains(it.Parsing, "!"):
			a.ID, a.Kind = it.Parsing, IDAppUserModelID
		case isAbsExe(path):
			a.ID, a.Kind, a.TargetExe = path, IDExe, path
		case documentExts[strings.ToLower(filepath.Ext(path))]:
			continue // help, notes and links, not an App
		default:
			a.ID, a.Kind = AppsFolderPrefix+it.Parsing, IDAppUserModelID
		}
		add(a)
	}
	for _, group := range [][]NamedExe{src.Aliases, src.AppPaths, src.Uninstall} {
		for _, e := range group {
			if isAbsExe(e.Exe) {
				add(InstalledApp{Name: e.Name, ID: e.Exe, Kind: IDExe, TargetExe: e.Exe, Fallback: true})
			}
		}
	}
	return out
}

// documentExts are the Apps-folder items that open a document.
var documentExts = map[string]bool{
	".txt": true, ".htm": true, ".html": true, ".chm": true, ".url": true, ".pdf": true,
	".md": true, ".rtf": true, ".doc": true, ".docx": true, ".hlp": true, ".xml": true,
}

func isAbsExe(p string) bool {
	return filepath.IsAbs(p) && strings.EqualFold(filepath.Ext(p), ".exe")
}

// listedInstalled are the installed Apps list-apps may print after the
// running and recent ones: the Apps-folder Apps that no listed App
// already stands for, by name.
func listedInstalled(installed []InstalledApp, listed []App) []App {
	taken := map[string]bool{}
	for _, a := range listed {
		for _, k := range []string{a.Name, a.ID, a.Exe()} {
			if k != "" {
				taken[strings.ToLower(k)] = true
			}
		}
	}
	var out []App
	for _, st := range installed {
		if st.Fallback || taken[strings.ToLower(st.Name)] || taken[strings.ToLower(st.ID)] ||
			st.TargetExe != "" && taken[strings.ToLower(st.TargetExe)] {
			continue
		}
		out = append(out, App{Name: st.Name, ID: st.ID, Kind: st.Kind, TargetExe: st.TargetExe})
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
