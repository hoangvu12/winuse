$file = Join-Path $env:WINUSE_TASK_SCRATCH 'published.txt'
if (-not (Test-Path -LiteralPath $file)) { Write-Output 'the stock list was never published'; exit 1 }
$got = @(Get-Content -LiteralPath $file)
if ($got.Count -ne 1) { Write-Output "the stock list was published $($got.Count) times"; exit 1 }
if ($got[0] -cne 'North: synced, Harbour: synced, Airport: synced') { Write-Output "published too early: $($got[0])"; exit 1 }
exit 0
