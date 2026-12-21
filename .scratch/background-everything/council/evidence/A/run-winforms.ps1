$ErrorActionPreference = 'Stop'
$dir = Split-Path -Parent $MyInvocation.MyCommand.Path
Add-Type -Path (Join-Path $dir 'HoverProbe.cs') -ReferencedAssemblies System.Windows.Forms, System.Drawing
[WinFormsProbe]::Run()
