param(
  [string]$MetricsUrl = "http://localhost:8080/metrics"
)

$content = Invoke-WebRequest -UseBasicParsing $MetricsUrl
$body = $content.Content

$dead = 0
if ($body -match "minifinance_outbox_dead_total\s+([0-9\.]+)") {
  $dead = [double]$Matches[1]
}

Write-Host "outbox_dead_total=$dead"
if ($dead -gt 0) {
  Write-Host "SLO WARNING: dead-letter exists"
  exit 1
}

Write-Host "SLO OK"
