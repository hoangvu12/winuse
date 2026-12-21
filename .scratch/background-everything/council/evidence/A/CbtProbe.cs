using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Threading;

public static class CbtProbe {
    [DllImport("user32.dll", SetLastError = true)] static extern IntPtr CreateDesktop(string name, IntPtr dev, IntPtr mode, int flags, uint access, IntPtr sa);
    [DllImport("user32.dll")] static extern bool CloseDesktop(IntPtr d);
    [DllImport("user32.dll", SetLastError = true)] static extern bool SetThreadDesktop(IntPtr d);
    [DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode)] static extern IntPtr CreateWindowEx(int ex, string cls, string title, uint style, int x, int y, int w, int h, IntPtr parent, IntPtr menu, IntPtr inst, IntPtr p);
    [DllImport("user32.dll")] static extern bool DestroyWindow(IntPtr h);
    [DllImport("user32.dll")] static extern bool ShowWindow(IntPtr h, int cmd);
    [DllImport("user32.dll")] static extern bool IsZoomed(IntPtr h);
    [DllImport("user32.dll")] static extern IntPtr GetActiveWindow();
    [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] static extern IntPtr SetWindowsHookEx(int id, Native.HookProc p, IntPtr mod, uint tid);
    [DllImport("user32.dll")] static extern bool UnhookWindowsHookEx(IntPtr h);
    [DllImport("user32.dll")] static extern IntPtr CallNextHookEx(IntPtr h, int c, IntPtr w, IntPtr l);
    [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();

    const int WH_CBT = 5, HCBT_ACTIVATE = 5, SW_SHOWNOACTIVATE = 4, SW_MAXIMIZE = 3;
    const uint WS_OVERLAPPEDWINDOW = 0x00CF0000, GENERIC_ALL = 0x10000000;

    public static string Run() {
        var log = new List<string>();
        IntPtr userFg0 = GetForegroundWindow();
        var t = new Thread(() => {
            IntPtr desk = CreateDesktop("winuse-member-probe", IntPtr.Zero, IntPtr.Zero, 0, GENERIC_ALL, IntPtr.Zero);
            if (desk == IntPtr.Zero || !SetThreadDesktop(desk)) { log.Add("desktop setup failed " + Marshal.GetLastWin32Error()); return; }
            IntPtr b = CreateWindowEx(0, "STATIC", "probe-b", WS_OVERLAPPEDWINDOW, 0, 0, 200, 100, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero);
            IntPtr a = CreateWindowEx(0, "STATIC", "probe-a", WS_OVERLAPPEDWINDOW, 0, 0, 200, 100, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero);
            ShowWindow(b, SW_SHOWNOACTIVATE); ShowWindow(a, SW_SHOWNOACTIVATE);
            log.Add("start: active is a=" + (GetActiveWindow() == a) + " b=" + (GetActiveWindow() == b));

            int blocked = 0; IntPtr hook = IntPtr.Zero;
            Native.HookProc proc = (c, w, l) => {
                if (c == HCBT_ACTIVATE && w == b) { blocked++; return (IntPtr)1; }
                return CallNextHookEx(hook, c, w, l);
            };
            hook = SetWindowsHookEx(WH_CBT, proc, IntPtr.Zero, GetCurrentThreadId());
            ShowWindow(b, SW_MAXIMIZE);
            log.Add("b with CBT block: zoomed=" + IsZoomed(b) + " active=" + (GetActiveWindow() == b) + " activations blocked=" + blocked);
            UnhookWindowsHookEx(hook);
            GC.KeepAlive(proc);

            ShowWindow(a, SW_MAXIMIZE);
            log.Add("a without hook: zoomed=" + IsZoomed(a) + " active=" + (GetActiveWindow() == a));
            DestroyWindow(a); DestroyWindow(b);
            CloseDesktop(desk);
        });
        t.Start(); t.Join();
        log.Add("user foreground unchanged=" + (GetForegroundWindow() == userFg0));
        return string.Join("\n", log.ToArray());
    }
}
