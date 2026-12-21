#include <windows.h>
#include <imm.h>
#include <stdio.h>

static int g_ime_comp_got = 0;
static wchar_t g_ime_text[64] = {0};

static LRESULT CALLBACK WndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_IME_COMPOSITION && (lp & GCS_RESULTSTR)) {
        HIMC himc = ImmGetContext(hwnd);
        if (himc) {
            LONG bytes = ImmGetCompositionStringW(himc, GCS_RESULTSTR, g_ime_text, sizeof(g_ime_text) - 2);
            if (bytes > 0) {
                g_ime_text[bytes / 2] = 0;
                g_ime_comp_got = 1;
            }
            ImmReleaseContext(hwnd, himc);
        }
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

int main(void) {
    HWND fgBefore = GetForegroundWindow();
    POINT curBefore; GetCursorPos(&curBefore);

    WNDCLASSW wc = {0};
    wc.lpfnWndProc = WndProc;
    wc.hInstance = GetModuleHandleW(NULL);
    wc.lpszClassName = L"WinuseProbeMaxIme";
    RegisterClassW(&wc);

    // Normal WS_OVERLAPPEDWINDOW, layered near-invisible, shown with SW_SHOWNOACTIVATE (never activates)
    HWND hwnd = CreateWindowExW(WS_EX_LAYERED | WS_EX_NOACTIVATE, wc.lpszClassName, L"probe",
        WS_OVERLAPPEDWINDOW, 100, 100, 300, 200, NULL, NULL, wc.hInstance, NULL);
    SetLayeredWindowAttributes(hwnd, 0, 1, LWA_ALPHA);
    ShowWindow(hwnd, SW_SHOWNOACTIVATE);

    BOOL zoomedBefore = IsZoomed(hwnd);
    // Test: can we maximize without activating using WS_MAXIMIZE + SetWindowPos(SWP_NOACTIVATE)?
    HMONITOR mon = MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST);
    MONITORINFO mi = { sizeof(mi) };
    GetMonitorInfoW(mon, &mi);
    LONG_PTR style = GetWindowLongPtrW(hwnd, GWL_STYLE);
    SetWindowLongPtrW(hwnd, GWL_STYLE, style | WS_MAXIMIZE);
    SetWindowPos(hwnd, NULL,
        mi.rcWork.left, mi.rcWork.top,
        mi.rcWork.right - mi.rcWork.left, mi.rcWork.bottom - mi.rcWork.top,
        SWP_NOACTIVATE | SWP_NOZORDER | SWP_FRAMECHANGED);
    BOOL zoomedAfter = IsZoomed(hwnd);
    HWND fgAfterMax = GetForegroundWindow();

    // Test in-process IME composition on background window
    HIMC himc = ImmGetContext(hwnd);
    BOOL setCompOk = FALSE;
    if (himc) {
        const wchar_t* sample = L"ni";
        setCompOk = ImmSetCompositionStringW(himc, SCS_SETSTR, (LPVOID)sample, 4, NULL, 0);
        ImmReleaseContext(hwnd, himc);
    }

    DestroyWindow(hwnd);
    HWND fgAfter = GetForegroundWindow();
    POINT curAfter; GetCursorPos(&curAfter);

    printf("zoomedBefore=%d zoomedAfter=%d fgAfterMax_same=%d\n",
        zoomedBefore, zoomedAfter, fgBefore == fgAfterMax);
    printf("inProcImmSetCompStr=%d\n", setCompOk);
    printf("fg_unchanged=%d cursor_unchanged=%d\n",
        fgBefore == fgAfter, curBefore.x == curAfter.x && curBefore.y == curAfter.y);
    return 0;
}
