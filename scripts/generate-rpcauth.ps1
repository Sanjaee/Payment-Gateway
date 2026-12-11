<#
.SYNOPSIS
    Generates a salted HMAC-SHA256 `rpcauth=` line for Bitcoin Core (bitcoin.conf).
.DESCRIPTION
    Replaces plaintext `rpcuser`/`rpcpassword` in production bitcoin.conf files.
    Uses a CSPRNG salt and HMAC-SHA256 matching Bitcoin Core's share/rpcauth/rpcauth.py format.
.EXAMPLE
    .\scripts\generate-rpcauth.ps1 -Username btcwallet_mainnet
#>
param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[a-zA-Z0-9_-]{3,64}$')]
    [string]$Username
)

$ErrorActionPreference = 'Stop'

$passBytes = New-Object byte[] 32
$saltBytes = New-Object byte[] 16
$rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
try {
    $rng.GetBytes($passBytes)
    $rng.GetBytes($saltBytes)
} finally {
    $rng.Dispose()
}

$password = [Convert]::ToBase64String($passBytes).TrimEnd('=').Replace('+', '-').Replace('/', '_')
$saltHex = ([BitConverter]::ToString($saltBytes) -replace '-', '').ToLowerInvariant()

$hmac = New-Object System.Security.Cryptography.HMACSHA256 (,[System.Text.Encoding]::UTF8.GetBytes($saltHex))
try {
    $hashBytes = $hmac.ComputeHash([System.Text.Encoding]::UTF8.GetBytes($password))
} finally {
    $hmac.Dispose()
}
$hashHex = ([BitConverter]::ToString($hashBytes) -replace '-', '').ToLowerInvariant()

Write-Output ""
Write-Output "# Add this line to deployments/mainnet/bitcoin.conf (and remove rpcuser/rpcpassword):"
Write-Output "rpcauth=${Username}:${saltHex}`$${hashHex}"
Write-Output ""
Write-Output "# Set these in deployments/mainnet/.env:"
Write-Output "BITCOIN_RPC_USER=${Username}"
Write-Output "BITCOIN_RPC_PASS=${password}"
Write-Output ""
