$names = 'Apron', 'Baking tray', 'Bread knife', 'Cake stand', 'Cheese grater', 'Colander', 'Corkscrew', 'Cutting board',
    'Egg timer', 'Garlic press', 'Gravy boat', 'Ladle', 'Measuring jug', 'Mixing bowl', 'Oven glove', 'Pastry brush',
    'Pepper mill', 'Pie dish', 'Rolling pin', 'Salad spinner', 'Sieve', 'Spatula', 'Tea towel', 'Whisk'
$file = Join-Path $env:WINUSE_TASK_SCRATCH 'prices.txt'
if (-not (Test-Path -LiteralPath $file)) { Write-Output 'the app was never started: prices.txt is missing'; exit 1 }
$got = @(Get-Content -LiteralPath $file)
$want = @(0..23 | ForEach-Object {
    $cents = (350 + 115 * ($_ * 7 % 24)) * 6 / 5
    '{0}={1}' -f $names[$_], ($cents / 100).ToString('0.00', [cultureinfo]::InvariantCulture)
})
$wrong = @(0..23 | Where-Object { $got[$_] -cne $want[$_] })
if ($got.Count -ne 24 -or $wrong.Count) {
    Write-Output "$($wrong.Count) of 24 prices are wrong, the first is '$($got[$wrong[0]])' and should be '$($want[$wrong[0]])'"
    exit 1
}
exit 0
