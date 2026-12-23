$file = Join-Path $env:WINUSE_TASK_SCRATCH 'settings.txt'
if (-not (Test-Path -LiteralPath $file)) { Write-Output 'the app was never started: settings.txt is missing'; exit 1 }
$got = @(Get-Content -LiteralPath $file) -join ', '
$want = 'Daily digest=on, Weekly summary=on, Product news=on, Sounds=off'
if ($got -cne $want) { Write-Output "the settings are '$got' and should be '$want'"; exit 1 }
exit 0
