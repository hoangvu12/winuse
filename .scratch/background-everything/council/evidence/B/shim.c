#include <windows.h>
#include <stdint.h>
#include <string.h>

static volatile LONG g_active = 0;
static HWND g_hwnd = NULL;
static HWND g_capture = NULL;
static int g_sx = 0, g_sy = 0;
static SHORT g_keys[256] = {0};

// Saved originals for win32u IAT entries in user32.dll
typedef BOOL (WINAPI *PFN_GetCursorPos)(LPPOINT);
typedef DWORD (WINAPI *PFN_GetMessagePos)(void);
typedef HWND (WINAPI *PFN_WindowFromPoint)(POINT);
typedef HWND (WINAPI *PFN_SetCapture)(HWND);
typedef BOOL (WINAPI *PFN_ReleaseCapture)(void);
typedef BOOL (WINAPI *PFN_TrackMouseEvent)(LPTRACKMOUSEEVENT);

// For user32 functions that jmp [rip+disp32] to win32u IAT slot,
// patching the IAT slot directly is atomic and zero-trampoline!
static void** resolve_iat_slot(void* fn) {
    unsigned char* p = (unsigned char*)fn;
    // Pattern 1: FF 25 disp32
    if (p[0] == 0xFF && p[1] == 0x25) {
        int32_t disp;
        memcpy(&disp, p + 2, 4);
        return (void**)(p + 6 + disp);
    }
    // Pattern 2: 48 FF 25 disp32
    if (p[0] == 0x48 && p[1] == 0xFF && p[2] == 0x25) {
        int32_t disp;
        memcpy(&disp, p + 3, 4);
        return (void**)(p + 7 + disp);
    }
    // Pattern 3: BA 01 00 00 00 48 FF 25 disp32 (GetCursorPos -> NtUserGetCursorPos(pt, 1))
    return NULL;
}

typedef BOOL (WINAPI *PFN_NtGetCursorPos)(LPPOINT, DWORD);
static PFN_NtGetCursorPos orig_NtGetCursorPos = NULL;
static void** slot_NtGetCursorPos = NULL;

static PFN_GetMessagePos orig_GetMessagePos = NULL;
static void** slot_GetMessagePos = NULL;

static PFN_WindowFromPoint orig_WindowFromPoint = NULL;
static void** slot_WindowFromPoint = NULL;

static PFN_SetCapture orig_SetCapture = NULL;
static void** slot_SetCapture = NULL;

static PFN_ReleaseCapture orig_ReleaseCapture = NULL;
static void** slot_ReleaseCapture = NULL;

static PFN_TrackMouseEvent orig_TrackMouseEvent = NULL;
static void** slot_TrackMouseEvent = NULL;

static BOOL WINAPI hk_NtGetCursorPos(LPPOINT pt, DWORD flag) {
    if (g_active && pt) {
        pt->x = g_sx;
        pt->y = g_sy;
        return TRUE;
    }
    return orig_NtGetCursorPos(pt, flag);
}

static DWORD WINAPI hk_GetMessagePos(void) {
    if (g_active) {
        return (DWORD)(((uint16_t)(int16_t)g_sx) | ((uint32_t)(uint16_t)(int16_t)g_sy << 16));
    }
    return orig_GetMessagePos();
}

static HWND WINAPI hk_WindowFromPoint(POINT pt) {
    if (g_active && g_hwnd) {
        return g_hwnd;
    }
    return orig_WindowFromPoint(pt);
}

static HWND WINAPI hk_SetCapture(HWND h) {
    if (g_active) {
        HWND prev = g_capture;
        g_capture = h;
        return prev;
    }
    return orig_SetCapture(h);
}

static BOOL WINAPI hk_ReleaseCapture(void) {
    if (g_active) {
        g_capture = NULL;
        return TRUE;
    }
    return orig_ReleaseCapture();
}

static BOOL WINAPI hk_TrackMouseEvent(LPTRACKMOUSEEVENT lp) {
    if (g_active) {
        return TRUE;
    }
    return orig_TrackMouseEvent(lp);
}

// Inline hook helper for non-stub user32 functions (save original 14 bytes, toggle when calling orig)
typedef struct {
    void* target;
    unsigned char orig[14];
    int installed;
} InlineHook;

static InlineHook ih_GetFG, ih_GetAct, ih_GetFocus, ih_GetCap, ih_GetKS, ih_GetAKS;

static void write_jmp(void* target, void* dst) {
    DWORD old;
    VirtualProtect(target, 14, PAGE_EXECUTE_READWRITE, &old);
    unsigned char stub[14] = {0xFF, 0x25, 0x00, 0x00, 0x00, 0x00};
    memcpy(stub + 6, &dst, 8);
    memcpy(target, stub, 14);
    VirtualProtect(target, 14, old, &old);
    FlushInstructionCache(GetCurrentProcess(), target, 14);
}

static void restore_bytes(InlineHook* h) {
    DWORD old;
    VirtualProtect(h->target, 14, PAGE_EXECUTE_READWRITE, &old);
    memcpy(h->target, h->orig, 14);
    VirtualProtect(h->target, 14, old, &old);
    FlushInstructionCache(GetCurrentProcess(), h->target, 14);
}

static void install_inline(InlineHook* h, void* target, void* detour) {
    h->target = target;
    memcpy(h->orig, target, 14);
    write_jmp(target, detour);
    h->installed = 1;
}

static HWND WINAPI hk_GetForegroundWindow(void) {
    if (g_active && g_hwnd) return g_hwnd;
    restore_bytes(&ih_GetFG);
    HWND r = ((HWND (WINAPI*)(void))ih_GetFG.target)();
    write_jmp(ih_GetFG.target, hk_GetForegroundWindow);
    return r;
}

static HWND WINAPI hk_GetActiveWindow(void) {
    if (g_active && g_hwnd) return g_hwnd;
    restore_bytes(&ih_GetAct);
    HWND r = ((HWND (WINAPI*)(void))ih_GetAct.target)();
    write_jmp(ih_GetAct.target, hk_GetActiveWindow);
    return r;
}

static HWND WINAPI hk_GetFocus(void) {
    if (g_active && g_hwnd) return g_hwnd;
    restore_bytes(&ih_GetFocus);
    HWND r = ((HWND (WINAPI*)(void))ih_GetFocus.target)();
    write_jmp(ih_GetFocus.target, hk_GetFocus);
    return r;
}

static HWND WINAPI hk_GetCapture(void) {
    if (g_active) return g_capture;
    restore_bytes(&ih_GetCap);
    HWND r = ((HWND (WINAPI*)(void))ih_GetCap.target)();
    write_jmp(ih_GetCap.target, hk_GetCapture);
    return r;
}

static SHORT WINAPI hk_GetKeyState(int vk) {
    if (g_active && vk >= 0 && vk < 256) return g_keys[vk];
    restore_bytes(&ih_GetKS);
    SHORT r = ((SHORT (WINAPI*)(int))ih_GetKS.target)(vk);
    write_jmp(ih_GetKS.target, hk_GetKeyState);
    return r;
}

static SHORT WINAPI hk_GetAsyncKeyState(int vk) {
    if (g_active && vk >= 0 && vk < 256) return g_keys[vk];
    restore_bytes(&ih_GetAKS);
    SHORT r = ((SHORT (WINAPI*)(int))ih_GetAKS.target)(vk);
    write_jmp(ih_GetAKS.target, hk_GetAsyncKeyState);
    return r;
}

typedef HWND (WINAPI *PFN_SetFocus)(HWND);
static PFN_SetFocus orig_SetFocus = NULL;
static void** slot_SetFocus = NULL;
static InlineHook ih_SetFocus;

static HWND WINAPI hk_SetFocus(HWND h) {
    if (g_active) {
        return g_hwnd;
    }
    if (slot_SetFocus && orig_SetFocus) return orig_SetFocus(h);
    restore_bytes(&ih_SetFocus);
    HWND r = ((HWND (WINAPI*)(HWND))ih_SetFocus.target)(h);
    write_jmp(ih_SetFocus.target, hk_SetFocus);
    return r;
}

static void patch_slot(void** slot, void* detour, void** save_orig) {
    if (!slot) return;
    DWORD old;
    VirtualProtect(slot, sizeof(void*), PAGE_READWRITE, &old);
    *save_orig = *slot;
    *slot = detour;
    VirtualProtect(slot, sizeof(void*), old, &old);
}

static void unpatch_slot(void** slot, void* orig) {
    if (!slot || !orig) return;
    DWORD old;
    VirtualProtect(slot, sizeof(void*), PAGE_READWRITE, &old);
    *slot = orig;
    VirtualProtect(slot, sizeof(void*), old, &old);
}

__declspec(dllexport) int WINAPI ShimInstall(void) {
    HMODULE u32 = GetModuleHandleA("user32.dll");
    if (!u32) return 0;

    unsigned char* pGCP = (unsigned char*)GetProcAddress(u32, "GetCursorPos");
    if (pGCP && pGCP[0] == 0xBA && pGCP[5] == 0x48 && pGCP[6] == 0xFF && pGCP[7] == 0x25) {
        int32_t disp;
        memcpy(&disp, pGCP + 8, 4);
        slot_NtGetCursorPos = (void**)(pGCP + 12 + disp);
        patch_slot(slot_NtGetCursorPos, hk_NtGetCursorPos, (void**)&orig_NtGetCursorPos);
    }

    slot_GetMessagePos = resolve_iat_slot(GetProcAddress(u32, "GetMessagePos"));
    patch_slot(slot_GetMessagePos, hk_GetMessagePos, (void**)&orig_GetMessagePos);

    slot_WindowFromPoint = resolve_iat_slot(GetProcAddress(u32, "WindowFromPoint"));
    patch_slot(slot_WindowFromPoint, hk_WindowFromPoint, (void**)&orig_WindowFromPoint);

    slot_SetCapture = resolve_iat_slot(GetProcAddress(u32, "SetCapture"));
    patch_slot(slot_SetCapture, hk_SetCapture, (void**)&orig_SetCapture);

    slot_ReleaseCapture = resolve_iat_slot(GetProcAddress(u32, "ReleaseCapture"));
    patch_slot(slot_ReleaseCapture, hk_ReleaseCapture, (void**)&orig_ReleaseCapture);

    slot_TrackMouseEvent = resolve_iat_slot(GetProcAddress(u32, "TrackMouseEvent"));
    patch_slot(slot_TrackMouseEvent, hk_TrackMouseEvent, (void**)&orig_TrackMouseEvent);

    install_inline(&ih_GetFG, GetProcAddress(u32, "GetForegroundWindow"), hk_GetForegroundWindow);
    install_inline(&ih_GetAct, GetProcAddress(u32, "GetActiveWindow"), hk_GetActiveWindow);
    install_inline(&ih_GetFocus, GetProcAddress(u32, "GetFocus"), hk_GetFocus);
    install_inline(&ih_GetCap, GetProcAddress(u32, "GetCapture"), hk_GetCapture);
    install_inline(&ih_GetKS, GetProcAddress(u32, "GetKeyState"), hk_GetKeyState);
    install_inline(&ih_GetAKS, GetProcAddress(u32, "GetAsyncKeyState"), hk_GetAsyncKeyState);

    void* pSF = GetProcAddress(u32, "SetFocus");
    slot_SetFocus = resolve_iat_slot(pSF);
    if (slot_SetFocus) {
        patch_slot(slot_SetFocus, hk_SetFocus, (void**)&orig_SetFocus);
    } else if (pSF) {
        install_inline(&ih_SetFocus, pSF, hk_SetFocus);
    }

    return (slot_NtGetCursorPos != NULL) ? 1 : 0;
}

__declspec(dllexport) void WINAPI ShimUninstall(void) {
    g_active = 0;
    unpatch_slot(slot_NtGetCursorPos, orig_NtGetCursorPos);
    unpatch_slot(slot_GetMessagePos, orig_GetMessagePos);
    unpatch_slot(slot_WindowFromPoint, orig_WindowFromPoint);
    unpatch_slot(slot_SetCapture, orig_SetCapture);
    unpatch_slot(slot_ReleaseCapture, orig_ReleaseCapture);
    unpatch_slot(slot_TrackMouseEvent, orig_TrackMouseEvent);
    if (ih_GetFG.installed) restore_bytes(&ih_GetFG);
    if (ih_GetAct.installed) restore_bytes(&ih_GetAct);
    if (ih_GetFocus.installed) restore_bytes(&ih_GetFocus);
    if (ih_GetCap.installed) restore_bytes(&ih_GetCap);
    if (ih_GetKS.installed) restore_bytes(&ih_GetKS);
    if (ih_GetAKS.installed) restore_bytes(&ih_GetAKS);
    unpatch_slot(slot_SetFocus, orig_SetFocus);
    if (ih_SetFocus.installed) restore_bytes(&ih_SetFocus);
}

__declspec(dllexport) void WINAPI ShimSetState(int active, HWND hwnd, int sx, int sy) {
    g_hwnd = hwnd;
    g_sx = sx;
    g_sy = sy;
    g_active = active;
}

__declspec(dllexport) void WINAPI ShimSetKey(int vk, int down) {
    if (vk >= 0 && vk < 256) g_keys[vk] = down ? (SHORT)0x8000 : 0;
}
