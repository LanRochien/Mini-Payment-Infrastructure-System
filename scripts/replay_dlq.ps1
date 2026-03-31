param(
  [string]$BaseUrl = "http://localhost:8080",
  [int]$Limit = 50
)

$messages = Invoke-RestMethod -Method Get -Uri "$BaseUrl/api/v1/dlq/messages?limit=$Limit"
if (-not $messages.data -or $messages.data.Count -eq 0) {
  Write-Host "No dead letters to replay"
  exit 0
}

foreach ($item in $messages.data) {
  $body = @{ msg_id = $item.msg_id } | ConvertTo-Json
  try {
    Invoke-RestMethod -Method Post -Uri "$BaseUrl/api/v1/dlq/replay" -ContentType "application/json" -Body $body | Out-Null
    Write-Host "Replayed: $($item.msg_id)"
  } catch {
    Write-Host "Replay failed: $($item.msg_id) - $($_.Exception.Message)"
  }
}
