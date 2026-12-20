// Package uia reads accessibility trees through Windows UI Automation from
// Go, with no cgo: raw COM vtable calls (syscall.SyscallN) against the
// UIAutomationClient interfaces.
//
// All UI Automation work happens on one OS-locked, COM-initialised (MTA)
// worker thread, reached through a job queue — never from other goroutines.
// The walk is scoped to a target Window with cache requests (one chunk per
// expanded node), bounded by caps and a time limit, and uses no UIA event
// subscriptions at all (a known cause of Codex's system-wide UIA freezes).
//
// The vtable slot numbers and GUIDs below are facts from the Windows SDK
// 10.0.26100.0 UIAutomationClient.h (verified in the project's research
// notes, uia-go.md §2); the call pattern follows y3owk1n/neru (MIT)'s
// approach — no code was copied.
package uia

import (
	"fmt"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// HRESULT is a Win32 HRESULT; a negative value is a failure.
type HRESULT int32

// Failed reports whether the HRESULT marks a failure.
func (h HRESULT) Failed() bool { return h < 0 }

// String renders the HRESULT as 0x%08x, the style used in winuse errors.
func (h HRESULT) String() string { return fmt.Sprintf("0x%08x", uint32(h)) }

// comPtr is a raw COM interface pointer: it points at the object's vtable
// pointer, in non-Go memory the GC ignores. COM pointers are stored as
// comPtr (never as uintptr) so go vet stays quiet; they are only ever
// dereferenced from the worker thread that owns the apartment.
type comPtr = unsafe.Pointer

// vtable returns the function pointer at slot i of o's vtable.
// IUnknown occupies slots 0 (QueryInterface), 1 (AddRef), 2 (Release).
func vtable(o comPtr, i uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(unsafe.Pointer(o))
	return *(*uintptr)(unsafe.Add(vtbl, i*unsafe.Sizeof(uintptr(0))))
}

// call invokes vtable slot i on COM interface o. args hold the arguments
// after the implicit this pointer. The //go:uintptrescapes pragma keeps
// uintptr(unsafe.Pointer(&out)) arguments alive and un-moved for the
// duration of the syscall (same contract as syscall.Proc.Call; the pattern
// is the one safe way to pass out-params to raw vtable calls).
//
//go:uintptrescapes
func call(o comPtr, i uintptr, args ...uintptr) HRESULT {
	var buf [12]uintptr
	buf[0] = uintptr(o)
	n := copy(buf[1:], args)
	r, _, _ := syscall.SyscallN(vtable(o, i), buf[:1+n]...)
	return HRESULT(int32(r))
}

// release drops one reference on a COM interface (IUnknown::Release).
func release(o comPtr) {
	if o != nil {
		call(o, 2)
	}
}

// addRef takes one reference on a COM interface (IUnknown::AddRef), for
// handing a stored Element to a caller that uses it beyond the store's
// own reference: a newer Window State can install and release the stored
// reference while the caller still holds its own (finding 4).
func addRef(o comPtr) {
	if o != nil {
		call(o, 1)
	}
}

// COM class/interface ids (SDK UIAutomationClient.h). CUIAutomation8 is the
// Win8+ class whose default interface is IUIAutomation2, which carries the
// connection/transaction timeout setters the bounded walk relies on.
var (
	clsidCUIAutomation8 = windows.GUID{Data1: 0xe22ad333, Data2: 0xb25f, Data3: 0x460c, Data4: [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	iidIUIAutomation2   = windows.GUID{Data1: 0x34723aff, Data2: 0x0c9d, Data3: 0x49d0, Data4: [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}
)

// IUIAutomation / IUIAutomation2 vtable slots (verified against SDK
// 10.0.26100.0; see uia-go.md §2). Never call slots 32–41 (event handlers).
const (
	uiaElementFromPoint            = 7  // ElementFromPoint(POINT, **el)
	uiaElementFromHandleBuildCache = 10 // ElementFromHandleBuildCache(hwnd, req, **el)
	uiaGetControlViewWalker        = 14 // get_ControlViewWalker(**walker)
	uiaGetControlViewCondition     = 18 // get_ControlViewCondition(**cond)
	uiaCreateCacheRequest          = 20 // CreateCacheRequest(**req)
	uia2PutAutoSetFocus            = 59 // put_AutoSetFocus(BOOL) [IUIAutomation2]
	uia2PutConnectionTimeout       = 61 // put_ConnectionTimeout(DWORD ms) [IUIAutomation2]
	uia2PutTransactionTimeout      = 63 // put_TransactionTimeout(DWORD ms) [IUIAutomation2]
)

// IUIAutomationElement vtable slots (cached getters are the current ones
// offset by +32).
const (
	elSetFocus               = 3  // SetFocus()
	elBuildUpdatedCache      = 9  // BuildUpdatedCache(req, **fresh)
	elGetCurrentPatternAs    = 14 // GetCurrentPatternAs(patternId, REFIID, **out)
	elGetCachedPropertyValue = 12 // GetCachedPropertyValue(propertyId, *VARIANT)
	elGetCachedChildren      = 19 // GetCachedChildren(**arr)
	elCurrentBoundingRect    = 43 // get_CurrentBoundingRectangle(*RECT)
	elCachedControlType      = 53 // get_CachedControlType(*int32)
	elCachedName             = 55 // get_CachedName(*BSTR)
	elCachedHasKeyboardFocus = 58 // get_CachedHasKeyboardFocus(*BOOL)
	elCachedIsEnabled        = 60 // get_CachedIsEnabled(*BOOL)
	elCachedAutomationId     = 61 // get_CachedAutomationId(*BSTR)
	elCachedClassName        = 62 // get_CachedClassName(*BSTR)
	elCachedHelpText         = 63 // get_CachedHelpText(*BSTR)
	elCachedBoundingRect     = 75 // get_CachedBoundingRectangle(*RECT)
	elGetClickablePoint      = 84 // GetClickablePoint(*POINT, *BOOL)
)

// IUIAutomationCacheRequest and IUIAutomationElementArray vtable slots.
const (
	reqAddProperty              = 3  // AddProperty(propertyId)
	reqPutTreeScope             = 7  // put_TreeScope(scope)
	reqPutTreeFilter            = 9  // put_TreeFilter(condition)
	reqPutAutomationElementMode = 11 // put_AutomationElementMode(mode)
	arrGetLength                = 3  // get_Length(*int32)
	arrGetElement               = 4  // GetElement(index, **el)
)

// IUIAutomationTreeWalker vtable slots (SDK UIAutomationClient.h: the six
// plain navigations at 3-8, their BuildCache forms at 9-14), for reading a
// huge child list one Element at a time (learn-from 08).
const (
	walkerGetFirstChildBuildCache  = 10 // GetFirstChildElementBuildCache(el, req, **first)
	walkerGetNextSiblingBuildCache = 12 // GetNextSiblingElementBuildCache(el, req, **next)
)

// IUIAutomationScrollItemPattern vtable slots and the pattern id used
// with GetCurrentPatternAs (uia-go.md §2).
const (
	scrollItemScrollIntoView = 3 // ScrollIntoView()
	patternScrollItem        = 10017
)

// iidScrollItemPattern is IUIAutomationScrollItemPattern's IID (SDK
// UIAutomationClient.h; uia-go.md §2).
var iidScrollItemPattern = windows.GUID{
	Data1: 0xb488300f, Data2: 0xd015, Data3: 0x4f19,
	Data4: [8]byte{0x9c, 0x29, 0xbb, 0x59, 0x5e, 0x36, 0x45, 0xef},
}

// UIA property ids cached for the tree read (SDK; uia-go.md §3). The
// basic ticket-03 set plus the ticket-07 pattern-availability and
// pattern-state properties (value.go's prop* constants) the rich Window
// State lines and Secondary Actions render from, and the bounds a point
// Action is first matched against (point.go, speed ticket 03).
var treeProperties = []uint32{
	30000, // RuntimeId (an Action checks its Element is still this one, sameelement.go)
	30001, // BoundingRectangle
	30002, // ProcessId
	30003, // ControlType
	30005, // Name
	30008, // HasKeyboardFocus
	30010, // IsEnabled
	30011, // AutomationId
	30012, // ClassName (the root's, for Chromium/Electron detection; ticket 14)
	30013, // HelpText
	30019, // IsPassword (a secret's Value never reaches the Window State; reliability-council 07)

	30028, // IsExpandCollapsePatternAvailable
	30033, // IsRangeValuePatternAvailable
	30034, // IsScrollPatternAvailable
	30036, // IsSelectionItemPatternAvailable
	30041, // IsTogglePatternAvailable
	30043, // IsValuePatternAvailable
	30044, // IsWindowPatternAvailable
	30045, // ValueValue
	30046, // ValueIsReadOnly
	30057, // ScrollHorizontallyScrollable
	30058, // ScrollVerticallyScrollable
	30070, // ExpandCollapseExpandCollapseState
	30079, // SelectionItemIsSelected
	30086, // ToggleToggleState
}

// TreeScope_Element|Children: one cache chunk covers a node and its direct
// (control-view) children. AutomationElementMode_Full keeps the returned
// elements live, so later Actions can use them. A count asks for
// AutomationElementMode_None (cached data only, no live references), and a
// step of a slow list for TreeScope_Element (the child alone).
const (
	treeScopeElement          = 1
	treeScopeElementChildren  = 3
	automationElementModeNone = 0
	automationElementModeFull = 1
)

// The set-position properties a cut slow list's note counts from
// (UIA_PositionInSetPropertyId, UIA_SizeOfSetPropertyId), read live from the
// last child read.
const (
	propPositionInSet = 30152
	propSizeOfSet     = 30153
)

// UIA HRESULTs the walk and the actions treat specially. Signed constants
// are used because the hex values do not fit in a positive int32; tests
// pin the hex values so they cannot be mistyped.
const (
	uiaErrTimeout          = HRESULT(-0x7FECEAFB) // 0x80131505 UIA_E_TIMEOUT: a provider did not answer in time
	uiaErrNoClickablePoint = HRESULT(-0x7FFBFDFE) // 0x80040202 UIA_E_NOCLICKABLEPOINT
	uiaErrElementDisabled  = HRESULT(-0x7FFBFE00) // 0x80040200 UIA_E_ELEMENTNOTENABLED
	uiaErrElementGone      = HRESULT(-0x7FFBFDFF) // 0x80040201 UIA_E_ELEMENTNOTAVAILABLE
	eFail                  = HRESULT(-0x7FFFBFFB) // 0x80004005 E_FAIL: a provider rebuilding its tree answers this for a moment
	eAccessDenied          = HRESULT(-0x7FF8FFFB) // 0x80070005 E_ACCESSDENIED
)

// hrTransient reports whether a failed tree read is worth reading again
// while its Window still exists (reliability-council 04): E_FAIL from a
// provider rebuilding its tree (cua's retry, its issue #1881) and the
// transport errors of a provider connection that dropped. Access denied
// and UIA_E_TIMEOUT stay failures: a second try meets the same wall, or
// spends the budget again.
func hrTransient(hr HRESULT) bool {
	switch uint32(hr) {
	case 0x80004005, // E_FAIL
		0x80010108, // RPC_E_DISCONNECTED
		0x800401FD, // CO_E_OBJNOTCONNECTED
		0x80010105, // RPC_E_SERVERFAULT
		0x800706BA, // RPC_S_SERVER_UNAVAILABLE
		0x800706BE, // RPC_S_CALL_FAILED
		0x800706BF: // RPC_S_CALL_FAILED_DNE
		return true
	}
	return false
}

// hrStale reports whether hr means the Element behind a stored Element
// Index is gone: the documented "stale" HRESULTs (uia-go.md §2 —
// UIA_E_ELEMENTNOTAVAILABLE plus the "target process gone" RPC errors,
// which a disconnected provider also surfaces). It classifies reads, and
// the reads before a write; a failed write itself is stale only on
// UIA_E_ELEMENTNOTAVAILABLE (callErr).
func hrStale(hr HRESULT) bool {
	switch uint32(hr) {
	case 0x80040201, // UIA_E_ELEMENTNOTAVAILABLE
		0x80010108, // RPC_E_DISCONNECTED
		0x800401FD, // CO_E_OBJNOTCONNECTED
		0x80010105: // RPC_E_SERVERFAULT
		return true
	}
	return false
}

var (
	ole32                 = windows.NewLazySystemDLL("ole32.dll")
	oleaut32              = windows.NewLazySystemDLL("oleaut32.dll")
	procCoInitializeEx    = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance  = ole32.NewProc("CoCreateInstance")
	procSysAllocStringLen = oleaut32.NewProc("SysAllocStringLen")
	procSysStringLen      = oleaut32.NewProc("SysStringLen")
	procSysFreeString     = oleaut32.NewProc("SysFreeString")
)

const coinitMultithreaded = 0 // COINIT_MULTITHREADED: the MTA (no message pump)

// coInitializeEx initialises COM (MTA) on the calling thread.
func coInitializeEx() HRESULT {
	r, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	return HRESULT(int32(r))
}

// coUninitialize balances a successful coInitializeEx.
func coUninitialize() {
	windows.CoUninitialize()
}

// coCreateAutomation creates the IUIAutomation2 object.
func coCreateAutomation() (comPtr, HRESULT) {
	var auto comPtr
	r, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation8)),
		0,
		1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidIUIAutomation2)),
		uintptr(unsafe.Pointer(&auto)),
	)
	return auto, HRESULT(int32(r))
}

// bstrToString reads a BSTR as a Go string (BSTRs may contain NULs, so the
// declared length is used, not NUL-scanning). The BSTR stays owned by the
// caller.
func bstrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	n, _, _ := procSysStringLen.Call(uintptr(unsafe.Pointer(p)))
	return string(utf16.Decode(unsafe.Slice(p, n)))
}

// freeBSTR frees a BSTR owned by the caller (a getter's out-param).
func freeBSTR(p *uint16) {
	if p != nil {
		procSysFreeString.Call(uintptr(unsafe.Pointer(p)))
	}
}
