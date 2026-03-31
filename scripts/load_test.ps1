param(
  [string]$BaseUrl = 'http://localhost:8080',
  [ValidateSet('count', 'duration')]
  [string]$Mode = 'count',
  [int]$TotalRequests = 10000,
  [int]$DurationSeconds = 300,
  [int]$Concurrency = 100,
  [int]$Amount = 100,
  [int]$PayerAccountId = 10001,
  [int]$PayeeAccountId = 20001,
  [string]$Currency = 'CNY',
  [string]$ReportNamePrefix = 'PaymentSystem_stress_report',
  [string]$ReportRound = 'round1',
  [string]$ReportDate = '',
  [string]$ReportDir = 'doc/test-results/stress',
  [string]$SummaryJsonPath = ''
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if ($Concurrency -le 0) {
  Write-Host 'Concurrency must be > 0'
  exit 1
}
if ($Mode -eq 'count' -and $TotalRequests -le 0) {
  Write-Host 'TotalRequests must be > 0 when Mode=count'
  exit 1
}
if ($Mode -eq 'duration' -and $DurationSeconds -le 0) {
  Write-Host 'DurationSeconds must be > 0 when Mode=duration'
  exit 1
}

$allResults = New-Object System.Collections.ArrayList
$api = "$BaseUrl/api/v1/payments"
$globalStart = Get-Date
$sent = 0

while ($true) {
  if ($Mode -eq 'count') {
    if ($sent -ge $TotalRequests) { break }
  } else {
    $elapsedSec = [int]((Get-Date) - $globalStart).TotalSeconds
    if ($elapsedSec -ge $DurationSeconds) { break }
  }

  $batchSize = $Concurrency
  if ($Mode -eq 'count') {
    $remaining = $TotalRequests - $sent
    $batchSize = [Math]::Min($Concurrency, $remaining)
  }

  $jobs = @()
  for ($i = 0; $i -lt $batchSize; $i++) {
    $requestSeq = $sent + $i + 1
    $suffix = [Guid]::NewGuid().ToString('N').Substring(0, 10)
    $orderNo = "PO_LOAD_${requestSeq}_${suffix}"
    $idemKey = "idem_load_${requestSeq}_${suffix}"

    $jobs += Start-Job -ScriptBlock {
      param($Uri, $OrderNo, $IdemKey, $Amount, $PayerId, $PayeeId, $Currency)
      $bodyObj = @{
        order_no = $OrderNo
        payer_account_id = $PayerId
        payee_account_id = $PayeeId
        amount = $Amount
        currency = $Currency
      }
      $body = $bodyObj | ConvertTo-Json
      $headers = @{ 'Idempotency-Key' = $IdemKey }

      $sw = [System.Diagnostics.Stopwatch]::StartNew()
      try {
        Invoke-RestMethod -Method Post -Uri $Uri -Headers $headers -ContentType 'application/json' -Body $body | Out-Null
        $sw.Stop()
        [PSCustomObject]@{ StatusCode = 200; DurationMs = [int]$sw.ElapsedMilliseconds; Error = '' }
      } catch {
        $sw.Stop()
        $statusCode = 0
        if ($_.Exception.Response -and $_.Exception.Response.StatusCode) {
          $statusCode = [int]$_.Exception.Response.StatusCode
        }
        [PSCustomObject]@{ StatusCode = $statusCode; DurationMs = [int]$sw.ElapsedMilliseconds; Error = $_.Exception.Message }
      }
    } -ArgumentList $api, $orderNo, $idemKey, $Amount, $PayerAccountId, $PayeeAccountId, $Currency
  }

  Wait-Job -Job $jobs | Out-Null
  foreach ($job in $jobs) {
    $result = Receive-Job -Job $job
    [void]$allResults.Add($result)
  }
  Remove-Job -Job $jobs | Out-Null

  $sent += $batchSize
  if ($Mode -eq 'count') {
    Write-Host "Progress: $sent / $TotalRequests"
  } else {
    $elapsedSec = [int]((Get-Date) - $globalStart).TotalSeconds
    Write-Host "Progress: $elapsedSec sec / $DurationSeconds sec, sent=$sent"
  }
}

$globalEnd = Get-Date
$totalMs = [int](($globalEnd - $globalStart).TotalMilliseconds)
$results = @($allResults)
$actualTotalRequests = $results.Count
$success = ($results | Where-Object { $_.StatusCode -eq 200 }).Count
$failed = $actualTotalRequests - $success

$durations = $results | ForEach-Object { [int]$_.DurationMs } | Sort-Object
$avg = 0
$p95 = 0
$max = 0
if ($durations.Count -gt 0) {
  $avg = [Math]::Round((($durations | Measure-Object -Average).Average), 2)
  $max = $durations[-1]
  $p95Index = [Math]::Ceiling($durations.Count * 0.95) - 1
  if ($p95Index -lt 0) { $p95Index = 0 }
  $p95 = $durations[$p95Index]
}

$statusGroupsRaw = $results | Group-Object -Property StatusCode | Sort-Object Name
$statusGroups = $statusGroupsRaw | ForEach-Object { '{0}:{1}' -f $_.Name, $_.Count }

$errorSummary = $results |
  Where-Object { $_.StatusCode -ne 200 } |
  Group-Object -Property Error |
  Sort-Object Count -Descending |
  Select-Object -First 5

$rps = 0
if ($totalMs -gt 0) {
  $rps = [Math]::Round(($actualTotalRequests * 1000.0 / $totalMs), 2)
}
$successRate = [Math]::Round(($success * 100.0 / [Math]::Max(1, $actualTotalRequests)), 2)

Write-Host ''
Write-Host '========== Load Test Summary =========='
Write-Host "Mode           : $Mode"
if ($Mode -eq 'count') {
  Write-Host "TargetRequests : $TotalRequests"
} else {
  Write-Host "DurationSec    : $DurationSeconds"
}
Write-Host "BaseUrl        : $BaseUrl"
Write-Host "ActualRequests : $actualTotalRequests"
Write-Host "Concurrency    : $Concurrency"
Write-Host "Success        : $success"
Write-Host "Failed         : $failed"
Write-Host "SuccessRate    : $successRate%"
Write-Host "TotalTimeMs    : $totalMs"
Write-Host "RPS            : $rps"
Write-Host "LatencyAvgMs   : $avg"
Write-Host "LatencyP95Ms   : $p95"
Write-Host "LatencyMaxMs   : $max"
Write-Host "StatusDist     : $($statusGroups -join ', ')"
Write-Host '======================================='

if ($failed -gt 0) {
  Write-Host ''
  Write-Host 'Top errors:'
  $errorSummary | ForEach-Object { Write-Host ("- [{0}] {1}" -f $_.Count, $_.Name) }
}

if ([string]::IsNullOrWhiteSpace($ReportDate)) {
  $ReportDate = (Get-Date).ToString('yyyyMMdd_HHmmss')
}
if (-not (Test-Path $ReportDir)) {
  New-Item -ItemType Directory -Path $ReportDir -Force | Out-Null
}

$reportFileName = "${ReportNamePrefix}_${ReportRound}_${ReportDate}.md"
$reportPath = Join-Path $ReportDir $reportFileName

$reportLines = @()
$reportLines += "# Payment System Stress Test Report ($ReportRound)"
$reportLines += ''
$reportLines += "## Test Configuration"
$reportLines += ''
$reportLines += "- TestTime: $((Get-Date).ToString('yyyy-MM-dd HH:mm:ss'))"
$reportLines += "- BaseUrl: $BaseUrl"
$reportLines += '- API: POST /api/v1/payments'
$reportLines += "- Mode: $Mode"
if ($Mode -eq 'count') {
  $reportLines += "- TargetRequests: $TotalRequests"
} else {
  $reportLines += "- DurationSeconds: $DurationSeconds"
}
$reportLines += "- ActualRequests: $actualTotalRequests"
$reportLines += "- Concurrency: $Concurrency"
$reportLines += "- Amount: $Amount"
$reportLines += "- PayerAccount: $PayerAccountId"
$reportLines += "- PayeeAccount: $PayeeAccountId"
$reportLines += "- Currency: $Currency"
$reportLines += ''
$reportLines += '## Metrics'
$reportLines += ''
$reportLines += "- Success: $success"
$reportLines += "- Failed: $failed"
$reportLines += "- SuccessRate: $successRate%"
$reportLines += "- TotalTimeMs: $totalMs"
$reportLines += "- RPS: $rps"
$reportLines += "- AvgMs: $avg"
$reportLines += "- P95Ms: $p95"
$reportLines += "- MaxMs: $max"
$reportLines += "- StatusDist: $($statusGroups -join ', ')"

if ($failed -gt 0) {
  $reportLines += ''
  $reportLines += '## Errors Top 5'
  $reportLines += ''
  foreach ($item in $errorSummary) {
    $reportLines += ("- [{0}] {1}" -f $item.Count, $item.Name)
  }
}

$reportLines += ''
$reportLines += '## Conclusion'
$reportLines += ''
if ($failed -eq 0) {
  $reportLines += '- No failed requests in this round.'
} else {
  $reportLines += '- There are failed requests; investigate based on error summary.'
}

$reportLines -join "`r`n" | Out-File -FilePath $reportPath -Encoding utf8
Write-Host "ReportSaved    : $reportPath"

$summaryObj = [PSCustomObject]@{
  mode = $Mode
  baseUrl = $BaseUrl
  reportPath = $reportPath
  reportRound = $ReportRound
  reportDate = $ReportDate
  targetRequests = $TotalRequests
  durationSeconds = $DurationSeconds
  actualRequests = $actualTotalRequests
  concurrency = $Concurrency
  success = $success
  failed = $failed
  successRate = $successRate
  totalTimeMs = $totalMs
  rps = $rps
  avgMs = $avg
  p95Ms = $p95
  maxMs = $max
  statusDist = ($statusGroups -join ', ')
}

if (-not [string]::IsNullOrWhiteSpace($SummaryJsonPath)) {
  $summaryDir = Split-Path -Parent $SummaryJsonPath
  if (-not [string]::IsNullOrWhiteSpace($summaryDir) -and -not (Test-Path $summaryDir)) {
    New-Item -ItemType Directory -Path $summaryDir -Force | Out-Null
  }
  $summaryObj | ConvertTo-Json -Depth 4 | Out-File -FilePath $SummaryJsonPath -Encoding utf8
  Write-Host "SummarySaved   : $SummaryJsonPath"
}
