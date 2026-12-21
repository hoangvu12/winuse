using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Reflection;

public static class Native {
    public const int WM_MOUSEMOVE = 0x0200, WM_MOUSELEAVE = 0x02A3, WM_MOUSEHOVER = 0x02A1, WM_NULL = 0, WH_GETMESSAGE = 3;
    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, int m, IntPtr w, IntPtr l);
    [DllImport("user32.dll")] public static extern bool GetCursorPos(out POINT p);
    [DllImport("user32.dll")] public static extern IntPtr SetWindowsHookEx(int id, HookProc p, IntPtr mod, uint tid);
    [DllImport("user32.dll")] public static extern bool UnhookWindowsHookEx(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr CallNextHookEx(IntPtr h, int c, IntPtr w, IntPtr l);
    [DllImport("kernel32.dll")] public static extern uint GetCurrentThreadId();
    [StructLayout(LayoutKind.Sequential)] public struct POINT { public int X, Y; }
    [StructLayout(LayoutKind.Sequential)] public struct MSG { public IntPtr hwnd; public int message; public IntPtr wParam, lParam; public uint time; public POINT pt; }
    public delegate IntPtr HookProc(int code, IntPtr w, IntPtr l);
    public static IntPtr MakeLParam(int x, int y) { return (IntPtr)((y << 16) | (x & 0xFFFF)); }

    static IntPtr hook = IntPtr.Zero;
    static HookProc keep;
    public static int Swallowed = 0;
    public static void InstallLeaveFilter() {
        keep = (c, w, l) => {
            if (c >= 0) {
                MSG m = (MSG)Marshal.PtrToStructure(l, typeof(MSG));
                if (m.message == WM_MOUSELEAVE) { m.message = WM_NULL; Marshal.StructureToPtr(m, l, false); Swallowed++; }
            }
            return CallNextHookEx(hook, c, w, l);
        };
        hook = SetWindowsHookEx(WH_GETMESSAGE, keep, IntPtr.Zero, GetCurrentThreadId());
    }
    public static void RemoveLeaveFilter() { if (hook != IntPtr.Zero) UnhookWindowsHookEx(hook); hook = IntPtr.Zero; }
}

public class ProbeForm : System.Windows.Forms.Form {
    protected override bool ShowWithoutActivation { get { return true; } }
    protected override System.Windows.Forms.CreateParams CreateParams {
        get { var cp = base.CreateParams; cp.ExStyle |= 0x08000000 | 0x00000080; return cp; } // WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW
    }
}

public static class WinFormsProbe {
    static List<string> log = new List<string>();
    static Stopwatch sw = Stopwatch.StartNew();
    static void L(string s) { log.Add(string.Format("{0,6} ms  {1}", sw.ElapsedMilliseconds, s)); }
    static void Pump(int ms) { var t = Stopwatch.StartNew(); while (t.ElapsedMilliseconds < ms) { System.Windows.Forms.Application.DoEvents(); System.Threading.Thread.Sleep(5); } }
    static bool MouseIsOver(System.Windows.Forms.Control b) {
        var p = typeof(System.Windows.Forms.ButtonBase).GetProperty("MouseIsOver", BindingFlags.Instance | BindingFlags.NonPublic);
        return (bool)p.GetValue(b, null);
    }
    public static string Run() {
        IntPtr fg0 = Native.GetForegroundWindow();
        var f = new ProbeForm();
        f.StartPosition = System.Windows.Forms.FormStartPosition.Manual;
        f.Location = new System.Drawing.Point(-20000, -20000);
        f.Size = new System.Drawing.Size(300, 200);
        var b = new System.Windows.Forms.Button(); b.Text = "probe"; b.Location = new System.Drawing.Point(10, 10); b.Size = new System.Drawing.Size(100, 40);
        b.MouseEnter += (s, e) => L("MouseEnter"); b.MouseLeave += (s, e) => L("MouseLeave"); b.MouseHover += (s, e) => L("MouseHover");
        f.Controls.Add(b);
        f.Show(); Pump(300);
        Native.POINT cp; Native.GetCursorPos(out cp);
        L("real cursor at " + cp.X + "," + cp.Y + " (window at -20000,-20000)");

        L("phase 1: posted WM_MOUSEMOVE, no filter");
        Native.PostMessage(b.Handle, Native.WM_MOUSEMOVE, IntPtr.Zero, Native.MakeLParam(20, 20));
        Pump(1000);
        L("phase 1 end: MouseIsOver=" + MouseIsOver(b));

        L("phase 2: WH_GETMESSAGE thread hook swallows WM_MOUSELEAVE, posted WM_MOUSEMOVE then WM_MOUSEHOVER");
        Native.InstallLeaveFilter();
        Native.PostMessage(b.Handle, Native.WM_MOUSEMOVE, IntPtr.Zero, Native.MakeLParam(20, 20));
        Pump(300);
        Native.PostMessage(b.Handle, Native.WM_MOUSEHOVER, IntPtr.Zero, Native.MakeLParam(20, 20));
        Pump(1000);
        L("phase 2 end: MouseIsOver=" + MouseIsOver(b) + " leaves swallowed=" + Native.Swallowed);
        Native.RemoveLeaveFilter();

        IntPtr fg1 = Native.GetForegroundWindow();
        L("foreground unchanged=" + (fg0 == fg1) + " foreground is probe=" + (fg1 == f.Handle));
        f.Close(); f.Dispose();
        return string.Join("\n", log.ToArray());
    }
}
