package apps

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

const (
	appPathsKey  = `Software\Microsoft\Windows\CurrentVersion\App Paths`
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall`
	wowUninstall = `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`
	packagesKey  = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
)

// registryPlace is one registry key a source reads.
type registryPlace struct {
	root registry.Key
	path string
}

var (
	appPathsPlaces  = []registryPlace{{registry.CURRENT_USER, appPathsKey}, {registry.LOCAL_MACHINE, appPathsKey}}
	uninstallPlaces = []registryPlace{{registry.CURRENT_USER, uninstallKey}, {registry.LOCAL_MACHINE, uninstallKey}, {registry.LOCAL_MACHINE, wowUninstall}}
)

// AliasDir is the folder of the user's App execution aliases.
func AliasDir() string {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return filepath.Join(d, `Microsoft\WindowsApps`)
	}
	return ""
}

// ReadAliases lists the App execution aliases (the .exe entries of
// AliasDir), each named by its file name without .exe. Read-only.
func ReadAliases() []NamedExe {
	dir := AliasDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []NamedExe
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		out = append(out, NamedExe{Name: trimExt(e.Name()), Exe: filepath.Join(dir, e.Name())})
	}
	return out
}

// ReadAppPaths lists the App Paths entries: each subkey's name without
// .exe and the executable its default value names. Read-only.
func ReadAppPaths() []NamedExe {
	var out []NamedExe
	for _, p := range appPathsPlaces {
		forSubkeys(p, func(name string, k registry.Key) {
			v, _, err := k.GetStringValue("")
			if exe := cleanExePath(v); err == nil && exe != "" {
				out = append(out, NamedExe{Name: trimExt(name), Exe: exe})
			}
		})
	}
	return out
}

// ReadUninstall lists the installed programs' uninstall entries that name
// their App's executable: DisplayName with the .exe its DisplayIcon
// points at. System components and updates are left out. Read-only.
func ReadUninstall() []NamedExe {
	var out []NamedExe
	for _, p := range uninstallPlaces {
		forSubkeys(p, func(_ string, k registry.Key) {
			if v, _, err := k.GetIntegerValue("SystemComponent"); err == nil && v == 1 {
				return
			}
			if _, _, err := k.GetStringValue("ParentKeyName"); err == nil {
				return
			}
			name, _, err := k.GetStringValue("DisplayName")
			if err != nil || name == "" {
				return
			}
			icon, _, _ := k.GetStringValue("DisplayIcon")
			exe := cleanExePath(icon)
			if exe == "" || strings.Contains(strings.ToLower(filepath.Base(exe)), "unins") {
				return
			}
			out = append(out, NamedExe{Name: name, Exe: exe})
		})
	}
	return out
}

// forSubkeys calls f with every readable subkey of p.
func forSubkeys(p registryPlace, f func(name string, k registry.Key)) {
	parent, err := registry.OpenKey(p.root, p.path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer parent.Close()
	names, err := parent.ReadSubKeyNames(-1)
	if err != nil {
		return
	}
	for _, n := range names {
		k, err := registry.OpenKey(parent, n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		f(n, k)
		k.Close()
	}
}

// cleanExePath turns a registry value naming an executable (quoted, with
// environment variables, with an icon index such as ",0") into its path,
// or "" when it names no .exe.
func cleanExePath(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, `"`) {
		if end := strings.Index(v[1:], `"`); end >= 0 {
			v = v[1 : 1+end]
		}
	} else if i := strings.LastIndex(v, ","); i > 0 && !strings.EqualFold(filepath.Ext(v), ".exe") {
		v = v[:i]
	}
	v = expandPercent(v)
	if !isAbsExe(v) {
		return ""
	}
	return v
}

// expandPercent expands %NAME% environment references.
func expandPercent(v string) string {
	for {
		i := strings.Index(v, "%")
		if i < 0 {
			return v
		}
		j := strings.Index(v[i+1:], "%")
		if j < 0 {
			return v
		}
		name := v[i+1 : i+1+j]
		v = v[:i] + os.Getenv(name) + v[i+2+j:]
	}
}

// ChangeSignals are the cheap reads that say the installed Apps may have
// changed: the modification times of the folders and registry keys the
// native sources read.
type ChangeSignals map[string]int64

// ReadChangeSignals reads the change signals now.
func ReadChangeSignals() ChangeSignals {
	sig := ChangeSignals{}
	dirs := append(StartMenuRoots(), AliasDir())
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if fi, err := os.Stat(d); err == nil {
			sig["dir:"+strings.ToLower(d)] = fi.ModTime().UnixNano()
		}
		if subs, err := os.ReadDir(d); err == nil {
			for _, e := range subs {
				if e.IsDir() {
					if fi, err := e.Info(); err == nil {
						sig["dir:"+strings.ToLower(filepath.Join(d, e.Name()))] = fi.ModTime().UnixNano()
					}
				}
			}
		}
	}
	places := append(append([]registryPlace{{registry.CURRENT_USER, packagesKey}}, appPathsPlaces...), uninstallPlaces...)
	for _, p := range places {
		k, err := registry.OpenKey(p.root, p.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if st, err := k.Stat(); err == nil {
			sig["reg:"+rootName(p.root)+`\`+strings.ToLower(p.path)] = st.ModTime().UnixNano()
		}
		k.Close()
	}
	return sig
}

func rootName(k registry.Key) string {
	if k == registry.LOCAL_MACHINE {
		return "hklm"
	}
	return "hkcu"
}

// Same reports whether two signal sets are equal.
func (s ChangeSignals) Same(o ChangeSignals) bool {
	if len(s) != len(o) {
		return false
	}
	for k, v := range s {
		if o[k] != v {
			return false
		}
	}
	return true
}

// ScanInstalled reads every native source and builds the installed Apps.
// Read-only: COM enumeration, directory listings and registry reads.
func ScanInstalled() ([]InstalledApp, error) {
	folder, err := ReadAppsFolder()
	menu, _ := WalkStartMenu()
	apps := Installed(InstalledSources{
		Folder:    folder,
		StartMenu: menu,
		Aliases:   ReadAliases(),
		AppPaths:  ReadAppPaths(),
		Uninstall: ReadUninstall(),
	}, KnownFolderPath)
	if err != nil && len(apps) == 0 {
		return nil, err
	}
	return apps, nil
}

// catalogMaxAge bounds how long a catalog is trusted without a rescan,
// whatever the change signals say.
const catalogMaxAge = 30 * time.Minute
