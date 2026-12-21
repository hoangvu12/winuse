using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;
using System.Threading;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

static class Program
{
    const string Title = "WV2 Probe";

    const string Html = @"<html><body style='margin:0;font:16px sans-serif'>
<input id=box style='position:absolute;left:40px;top:40px;width:300px;height:30px'>
<button id=btn style='position:absolute;left:40px;top:120px;width:160px;height:50px'>Click</button>
<script>
const send=o=>chrome.webview.postMessage(JSON.stringify(o));
const box=document.getElementById('box'), btn=document.getElementById('btn');
for (const ev of ['mousedown','click','dblclick','contextmenu']) btn.addEventListener(ev, e=>{send({ev, trusted:e.isTrusted, button:e.button, detail:e.detail}); if (ev==='click') setTimeout(()=>box.focus(),0);});
box.addEventListener('keydown', e=>send({ev:'keydown', key:e.key, trusted:e.isTrusted}));
box.addEventListener('input', e=>send({ev:'input', value:box.value, trusted:e.isTrusted}));
addEventListener('focus', ()=>send({ev:'window-focus'}));
addEventListener('blur', ()=>send({ev:'window-blur'}));
onload=()=>{box.focus(); const r=btn.getBoundingClientRect(); send({ev:'ready', dpr:devicePixelRatio, btn:[r.left,r.top,r.width,r.height]});};
</script></body></html>";

    [STAThread]
    static int Main(string[] args)
    {
        if (args.Length == 2 && args[0] == "fixture") return Fixture(args[1]);
        if (args.Length == 4 && args[0] == "drive") return Drive(args[1], args[2], args[3]);
        return 2;
    }

    class ProbeForm : Form
    {
        protected override bool ShowWithoutActivation => true;
    }

    static int Fixture(string log)
    {
        File.WriteAllText(log, "");
        Application.SetHighDpiMode(HighDpiMode.PerMonitorV2);
        var form = new ProbeForm { Text = Title, StartPosition = FormStartPosition.Manual, Left = 120, Top = 120, Width = 900, Height = 600 };
        var view = new WebView2 { Dock = DockStyle.Fill };
        form.Controls.Add(view);
        form.Load += async (_, _) =>
        {
            var env = await CoreWebView2Environment.CreateAsync(null, Path.Combine(Path.GetTempPath(), "winuse-wv2-probe-data"));
            await view.EnsureCoreWebView2Async(env);
            view.CoreWebView2.WebMessageReceived += (_, e) => File.AppendAllText(log, e.TryGetWebMessageAsString() + "\n");
            view.CoreWebView2.NavigateToString(Html);
        };
        Application.Run(form);
        return 0;
    }

    // ---- driver ----

    [StructLayout(LayoutKind.Sequential)] struct POINT { public int X, Y; }
    [StructLayout(LayoutKind.Sequential)] struct RECT { public int L, T, R, B; }
    delegate bool EnumProc(IntPtr h, IntPtr l);

    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern IntPtr FindWindowW(string cls, string name);
    [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr parent, EnumProc f, IntPtr l);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassNameW(IntPtr h, StringBuilder sb, int n);
    [DllImport("user32.dll")] static extern IntPtr GetParent(IntPtr h);
    [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] static extern bool ClientToScreen(IntPtr h, ref POINT p);
    [DllImport("user32.dll")] static extern bool ScreenToClient(IntPtr h, ref POINT p);
    [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] static extern bool GetCursorPos(out POINT p);
    [DllImport("user32.dll")] static extern bool PostMessageW(IntPtr h, uint m, IntPtr w, IntPtr l);
    [DllImport("user32.dll")] static extern IntPtr SendMessageTimeoutW(IntPtr h, uint m, IntPtr w, IntPtr l, uint flags, uint ms, out IntPtr result);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);

    static readonly Stopwatch clock = Stopwatch.StartNew();
    static TextWriter outw;
    static void Say(string s) { var line = $"{clock.ElapsedMilliseconds,6} ms  {s}"; outw.WriteLine(line); outw.Flush(); }

    static string Class(IntPtr h) { var sb = new StringBuilder(256); GetClassNameW(h, sb, 256); return sb.ToString(); }
    static string Describe(IntPtr h) { GetWindowThreadProcessId(h, out var pid); string name = "?"; try { name = Process.GetProcessById((int)pid).ProcessName; } catch { } return $"0x{h.ToInt64():X} {name} [{Class(h)}]"; }

    static bool Send(IntPtr h, uint m, long w, long l)
    {
        const uint SMTO_ABORTIFHUNG = 0x2;
        return SendMessageTimeoutW(h, m, new IntPtr(w), new IntPtr(l), SMTO_ABORTIFHUNG, 500, out _) != IntPtr.Zero;
    }

    static long KeyLParam(int scan, bool up) { long l = 1 | ((long)(scan & 0xFF) << 16); if (up) l |= (1L << 30) | (1L << 31); return l; }
    static long MouseLParam(int x, int y) => (long)(ushort)x | ((long)(ushort)y << 16);

    static List<string> ReadFrom(string log, ref int seen)
    {
        var lines = File.ReadAllLines(log).Where(l => l.Length > 0).ToList();
        var fresh = lines.Skip(seen).ToList();
        seen = lines.Count;
        return fresh;
    }

    static int Drive(string log, string outPath, string onlyClass)
    {
        outw = new StreamWriter(outPath);
        var userFg = GetForegroundWindow();
        GetCursorPos(out var cursor0);
        Say($"user foreground={Describe(userFg)} cursor={cursor0.X},{cursor0.Y}");

        var fgChanges = new List<string>();
        var stop = false;
        var watcher = new Thread(() =>
        {
            var last = GetForegroundWindow();
            while (!Volatile.Read(ref stop))
            {
                var now = GetForegroundWindow();
                if (now != last) { lock (fgChanges) fgChanges.Add($"{clock.ElapsedMilliseconds} ms -> {Describe(now)}"); last = now; }
                Thread.Sleep(2);
            }
        });
        watcher.Start();

        IntPtr top = IntPtr.Zero;
        for (int i = 0; i < 200 && top == IntPtr.Zero; i++) { top = FindWindowW(null, Title); Thread.Sleep(50); }
        if (top == IntPtr.Zero) { Say("no fixture window"); outw.Close(); return 1; }
        JsonElement ready = default;
        int seen = 0;
        for (int i = 0; i < 300; i++)
        {
            var hit = ReadFrom(log, ref seen).Select(l => JsonDocument.Parse(l).RootElement).FirstOrDefault(e => e.GetProperty("ev").GetString() == "ready");
            if (hit.ValueKind != JsonValueKind.Undefined) { ready = hit; break; }
            Thread.Sleep(50);
        }
        if (ready.ValueKind == JsonValueKind.Undefined) { Say("the page never said ready"); outw.Close(); return 1; }
        Say($"page ready: {ready}");
        Say($"after the fixture showed: foreground={Describe(GetForegroundWindow())} (user's: {GetForegroundWindow() == userFg})");
        Thread.Sleep(1500);
        Say($"1.5 s after ready: foreground={Describe(GetForegroundWindow())} (user's: {GetForegroundWindow() == userFg})");
        if (GetForegroundWindow() != userFg)
        {
            bool back = SetForegroundWindow(userFg);
            Thread.Sleep(300);
            Say($"gave the foreground back: {back}; now {Describe(GetForegroundWindow())} (user's: {GetForegroundWindow() == userFg})");
        }
        Say("--- sending starts");

        var all = new List<IntPtr>();
        EnumChildWindows(top, (h, _) => { all.Add(h); return true; }, IntPtr.Zero);
        Say($"top {Describe(top)}");
        foreach (var h in all)
        {
            GetWindowRect(h, out var r);
            Say($"  child {Describe(h)} parent=0x{GetParent(h).ToInt64():X} visible={IsWindowVisible(h)} rect={r.L},{r.T} {r.R - r.L}x{r.B - r.T}");
        }

        var render = all.FirstOrDefault(h => Class(h) == "Chrome_RenderWidgetHostHWND");
        if (render == IntPtr.Zero) { Say("no Chrome_RenderWidgetHostHWND"); outw.Close(); return 1; }
        double dpr = ready.GetProperty("dpr").GetDouble();
        var b = ready.GetProperty("btn").EnumerateArray().Select(v => v.GetDouble()).ToArray();
        var btnScreen = new POINT { X = (int)Math.Round((b[0] + b[2] / 2) * dpr), Y = (int)Math.Round((b[1] + b[3] / 2) * dpr) };
        ClientToScreen(render, ref btnScreen);
        Say($"button centre on screen {btnScreen.X},{btnScreen.Y} (dpr {dpr})");


        var candidates = all.Where(h => Class(h) == onlyClass).ToList();
        char letter = 'a';
        foreach (var target in candidates)
        {
            Say($"=== target {Describe(target)}");
            ReadFrom(log, ref seen);

            if (Environment.GetEnvironmentVariable("PROBE_CLICK_ONLY") != "1") {
            var typed = new[] { letter, (char)(letter + 1) };
            letter += (char)2;
            var okType = Send(target, 0x86, 1, 0) && Send(target, 0x06, 1, 0) && Send(target, 0x07, 0, 0);
            foreach (var ch in typed)
                okType &= Send(target, 0x100, 0xE7, KeyLParam(0, false)) && Send(target, 0x102, ch, KeyLParam(0, false)) && Send(target, 0x101, 0xE7, KeyLParam(0, true));
            okType &= Send(target, 0x08, 0, 0) && Send(target, 0x06, 0, 0) && Send(target, 0x86, 0, 0);
            Thread.Sleep(500);
            Say($"  typing '{new string(typed)}' sent={okType}; page saw: {string.Join(" | ", ReadFrom(log, ref seen))}");
            }

            var p = btnScreen;
            ScreenToClient(target, ref p);
            var lp = MouseLParam(p.X, p.Y);
            bool ok = Send(target, 0x200, 0, lp) && Send(target, 0x201, 1, lp) && Send(target, 0x202, 0, lp) && Send(target, 0x1F, 0, 0);
            Thread.Sleep(500);
            Say($"  click at client {p.X},{p.Y} sent={ok}; page saw: {string.Join(" | ", ReadFrom(log, ref seen))}");

            ok = Send(target, 0x200, 0, lp) && Send(target, 0x204, 2, lp) && Send(target, 0x205, 0, lp);
            Thread.Sleep(500);
            Say($"  right click sent={ok}; page saw: {string.Join(" | ", ReadFrom(log, ref seen))}");
            Send(target, 0x100, 0x1B, KeyLParam(1, false));
            Send(target, 0x101, 0x1B, KeyLParam(1, true));
        }

        Volatile.Write(ref stop, true);
        watcher.Join();
        GetCursorPos(out var cursor1);
        Say($"foreground changes during the drive: {(fgChanges.Count == 0 ? "none" : string.Join("; ", fgChanges))}");
        Say($"end: foreground={Describe(GetForegroundWindow())} user's={GetForegroundWindow() == userFg} cursor moved={cursor1.X != cursor0.X || cursor1.Y != cursor0.Y}");
        PostMessageW(top, 0x10, IntPtr.Zero, IntPtr.Zero);
        outw.Close();
        return 0;
    }
}
