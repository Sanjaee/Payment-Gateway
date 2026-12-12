import { describe, expect, it } from 'vitest';
import { AdminUsersResponseSchema } from './schemas';

describe('AdminUsersResponseSchema', () => {
  it('parses a valid admin users response with active and suspended users', () => {
    const sample = {
      network: 'signet',
      summary: {
        total_users: 2,
        active_users: 1,
        suspended_users: 1,
        wallets_connected: 1,
        total_confirmed_sats: 120000,
        total_unconfirmed_sats: 12000,
        total_invoices: 5,
        total_withdrawals: 2,
        total_platform_fee_sats: 1200
      },
      users: [
        {
          id: '11111111-1111-1111-1111-111111111111',
          email: 'admin@example.com',
          email_verified: true,
          full_name: 'Gateway Admin',
          status: 'active',
          is_admin: true,
          created_at: '2026-12-12T00:00:00Z',
          merchant_id: '22222222-2222-2222-2222-222222222222',
          merchant_name: 'Admin Store',
          has_wallet: true,
          wallet_label: 'Primary Wallet',
          master_fingerprint: 'a1b2c3d4',
          wallet_created_at: '2026-12-12T00:05:00Z',
          confirmed_sats: 120000,
          unconfirmed_sats: 12000,
          total_balance_sats: 132000,
          invoice_count: 5,
          paid_invoice_count: 3,
          withdrawal_count: 2,
          platform_fee_paid_sats: 1200,
          active_api_keys: 1,
          active_sessions: 1,
          last_seen_at: '2026-12-12T01:00:00Z'
        },
        {
          id: '33333333-3333-3333-3333-333333333333',
          email: 'suspended@example.com',
          email_verified: true,
          full_name: 'Suspended Merchant',
          status: 'suspended',
          is_admin: false,
          created_at: '2026-12-11T00:00:00Z',
          merchant_id: null,
          merchant_name: '',
          has_wallet: false,
          wallet_label: '',
          master_fingerprint: '',
          wallet_created_at: null,
          confirmed_sats: 0,
          unconfirmed_sats: 0,
          total_balance_sats: 0,
          invoice_count: 0,
          paid_invoice_count: 0,
          withdrawal_count: 0,
          platform_fee_paid_sats: 0,
          active_api_keys: 0,
          active_sessions: 0,
          last_seen_at: null
        }
      ],
      total_filtered: 2,
      limit: 500,
      offset: 0
    };

    const parsed = AdminUsersResponseSchema.parse(sample);
    expect(parsed.users).toHaveLength(2);
    expect(parsed.users[0]?.is_admin).toBe(true);
    expect(parsed.users[1]?.status).toBe('suspended');
  });

  it('rejects invalid user status values and missing summary totals', () => {
    expect(() =>
      AdminUsersResponseSchema.parse({
        network: 'signet',
        summary: {},
        users: [{ status: 'deleted' }],
        total_filtered: 1,
        limit: 10,
        offset: 0
      })
    ).toThrow();
  });
});
