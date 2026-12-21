using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using WpfButton = System.Windows.Controls.Button;
using WpfWindow = System.Windows.Window;

static class Program
{
    static readonly Stopwatch Clock = Stopwatch.StartNew();
    static readonly List<string> Log = new();
    static void Note(string s) { lock (Log) Log.Add($"{Clock.ElapsedMilliseconds,6} ms  {s}"); }

    [STAThread]
    static int Main(string[] args)
    {
        string outPath = args[0];
        bool pointerStack = args.Length > 1 && args[1] == "wpf-pointer";
        if (pointerStack) AppContext.SetSwitch("Switch.System.Windows.Input.Stylus.EnablePointerSupport", true);
        Note($"mode={(pointerStack ? "WPF WM_POINTER stack" : "WPF default (WISP) stack")} sizeof(POINTER_TYPE_INFO)={Marshal.SizeOf<N.POINTER_TYPE_INFO>()}");

        IntPtr userFg = N.GetForegroundWindow();
        N.GetCursorPos(out var userCursor);
        Note($"user foreground={Describe(userFg)} cursor={userCursor.X},{userCursor.Y} focus={FocusOf()}");

        var fgThread = new Thread(ForegroundWatcher) { IsBackground = true };
        fgThread.Start();

        IntPtr wpfHwnd = IntPtr.Zero, formHwnd = IntPtr.Zero;
        WpfWindow wpfWin = null;
        System.Windows.Forms.Form form = null;
        var wpfReady = new ManualResetEventSlim();
        var formReady = new ManualResetEventSlim();
        WpfButton wpfButton = null;

        var wpfThread = new Thread(() =>
        {
            wpfWin = new WpfWindow
            {
                Title = "winuse pen probe (WPF)", Width = 300, Height = 200, Left = 60, Top = 60,
                WindowStartupLocation = System.Windows.WindowStartupLocation.Manual,
                Topmost = true, ShowActivated = false, ShowInTaskbar = false,
            };
            wpfButton = new WpfButton { Content = "WPF target" };
            wpfButton.MouseEnter += (_, e) => Note($"WPF Button.MouseEnter stylus={e.StylusDevice != null}");
            wpfButton.MouseLeave += (_, _) => Note("WPF Button.MouseLeave");
            wpfButton.PreviewMouseDown += (_, e) => Note($"WPF Button.PreviewMouseDown {e.ChangedButton} stylus={e.StylusDevice != null}");
            wpfButton.Click += (_, _) => Note("WPF Button.Click");
            wpfButton.StylusEnter += (_, e) => Note($"WPF Button.StylusEnter {e.StylusDevice.TabletDevice?.Type}");
            wpfButton.StylusInAirMove += (_, _) => Note("WPF Button.StylusInAirMove");
            wpfButton.StylusDown += (_, e) => Note($"WPF Button.StylusDown {e.StylusDevice.TabletDevice?.Type}");
            wpfButton.TouchDown += (_, _) => Note("WPF Button.TouchDown");
            wpfWin.Activated += (_, _) => Note("WPF Window.Activated");
            wpfWin.Deactivated += (_, _) => Note("WPF Window.Deactivated");
            wpfWin.Content = wpfButton;
            wpfWin.Show();
            wpfHwnd = new System.Windows.Interop.WindowInteropHelper(wpfWin).Handle;
            wpfReady.Set();
            System.Windows.Threading.Dispatcher.Run();
        });
        wpfThread.SetApartmentState(ApartmentState.STA);
        wpfThread.Start();

        var formThread = new Thread(() =>
        {
            form = new NoActivateForm
            {
                Text = "winuse pen probe (WinForms)", StartPosition = System.Windows.Forms.FormStartPosition.Manual,
                Left = 420, Top = 60, Width = 300, Height = 200, TopMost = true, ShowInTaskbar = false,
            };
            var b = new System.Windows.Forms.Button { Text = "WinForms target", Dock = System.Windows.Forms.DockStyle.Fill };
            b.MouseEnter += (_, _) => Note("WinForms Button.MouseEnter");
            b.MouseDown += (_, e) => Note($"WinForms Button.MouseDown {e.Button}");
            b.Click += (_, _) => Note("WinForms Button.Click");
            form.Activated += (_, _) => Note("WinForms Form.Activated");
            form.Deactivate += (_, _) => Note("WinForms Form.Deactivate");
            form.Controls.Add(b);
            form.Shown += (_, _) => { formHwnd = form.Handle; formReady.Set(); };
            System.Windows.Forms.Application.Run(form);
        });
        formThread.SetApartmentState(ApartmentState.STA);
        formThread.Start();

        wpfReady.Wait(); formReady.Wait();
        Thread.Sleep(1200);
        Note($"after showing probe windows: foreground={Describe(N.GetForegroundWindow())} (same as user's: {N.GetForegroundWindow() == userFg})");

        IntPtr pen = N.CreateSyntheticPointerDevice(N.PT_PEN, 1, N.POINTER_FEEDBACK_NONE);
        Note($"CreateSyntheticPointerDevice(PEN) = {pen} err={Marshal.GetLastWin32Error()}");
        IntPtr touch = N.CreateSyntheticPointerDevice(N.PT_TOUCH, 1, N.POINTER_FEEDBACK_NONE);
        Note($"CreateSyntheticPointerDevice(TOUCH) = {touch} err={Marshal.GetLastWin32Error()}");

        foreach (var (name, hwnd) in new[] { ("WPF", wpfHwnd), ("WinForms", formHwnd) })
        {
            N.GetWindowRect(hwnd, out var r);
            var pt = new N.POINT { X = (r.Left + r.Right) / 2, Y = (r.Top + r.Bottom) / 2 + 15 };
            IntPtr hit = N.GetAncestor(N.WindowFromPoint(pt), 2);
            if (hit != hwnd)
            {
                Note($"[{name}] SKIPPED: point {pt.X},{pt.Y} is on {Describe(hit)}, not the probe window");
                continue;
            }
            Note($"[{name}] target point {pt.X},{pt.Y}");

            if (!pointerStack) Phase(name, "pen hover", userFg, () =>
            {
                for (int i = 0; i < 6; i++) { Pen(pen, pt.X + i * 3, pt.Y, N.INRANGE | N.UPDATE, 0); Thread.Sleep(40); }
                Thread.Sleep(300);
                if (name == "WPF") Note($"[WPF] IsMouseOver={wpfButton.Dispatcher.Invoke(() => wpfButton.IsMouseOver)} IsStylusOver={wpfButton.Dispatcher.Invoke(() => wpfButton.IsStylusOver)}");
                Pen(pen, pt.X + 15, pt.Y, N.UPDATE, 0);
            });
            if (!pointerStack) Phase(name, "pen tap", userFg, () =>
            {
                Pen(pen, pt.X, pt.Y, N.INRANGE | N.UPDATE, 0); Thread.Sleep(30);
                Pen(pen, pt.X, pt.Y, N.INRANGE | N.INCONTACT | N.DOWN, 512); Thread.Sleep(60);
                Pen(pen, pt.X, pt.Y, N.INRANGE | N.UP, 0); Thread.Sleep(30);
                Pen(pen, pt.X, pt.Y, N.UPDATE, 0);
            });
            Phase(name, "touch tap", userFg, () =>
            {
                Touch(touch, pt.X, pt.Y, N.INRANGE | N.INCONTACT | N.DOWN); Thread.Sleep(60);
                Touch(touch, pt.X, pt.Y, N.UP);
            });
        }

        N.DestroySyntheticPointerDevice(pen);
        N.DestroySyntheticPointerDevice(touch);
        wpfWin.Dispatcher.Invoke(() => wpfWin.Close());
        wpfWin.Dispatcher.InvokeShutdown();
        form.Invoke(() => form.Close());
        Thread.Sleep(300);
        N.GetCursorPos(out var endCursor);
        Note($"end: foreground={Describe(N.GetForegroundWindow())} user's={N.GetForegroundWindow() == userFg} cursor={endCursor.X},{endCursor.Y} moved={(endCursor.X != userCursor.X || endCursor.Y != userCursor.Y)}");
        lock (Log) File.WriteAllLines(outPath, Log);
        return 0;
    }

    static void Phase(string target, string phase, IntPtr userFg, Action act)
    {
        N.GetCursorPos(out var c0);
        Note($"[{target}] --- {phase} --- foreground is user's: {N.GetForegroundWindow() == userFg}");
        act();
        Thread.Sleep(500);
        IntPtr fg = N.GetForegroundWindow();
        N.GetCursorPos(out var c1);
        Note($"[{target}] {phase} done: foreground={Describe(fg)} user's={fg == userFg} cursorMoved={(c0.X != c1.X || c0.Y != c1.Y)} focus={FocusOf()}");
        if (fg != userFg)
        {
            bool ok = N.SetForegroundWindow(userFg);
            Thread.Sleep(150);
            Note($"[{target}] gave foreground back: SetForegroundWindow={ok} now user's={N.GetForegroundWindow() == userFg}");
        }
    }

    static void Pen(IntPtr dev, int x, int y, uint flags, uint pressure)
    {
        var info = new N.POINTER_TYPE_INFO { type = N.PT_PEN };
        info.penInfo.pointerInfo.pointerType = N.PT_PEN;
        info.penInfo.pointerInfo.pointerFlags = flags;
        info.penInfo.pointerInfo.ptPixelLocation = new N.POINT { X = x, Y = y };
        info.penInfo.penMask = N.PEN_MASK_PRESSURE;
        info.penInfo.pressure = pressure;
        if (!N.InjectSyntheticPointerInput(dev, new[] { info }, 1))
            Note($"pen inject flags=0x{flags:X} FAILED err={Marshal.GetLastWin32Error()}");
    }

    static void Touch(IntPtr dev, int x, int y, uint flags)
    {
        var info = new N.POINTER_TYPE_INFO { type = N.PT_TOUCH };
        info.touchInfo.pointerInfo.pointerType = N.PT_TOUCH;
        info.touchInfo.pointerInfo.pointerFlags = flags;
        info.touchInfo.pointerInfo.ptPixelLocation = new N.POINT { X = x, Y = y };
        info.touchInfo.touchMask = N.TOUCH_MASK_CONTACTAREA;
        info.touchInfo.rcContact = new N.RECT { Left = x - 2, Top = y - 2, Right = x + 2, Bottom = y + 2 };
        if (!N.InjectSyntheticPointerInput(dev, new[] { info }, 1))
            Note($"touch inject flags=0x{flags:X} FAILED err={Marshal.GetLastWin32Error()}");
    }

    static void ForegroundWatcher()
    {
        N.WinEventProc proc = (_, _, hwnd, _, _, _, _) => Note($"EVENT foreground -> {Describe(hwnd)}");
        GC.KeepAlive(proc);
        IntPtr hook = N.SetWinEventHook(3, 3, IntPtr.Zero, proc, 0, 0, 0);
        Note($"foreground watcher hook={hook != IntPtr.Zero}");
        while (N.GetMessage(out var msg, IntPtr.Zero, 0, 0) > 0) { N.TranslateMessage(ref msg); N.DispatchMessage(ref msg); }
        GC.KeepAlive(proc);
    }

    static string FocusOf()
    {
        var gi = new N.GUITHREADINFO { cbSize = Marshal.SizeOf<N.GUITHREADINFO>() };
        return N.GetGUIThreadInfo(0, ref gi) ? $"0x{gi.hwndFocus.ToInt64():X}" : "?";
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
    public const uint PT_TOUCH = 2, PT_PEN = 3, POINTER_FEEDBACK_NONE = 3;
    public const uint INRANGE = 0x2, INCONTACT = 0x4, DOWN = 0x10000, UPDATE = 0x20000, UP = 0x40000;
    public const uint PEN_MASK_PRESSURE = 0x1, TOUCH_MASK_CONTACTAREA = 0x1;

    [StructLayout(LayoutKind.Sequential)] public struct POINT { public int X, Y; }
    [StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left, Top, Right, Bottom; }

    [StructLayout(LayoutKind.Sequential)]
    public struct POINTER_INFO
    {
        public uint pointerType, pointerId, frameId, pointerFlags;
        public IntPtr sourceDevice, hwndTarget;
        public POINT ptPixelLocation, ptHimetricLocation, ptPixelLocationRaw, ptHimetricLocationRaw;
        public uint dwTime, historyCount;
        public int InputData;
        public uint dwKeyStates;
        public ulong PerformanceCount;
        public int ButtonChangeType;
    }

    [StructLayout(LayoutKind.Sequential)]
    public struct POINTER_PEN_INFO
    {
        public POINTER_INFO pointerInfo;
        public uint penFlags, penMask, pressure, rotation;
        public int tiltX, tiltY;
    }

    [StructLayout(LayoutKind.Sequential)]
    public struct POINTER_TOUCH_INFO
    {
        public POINTER_INFO pointerInfo;
        public uint touchFlags, touchMask;
        public RECT rcContact, rcContactRaw;
        public uint orientation, pressure;
    }

    [StructLayout(LayoutKind.Explicit)]
    public struct POINTER_TYPE_INFO
    {
        [FieldOffset(0)] public uint type;
        [FieldOffset(8)] public POINTER_TOUCH_INFO touchInfo;
        [FieldOffset(8)] public POINTER_PEN_INFO penInfo;
    }

    [StructLayout(LayoutKind.Sequential)]
    public struct GUITHREADINFO
    {
        public int cbSize;
        public uint flags;
        public IntPtr hwndActive, hwndFocus, hwndCapture, hwndMenuOwner, hwndMoveSize, hwndCaret;
        public RECT rcCaret;
    }

    [StructLayout(LayoutKind.Sequential)]
    public struct MSG { public IntPtr hwnd; public uint message; public IntPtr wParam, lParam; public uint time; public POINT pt; }

    public delegate void WinEventProc(IntPtr hook, uint evt, IntPtr hwnd, int idObject, int idChild, uint thread, uint time);

    [DllImport("user32.dll", SetLastError = true)] public static extern IntPtr CreateSyntheticPointerDevice(uint type, ulong maxCount, uint mode);
    [DllImport("user32.dll", SetLastError = true)] public static extern bool InjectSyntheticPointerInput(IntPtr device, POINTER_TYPE_INFO[] info, uint count);
    [DllImport("user32.dll")] public static extern void DestroySyntheticPointerDevice(IntPtr device);
    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hwnd);
    [DllImport("user32.dll")] public static extern bool GetCursorPos(out POINT p);
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hwnd, out RECT r);
    [DllImport("user32.dll")] public static extern IntPtr WindowFromPoint(POINT p);
    [DllImport("user32.dll")] public static extern IntPtr GetAncestor(IntPtr hwnd, uint flags);
    [DllImport("user32.dll")] public static extern bool GetGUIThreadInfo(uint thread, ref GUITHREADINFO info);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassName(IntPtr hwnd, StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint pid);
    [DllImport("user32.dll")] public static extern IntPtr SetWinEventHook(uint min, uint max, IntPtr mod, WinEventProc proc, uint pid, uint tid, uint flags);
    [DllImport("user32.dll")] public static extern int GetMessage(out MSG msg, IntPtr hwnd, uint min, uint max);
    [DllImport("user32.dll")] public static extern bool TranslateMessage(ref MSG msg);
    [DllImport("user32.dll")] public static extern IntPtr DispatchMessage(ref MSG msg);
}
