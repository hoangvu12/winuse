package apps

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	folderIDAppsFolder = windows.GUID{Data1: 0x1e87508d, Data2: 0x89c2, Data3: 0x42f0, Data4: [8]byte{0x8a, 0x7e, 0x64, 0x5a, 0x0f, 0x50, 0xca, 0x58}}
	iidIShellItem      = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
	bhidEnumItems      = windows.GUID{Data1: 0x94f60519, Data2: 0x2850, Data3: 0x4924, Data4: [8]byte{0xaa, 0x5a, 0xd1, 0x5e, 0x84, 0x86, 0x80, 0x39}}
	iidIEnumShellItems = windows.GUID{Data1: 0x70629033, Data2: 0xe363, Data3: 0x4a28, Data4: [8]byte{0xa5, 0x67, 0x0d, 0xb7, 0x80, 0x06, 0xe6, 0xd7}}

	procSHGetKnownFolderItem = shell32.NewProc("SHGetKnownFolderItem")
)

const (
	shellItemBindToHandler  = 3
	shellItemGetDisplayName = 5
	enumShellItemsNext      = 3

	sigdnNormalDisplay         = 0
	sigdnParentRelativeParsing = 0x80018001

	maxFolderItems = 5000
)

// comCall invokes vtable slot i of COM object o.
func comCall(o unsafe.Pointer, i uintptr, args ...uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(o)
	fn := *(*uintptr)(unsafe.Add(vtbl, i*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(o)}, args...)...)
	return r
}

func comRelease(o unsafe.Pointer) {
	if o != nil {
		comCall(o, 2)
	}
}

// ReadAppsFolder lists the shell's Apps folder (shell:AppsFolder): every
// App the Start menu's All list shows, packaged or not, with its display
// and parsing names. Read-only. COM runs on its own locked OS thread.
func ReadAppsFolder() ([]FolderItem, error) {
	var items []FolderItem
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if ierr := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); ierr == nil {
			defer windows.CoUninitialize()
		}
		items, err = readAppsFolder()
	}()
	<-done
	return items, err
}

func readAppsFolder() ([]FolderItem, error) {
	var folder unsafe.Pointer
	if hr, _, _ := procSHGetKnownFolderItem.Call(uintptr(unsafe.Pointer(&folderIDAppsFolder)), 0, 0,
		uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&folder))); int32(hr) < 0 || folder == nil {
		return nil, fmt.Errorf("opening the Apps folder failed (HRESULT 0x%08X)", uint32(hr))
	}
	defer comRelease(folder)
	var enum unsafe.Pointer
	if hr := comCall(folder, shellItemBindToHandler, 0, uintptr(unsafe.Pointer(&bhidEnumItems)),
		uintptr(unsafe.Pointer(&iidIEnumShellItems)), uintptr(unsafe.Pointer(&enum))); int32(hr) < 0 || enum == nil {
		return nil, fmt.Errorf("enumerating the Apps folder failed (HRESULT 0x%08X)", uint32(hr))
	}
	defer comRelease(enum)
	var out []FolderItem
	for len(out) < maxFolderItems {
		var item unsafe.Pointer
		var fetched uint32
		hr := comCall(enum, enumShellItemsNext, 1, uintptr(unsafe.Pointer(&item)), uintptr(unsafe.Pointer(&fetched)))
		if int32(hr) < 0 {
			return out, fmt.Errorf("reading the Apps folder failed (HRESULT 0x%08X)", uint32(hr))
		}
		if hr != 0 || fetched == 0 || item == nil {
			break // S_FALSE: the end
		}
		name, _ := displayName(item, sigdnNormalDisplay)
		parsing, _ := displayName(item, sigdnParentRelativeParsing)
		comRelease(item)
		out = append(out, FolderItem{Name: name, Parsing: parsing})
	}
	return out, nil
}

var errNoName = errors.New("no display name")

func displayName(item unsafe.Pointer, sigdn uint32) (string, error) {
	var p *uint16
	if hr := comCall(item, shellItemGetDisplayName, uintptr(sigdn), uintptr(unsafe.Pointer(&p))); int32(hr) < 0 || p == nil {
		return "", errNoName
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p), nil
}
