param(
  [string]$BaseUrl = 'http://127.0.0.1:8080',
  [int[]]$Concurrencies = @(50, 100, 200, 500),
  [int]$DurationSecondsPerRound = 300,
  [int]$Amount = 100,
  [int]$PayerAccountId = 10001,
  [int]$PayeeAccountId = 20001,
  [string]$Currency = 'CNY',
  [string]$ReportDir = 'doc/test-results/stress',
  [string]$SuiteName = 'PaymentSystem_stress_suite',
  [int]$TargetMinRequests = 100000
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$timestamp = (Get-Date).ToString('yyyyMMdd_HHmmss')
if (-not (Test-Path $ReportDir)) {
  New-Item -ItemType Directory -Path $ReportDir -Force | Out-Null
}

$roundResults = New-Object System.Collections.ArrayList
$totalRequestsAll = 0
$totalFailedAll = 0

for ($i = 0; $i -lt $Concurrencies.Count; $i++) {
  $concurrency = $Concurrencies[$i]
  $roundNo = $i + 1

  $phase = 'load'
  if ($roundNo -eq 1) { $phase = 'baseline' }
  elseif ($roundNo -eq $Concurrencies.Count) { $phase = 'stress' }

  $roundName = "${phase}_c${concurrency}"
  $summaryPath = Join-Path $ReportDir "tmp_${SuiteName}_${roundName}_${timestamp}.json"

  Write-Host "Running round $roundNo/$($Concurrencies.Count): phase=$phase concurrency=$concurrency duration=${DurationSecondsPerRound}s"

  $loadParams = @{
    BaseUrl = $BaseUrl
    Mode = 'duration'
    DurationSeconds = $DurationSecondsPerRound
    Concurrency = $concurrency
    Amount = $Amount
    PayerAccountId = $PayerAccountId
    PayeeAccountId = $PayeeAccountId
    Currency = $Currency
    ReportNamePrefix = 'PaymentSystem_stress_round'
    ReportRound = $roundName
    ReportDir = $ReportDir
    SummaryJsonPath = $summaryPath
  }

  & "$PSScriptRoot\load_test.ps1" @loadParams

  if (-not (Test-Path $summaryPath)) {
    throw "Round summary not found: $summaryPath"
  }

  $summary = Get-Content $summaryPath -Raw | ConvertFrom-Json
  [void]$roundResults.Add($summary)

  $totalRequestsAll += [int]$summary.actualRequests
  $totalFailedAll += [int]$summary.failed

  Remove-Item $summaryPath -Force -ErrorAction SilentlyContinue
}

$overallSuccessRate = [Math]::Round((($totalRequestsAll - $totalFailedAll) * 100.0 / [Math]::Max(1, $totalRequestsAll)), 2)
$targetReached = $totalRequestsAll -ge $TargetMinRequests

$suiteReportPath = Join-Path $ReportDir "${SuiteName}_${timestamp}.md"

$lines = @()
$lines += '# Payment System Gradient Stress Test Report'
$lines += ''
$lines += '## Test Strategy'
$lines += ''
$lines += '- Strategy: Gradient test (small to large concurrency)'
$lines += "- Concurrency Ladder: $($Concurrencies -join ' -> ')"
$lines += "- Duration Per Round: ${DurationSecondsPerRound}s"
$lines += "- Target Minimum Requests: $TargetMinRequests"
$lines += ''
$lines += '## Round Results'
$lines += ''
$lines += '| Round | Phase | Concurrency | Duration(s) | Requests | SuccessRate(%) | RPS | P95(ms) | Max(ms) | Failed |'
$lines += '|---|---|---:|---:|---:|---:|---:|---:|---:|---:|'

for ($i = 0; $i -lt $roundResults.Count; $i++) {
  $roundNo = $i + 1
  $item = $roundResults[$i]
  $phase = 'load'
  if ($roundNo -eq 1) { $phase = 'baseline' }
  elseif ($roundNo -eq $roundResults.Count) { $phase = 'stress' }

  $lines += "| $roundNo | $phase | $($item.concurrency) | $DurationSecondsPerRound | $($item.actualRequests) | $($item.successRate) | $($item.rps) | $($item.p95Ms) | $($item.maxMs) | $($item.failed) |"
}

$lines += ''
$lines += '## Overall Summary'
$lines += ''
$lines += "- Total Requests: $totalRequestsAll"
$lines += "- Total Failed: $totalFailedAll"
$lines += "- Overall Success Rate: $overallSuccessRate%"
$lines += "- Meets Course Target (>=${TargetMinRequests} requests): $targetReached"
$lines += ''
$lines += '## Bottleneck Analysis Guidance'
$lines += ''
$lines += '- Observe P95/P99 trend as concurrency increases.'
$lines += '- If error rate rises rapidly, inspect DB connection pool, MQ publish latency, and rate limiter fallback.'
$lines += '- If RPS plateaus while latency increases, system is near saturation point.'
$lines += ''
$lines += '## Conclusion'
$lines += ''
if ($totalFailedAll -eq 0) {
  $lines += '- All rounds passed without failed requests.'
} else {
  $lines += '- There are failed requests in one or more rounds; investigate bottlenecks before higher load.'
}

$lines -join "`r`n" | Out-File -FilePath $suiteReportPath -Encoding utf8
Write-Host "SuiteReportSaved: $suiteReportPath"
