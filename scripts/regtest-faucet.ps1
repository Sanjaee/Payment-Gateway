param(
  [Parameter(Mandatory=$true)][string]$Address,
  [string]$AmountBtc = "0.5",
  [int]$MineBlocks = 1
)

$json = @{
  address = $Address
  amount_btc = $AmountBtc
  mine_blocks = $MineBlocks
} | ConvertTo-Json

Invoke-RestMethod -Uri "http://localhost:3000/api/v1/regtest/faucet" -Method POST -ContentType "application/json" -Body $json | ConvertTo-Json -Depth 4
