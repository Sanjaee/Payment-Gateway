---
trigger: always_on
---

# Security Engineering Policy (btc-gateway)

Follow [SECURITY.md](../../SECURITY.md) on every code change, architecture review, and security audit:

1. **Standards**: Enforce **OWASP ASVS 5.0**, **OWASP Top 10**, **NIST SSDF**, **CWE Top 25**, Least Privilege, Defense in Depth, and Zero Trust.
2. **Non-Custodial Boundary**: Private keys, seeds, mnemonics, `xprv`/`tprv`, and unencrypted vault secrets MUST remain exclusively inside the browser. Never transmit, log, or store them in Go services or PostgreSQL.
3. **PSBT Verification**: Client signing MUST validate destination, integer satoshi amount, local change derivation ownership, input `witnessUtxo.script` ownership, `SIGHASH_ALL`, and an independent client fee cap against user-supplied values (never blindly trust server `/prepare` metadata). Backend MUST verify inputs, witnesses, outputs, and PSBT TTL before `sendrawtransaction`.
4. **Input, Error & Secret Discipline**: Use strictly parameterized SQL (`pgx`), bounds-checked integer conversions (`address.SafeBIP32Index` / `address.SafeUint32`), URL/SSRF guards (`security.ValidateWebhookURL`, `security.ValidatePublicURL`, `security.SafeDialContext`), `s.writeInternalError` for 500s, and immutable `audit_logs` / `ledger_entries`.
5. **Never Weaken Security**: Never disable security checks, downgrade crypto, trust client-side auth claims, bypass SSRF/CORS/CSRF/IP allowlist checks, or mark vulnerabilities fixed without regression tests and scanner verification (`go vet`, `gosec`, `govulncheck`, `npm audit`, TypeScript/Vitest).
6. **Available AI Security Skills**: Consult installed global skills when reviewing relevant domains (`security-audit`, `code-security`, `semgrep`, `sharp-edges`, `audit-context-building`, `constant-time-analysis`, `supply-chain-risk-auditor`, `differential-review`, `go-security`, `react-security`, `database-security`, `container-hardening`, `session-management-cookies`).
