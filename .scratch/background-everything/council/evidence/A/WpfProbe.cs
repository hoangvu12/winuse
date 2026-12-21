using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Interop;
using System.Windows.Threading;

public static class WpfProbe {
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern IntPtr SetCapture(IntPtr h);
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern IntPtr GetCapture();
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern bool ReleaseCapture();
    static List<string> log = new List<string>();
    static Stopwatch sw = Stopwatch.StartNew();
    static void L(string s) { log.Add(string.Format("{0,6} ms  {1}", sw.ElapsedMilliseconds, s)); }
    static void Pump(int ms) {
        var frame = new DispatcherFrame();
        var t = new DispatcherTimer(TimeSpan.FromMilliseconds(ms), DispatcherPriority.Background, (s, e) => { frame.Continue = false; ((DispatcherTimer)s).Stop(); }, Dispatcher.CurrentDispatcher);
        Dispatcher.PushFrame(frame);
    }
    public static string Run() {
        IntPtr fg0 = Native.GetForegroundWindow();
        var w = new Window { Left = -20000, Top = -20000, Width = 300, Height = 200, ShowActivated = false, ShowInTaskbar = false, WindowStyle = WindowStyle.ToolWindow };
        var b = new Button { Content = "probe", Width = 100, Height = 40, HorizontalAlignment = HorizontalAlignment.Left, VerticalAlignment = VerticalAlignment.Top };
        b.MouseEnter += (s, e) => L("MouseEnter");
        b.MouseLeave += (s, e) => L("MouseLeave");
        b.MouseMove += (s, e) => L("MouseMove at " + e.GetPosition(b));
        w.Content = b;
        w.Show(); Pump(400);
        IntPtr hwnd = new WindowInteropHelper(w).Handle;
        L("IsActive=" + w.IsActive);

        L("phase 1: posted WM_MOUSEMOVE, no filter");
        Native.PostMessage(hwnd, Native.WM_MOUSEMOVE, IntPtr.Zero, Native.MakeLParam(20, 20));
        Pump(1000);
        L("phase 1 end: IsMouseOver=" + b.IsMouseOver);

        L("phase 2: WM_MOUSELEAVE swallowed by WH_GETMESSAGE thread hook");
        Native.InstallLeaveFilter();
        Native.PostMessage(hwnd, Native.WM_MOUSEMOVE, IntPtr.Zero, Native.MakeLParam(22, 22));
        Pump(1000);
        L("phase 2 end: IsMouseOver=" + b.IsMouseOver + " leaves swallowed=" + Native.Swallowed);
        L("phase 3: same, plus in-process SetCapture(hwnd) so WPF's GetCapture gate passes");
        SetCapture(hwnd);
        L("GetCapture==hwnd: " + (GetCapture() == hwnd));
        Native.PostMessage(hwnd, Native.WM_MOUSEMOVE, IntPtr.Zero, Native.MakeLParam(24, 24));
        Pump(300);
        ReleaseCapture();
        Native.PostMessage(hwnd, Native.WM_MOUSEMOVE, IntPtr.Zero, Native.MakeLParam(26, 26));
        Pump(700);
        L("phase 3 end: IsMouseOver=" + b.IsMouseOver + " leaves swallowed=" + Native.Swallowed);
        Native.RemoveLeaveFilter();

        IntPtr fg1 = Native.GetForegroundWindow();
        L("foreground unchanged=" + (fg0 == fg1) + " foreground is probe=" + (fg1 == hwnd));
        w.Close();
        return string.Join("\n", log.ToArray());
    }
}
