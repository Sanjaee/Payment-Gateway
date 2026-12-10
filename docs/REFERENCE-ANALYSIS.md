# Reference Analysis: Phantom Wallet UX Adapted for Self-Hosted Bitcoin

> **Scope & Provenance**: This document captures observable user-experience patterns, navigation flows, ergonomic guardrails, and state transitions inspired by Phantom Wallet's consumer UX (per public documentation and product behavior), adapted strictly to a **Bitcoin-only, non-custodial, self-hosted** web wallet built with SvelteKit, Tailwind CSS, `shadcn-svelte`, Go, PostgreSQL, and Bitcoin Core.
>
> **Strict Exclusion**: No proprietary Phantom source code, logos, brand names, multi-chain assets, swaps, NFTs, or fiat market data are reproduced.

---

## 1. Core UX Design Philosophy (Phantom Reference → Bitcoin Adaptation)

| Dimension | Observable Phantom Pattern | BTC Wallet Adaptation (`btc-wallet`) |
| :--- | :--- | :--- |
| **Visual Tone** | High-contrast dark surface hierarchy, soft elevated cards, clear primary CTAs, compact scan-friendly typography | Dark-mode primary theme (`#0B0D12` canvas, `#131722` cards, crisp mono formatting for addresses/TXIDs/satoshis) using Tailwind + `shadcn-svelte` |
| **Balance Hierarchy** | Prominent hero balance + immediate primary actions (`Send`, `Receive`) | Hero balance in **BTC** (`0.02500000 BTC`) + **satoshi equivalent** (`2,500,000 sats`) + breakdown (`Available`, `Pending`, `Locked UTXO`). **Zero fiat/prices/charts** |
| **Onboarding** | Dual paths (Create vs Import), clear recovery phrase backup warning, verification gate before readiness | 12/24-word BIP39 generation via Web Crypto CSPRNG, mandatory phrase verification, local password encrypting browser vault (explicitly labeled as local lock, not seed replacement) |
| **Send Flow** | Step-by-step progressive form (`Asset -> Recipient -> Amount -> Review -> Confirm`) to prevent irreversible mistakes | `Recipient (address/QR) -> Amount (BTC/sats/Max) -> Fee & UTXO Selection -> Full PSBT Review -> Local Password/Sign -> Broadcast -> Confirmation` |
| **Receive Flow** | Large QR code + 1-click Copy with feedback + explicit network warning | BIP84 Native SegWit (`bc1q` / `tb1q` / `bcrt1q`) QR + Copy + derivation index (`m/84'/.../0/i`) + address history + real-time incoming detection |
| **Activity** | Plain-language labels (`Sent`, `Received`, `Pending`), clean +/- indicators, slide/detail sheet with explorer deep link | Status-driven ledger (`Pending`, `Confirming x/6`, `Confirmed`, `Failed`, `Reorged`) + TXID/height/confirmations/fee/UTXO I/O detail; explorer link **only** on Signet/Mainnet, local node panel on Regtest |
| **Settings & Security** | Avatar/menu entry to categorized settings; blurred recovery reveal behind password + anti-screenshot warning; manual + auto lock | Categorized settings (`General`, `Network`, `Security`, `Recovery`, `Wallet Management`, `Address Management`, `About`); strict network switcher isolating all state per chain |

---

## 2. Page Inventory

### 2.1 Public / Lock Gate Routes
| Route | Page Name | Purpose & Key Interactive Elements |
| :--- | :--- | :--- |
| `/` | Entry Router | Checks local encrypted vault existence & unlock session; redirects to `/onboarding`, `/unlock`, or `/dashboard`. |
| `/unlock` | Wallet Unlock Screen | Shown when an encrypted vault exists in browser storage and session key is locked/expired. Password input, show/hide toggle, error feedback, "Forgot password? Restore with recovery phrase" escape hatch. |

### 2.2 Onboarding Routes (`/onboarding/*`)
| Route | Page Name | Purpose & Interactive Elements |
| :--- | :--- | :--- |
| `/onboarding` | Welcome | Value proposition (non-custodial, self-hosted Bitcoin Core, local signing), `Create New Wallet` CTA, `Import Existing Wallet` CTA, active network indicator (`Regtest` default). |
| `/onboarding/create` | Create Wallet — Choose Strength & Generate | Select 12 or 24 words; triggers client-side CSPRNG + BIP39 generation. Displays non-custodial security warning before revealing phrase. |
| `/onboarding/backup` | Recovery Phrase Backup | 12/24 numbered word grid with blur-until-hover/reveal toggle, copy-to-clipboard (with auto-clear warning), explicit checkbox: *"Losing this phrase and backup means permanent loss of funds."* |
| `/onboarding/verify` | Verify Recovery Phrase | Challenges user to select/enter 3–4 randomly sampled word indices from the generated mnemonic to prove offline backup. Blocks progression until all match. |
| `/onboarding/import` | Import Existing Wallet | Supports 12/24-word paste or word-by-word grid with BIP39 wordlist autocomplete + live checksum validation + optional passphrase warning notice + target network selection (`Regtest`/`Signet`/`Mainnet`). |
| `/onboarding/password` | Set Wallet Password | Password + confirm password + strength meter + clear notice: *"Password encrypts local storage on this device only; it cannot recover your seed."* Derives KDF key, encrypts vault, exports **account XPUB/public descriptor only** to Go API. |
| `/onboarding/ready` | Wallet Ready | Success confirmation, derived first receive address preview (`bcrt1q...` / `tb1q...` / `bc1q...`), `Open Wallet` CTA to `/dashboard`. |

### 2.3 Authenticated Main Application Routes
| Route | Page Name | Purpose & Interactive Elements |
| :--- | :--- | :--- |
| `/dashboard` | Wallet Dashboard | Hero Total BTC + sats equivalent; `Available`, `Pending`, `Locked UTXOs` pills; `Send` & `Receive` action buttons; Active receive address chip (copyable); Recent Activity (top 5–10 txs + `View all`); Top bar with Wallet Switcher, Network Indicator, Node/WS Connection Status, Lock button. |
| `/send` | Send Bitcoin (Multi-Step Wizard) | Step 1: Recipient address (paste, webcam/image QR scan, live network/Bech32 validation). Step 2: Amount (`BTC` ↔ `sats` toggle, `Max` minus fee sweep, dust validation). Step 3: Fee rate selector (`Slow` / `Normal` / `Fast` / `Custom sat/vB`) + Automatic vs Manual UTXO coin control (respecting locked UTXOs) + Change output preview. Step 4: Full Transaction Review (inputs, recipient, change, fee BTC/sats/sat-vB, warning checks). Step 5: Unlock/confirm -> Local PSBT build & signing -> Broadcast -> Step 6: Submitted / Confirming status with TXID. |
| `/receive` | Receive Bitcoin | Large crisp QR code (`bitcoin:<addr>`), formatted Native SegWit address (`bc1q`/`tb1q`/`bcrt1q`), 1-click Copy button, derivation path (`m/84'/.../0/i`) & index badge, `Next Unused Address` button, Address History list (index, address, status `Unused`/`Used`, received total, tx count), live incoming payment toast/card. |
| `/activity` | Transaction Activity | Filter tabs (`All`, `Received`, `Sent`, `Pending`, `Confirmed`, `Failed`), search by TXID/address, chronological list with direction, status badge, net BTC/sats delta, confirmations, timestamp. |
| `/activity/[txid]` | Transaction Detail | Full tx summary: Direction, status (`Pending`, `Confirming x/6`, `Confirmed`, `Failed`, `Reorged`), TXID (copy), Block Height & Block Hash, Confirmations, Timestamp, Fee (BTC, sats, sat/vB), Inputs list (txid:vout, value), Outputs list (address, value, badge for `Own Receive` vs `Change` vs `External`). Explorer external link **only** on `Signet`/`Mainnet`; local Bitcoin Core RPC details on `Regtest`. |
| `/settings` | Settings Hub | Categorized navigation list linking to sub-pages below + quick `Lock Wallet` action. |
| `/settings/general` | General Settings | Preferred display emphasis (`BTC primary + sats sub` vs `sats primary + BTC sub`), explorer provider (for Signet/Mainnet only), local Regtest mining shortcut visibility toggle. |
| `/settings/network` | Network Selector | Exclusive radio selector: `Regtest (Local blockchain)` ●, `Signet (Public testing network)` ○, `Mainnet (Real Bitcoin network)` ○. Switching displays isolation guarantee & active node block height; Mainnet requires typed/explicit confirmation modal. |
| `/settings/security` | Security Settings | `Lock Wallet Now`, Auto-Lock Timer (`Immediate`, `1m`, `5m`, `15m`, `1h`), Change Local Password, Recent Security Audit Events (`audit_events`), Web Wallet Security Notice & Hardware Wallet Recommendation. |
| `/settings/recovery` | Recovery Phrase Backup | Password re-authentication gate -> anti-screenshot warning -> blurred 12/24-word reveal with auto-hide timer (30s) -> optional "Verify Backup Again" quiz. |
| `/settings/wallets` | Wallet Management | Switch active wallet, rename wallet label, Create/Import another wallet, view/export **Public Account Descriptor & XPUB**, Remove Local Wallet (requires password + typed confirmation). |
| `/settings/addresses` | Address Management & UTXOs | Browse derived External (`0/*`) & Internal (`1/*`) BIP84 addresses, gap limit counter, UTXO list with **Lock/Unlock UTXO** toggle (persisted via backend `utxos.is_locked` so coin selection avoids frozen UTXOs), trigger address rescan. |
| `/settings/about` | About & Node Diagnostics | Wallet version, non-custodial architecture summary, Bitcoin Core node status (chain, block height, verification progress, peers), ZMQ/WebSocket health, DB sync checkpoint height. |

---

## 3. Navigation Map

```mermaid
flowchart TD
    Entry["/ Entry Guard"] -->|No encrypted vault| Onb["/onboarding Welcome"]
    Entry -->|Vault locked| Unlock["/unlock Password Gate"]
    Entry -->|Vault unlocked| Dash["/dashboard"]

    Onb --> Create["/onboarding/create"]
    Create --> Backup["/onboarding/backup"]
    Backup --> Verify["/onboarding/verify"]
    Verify --> SetPwd["/onboarding/password"]

    Onb --> Import["/onboarding/import"]
    Import --> SetPwd
    SetPwd --> Ready["/onboarding/ready"]
    Ready --> Dash

    Unlock -->|Success| Dash
    Unlock -->|Restore seed| Import

    subgraph AppShell["Authenticated App Shell (Header + Nav Rail/Bottom Bar)"]
        Dash --> Send["/send Wizard"]
        Dash --> Receive["/receive"]
        Dash --> Activity["/activity"]
        Activity --> TxDetail["/activity/[txid]"]
        Dash --> Settings["/settings"]

        Settings --> SGen["/settings/general"]
        Settings --> SNet["/settings/network"]
        Settings --> SSec["/settings/security"]
        Settings --> SRec["/settings/recovery"]
        Settings --> SWal["/settings/wallets"]
        Settings --> SAdm["/settings/addresses"]
        Settings --> SAbt["/settings/about"]
    end

    SSec -->|Lock Now / Idle Timeout| Unlock
    HeaderLock["Header Lock Button"] --> Unlock
```

---

## 4. User Flow Diagrams

### 4.1 Onboarding Flow (Create & Import)
```mermaid
flowchart LR
    W["Welcome"] --> Choice{"User Choice"}
    Choice -->|Create| Gen["Generate 12/24-word BIP39<br/>(Web Crypto CSPRNG)"]
    Gen --> Show["Display & Confirm<br/>Loss Warning"]
    Show --> Quiz["Verify 3-4 Random Words"]
    Quiz -->|Mismatch| Show
    Quiz -->|Match| Pwd["Set Local Password<br/>(KDF + AES-GCM Vault)"]

    Choice -->|Import| Enter["Enter 12/24-word Phrase"]
    Enter --> Val{"Valid BIP39<br/>Checksum?"}
    Val -->|No| Enter
    Val -->|Yes| Pwd

    Pwd --> Derive["Derive BIP84 Account XPUB<br/>Register Public Descriptor with Go API"]
    Derive --> Ready["Wallet Ready -> /dashboard"]
```

### 4.2 Send Bitcoin Flow (PSBT + Local Signing)
```mermaid
flowchart TD
    S0["Click Send on /dashboard"] --> S1["Enter/Scan Recipient Address"]
    S1 --> V1{"Valid Address for<br/>Active Network?"}
    V1 -->|No| E1["Show Cross-Network / Format Error"] --> S1
    V1 -->|Yes| S2["Enter Amount (BTC / sats / Max)"]
    S2 --> V2{"Available >= Amount + Fee<br/>& Output >= Dust (546 sats)?"}
    V2 -->|No| E2["Show Insufficient / Dust Error"] --> S2
    V2 -->|Yes| S3["Select Fee Rate & Coin Control<br/>(Exclude Locked UTXOs)"]
    S3 --> Build["Build Unsigned PSBT<br/>+ Compute Change Output"]
    Build --> Review["Review Screen:<br/>Inputs, Recipient, Change, Fee, Total"]
    Review -->|User Cancels| S3
    Review -->|User Approves| Auth{"Session Unlocked?"}
    Auth -->|Locked / Re-auth| PwdModal["Password Unlock Modal"] --> Sign
    Auth -->|Unlocked| Sign["Local PSBT Signing + Signature Verify<br/>(Browser Only)"]
    Sign --> Broadcast["POST /api/v1/transactions/broadcast<br/>(Signed Raw Tx Hex Only)"]
    Broadcast --> Pending["Submitted -> Waiting Confirmation<br/>(TXID + Pending Balance Update)"]
    Pending -->|WS Event| Confirmed["Confirmed in Block -> Final"]
```

### 4.3 Receive Bitcoin & Realtime Confirmation Flow
```mermaid
flowchart LR
    R0["Open /receive"] --> R1["Fetch Current Unused BIP84 Address<br/>(e.g. m/84'/1'/0'/0/0)"]
    R1 --> R2["Render QR + Address + Path + History"]
    R2 -->|User clicks Next Address| R3["POST /api/v1/addresses/derive-next<br/>Advance External Index"]
    R2 -->|External Sender Pays| ZMQ["Bitcoin Core ZMQ rawtx -> Go Listener"]
    ZMQ --> DB["PostgreSQL: Insert Pending Tx + Output<br/>Emit WS wallet.transaction.detected"]
    DB --> UIPending["UI Updates Pending BTC + Activity Row"]
    UIPending -->|Block Mined -> ZMQ hashblock| Conf["Scanner Updates Confirmations + UTXO<br/>Emit WS wallet.transaction.confirming / confirmed"]
    Conf --> UIAvail["UI Moves Pending BTC -> Available BTC"]
```

### 4.4 Network Switching & State Isolation Flow
```mermaid
flowchart TD
    N0["/settings/network or Header Pill"] --> Select{"Target Network"}
    Select -->|Regtest| Switch["Switch Active Network Store"]
    Select -->|Signet| Switch
    Select -->|Mainnet| Gate["Mainnet Activation Modal:<br/>Confirm Real Funds Risk"]
    Gate -->|Cancel| Keep["Keep Current Network"]
    Gate -->|Confirm| Switch
    Switch --> API["Update wallet_settings.active_network<br/>& Re-scope API + WS Subscription"]
    API --> Derive["Derive Network-Specific XPUB/Addresses<br/>(m/84'/0'/0' vs m/84'/1'/0')"]
    Derive --> Clear["Flush Previous Network Query Cache<br/>Fetch Isolated Snapshot"]
```

---

## 5. Component Inventory (`apps/web/src/lib/components/`)

| Category | Component Name | Responsibility & `shadcn-svelte` Primitives |
| :--- | :--- | :--- |
| **Layout** | `AppShell.svelte` | Responsive shell: desktop sidebar rail + mobile bottom nav + top header bar. |
| **Layout** | `TopBar.svelte` | Wallet switcher dropdown, network pill badge, node/WS live indicator, Lock button. |
| **Layout** | `NetworkBadge.svelte` | Color-coded badge (`Regtest` emerald/amber local, `Signet` sky, `Mainnet` orange) with click-to-switch shortcut. |
| **Layout** | `ConnectionBanner.svelte` | Non-intrusive banner when WebSocket reconnects or Bitcoin Core node is unreachable/syncing. |
| **Balance** | `BalanceCard.svelte` | Hero BTC balance + sats equivalent + Available / Pending / Locked UTXO breakdown (`Card`, `Badge`, `Skeleton`). |
| **Balance** | `AmountDisplay.svelte` | Consistent formatter rendering exact 8-decimal BTC and comma-separated sats; enforces zero-fiat rule. |
| **Onboarding** | `MnemonicGrid.svelte` | Indexed 12/24-word pill grid supporting view-blur, reveal toggle, and import edit/autocomplete modes. |
| **Onboarding** | `PhraseQuiz.svelte` | Random-index word verification challenge before completing wallet creation. |
| **Onboarding** | `PasswordForm.svelte` | Password + confirmation + strength bar + local-encryption disclaimer (`Input`, `Progress`, `Alert`). |
| **Send** | `AddressInput.svelte` | Paste button, QR upload/camera scan trigger, live Bech32/network validation feedback. |
| **Send** | `BtcAmountInput.svelte` | Dual `BTC`/`sats` unit toggle, `Max` sweep button, live balance check. |
| **Send** | `FeeSelector.svelte` | Fee rate tiers (`Slow`/`Normal`/`Fast`/`Custom sat/vB`) sourced from Bitcoin Core `estimatesmartfee`. |
| **Send** | `UtxoSelectorDialog.svelte` | Optional manual coin-control `Dialog` displaying UTXOs, confirmations, and locked status. |
| **Send** | `TxReviewCard.svelte` | Pre-sign PSBT verification summary (inputs, outputs, change, fee, total, risk warnings). |
| **Receive** | `ReceiveQrCard.svelte` | SVG QR code (`bitcoin:<addr>`), copyable monospace address, derivation path badge, next-address button. |
| **Receive** | `AddressHistoryTable.svelte` | Tabular list of derived addresses (`index`, `address`, `status`, `received sats`, `tx count`). |
| **Activity** | `ActivityList.svelte` | Grouped/filtered transaction rows with direction icon, status pill, net delta, confirmations. |
| **Activity** | `TxDetailView.svelte` | Full TXID, block info, confirmations, fee stats, I/O breakdown, conditional explorer / Regtest node link. |
| **Security** | `LockOverlay.svelte` | Fullscreen/route guard when wallet is locked; zeroes in-memory secrets on lock. |
| **Security** | `RevealSecretDialog.svelte` | Password-gated modal for revealing recovery phrase with auto-hide countdown & warnings. |
| **Dev/Regtest** | `RegtestQuickPanel.svelte` | Visible **only** when active network is `regtest`: one-click faucet fund & mine blocks via Regtest API helper for local testing. |

---

## 6. UI State Matrix

| State | Trigger Condition | Visual & Behavioral Contract |
| :--- | :--- | :--- |
| **Locked** | Fresh browser reload, idle auto-lock timer elapsed, or user clicks `Lock` | In-memory seed/xprv cleared immediately; redirect to `/unlock`; no balances or addresses exposed until password decrypts vault. |
| **Loading / Initial Sync** | Fetching initial snapshot or node still scanning | `Skeleton` placeholders for balance/activity + non-blocking sync progress (`Synced block X / Y`). |
| **Empty (New Wallet)** | Zero transactions & zero UTXOs on active network | `0.00000000 BTC / 0 sats`; friendly empty-state card with direct `Receive BTC` (and `Mine / Fund Regtest` shortcut on Regtest). |
| **Pending (0-conf)** | Tx detected in mempool via ZMQ `rawtx` or own broadcast | Incoming funds appear under `Pending BTC` (not `Available`); outgoing funds deduct spendable UTXOs to prevent accidental double-spend; badge `Pending (Mempool)`. |
| **Confirming (1–5 conf)** | Tx included in mined block, `< 6` confirmations | Badge `Confirming (k/6)` with progress indicator; once `>= 1` conf, funds become spendable under standard confirmation policy (configurable/clear indicator). |
| **Confirmed (6+ conf)** | `confirmations >= 6` | Solid `Confirmed` badge; block height and timestamp locked in. |
| **Reorged** | Blockchain listener detects canonical chain tip mismatch affecting a previously seen block/tx | Activity row highlights `Reorged / Unconfirmed`, balance rolls back to canonical UTXO state immediately via `wallet.transaction.reorged`, toast notifies user. |
| **Failed / Dropped** | Broadcast rejected by node or mempool tx evicted/replaced | Status `Failed` with exact sanitized RPC error reason; reserved local UTXO state released on reconciliation. |
| **WS Reconnecting** | WebSocket dropped due to API restart or network drop | Amber status chip `Reconnecting...`; exponential backoff reconnect -> automatically calls snapshot REST endpoints to reconcile missed events. |
| **Node Disconnected** | Go API reports Bitcoin Core RPC offline | Red status chip `Bitcoin Core Offline`; cached read-only history remains visible; **Send / Broadcast / Fee estimation disabled** with clear message. |
| **Validation / Guard Errors** | Wrong-network address (`bc1q` on Regtest), invalid Bech32 checksum, dust (`< 546 sats`), insufficient funds incl. fee | Inline red `Alert` blocking progression to Review/Sign step; specifies exact discrepancy in sats. |
