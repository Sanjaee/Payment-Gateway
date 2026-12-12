import { z } from 'zod';

export const WalletAccountSchema = z.object({
  id: z.string(),
  purpose: z.enum(['bip84', 'bip86']),
  account_index: z.number(),
  derivation_path: z.string(),
  account_xpub: z.string(),
  external_descriptor: z.string(),
  internal_descriptor: z.string(),
  next_external_index: z.number(),
  next_internal_index: z.number(),
  gap_limit: z.number(),
  primary_address: z.string()
});

export const WalletSummarySchema = z.object({
  id: z.string(),
  merchant_id: z.string(),
  network: z.enum(['regtest', 'signet', 'mainnet']),
  label: z.string(),
  master_fingerprint: z.string(),
  mnemonic_word_count: z.number(),
  has_bip39_passphrase: z.boolean(),
  is_active: z.boolean().optional().default(true),
  created_at: z.string(),
  accounts: z.array(WalletAccountSchema).default([])
});

export const WalletBalancesSchema = z.object({
  confirmed_sats: z.number(),
  unconfirmed_sats: z.number(),
  total_sats: z.number(),
  spendable_sats: z.number(),
  total_received_sats: z.number(),
  total_withdrawn_sats: z.number(),
  utxo_count: z.number()
});

export const InvoicePaymentSchema = z.object({
  id: z.string(),
  txid: z.string(),
  vout: z.number(),
  amount_sats: z.number(),
  confirmations: z.number(),
  block_height: z.number().nullable().optional(),
  status: z.string(),
  detected_at: z.string(),
  confirmed_at: z.string().nullable().optional()
});

export const InvoiceSchema = z.object({
  id: z.string(),
  public_id: z.string(),
  merchant_id: z.string(),
  network: z.enum(['regtest', 'signet', 'mainnet']),
  external_id: z.string(),
  description: z.string(),
  required_sats: z.number(),
  btc_amount: z.string(),
  received_sats: z.number(),
  received_btc: z.string().optional(),
  confirmed_sats: z.number(),
  confirmed_btc: z.string().optional(),
  remaining_sats: z.number().optional(),
  remaining_btc: z.string().optional(),
  overpaid_sats: z.number().optional(),
  overpaid_btc: z.string().optional(),
  required_confirmations: z.number(),
  deposit_address: z.string(),
  script_type: z.enum(['bip84', 'bip86']),
  derivation_index: z.number(),
  qr: z.string().optional().default(''),
  invoice_url: z.string().optional().default(''),
  status: z.enum([
    'pending',
    'detected',
    'confirming',
    'confirmed',
    'underpaid',
    'overpaid',
    'expired',
    'late_payment',
    'failed'
  ]),
  checkout_url: z.string().optional().default(''),
  success_url: z.string(),
  cancel_url: z.string(),
  expires_at: z.string(),
  paid_at: z.string().nullable().optional(),
  confirmed_at: z.string().nullable().optional(),
  created_at: z.string(),
  payments: z.array(InvoicePaymentSchema).optional().default([])
});

export const SelectedUTXORefSchema = z.object({
  txid: z.string(),
  vout: z.number(),
  amount_sats: z.number(),
  address: z.string(),
  purpose: z.enum(['bip84', 'bip86']),
  chain: z.enum(['external', 'internal']),
  derivation_index: z.number(),
  script_pubkey_hex: z.string(),
  pubkey_hex: z.string(),
  master_fingerprint: z.string()
});

export const WithdrawalSchema = z.object({
  id: z.string(),
  public_id: z.string(),
  merchant_id: z.string(),
  wallet_id: z.string(),
  network: z.enum(['regtest', 'signet', 'mainnet']),
  destination_address: z.string(),
  amount_sats: z.number(),
  fee_sats: z.number(),
  fee_rate_sat_vb: z.number(),
  platform_fee_sats: z.number().optional().default(0),
  platform_fee_address: z.string().optional().default(''),
  platform_fee_index: z.number().nullable().optional(),
  platform_fee_bps: z.number().optional().default(0),
  change_address: z.string(),
  change_index: z.number().nullable().optional(),
  change_sats: z.number(),
  unsigned_psbt_base64: z.string(),
  selected_utxos: z.array(SelectedUTXORefSchema).default([]),
  txid: z.string(),
  status: z.enum([
    'pending_signature',
    'broadcast',
    'confirming',
    'confirmed',
    'failed',
    'cancelled'
  ]),
  confirmations: z.number(),
  created_at: z.string(),
  broadcast_at: z.string().nullable().optional(),
  confirmed_at: z.string().nullable().optional()
});

export const TransactionItemSchema = z.object({
  id: z.string(),
  txid: z.string(),
  block_hash: z.string().nullable().optional(),
  block_height: z.number().nullable().optional(),
  confirmations: z.number(),
  fee_sats: z.number(),
  vsize: z.number(),
  status: z.string(),
  direction: z.enum(['incoming', 'outgoing']),
  amount_sats: z.number(),
  address: z.string(),
  sender_address: z.string(),
  invoice_id: z.string().optional().default(''),
  timestamp: z.string()
});

export const AuthMeSchema = z.object({
  user: z.object({
    id: z.string(),
    merchant_id: z.string(),
    email: z.string(),
    full_name: z.string(),
    avatar_url: z.string()
  }),
  csrf_token: z.string(),
  has_wallet: z.boolean(),
  wallet: WalletSummarySchema.nullable().optional(),
  wallets: z.array(WalletSummarySchema).optional().default([]),
  auth_method: z.enum(['google', 'wallet']).optional().default('google'),
  can_manage_multi_wallet: z.boolean().optional().default(false),
  network: z.enum(['regtest', 'signet', 'mainnet']),
  is_admin: z.boolean().optional().default(false)
});

export const AdminUserRowSchema = z.object({
  id: z.string(),
  email: z.string(),
  email_verified: z.boolean(),
  full_name: z.string(),
  status: z.enum(['active', 'suspended']),
  is_admin: z.boolean(),
  created_at: z.string(),
  merchant_id: z.string().nullable().optional(),
  merchant_name: z.string(),
  has_wallet: z.boolean(),
  wallet_label: z.string(),
  master_fingerprint: z.string(),
  wallet_created_at: z.string().nullable().optional(),
  confirmed_sats: z.number(),
  unconfirmed_sats: z.number(),
  total_balance_sats: z.number(),
  invoice_count: z.number(),
  paid_invoice_count: z.number(),
  withdrawal_count: z.number(),
  platform_fee_paid_sats: z.number(),
  active_api_keys: z.number(),
  active_sessions: z.number(),
  last_seen_at: z.string().nullable().optional()
});

export const AdminUsersSummarySchema = z.object({
  total_users: z.number(),
  active_users: z.number(),
  suspended_users: z.number(),
  wallets_connected: z.number(),
  total_confirmed_sats: z.number(),
  total_unconfirmed_sats: z.number(),
  total_invoices: z.number(),
  total_withdrawals: z.number(),
  total_platform_fee_sats: z.number()
});

export const AdminUsersResponseSchema = z.object({
  network: z.enum(['regtest', 'signet', 'mainnet']),
  summary: AdminUsersSummarySchema,
  users: z.array(AdminUserRowSchema),
  total_filtered: z.number(),
  limit: z.number(),
  offset: z.number()
});

export type WalletSummary = z.infer<typeof WalletSummarySchema>;
export type WalletBalances = z.infer<typeof WalletBalancesSchema>;
export type InvoiceRecord = z.infer<typeof InvoiceSchema>;
export type WithdrawalRecord = z.infer<typeof WithdrawalSchema>;
export type TransactionListItem = z.infer<typeof TransactionItemSchema>;
export type AuthMeResponse = z.infer<typeof AuthMeSchema>;
export type AdminUserRow = z.infer<typeof AdminUserRowSchema>;
export type AdminUsersSummary = z.infer<typeof AdminUsersSummarySchema>;
export type AdminUsersResponse = z.infer<typeof AdminUsersResponseSchema>;
