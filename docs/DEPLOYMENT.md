# Deployment Guide — Regtest, Signet & Mainnet

## Environments
- **Regtest (`deployments/regtest/`)**: Default local stack on `http://localhost:3000` with `OAUTH_REGTEST_STUB_ENABLED=true`.
- **Signet (`deployments/signet/`)**: Public Bitcoin test network (`OAUTH_REGTEST_STUB_ENABLED=false`, requires real Google OAuth & strong `SESSION_SECRET`/`WEBHOOK_ENC_KEY`).
- **Mainnet (`deployments/mainnet/`)**: Production TLS Nginx + HSTS + strict rate limits + `MAINNET_ENABLED=true` explicit activation gate.

## Production VPS Checklist
1. Copy `deployments/mainnet/.env.example` to `deployments/mainnet/.env` and set strong random values for `POSTGRES_PASSWORD`, `BITCOIN_RPC_PASS`, `SESSION_SECRET`, `WEBHOOK_ENC_KEY` (64 hex chars), and Google OAuth credentials.
2. Provision Let's Encrypt TLS certificates at `/etc/letsencrypt/live/gateway/`.
3. Set `MAINNET_ENABLED=true` only after completing Regtest and Signet validation.
4. Schedule periodic PostgreSQL backups via `scripts/backup-postgres.sh`.
