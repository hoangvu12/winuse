$ErrorActionPreference = 'Stop'
$dir = Split-Path -Parent $MyInvocation.MyCommand.Path
Add-Type -Path (Join-Path $dir 'HoverProbe.cs'), (Join-Path $dir 'CbtProbe.cs') -ReferencedAssemblies System.Windows.Forms, System.Drawing
[CbtProbe]::Run()
