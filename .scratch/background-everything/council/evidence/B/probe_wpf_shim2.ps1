$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName PresentationFramework
Add-Type -AssemblyName PresentationCore
Add-Type -AssemblyName WindowsBase

Add-Type @"
using System;
using System.Runtime.InteropServices;

public static class ShimNative2 {
    [StructLayout(LayoutKind.Sequential)]
    public struct POINT { public int X; public int Y; }

    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern bool GetCursorPos(out POINT pt);
    [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr hWnd, ref POINT pt);
    [DllImport("user32.dll")] public static extern bool ScreenToClient(IntPtr hWnd, ref POINT pt);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);
    [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);
    [DllImport("user32.dll")] public static extern bool IsZoomed(IntPtr hWnd);
    [DllImport("user32.dll")] public static extern IntPtr GetWindowLongPtr(IntPtr hWnd, int nIndex);
    [DllImport("user32.dll")] public static extern IntPtr SetWindowLongPtr(IntPtr hWnd, int nIndex, IntPtr dwNewLong);
    [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr hWnd, IntPtr hWndInsertAfter, int X, int Y, int cx, int cy, uint uFlags);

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

$fgBefore = [ShimNative2]::GetForegroundWindow()
$curBefore = New-Object ShimNative2+POINT
[ShimNative2]::GetCursorPos([ref]$curBefore) | Out-Null

$events = New-Object System.Collections.Generic.List[string]
$win = New-Object System.Windows.Window
$win.Title = "winuse-probe-wpf-shim2"
$win.Width = 400; $win.Height = 300
$win.Left = 80; $win.Top = 80
$win.ShowActivated = $false
$win.ShowInTaskbar = $false
$win.Opacity = 0.01

$grid = New-Object System.Windows.Controls.Grid
$canvas = New-Object System.Windows.Controls.Border
$canvas.Background = [System.Windows.Media.Brushes]::Transparent
$canvas.Width = 200; $canvas.Height = 80
$canvas.HorizontalAlignment = "Left"; $canvas.VerticalAlignment = "Top"
$canvas.Margin = New-Object System.Windows.Thickness(20, 20, 0, 0)

$dragging = $false
$dragMoves = 0
$canvas.Add_MouseLeftButtonDown({
    param($s,$e)
    $events.Add("Canvas.LDown(cnt=$($e.ClickCount))")
    if ($e.ClickCount -eq 1) {
        $script:dragging = $true
        $canvas.CaptureMouse() | Out-Null
    }
})
$canvas.Add_MouseMove({
    param($s,$e)
    if ($script:dragging -and $canvas.IsMouseCaptured) {
        $script:dragMoves++
    }
})
$canvas.Add_MouseLeftButtonUp({
    param($s,$e)
    if ($script:dragging) {
        $script:dragging = $false
        $canvas.ReleaseMouseCapture()
        $events.Add("Canvas.DragEnd(moves=$($script:dragMoves))")
    }
})

$tb = New-Object System.Windows.Controls.TextBox
$tb.Width = 200; $tb.Height = 40
$tb.HorizontalAlignment = "Left"; $tb.VerticalAlignment = "Top"
$tb.Margin = New-Object System.Windows.Thickness(20, 120, 0, 0)

$grid.Children.Add($canvas) | Out-Null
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

# Test non-activating WS_MAXIMIZE on normal WPF window (no WS_EX_NOACTIVATE!)
$zoomBefore = [ShimNative2]::IsZoomed($hwnd)
$style = [ShimNative2]::GetWindowLongPtr($hwnd, -16).ToInt64()
[ShimNative2]::SetWindowLongPtr($hwnd, -16, [IntPtr]($style -bor 0x01000000)) | Out-Null
[ShimNative2]::SetWindowPos($hwnd, [IntPtr]::Zero, 0, 0, 800, 600, 0x0010 -bor 0x0004 -bor 0x0020) | Out-Null
Pump
$zoomAfter = [ShimNative2]::IsZoomed($hwnd)
$fgAfterMax = [ShimNative2]::GetForegroundWindow()
# Restore normal style
[ShimNative2]::SetWindowLongPtr($hwnd, -16, [IntPtr]($style)) | Out-Null
[ShimNative2]::SetWindowPos($hwnd, [IntPtr]::Zero, 80, 80, 400, 300, 0x0010 -bor 0x0004 -bor 0x0020) | Out-Null
Pump
Write-Output "NormalWPF MaxNoActivate: zoomBefore=$zoomBefore zoomAfter=$zoomAfter fg_unchanged=$($fgBefore -eq $fgAfterMax)"

$ptC1 = New-Object ShimNative2+POINT; $ptC1.X = 50; $ptC1.Y = 50
[ShimNative2]::ClientToScreen($hwnd, [ref]$ptC1) | Out-Null
$ptC2 = New-Object ShimNative2+POINT; $ptC2.X = 140; $ptC2.Y = 60
[ShimNative2]::ClientToScreen($hwnd, [ref]$ptC2) | Out-Null
$lpC1 = [IntPtr]((50 -shl 16) -bor 50)
$lpC2 = [IntPtr]((60 -shl 16) -bor 140)

$scrTB = $tb.PointToScreen((New-Object System.Windows.Point(40, 20)))
$ptTB = New-Object ShimNative2+POINT; $ptTB.X = [int]$scrTB.X; $ptTB.Y = [int]$scrTB.Y
$cliTB = $ptTB
[ShimNative2]::ScreenToClient($hwnd, [ref]$cliTB) | Out-Null
$lpTB = [IntPtr](($cliTB.Y -shl 16) -bor ($cliTB.X -band 0xFFFF))

$WM_ACTIVATE     = 0x0006
$WM_SETFOCUS     = 0x0007
$WM_KILLFOCUS    = 0x0008
$WM_NCACTIVATE   = 0x0086
$WM_MOUSEMOVE    = 0x0200
$WM_LBUTTONDOWN  = 0x0201
$WM_LBUTTONUP    = 0x0202
$WM_LBUTTONDBLCLK= 0x0203
$WM_KEYDOWN      = 0x0100
$WM_KEYUP        = 0x0101
$WM_CHAR         = 0x0102

[ShimNative2]::ShimInstall() | Out-Null
try {
    [ShimNative2]::ShimSetState(1, $hwnd, $ptC1.X, $ptC1.Y)
    [ShimNative2]::SendMessage($hwnd, $WM_NCACTIVATE, [IntPtr]1, [IntPtr]::Zero) | Out-Null
    [ShimNative2]::SendMessage($hwnd, $WM_ACTIVATE, [IntPtr]1, [IntPtr]::Zero) | Out-Null
    [ShimNative2]::SendMessage($hwnd, $WM_SETFOCUS, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null

    # 1. Drag across Canvas with CaptureMouse
    $events.Clear(); $dragMoves = 0
    [ShimNative2]::SendMessage($hwnd, $WM_MOUSEMOVE, [IntPtr]::Zero, $lpC1) | Out-Null
    [ShimNative2]::ShimSetKey(0x01, 1)
    [ShimNative2]::SendMessage($hwnd, $WM_LBUTTONDOWN, [IntPtr]1, $lpC1) | Out-Null
    Pump
    [ShimNative2]::ShimSetState(1, $hwnd, $ptC2.X, $ptC2.Y)
    [ShimNative2]::SendMessage($hwnd, $WM_MOUSEMOVE, [IntPtr]1, $lpC2) | Out-Null
    Pump
    [ShimNative2]::ShimSetKey(0x01, 0)
    [ShimNative2]::SendMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lpC2) | Out-Null
    Pump
    Write-Output "1. Canvas Drag (CaptureMouse): [$($events -join ', ')]"

    # 2. Double-click on Canvas (two rapid LBUTTONDOWN via PostMessage so timestamps match)
    $events.Clear(); $dragMoves = 0
    [ShimNative2]::ShimSetState(1, $hwnd, $ptC1.X, $ptC1.Y)
    [ShimNative2]::ShimSetKey(0x01, 1)
    [ShimNative2]::PostMessage($hwnd, $WM_LBUTTONDOWN, [IntPtr]1, $lpC1) | Out-Null
    [ShimNative2]::PostMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lpC1) | Out-Null
    [ShimNative2]::PostMessage($hwnd, $WM_LBUTTONDBLCLK, [IntPtr]1, $lpC1) | Out-Null
    [ShimNative2]::PostMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lpC1) | Out-Null
    Start-Sleep -Milliseconds 60; Pump
    [ShimNative2]::ShimSetKey(0x01, 0)
    Write-Output "2. Canvas DoubleClick (PostMessage): [$($events -join ', ')]"

    # 3. Click TextBox + PostMessage WM_KEYDOWN/WM_CHAR
    [ShimNative2]::ShimSetState(1, $hwnd, $ptTB.X, $ptTB.Y)
    [ShimNative2]::SendMessage($hwnd, $WM_MOUSEMOVE, [IntPtr]::Zero, $lpTB) | Out-Null
    [ShimNative2]::ShimSetKey(0x01, 1)
    [ShimNative2]::SendMessage($hwnd, $WM_LBUTTONDOWN, [IntPtr]1, $lpTB) | Out-Null
    [ShimNative2]::ShimSetKey(0x01, 0)
    [ShimNative2]::SendMessage($hwnd, $WM_LBUTTONUP, [IntPtr]0, $lpTB) | Out-Null
    Pump
    $tb.Focus() | Out-Null
    Pump
    Write-Output "3a. After focus TB: IsFocused=$($tb.IsFocused) FocusedEl=$([System.Windows.Input.Keyboard]::FocusedElement)"
    foreach ($ch in @([int][char]'H', [int][char]'i', [int][char]'!')) {
        [ShimNative2]::PostMessage($hwnd, $WM_CHAR, [IntPtr]$ch, [IntPtr]1) | Out-Null
    }
    Start-Sleep -Milliseconds 60; Pump
    Write-Output "3b. TextBox PostMessage WM_CHAR: IsFocused=$($tb.IsFocused) Text='$($tb.Text)'"

    [ShimNative2]::SendMessage($hwnd, $WM_KILLFOCUS, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    [ShimNative2]::SendMessage($hwnd, $WM_ACTIVATE, [IntPtr]0, [IntPtr]::Zero) | Out-Null
    [ShimNative2]::SendMessage($hwnd, $WM_NCACTIVATE, [IntPtr]0, [IntPtr]::Zero) | Out-Null
} finally {
    [ShimNative2]::ShimSetState(0, [IntPtr]::Zero, 0, 0)
    [ShimNative2]::ShimUninstall()
    $win.Close()
}

$fgAfter = [ShimNative2]::GetForegroundWindow()
$curAfter = New-Object ShimNative2+POINT
[ShimNative2]::GetCursorPos([ref]$curAfter) | Out-Null
Write-Output "=== Safety Check ==="
Write-Output "fg_unchanged=$($fgBefore -eq $fgAfter) cursor_unchanged=$(($curBefore.X -eq $curAfter.X) -and ($curBefore.Y -eq $curAfter.Y))"
