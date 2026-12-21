$ErrorActionPreference = 'Stop'
$dir = Split-Path -Parent $MyInvocation.MyCommand.Path
Add-Type -AssemblyName PresentationFramework, PresentationCore, WindowsBase, System.Xaml
$refs = @('System.Windows.Forms', 'System.Drawing',
  [System.Windows.Window].Assembly.Location,
  [System.Windows.UIElement].Assembly.Location,
  [System.Windows.Threading.Dispatcher].Assembly.Location,
  [System.Xaml.XamlReader].Assembly.Location)
Add-Type -Path (Join-Path $dir 'HoverProbe.cs'), (Join-Path $dir 'WpfProbe.cs') -ReferencedAssemblies $refs
[WpfProbe]::Run()
