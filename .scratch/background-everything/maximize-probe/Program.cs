using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;

static class Program
{
    const string WpfTitle = "winuse max probe (WPF)";
    const string FormTitle = "winuse max probe (WinForms)";
    static readonly Stopwatch Clock = Stopwatch.StartNew();
    static readonly List<string> Log = new();
    static void Note(string s) { lock (Log) Log.Add($"{DateTime.Now:HH:mm:ss.fff}  {s}"); }
    static void Flush(string path) { lock (Log) File.WriteAllLines(path, Log); }

    [STAThread]
    static int Main(string[] args)
    {
        if (args[0] == "watch") return Watch(args[1], int.Parse(args[2]));
        return args[0] == "fixture" ? Fixture(args[1]) : Drive(args[1]);
    }

    static int Watch(string logPath, int seconds)
    {
        Note($"watching; foreground={Describe(N.GetForegroundWindow())}");
        N.WinEventProc proc = (_, _, hwnd, _, _, _, _) => Note($"EVENT foreground -> {Describe(hwnd)}");
        N.SetWinEventHook(3, 3, IntPtr.Zero, proc, 0, 0, 0);
        var until = DateTime.Now.AddSeconds(seconds);
        while (DateTime.Now < until)
        {
            while (N.PeekMessage(out var m, IntPtr.Zero, 0, 0, 1)) { N.TranslateMessage(ref m); N.DispatchMessage(ref m); }
            Thread.Sleep(10);
        }
        GC.KeepAlive(proc);
        Note($"done; foreground={Describe(N.GetForegroundWindow())}");
        Flush(logPath);
        return 0;
    }

    static int Fixture(string logPath)
    {
        var wpfThread = new Thread(() =>
        {
            var w = new System.Windows.Window
            {
                Title = WpfTitle, Width = 360, Height = 240, Left = 120, Top = 420, ShowActivated = false,
                WindowStartupLocation = System.Windows.WindowStartupLocation.Manual,
                Content = new System.Windows.Controls.TextBlock { Text = "WPF fixture" },
            };
            w.StateChanged += (_, _) => Note($"WPF Window.WindowState={w.WindowState}");
            w.Activated += (_, _) => Note("WPF Window.Activated");
            w.Show();
            System.Windows.Threading.Dispatcher.Run();
        });
        wpfThread.SetApartmentState(ApartmentState.STA);
        wpfThread.IsBackground = true;
        wpfThread.Start();

        var form = new NoActivateForm { Text = FormTitle, StartPosition = System.Windows.Forms.FormStartPosition.Manual, Left = 520, Top = 420, Width = 360, Height = 240 };
        form.Resize += (_, _) => Note($"WinForms Form.WindowState={form.WindowState}");
        form.Activated += (_, _) => Note("WinForms Form.Activated");
        var t = new System.Windows.Forms.Timer { Interval = 200 };
        var started = DateTime.Now;
        t.Tick += (_, _) =>
        {
            if (File.Exists(logPath + ".quit") || (DateTime.Now - started).TotalSeconds > 120) { Flush(logPath); form.Close(); }
        };
        t.Start();
        System.Windows.Forms.Application.Run(form);
        return 0;
    }

    static int Drive(string logPath)
    {
        IntPtr userFg = N.GetForegroundWindow();
        Note($"user foreground={Describe(userFg)}");
        int fgEvents = 0;
        var watcher = new Thread(() =>
        {
            N.WinEventProc proc = (_, _, hwnd, _, _, _, _) => { Interlocked.Increment(ref fgEvents); Note($"EVENT foreground -> {Describe(hwnd)}"); };
            N.SetWinEventHook(3, 3, IntPtr.Zero, proc, 0, 0, 0);
            while (N.GetMessage(out var m, IntPtr.Zero, 0, 0) > 0) { N.TranslateMessage(ref m); N.DispatchMessage(ref m); }
            GC.KeepAlive(proc);
        }) { IsBackground = true };
        watcher.Start();

        var targets = new List<(string, IntPtr)>();
        if (Environment.GetCommandLineArgs().Length > 3)
        {
            foreach (var a in Environment.GetCommandLineArgs()[3..])
            {
                var h = new IntPtr(Convert.ToInt64(a, a.StartsWith("0x") ? 16 : 10));
                targets.Add((Describe(h), h));
            }
        }
        else
        {
            IntPtr wpf = Find(WpfTitle), form = Find(FormTitle);
            Note($"fixtures: WPF={wpf:X} WinForms={form:X}");
            if (wpf == IntPtr.Zero || form == IntPtr.Zero) { Flush(logPath); return 1; }
            targets.Add(("WPF", wpf));
            targets.Add(("WinForms", form));
        }
        Thread.Sleep(500);

        var methods = new (string, Action<IntPtr>)[]
        {
            ("M3 style maximize, then SetWindowPlacement(SW_SHOWNA) with the normal rect moved +40,+40", h => StyleMaximizeKeepingNormal(h, 40)),
            ("M3b style maximize, then SetWindowPlacement(SW_SHOWNA) with the normal rect as it was", h => StyleMaximizeKeepingNormal(h, 0)),
        };

        foreach (var (name, h) in targets)
        {
            foreach (var (mname, act) in methods)
            {
                var before = State(h);
                int ev0 = fgEvents;
                Note($"[{name}] {mname}");
                Note($"[{name}]   before: {before}");
                act(h);
                Thread.Sleep(700);
                Note($"[{name}]   after:  {State(h)}  fgEvents={fgEvents - ev0} userFg={N.GetForegroundWindow() == userFg}");
                ev0 = fgEvents;
                N.ShowWindowAsync(h, 4);
                Thread.Sleep(600);
                Note($"[{name}]   winuse restore-window (ShowWindowAsync SW_SHOWNOACTIVATE): {State(h)}  fgEvents={fgEvents - ev0} sameRectAsBefore={Rect(h) == before.Split(' ')[1]}");
                if (N.GetForegroundWindow() != userFg) { N.SetForegroundWindow(userFg); Thread.Sleep(150); Note($"[{name}]   gave foreground back: userFg={N.GetForegroundWindow() == userFg}"); }
                Thread.Sleep(300);
            }
        }
        Note($"end: user foreground kept={N.GetForegroundWindow() == userFg}");
        Flush(logPath);
        return 0;
    }

    static void MinRestoreToMax(IntPtr h)
    {
        var p = new N.WINDOWPLACEMENT { length = Marshal.SizeOf<N.WINDOWPLACEMENT>() };
        N.GetWindowPlacement(h, ref p);
        p.flags |= 2;
        p.showCmd = 7;
        N.SetWindowPlacement(h, ref p);
        for (int i = 0; i < 50 && !N.IsIconic(h); i++) Thread.Sleep(10);
    }

    static void StyleMaximize(IntPtr h)
    {
        var mon = N.MonitorFromWindow(h, 2);
        var mi = new N.MONITORINFO { cbSize = Marshal.SizeOf<N.MONITORINFO>() };
        N.GetMonitorInfo(mon, ref mi);
        long style = N.GetWindowLongPtr(h, -16).ToInt64();
        N.SetWindowLongPtr(h, -16, new IntPtr(style | 0x01000000));
        var w = mi.rcWork;
        N.SetWindowPos(h, IntPtr.Zero, w.Left, w.Top, w.Right - w.Left, w.Bottom - w.Top, 0x0010 | 0x0004 | 0x0020);
    }

    static void StyleMaximizeKeepingNormal(IntPtr h, int shift)
    {
        var p = new N.WINDOWPLACEMENT { length = Marshal.SizeOf<N.WINDOWPLACEMENT>() };
        N.GetWindowPlacement(h, ref p);
        StyleMaximize(h);
        Note($"    after the style maximize: {State(h)}");
        p.showCmd = 8;
        p.rcNormalPosition.Left += shift; p.rcNormalPosition.Right += shift;
        p.rcNormalPosition.Top += shift; p.rcNormalPosition.Bottom += shift;
        Note($"    SetWindowPlacement(SW_SHOWNA, normal={p.rcNormalPosition.Left},{p.rcNormalPosition.Top},{p.rcNormalPosition.Right},{p.rcNormalPosition.Bottom}) = {N.SetWindowPlacement(h, ref p)}");
    }

    static string Rect(IntPtr h) { N.GetWindowRect(h, out var r); return $"{r.Left},{r.Top},{r.Right},{r.Bottom}"; }

    static string State(IntPtr h)
    {
        var mon = N.MonitorFromWindow(h, 2);
        var mi = new N.MONITORINFO { cbSize = Marshal.SizeOf<N.MONITORINFO>() };
        N.GetMonitorInfo(mon, ref mi);
        var p = new N.WINDOWPLACEMENT { length = Marshal.SizeOf<N.WINDOWPLACEMENT>() };
        N.GetWindowPlacement(h, ref p);
        var w = mi.rcWork;
        return $"rect {Rect(h)} zoomed={N.IsZoomed(h)} iconic={N.IsIconic(h)} showCmd={p.showCmd} normal={p.rcNormalPosition.Left},{p.rcNormalPosition.Top},{p.rcNormalPosition.Right},{p.rcNormalPosition.Bottom} work={w.Left},{w.Top},{w.Right},{w.Bottom}";
    }

    static IntPtr Find(string title)
    {
        for (int i = 0; i < 100; i++) { var h = N.FindWindow(null, title); if (h != IntPtr.Zero) return h; Thread.Sleep(100); }
        return IntPtr.Zero;
    }

    static string Describe(IntPtr hwnd)
    {
        var sb = new StringBuilder(256);
        N.GetClassName(hwnd, sb, sb.Capacity);
        N.GetWindowThreadProcessId(hwnd, out uint pid);
        string proc;
        try { proc = Process.GetProcessById((int)pid).ProcessName; } catch { proc = "?"; }
        return $"0x{hwnd.ToInt64():X} {proc} [{sb}]";
    }
}

class NoActivateForm : System.Windows.Forms.Form
{
    protected override bool ShowWithoutActivation => true;
}

static class N
{
    [StructLayout(LayoutKind.Sequential)] public struct POINT { public int X, Y; }
    [StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left, Top, Right, Bottom; }
    [StructLayout(LayoutKind.Sequential)] public struct WINDOWPLACEMENT { public int length, flags, showCmd; public POINT ptMin, ptMax; public RECT rcNormalPosition; }
    [StructLayout(LayoutKind.Sequential)] public struct MONITORINFO { public int cbSize; public RECT rcMonitor, rcWork; public uint dwFlags; }
    [StructLayout(LayoutKind.Sequential)] public struct MSG { public IntPtr hwnd; public uint message; public IntPtr wParam, lParam; public uint time; public POINT pt; }
    public delegate void WinEventProc(IntPtr hook, uint evt, IntPtr hwnd, int idObject, int idChild, uint thread, uint time);

    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindow(string cls, string title);
    [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int cmd);
    [DllImport("user32.dll")] public static extern bool ShowWindowAsync(IntPtr h, int cmd);
    [DllImport("user32.dll")] public static extern bool GetWindowPlacement(IntPtr h, ref WINDOWPLACEMENT p);
    [DllImport("user32.dll")] public static extern bool SetWindowPlacement(IntPtr h, ref WINDOWPLACEMENT p);
    [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr h);
    [DllImport("user32.dll")] public static extern bool IsZoomed(IntPtr h);
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern IntPtr MonitorFromWindow(IntPtr h, uint flags);
    [DllImport("user32.dll")] public static extern bool GetMonitorInfo(IntPtr mon, ref MONITORINFO mi);
    [DllImport("user32.dll")] public static extern IntPtr GetWindowLongPtr(IntPtr h, int idx);
    [DllImport("user32.dll")] public static extern IntPtr SetWindowLongPtr(IntPtr h, int idx, IntPtr v);
    [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassName(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll")] public static extern IntPtr SetWinEventHook(uint min, uint max, IntPtr mod, WinEventProc proc, uint pid, uint tid, uint flags);
    [DllImport("user32.dll")] public static extern int GetMessage(out MSG m, IntPtr h, uint min, uint max);
    [DllImport("user32.dll")] public static extern bool PeekMessage(out MSG m, IntPtr h, uint min, uint max, uint remove);
    [DllImport("user32.dll")] public static extern bool TranslateMessage(ref MSG m);
    [DllImport("user32.dll")] public static extern IntPtr DispatchMessage(ref MSG m);
}
