$file = Join-Path $env:WINUSE_TASK_SCRATCH 'decisions.txt'
if (-not (Test-Path -LiteralPath $file)) { Write-Output 'the app was never started: decisions.txt is missing'; exit 1 }
$got = @(Get-Content -LiteralPath $file)
foreach ($n in 1..14) {
    $want = "$(400 + $n) approved"
    if ($n -in 2, 5, 9, 11) { $want = "$(400 + $n) rejected: No receipt" }
    if ($n -in 3, 8, 12) { $want = "$(400 + $n) rejected: Over budget" }
    if ($got[$n - 1] -cne $want) { Write-Output "claim $(400 + $n) is '$($got[$n - 1])' and should be '$want'"; exit 1 }
}
exit 0
