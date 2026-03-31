param(
  [string]$BaseUrl = 'http://127.0.0.1:8080',
  [int[]]$Concurrencies = @(50, 100, 200, 500, 1000, 1500, 2000),
  [ValidateSet('duration', 'count')]
  [string]$RoundMode = 'count',
  [int]$DurationSecondsPerRound = 8,
  [int]$RequestsMultiplier = 1,
  [int]$Amount = 100,
  [int]$PayerAccountId = 10001,
  [int]$PayeeAccountId = 20001,
  [string]$Currency = 'CNY',
  [string]$ReportDir = 'doc/test-results/stress',
  [string]$SuiteName = 'PaymentSystem_knee_suite',
  [double]$P95JumpThreshold = 1.5,
  [double]$RpsGainThreshold = 1.05
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not (Test-Path $ReportDir)) {
  New-Item -ItemType Directory -Path $ReportDir -Force | Out-Null
}

$timestamp = (Get-Date).ToString('yyyyMMdd_HHmmss')
$roundResults = New-Object System.Collections.ArrayList

for ($i = 0; $i -lt $Concurrencies.Count; $i++) {
  $c = $Concurrencies[$i]
  $roundName = "knee_c${c}"
  $summaryPath = Join-Path $ReportDir "tmp_${SuiteName}_${roundName}_${timestamp}.json"

  Write-Host "Running round $($i+1)/$($Concurrencies.Count): concurrency=$c duration=${DurationSecondsPerRound}s"

  $loadParams = @{
    BaseUrl = $BaseUrl
    Mode = $RoundMode
    Concurrency = $c
    Amount = $Amount
    PayerAccountId = $PayerAccountId
    PayeeAccountId = $PayeeAccountId
    Currency = $Currency
    ReportNamePrefix = 'PaymentSystem_stress_round'
    ReportRound = $roundName
    ReportDir = $ReportDir
    SummaryJsonPath = $summaryPath
  }

  if ($RoundMode -eq 'duration') {
    $loadParams.DurationSeconds = $DurationSecondsPerRound
  } else {
    $loadParams.TotalRequests = [Math]::Max($c * $RequestsMultiplier, $c)
  }

  & "$PSScriptRoot\load_test.ps1" @loadParams

  if (-not (Test-Path $summaryPath)) {
    throw "Missing round summary: $summaryPath"
  }

  $summary = Get-Content $summaryPath -Raw | ConvertFrom-Json
  [void]$roundResults.Add($summary)
  Remove-Item $summaryPath -Force -ErrorAction SilentlyContinue
}

$kneeConcurrency = 0
$kneeReason = 'Not detected'
for ($i = 1; $i -lt $roundResults.Count; $i++) {
  $prev = $roundResults[$i-1]
  $curr = $roundResults[$i]

  $prevP95 = [double][Math]::Max(1, [double]$prev.p95Ms)
  $currP95 = [double]$curr.p95Ms
  $prevRps = [double][Math]::Max(0.01, [double]$prev.rps)
  $currRps = [double]$curr.rps
  $currSuccessRate = [double]$curr.successRate

  $p95Jump = $currP95 / $prevP95
  $rpsGain = $currRps / $prevRps

  if ($currSuccessRate -lt 99.0) {
    $kneeConcurrency = [int]$curr.concurrency
    $kneeReason = "Success rate dropped below 99% (actual=$currSuccessRate%)"
    break
  }

  if ($p95Jump -ge $P95JumpThreshold -and $rpsGain -lt $RpsGainThreshold) {
    $kneeConcurrency = [int]$curr.concurrency
    $kneeReason = "P95 jump ${p95Jump}x while RPS gain ${rpsGain}x"
    break
  }
}

if ($kneeConcurrency -eq 0 -and $roundResults.Count -gt 0) {
  $kneeConcurrency = [int]$roundResults[$roundResults.Count - 1].concurrency
  $kneeReason = 'No clear knee under current load window; highest tested concurrency used as tentative knee'
}

$csvPath = Join-Path $ReportDir "${SuiteName}_${timestamp}.csv"
$rows = @()
foreach ($r in $roundResults) {
  $rows += [PSCustomObject]@{
    concurrency = [int]$r.concurrency
    requests = [int]$r.actualRequests
    successRate = [double]$r.successRate
    rps = [double]$r.rps
    avgMs = [double]$r.avgMs
    p95Ms = [double]$r.p95Ms
    maxMs = [double]$r.maxMs
    failed = [int]$r.failed
  }
}
$rows | Export-Csv -Path $csvPath -NoTypeInformation -Encoding UTF8

$p95Series = ($rows | ForEach-Object { "$($_.concurrency):$([int]$_.p95Ms)" }) -join ', '
$rpsSeries = ($rows | ForEach-Object { "$($_.concurrency):$([double]$_.rps)" }) -join ', '

$mermaidPath = Join-Path $ReportDir "${SuiteName}_${timestamp}.mmd"
$mermaid = @()
$mermaid += 'xychart-beta'
$mermaid += '  title "Performance Knee Detection"'
$mermaid += '  x-axis "Concurrency" [' + (($rows | ForEach-Object { $_.concurrency }) -join ', ') + ']'
$mermaid += '  y-axis "P95 ms" 0 --> ' + [int]([Math]::Max(50, ($rows | Measure-Object -Property p95Ms -Maximum).Maximum))
$mermaid += '  line [' + (($rows | ForEach-Object { [int]$_.p95Ms }) -join ', ') + ']'
$mermaid += '  y-axis "RPS" 0 --> ' + [int]([Math]::Max(10, ($rows | Measure-Object -Property rps -Maximum).Maximum))
$mermaid += '  line [' + (($rows | ForEach-Object { [int][Math]::Round($_.rps,0) }) -join ', ') + ']'
$mermaid -join "`r`n" | Out-File -FilePath $mermaidPath -Encoding utf8

$reportPath = Join-Path $ReportDir "${SuiteName}_${timestamp}.md"
$lines = @()
$lines += '# Payment System Knee Stress Report'
$lines += ''
$lines += '## Test Plan'
$lines += ''
$lines += "- BaseUrl: $BaseUrl"
$lines += "- Concurrency Ladder: $($Concurrencies -join ' -> ')"
$lines += "- Duration Per Round: ${DurationSecondsPerRound}s"
$lines += ''
$lines += '## Round Metrics'
$lines += ''
$lines += '| Round | Concurrency | Requests | SuccessRate(%) | RPS | Avg(ms) | P95(ms) | Max(ms) | Failed |'
$lines += '|---|---:|---:|---:|---:|---:|---:|---:|---:|'
for ($i = 0; $i -lt $rows.Count; $i++) {
  $r = $rows[$i]
  $lines += "| $($i+1) | $($r.concurrency) | $($r.requests) | $($r.successRate) | $($r.rps) | $($r.avgMs) | $($r.p95Ms) | $($r.maxMs) | $($r.failed) |"
}
$lines += ''
$lines += '## Knee Point'
$lines += ''
$lines += "- Knee Concurrency: $kneeConcurrency"
$lines += "- Detection Reason: $kneeReason"
$lines += ''
$lines += '## Visualization Artifacts'
$lines += ''
$lines += "- CSV: ${SuiteName}_${timestamp}.csv"
$lines += "- Mermaid: ${SuiteName}_${timestamp}.mmd"
$lines += ''
$lines += '## Mermaid'
$lines += ''
$lines += '```mermaid'
$lines += ($mermaid -join "`r`n")
$lines += '```'

$lines -join "`r`n" | Out-File -FilePath $reportPath -Encoding utf8

Write-Host "KneeReportSaved : $reportPath"
Write-Host "KneeCsvSaved    : $csvPath"
Write-Host "KneeMmdSaved    : $mermaidPath"
Write-Host "KneeConcurrency : $kneeConcurrency"
Write-Host "KneeReason      : $kneeReason"
