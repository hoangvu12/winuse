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
