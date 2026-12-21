$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName PresentationFramework
Add-Type -AssemblyName PresentationCore
Add-Type -AssemblyName WindowsBase

$dllPath = Join-Path $PSScriptRoot "shim.dll"

Add-Type @"
using System;
using System.Runtime.InteropServices;

public static class ShimNative {
    [StructLayout(LayoutKind.Sequential)]
    public struct POINT { public int X; public int Y; }

    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern bool GetCursorPos(out POINT pt);
    [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr hWnd, ref POINT pt);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);
    [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);

    [DllImport(@"C:\Users\ADMIN\AppData\Local\Temp\winuse-bg-council\member\shim.dll")]
    public static extern int ShimInstall();
    [DllImport(@"C:\Users\ADMIN\AppData\Local\Temp\winuse-bg-council\member\shim.dll")]
    public static extern void ShimUninstall();
    [DllImport(@"C:\Users\ADMIN\AppData\Local\Temp\winuse-bg-council\member\shim.dll")]
    public static extern void ShimSetState(int active, IntPtr hwnd, int sx, int sy);
    [DllImport(@"C:\Users\ADMIN\AppData\Local\Temp\winuse-bg-council\member\shim.dll")]
    public static extern void ShimSetKey(int vk, int down);
}
"@

$fgBefore = [ShimNative]::GetForegroundWindow()
$curBefore = New-Object ShimNative+POINT
[ShimNative]::GetCursorPos([ref]$curBefore) | Out-Null

$events = New-Object System.Collections.Generic.List[string]
$win = New-Object System.Windows.Window
$win.Title = "winuse-probe-wpf-shim"
$win.Width = 400; $win.Height = 300
$win.Left = 80; $win.Top = 80
$win.ShowActivated = $false
$win.ShowInTaskbar = $false
$win.Opacity = 0.01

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

$btn.Add_MouseEnter({ $events.Add("Btn.MouseEnter") })
$btn.Add_MouseMove({ $events.Add("Btn.MouseMove") })
$btn.Add_MouseLeftButtonDown({ param($s,$e) $events.Add("Btn.LDown(cnt=$($e.ClickCount))") })
$btn.Add_MouseRightButtonDown({ $events.Add("Btn.RDown") })
$btn.Add_MouseRightButtonUp({ $events.Add("Btn.RUp") })
$btn.Add_MouseDown({ param($s,$e) if ($e.ChangedButton -eq 'Middle') { $events.Add("Btn.MDown") } })
$btn.Add_ContextMenuOpening({ $events.Add("Btn.ContextMenuOpening") })

$tb = New-Object System.Windows.Controls.TextBox
$tb.Width = 200; $tb.Height = 40
$tb.HorizontalAlignment = "Left"; $tb.VerticalAlignment = "Top"
$tb.Margin = New-Object System.Windows.Thickness(20, 120, 0, 0)
$tb.Add_TextChanged({ $events.Add("TB.Text='$($tb.Text)'") })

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

$ptBtn = New-Object ShimNative+POINT; $ptBtn.X = 80; $ptBtn.Y = 60
[ShimNative]::ClientToScreen($hwnd, [ref]$ptBtn) | Out-Null
$lpBtn = [IntPtr]((60 -shl 16) -bor 80)

$ptTB = New-Object ShimNative+POINT; $ptTB.X = 80; $ptTB.Y = 140
[ShimNative]::ClientToScreen($hwnd, [ref]$ptTB) | Out-Null
$lpTB = [IntPtr]((140 -shl 16) -bor 80)

$WM_ACTIVATE     = 0x0006
$WM_SETFOCUS     = 0x0007
$WM_KILLFOCUS    = 0x0008
$WM_NCACTIVATE   = 0x0086
$WM_MOUSEMOVE    = 0x0200
$WM_LBUTTONDOWN  = 0x0201
$WM_LBUTTONUP    = 0x0202
$WM_LBUTTONDBLCLK= 0x0203
$WM_RBUTTONDOWN  = 0x0204
$WM_RBUTTONUP    = 0x0205
$WM_MBUTTONDOWN  = 0x0207
$WM_MBUTTONUP    = 0x0208
$WM_KEYDOWN      = 0x0100
$WM_KEYUP        = 0x0101
$WM_CHAR         = 0x0102

$ok = [ShimNative]::ShimInstall()
Write-Output "ShimInstall=$ok"
try {
    [ShimNative]::ShimSetState(1, $hwnd, $ptBtn.X, $ptBtn.Y)

    # 1. Hover
    $events.Clear()
    [ShimNative]::SendMessage($hwnd, $WM_MOUSEMOVE, [IntPtr]::Zero, $lpBtn) | Out-Null
    Pump
    Write-Output "1. Hover: [$($events -join ', ')] IsMouseOver=$($btn.IsMouseOver)"

    # 2. Double-click
    $events.Clear()
    [ShimNative]::ShimSetKey(0x01, 1)
    [ShimNative]::SendMessage($hwnd, $WM_LBUTTONDOWN, [IntPtr]1, $lpBtn) | Out-Null
    [ShimNative]::ShimSetKey(0x01, 0)
    [ShimNative]::SendMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lpBtn) | Out-Null
    [ShimNative]::ShimSetKey(0x01, 1)
    [ShimNative]::SendMessage($hwnd, $WM_LBUTTONDBLCLK, [IntPtr]1, $lpBtn) | Out-Null
    [ShimNative]::ShimSetKey(0x01, 0)
    [ShimNative]::SendMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lpBtn) | Out-Null
    Pump
    Write-Output "2. DoubleClick: [$($events -join ', ')]"

    # 3. Middle-click
    $events.Clear()
    [ShimNative]::ShimSetKey(0x04, 1)
    [ShimNative]::SendMessage($hwnd, $WM_MBUTTONDOWN, [IntPtr]0x10, $lpBtn) | Out-Null
    [ShimNative]::ShimSetKey(0x04, 0)
    [ShimNative]::SendMessage($hwnd, $WM_MBUTTONUP, [IntPtr]0, $lpBtn) | Out-Null
    Pump
    Write-Output "3. MiddleClick: [$($events -join ', ')]"

    # 4. Right-click + ContextMenu (with synthetic activation pair inside shim)
    $events.Clear()
    [ShimNative]::SendMessage($hwnd, $WM_NCACTIVATE, [IntPtr]1, [IntPtr]::Zero) | Out-Null
    [ShimNative]::SendMessage($hwnd, $WM_ACTIVATE, [IntPtr]1, [IntPtr]::Zero) | Out-Null
    [ShimNative]::SendMessage($hwnd, $WM_SETFOCUS, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    [ShimNative]::ShimSetKey(0x02, 1)
    [ShimNative]::SendMessage($hwnd, $WM_RBUTTONDOWN, [IntPtr]2, $lpBtn) | Out-Null
    [ShimNative]::ShimSetKey(0x02, 0)
    [ShimNative]::SendMessage($hwnd, $WM_RBUTTONUP, [IntPtr]0, $lpBtn) | Out-Null
    Start-Sleep -Milliseconds 80; Pump
    $ctxOpen = $cm.IsOpen
    Write-Output "4. RightClick+ContextMenu: [$($events -join ', ')] CtxIsOpen=$ctxOpen"
    $cm.IsOpen = $false
    Pump

    # 5. Click TextBox + type 'Hi'
    $events.Clear()
    [ShimNative]::ShimSetState(1, $hwnd, $ptTB.X, $ptTB.Y)
    [ShimNative]::SendMessage($hwnd, $WM_MOUSEMOVE, [IntPtr]::Zero, $lpTB) | Out-Null
    [ShimNative]::ShimSetKey(0x01, 1)
    [ShimNative]::SendMessage($hwnd, $WM_LBUTTONDOWN, [IntPtr]1, $lpTB) | Out-Null
    [ShimNative]::ShimSetKey(0x01, 0)
    [ShimNative]::SendMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lpTB) | Out-Null
    Pump
    foreach ($ch in @([int][char]'H', [int][char]'i')) {
        [ShimNative]::SendMessage($hwnd, $WM_CHAR, [IntPtr]$ch, [IntPtr]1) | Out-Null
    }
    Pump
    Write-Output "5. TextBox Click+Type: [$($events -join ', ')] FinalText='$($tb.Text)'"

    [ShimNative]::SendMessage($hwnd, $WM_KILLFOCUS, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    [ShimNative]::SendMessage($hwnd, $WM_ACTIVATE, [IntPtr]0, [IntPtr]::Zero) | Out-Null
    [ShimNative]::SendMessage($hwnd, $WM_NCACTIVATE, [IntPtr]0, [IntPtr]::Zero) | Out-Null
} finally {
    [ShimNative]::ShimSetState(0, [IntPtr]::Zero, 0, 0)
    [ShimNative]::ShimUninstall()
    $win.Close()
}

$fgAfter = [ShimNative]::GetForegroundWindow()
$curAfter = New-Object ShimNative+POINT
[ShimNative]::GetCursorPos([ref]$curAfter) | Out-Null
Write-Output "=== Safety Check ==="
Write-Output "fg_unchanged=$($fgBefore -eq $fgAfter) cursor_unchanged=$(($curBefore.X -eq $curAfter.X) -and ($curBefore.Y -eq $curAfter.Y))"
