param(
  [string]$AppAddr = ':8080',
  [string]$MySQLDsn = 'app:app@tcp(127.0.0.1:3307)/minifinance?charset=utf8mb4&parseTime=True&loc=Local',
  [string]$RedisAddr = '127.0.0.1:6379',
  [string]$RabbitUrl = 'amqp://guest:guest@127.0.0.1:5672/',
  [string]$RabbitQueue = 'settlement.trigger',
  [string]$RabbitDLQ = 'settlement.dlq',
  [int]$OutboxTickMs = 1000,
  [int]$MaxOutboxRetry = 5
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

Push-Location (Join-Path $PSScriptRoot '..')
try {
  Write-Host '[1/3] Starting infra containers (mysql, redis, rabbitmq)...'
  docker compose up -d mysql redis rabbitmq

  Write-Host '[2/3] Exporting runtime env (mysql + redis + rabbitmq)...'
  $env:APP_ADDR = $AppAddr
  $env:STORE_BACKEND = 'mysql'
  $env:MYSQL_DSN = $MySQLDsn
  $env:REDIS_ADDR = $RedisAddr
  $env:ENABLE_RABBITMQ = 'true'
  $env:RABBITMQ_URL = $RabbitUrl
  $env:RABBITMQ_QUEUE = $RabbitQueue
  $env:RABBITMQ_DLQ = $RabbitDLQ
  $env:OUTBOX_TICK_MS = [string]$OutboxTickMs
  $env:MAX_OUTBOX_RETRY = [string]$MaxOutboxRetry

  Write-Host '[3/3] Running backend...'
  go run ./cmd/server
}
finally {
  Pop-Location
}
