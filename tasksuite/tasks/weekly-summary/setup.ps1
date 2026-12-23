$ErrorActionPreference = 'Stop'
$scratch = $env:WINUSE_TASK_SCRATCH
New-Item -ItemType Directory -Force -Path $scratch | Out-Null
Add-Type -Path (Join-Path $PSScriptRoot 'app.cs') -OutputAssembly (Join-Path $scratch 'ShopSettings.exe') -OutputType WindowsApplication -ReferencedAssemblies System.Windows.Forms, System.Drawing
exit 0
