$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName PresentationFramework
Add-Type -AssemblyName PresentationCore
Add-Type -AssemblyName WindowsBase

$reg = Get-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System' -Name EnableSecureUIAPaths, EnableUIADesktopToggle, EnableLUA -ErrorAction SilentlyContinue
Write-Output "=== UAC Policy ==="
Write-Output "EnableLUA=$($reg.EnableLUA) EnableSecureUIAPaths=$($reg.EnableSecureUIAPaths) EnableUIADesktopToggle=$($reg.EnableUIADesktopToggle)"

Add-Type @"
using System;
using System.Runtime.InteropServices;

public static class NativeProbe {
    [StructLayout(LayoutKind.Sequential)]
    public struct POINT { public int X; public int Y; }

    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern bool GetCursorPos(out POINT pt);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);
    [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr GetProp(IntPtr hWnd, string lpString);
    [DllImport("dwmapi.dll")] public static extern int DwmSetWindowAttribute(IntPtr hwnd, uint dwAttribute, ref int pvAttribute, int cbAttribute);
    [DllImport("imm32.dll")] public static extern IntPtr ImmGetContext(IntPtr hWnd);
    [DllImport("imm32.dll")] public static extern bool ImmReleaseContext(IntPtr hWnd, IntPtr hIMC);
}
"@

# 1. Start a tiny background child process (hidden Win32 window with WS_EX_NOACTIVATE) to test cross-process DWMWA_CLOAK and ImmGetContext
$childScript = Join-Path $PSScriptRoot "child_win.ps1"
@'
Add-Type -AssemblyName PresentationFramework
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class ChildNative {
    [DllImport("dwmapi.dll")] public static extern int DwmSetWindowAttribute(IntPtr hwnd, uint dwAttribute, ref int pvAttribute, int cbAttribute);
    [DllImport("imm32.dll")] public static extern IntPtr ImmGetContext(IntPtr hWnd);
    [DllImport("imm32.dll")] public static extern bool ImmReleaseContext(IntPtr hWnd, IntPtr hIMC);
}
"@
$w = New-Object System.Windows.Window
$w.Title = "winuse-probe-child"
$w.Width = 200; $w.Height = 150
$w.Left = 50; $w.Top = 50
$w.ShowActivated = $false
$w.ShowInTaskbar = $false
$w.Opacity = 0.01
$w.Show()
$hwnd = (New-Object System.Windows.Interop.WindowInteropHelper($w)).Handle
$himc = [ChildNative]::ImmGetContext($hwnd)
$inProcImmOk = ($himc -ne [IntPtr]::Zero)
if ($inProcImmOk) { [ChildNative]::ImmReleaseContext($hwnd, $himc) | Out-Null }
$cloak = 1
$hrInProc = [ChildNative]::DwmSetWindowAttribute($hwnd, 13, [ref]$cloak, 4)
$cloak = 0
[ChildNative]::DwmSetWindowAttribute($hwnd, 13, [ref]$cloak, 4) | Out-Null
$outFile = Join-Path $PSScriptRoot "child_info.txt"
"$($hwnd.ToInt64())|$inProcImmOk|0x$($hrInProc.ToString('X8'))" | Set-Content $outFile
$stopFile = Join-Path $PSScriptRoot "child_stop.txt"
$deadline = [DateTime]::UtcNow.AddSeconds(10)
while (-not (Test-Path $stopFile) -and [DateTime]::UtcNow -lt $deadline) {
    [System.Windows.Threading.Dispatcher]::CurrentDispatcher.Invoke([Action]{}, [System.Windows.Threading.DispatcherPriority]::Background)
    Start-Sleep -Milliseconds 50
}
$w.Close()
'@ | Set-Content $childScript

$infoFile = Join-Path $PSScriptRoot "child_info.txt"
$stopFile = Join-Path $PSScriptRoot "child_stop.txt"
Remove-Item $infoFile, $stopFile -ErrorAction SilentlyContinue

$fgBefore = [NativeProbe]::GetForegroundWindow()
$curBefore = New-Object NativeProbe+POINT
[NativeProbe]::GetCursorPos([ref]$curBefore) | Out-Null

$child = Start-Process powershell.exe -ArgumentList "-NoProfile -STA -File `"$childScript`"" -WindowStyle Hidden -PassThru
try {
    $deadline = [DateTime]::UtcNow.AddSeconds(8)
    while (-not (Test-Path $infoFile) -and [DateTime]::UtcNow -lt $deadline) { Start-Sleep -Milliseconds 50 }
    $parts = (Get-Content $infoFile).Split('|')
    $childHwnd = [IntPtr]([int64]$parts[0])
    Write-Output "=== Cross-process vs In-process ==="
    Write-Output "childHwnd=$($childHwnd.ToInt64()) inProcImmGetContext=$($parts[1]) inProcDwmCloakHR=$($parts[2])"
    $cloak = 1
    $hrCross = [NativeProbe]::DwmSetWindowAttribute($childHwnd, 13, [ref]$cloak, 4)
    $crossImm = [NativeProbe]::ImmGetContext($childHwnd)
    Write-Output "crossProcDwmCloakHR=0x$($hrCross.ToString('X8')) crossProcImmGetContext=$($crossImm -ne [IntPtr]::Zero)"
} finally {
    "stop" | Set-Content $stopFile
    if (-not $child.WaitForExit(3000)) { $child.Kill() }
    Remove-Item $infoFile, $stopFile -ErrorAction SilentlyContinue
}

# 2. Local background WPF window (ShowActivated = false) to measure out-of-process-equivalent WM_* messages
$events = New-Object System.Collections.Generic.List[string]
$win = New-Object System.Windows.Window
$win.Title = "winuse-probe-wpf"
$win.Width = 400; $win.Height = 300
$win.Left = 80; $win.Top = 80
$win.ShowActivated = $false
$win.ShowInTaskbar = $false
$win.Opacity = 0.01
$win.AllowDrop = $true

$grid = New-Object System.Windows.Controls.Grid
$btn = New-Object System.Windows.Controls.Button
$btn.Content = "TargetBtn"
$btn.Width = 200; $btn.Height = 80
$btn.HorizontalAlignment = "Left"; $btn.VerticalAlignment = "Top"
$btn.Margin = New-Object System.Windows.Thickness(20, 20, 0, 0)

$cm = New-Object System.Windows.Controls.ContextMenu
$mi = New-Object System.Windows.Controls.MenuItem; $mi.Header = "CtxItem1"
$cm.Items.Add($mi) | Out-Null
$cm.Add_Opened({ $events.Add("ContextMenu.Opened") })
$btn.ContextMenu = $cm

$btn.Add_MouseEnter({ $events.Add("Btn.MouseEnter IsMouseOver=$($btn.IsMouseOver)") })
$btn.Add_MouseMove({ $events.Add("Btn.MouseMove") })
$btn.Add_MouseLeftButtonDown({ param($s,$e) $events.Add("Btn.LDown ClickCount=$($e.ClickCount)") })
$btn.Add_MouseRightButtonDown({ $events.Add("Btn.RDown") })
$btn.Add_MouseRightButtonUp({ $events.Add("Btn.RUp") })
$btn.Add_MouseDown({ param($s,$e) if ($e.ChangedButton -eq 'Middle') { $events.Add("Btn.MDown") } })
$btn.Add_ContextMenuOpening({ $events.Add("Btn.ContextMenuOpening") })

$tb = New-Object System.Windows.Controls.TextBox
$tb.Width = 200; $tb.Height = 40
$tb.HorizontalAlignment = "Left"; $tb.VerticalAlignment = "Top"
$tb.Margin = New-Object System.Windows.Thickness(20, 120, 0, 0)
$tb.Add_TextChanged({ $events.Add("TB.TextChanged='$($tb.Text)'") })

$grid.Children.Add($btn) | Out-Null
$grid.Children.Add($tb) | Out-Null
$win.Content = $grid
$win.Show()

function Pump {
    $frame = New-Object System.Windows.Threading.DispatcherFrame
    $win.Dispatcher.BeginInvoke([System.Windows.Threading.DispatcherPriority]::Background, [Action]{ $frame.Continue = $false }) | Out-Null
    [System.Windows.Threading.Dispatcher]::PushFrame($frame)
}
Pump

$hwnd = (New-Object System.Windows.Interop.WindowInteropHelper($win)).Handle
$oleProp = [NativeProbe]::GetProp($hwnd, "OleDropTargetInterface")
Write-Output "=== WPF Window Props ==="
Write-Output "OleDropTargetInterface=$($oleProp.ToInt64() -ne 0) (ptr=0x$($oleProp.ToInt64().ToString('X')))"

# Client coord inside button: (80, 60) -> pack lParam
$lp = [IntPtr]((60 -shl 16) -bor 80)

$WM_MOUSEMOVE    = 0x0200
$WM_LBUTTONDOWN  = 0x0201
$WM_LBUTTONUP    = 0x0202
$WM_LBUTTONDBLCLK= 0x0203
$WM_RBUTTONDOWN  = 0x0204
$WM_RBUTTONUP    = 0x0205
$WM_MBUTTONDOWN  = 0x0207
$WM_MBUTTONUP    = 0x0208
$WM_CONTEXTMENU  = 0x007B
$WM_CHAR         = 0x0102

Write-Output "=== Background WPF raw WM_* (no activation, no hooks) ==="
$events.Clear()
[NativeProbe]::PostMessage($hwnd, $WM_MOUSEMOVE, [IntPtr]::Zero, $lp) | Out-Null
Start-Sleep -Milliseconds 80; Pump
Write-Output "After WM_MOUSEMOVE: [$($events -join ', ')] IsMouseOver=$($btn.IsMouseOver)"

$events.Clear()
[NativeProbe]::PostMessage($hwnd, $WM_LBUTTONDOWN, [IntPtr]1, $lp) | Out-Null
[NativeProbe]::PostMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lp) | Out-Null
[NativeProbe]::PostMessage($hwnd, $WM_LBUTTONDBLCLK, [IntPtr]1, $lp) | Out-Null
[NativeProbe]::PostMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lp) | Out-Null
Start-Sleep -Milliseconds 80; Pump
Write-Output "After LDown/Up/DblClk/Up: [$($events -join ', ')]"

$events.Clear()
[NativeProbe]::PostMessage($hwnd, $WM_RBUTTONDOWN, [IntPtr]2, $lp) | Out-Null
[NativeProbe]::PostMessage($hwnd, $WM_RBUTTONUP, [IntPtr]0, $lp) | Out-Null
Start-Sleep -Milliseconds 80; Pump
Write-Output "After RDown/RUp: [$($events -join ', ')] CtxIsOpen=$($cm.IsOpen)"

$events.Clear()
[NativeProbe]::PostMessage($hwnd, $WM_CONTEXTMENU, $hwnd, [IntPtr](-1)) | Out-Null
Start-Sleep -Milliseconds 80; Pump
Write-Output "After WM_CONTEXTMENU(-1): [$($events -join ', ')] CtxIsOpen=$($cm.IsOpen)"

$events.Clear()
[NativeProbe]::PostMessage($hwnd, $WM_MBUTTONDOWN, [IntPtr]0x10, $lp) | Out-Null
[NativeProbe]::PostMessage($hwnd, $WM_MBUTTONUP, [IntPtr]0, $lp) | Out-Null
Start-Sleep -Milliseconds 80; Pump
Write-Output "After MDown/MUp: [$($events -join ', ')]"

$win.Close()

$fgAfter = [NativeProbe]::GetForegroundWindow()
$curAfter = New-Object NativeProbe+POINT
[NativeProbe]::GetCursorPos([ref]$curAfter) | Out-Null
Write-Output "=== Safety Check ==="
Write-Output "fg_unchanged=$($fgBefore -eq $fgAfter) cursor_unchanged=$(($curBefore.X -eq $curAfter.X) -and ($curBefore.Y -eq $curAfter.Y))"
