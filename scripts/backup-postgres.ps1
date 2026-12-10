param(
  [string]$Container = "btc-gateway-regtest-postgres",
  [string]$DbUser = "btcgateway",
  [string]$DbName = "btcgateway_regtest",
  [string]$OutDir = "./backups"
)

$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$stamp = (Get-Date).ToUniversalTime().ToString("yyyyMMddTHHmmssZ")
$outFile = Join-Path $OutDir "${DbName}_${stamp}.sql"

Write-Host "Backing up $DbName from $Container to $outFile..."
docker exec $Container pg_dump -U $DbUser -d $DbName --clean --if-exists | Set-Content -Path $outFile -Encoding utf8
Write-Host "Backup complete: $outFile"
