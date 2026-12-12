'use client';

import React, { useMemo, useState } from 'react';
import {
  type ColumnDef,
  type PaginationState,
  type SortingState,
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable
} from '@tanstack/react-table';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronLeft,
  ChevronRight,
  Download,
  RefreshCw,
  Search,
  ShieldAlert,
  ShieldCheck,
  UserCheck,
  UserX
} from 'lucide-react';
import { DashboardShell } from '@/components/layout/DashboardShell';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label,
  Modal,
  StatusBadge
} from '@/components/ui/primitives';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@/components/ui/select';
import { apiRequest, fetchAuthMe } from '@/lib/api/client';
import { AdminUsersResponseSchema, type AdminUserRow } from '@/lib/api/schemas';
import { toast } from '@/lib/stores/toastStore';
import { formatBtcFromSats, formatDateTime, formatSats } from '@/lib/utils';

type StatusTarget = {
  user: AdminUserRow;
  nextStatus: 'active' | 'suspended';
};

function SortIcon({ sorted }: { sorted: false | 'asc' | 'desc' }) {
  if (sorted === 'asc') return <ArrowUp className="h-3.5 w-3.5 text-[#F7931A]" />;
  if (sorted === 'desc') return <ArrowDown className="h-3.5 w-3.5 text-[#F7931A]" />;
  return <ArrowUpDown className="h-3.5 w-3.5 opacity-50" />;
}

export default function AdminUsersPage() {
  const queryClient = useQueryClient();
  const [globalFilter, setGlobalFilter] = useState('');
  const [statusFilter, setStatusFilter] = useState<'' | 'active' | 'suspended'>('');
  const [walletFilter, setWalletFilter] = useState<'' | 'connected' | 'none'>('');
  const [sorting, setSorting] = useState<SortingState>([{ id: 'created_at', desc: true }]);
  const [pagination, setPagination] = useState<PaginationState>({ pageIndex: 0, pageSize: 10 });
  const [statusTarget, setStatusTarget] = useState<StatusTarget | null>(null);
  const [reason, setReason] = useState('');
  const [mutationError, setMutationError] = useState('');

  const { data: me } = useQuery({ queryKey: ['auth-me'], queryFn: fetchAuthMe });

  const { data, isLoading, isError, refetch, isFetching } = useQuery({
    queryKey: ['admin-users'],
    queryFn: async () => {
      const raw = await apiRequest<unknown>('/api/v1/admin/users?limit=500');
      return AdminUsersResponseSchema.parse(raw);
    },
    enabled: Boolean(me?.is_admin),
    retry: false
  });

  const statusMutation = useMutation({
    mutationFn: async (input: { id: string; status: 'active' | 'suspended'; reason: string }) =>
      apiRequest<{ user: { id: string; email: string; status: string }; revoked_sessions: number }>(
        `/api/v1/admin/users/${encodeURIComponent(input.id)}/status`,
        {
          method: 'PATCH',
          body: JSON.stringify({
            status: input.status,
            reason: input.reason.trim()
          })
        }
      ),
    onSuccess: (res, vars) => {
      setStatusTarget(null);
      setReason('');
      setMutationError('');
      void queryClient.invalidateQueries({ queryKey: ['admin-users'] });
      toast({
        title: vars.status === 'suspended' ? 'User Suspended' : 'User Reactivated',
        description:
          vars.status === 'suspended'
            ? `${res.user.email} suspended (${res.revoked_sessions} sessions revoked)`
            : `${res.user.email} account reactivated`
      });
    },
    onError: (err) => {
      setMutationError(err instanceof Error ? err.message : 'Failed to update user status');
    }
  });

  const filteredData = useMemo(() => {
    const rows = data?.users ?? [];
    return rows.filter((row) => {
      if (statusFilter && row.status !== statusFilter) return false;
      if (walletFilter === 'connected' && !row.has_wallet) return false;
      if (walletFilter === 'none' && row.has_wallet) return false;
      return true;
    });
  }, [data?.users, statusFilter, walletFilter]);

  const columns = useMemo<ColumnDef<AdminUserRow>[]>(
    () => [
      {
        accessorKey: 'email',
        header: 'User / Merchant',
        cell: ({ row }) => {
          const u = row.original;
          const initial = (u.full_name || u.email || 'U').trim().charAt(0).toUpperCase();
          return (
            <div className="flex items-center gap-2.5 min-w-[210px]">
              <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full border border-[var(--border)] bg-[var(--surface-muted)] text-xs font-semibold text-[var(--fg)]">
                {initial}
              </div>
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <span className="truncate font-medium text-[var(--fg)]">
                    {u.full_name || u.email}
                  </span>
                  {u.is_admin && <Badge tone="bitcoin">ADMIN</Badge>}
                </div>
                <div className="truncate text-[11px] text-[var(--fg-muted)]">{u.email}</div>
                {u.merchant_name && (
                  <div className="truncate text-[10px] text-[var(--fg-muted)]/80">
                    Merchant: {u.merchant_name}
                  </div>
                )}
              </div>
            </div>
          );
        }
      },
      {
        accessorKey: 'status',
        header: 'Status',
        cell: ({ row }) => <StatusBadge status={row.original.status} />
      },
      {
        id: 'wallet',
        accessorFn: (row) => (row.has_wallet ? 1 : 0),
        header: 'Non-Custodial Wallet',
        cell: ({ row }) => {
          const u = row.original;
          if (!u.has_wallet) {
            return <Badge tone="neutral">Not Setup</Badge>;
          }
          return (
            <div className="space-y-0.5">
              <Badge tone="success">Connected</Badge>
              {u.master_fingerprint && (
                <div className="text-[11px] font-mono text-[var(--fg-muted)]">
                  fp: {u.master_fingerprint}
                </div>
              )}
            </div>
          );
        }
      },
      {
        id: 'balance',
        accessorFn: (row) => row.total_balance_sats,
        header: 'BTC Balance',
        cell: ({ row }) => {
          const u = row.original;
          return (
            <div className="tabular-nums">
              <div className="font-medium text-[var(--fg)]">
                {formatBtcFromSats(u.confirmed_sats)} BTC
              </div>
              <div className="text-[11px] text-[var(--fg-muted)]">
                {formatSats(u.confirmed_sats)} sats
                {u.unconfirmed_sats > 0 && (
                  <span className="text-amber-400">
                    {' '}
                    (+{formatSats(u.unconfirmed_sats)} mempool)
                  </span>
                )}
              </div>
            </div>
          );
        }
      },
      {
        id: 'activity',
        accessorFn: (row) => row.invoice_count + row.withdrawal_count,
        header: 'Activity',
        cell: ({ row }) => {
          const u = row.original;
          return (
            <div className="tabular-nums text-[11px] space-y-0.5">
              <div>
                <span className="font-medium text-[var(--fg)]">{u.invoice_count}</span> inv (
                {u.paid_invoice_count} paid) ·{' '}
                <span className="font-medium text-[var(--fg)]">{u.withdrawal_count}</span> wd
              </div>
              <div className="text-[var(--fg-muted)]">
                {u.active_api_keys} keys · {u.active_sessions} sessions
              </div>
            </div>
          );
        }
      },
      {
        accessorKey: 'platform_fee_paid_sats',
        header: 'Platform Fees',
        cell: ({ row }) => {
          const sats = row.original.platform_fee_paid_sats;
          return (
            <div className="tabular-nums">
              <div className="font-semibold text-emerald-400">
                +{formatBtcFromSats(sats)} BTC
              </div>
              <div className="text-[11px] text-[var(--fg-muted)]">{formatSats(sats)} sats</div>
            </div>
          );
        }
      },
      {
        accessorKey: 'created_at',
        header: 'Last Seen / Joined',
        cell: ({ row }) => {
          const u = row.original;
          return (
            <div className="text-[11px] text-[var(--fg-muted)] tabular-nums">
              <div className="text-[var(--fg)]">
                {u.last_seen_at ? formatDateTime(u.last_seen_at) : 'No active session'}
              </div>
              <div>Joined {formatDateTime(u.created_at)}</div>
            </div>
          );
        }
      },
      {
        id: 'actions',
        enableSorting: false,
        header: 'Action',
        cell: ({ row }) => {
          const u = row.original;
          const isProtected = u.is_admin || u.id === me?.user.id;
          if (isProtected) {
            return (
              <span className="inline-flex items-center gap-1 text-[11px] text-[var(--fg-muted)]">
                <ShieldCheck className="h-3.5 w-3.5 text-emerald-400" /> Protected
              </span>
            );
          }
          if (u.status === 'active') {
            return (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-red-400 border-red-500/30 hover:bg-red-500/10"
                onClick={() => {
                  setMutationError('');
                  setReason('');
                  setStatusTarget({ user: u, nextStatus: 'suspended' });
                }}
              >
                <UserX className="h-3.5 w-3.5" /> Suspend
              </Button>
            );
          }
          return (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="text-emerald-400 border-emerald-500/30 hover:bg-emerald-500/10"
              onClick={() => {
                setMutationError('');
                setReason('');
                setStatusTarget({ user: u, nextStatus: 'active' });
              }}
            >
              <UserCheck className="h-3.5 w-3.5" /> Reactivate
            </Button>
          );
        }
      }
    ],
    [me?.user.id]
  );

  const table = useReactTable({
    data: filteredData,
    columns,
    state: {
      sorting,
      globalFilter,
      pagination
    },
    onSortingChange: setSorting,
    onGlobalFilterChange: (updater) => {
      setGlobalFilter(updater);
      setPagination((prev) => ({ ...prev, pageIndex: 0 }));
    },
    onPaginationChange: setPagination,
    globalFilterFn: (row, _columnId, filterValue) => {
      const q = String(filterValue ?? '')
        .trim()
        .toLowerCase();
      if (!q) return true;
      const u = row.original;
      return (
        u.email.toLowerCase().includes(q) ||
        u.full_name.toLowerCase().includes(q) ||
        u.merchant_name.toLowerCase().includes(q) ||
        u.master_fingerprint.toLowerCase().includes(q)
      );
    },
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel()
  });

  if (me && !me.is_admin) {
    return (
      <DashboardShell>
        <Alert tone="danger" title="Admin Access Required">
          <div className="flex items-center gap-2">
            <ShieldAlert className="h-4 w-4 shrink-0" />
            <span>
              Your account ({me.user.email}) is not listed in{' '}
              <code className="font-mono">ADMIN_EMAILS</code>.
            </span>
          </div>
        </Alert>
      </DashboardShell>
    );
  }

  const summary = data?.summary;
  const activeNet = data?.network ?? me?.network ?? 'signet';
  const csvParams = new URLSearchParams({ format: 'csv' });
  if (statusFilter) csvParams.set('status', statusFilter);
  if (walletFilter) csvParams.set('wallet', walletFilter);
  const csvHref = `/api/v1/admin/users?${csvParams.toString()}`;

  const totalFilteredRows = table.getFilteredRowModel().rows.length;
  const pageCount = Math.max(1, table.getPageCount());
  const currentPageRows = table.getRowModel().rows.length;
  const startIndex =
    totalFilteredRows === 0 ? 0 : pagination.pageIndex * pagination.pageSize + 1;
  const endIndex =
    totalFilteredRows === 0 ? 0 : startIndex + currentPageRows - 1;
  const walletAdoptionPct =
    summary && summary.total_users > 0
      ? Math.round((summary.wallets_connected / summary.total_users) * 100)
      : 0;

  return (
    <DashboardShell>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <h1 className="text-2xl font-bold tracking-tight">All Users</h1>
              <Badge tone="bitcoin">ADMIN DIRECTORY</Badge>
            </div>
            <p className="text-xs text-[var(--fg-muted)]">
              Non-custodial user, merchant, and wallet overview on{' '}
              <span className="uppercase font-medium text-[var(--fg)]">{activeNet}</span>. Private
              keys, mnemonics, and secret tokens never leave user browsers.
            </p>
          </div>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => refetch()}
              disabled={isFetching}
            >
              <RefreshCw className={`h-3.5 w-3.5 ${isFetching ? 'animate-spin' : ''}`} /> Refresh
            </Button>
            <a href={csvHref}>
              <Button type="button" variant="outline" size="sm">
                <Download className="h-3.5 w-3.5" /> Export CSV
              </Button>
            </a>
          </div>
        </div>

        {isError && (
          <Alert tone="danger">
            Failed to load admin user directory. Verify your email is configured in{' '}
            <code className="font-mono">ADMIN_EMAILS</code>.
          </Alert>
        )}

        {isLoading || !data ? (
          <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
            {[1, 2, 3, 4].map((i) => (
              <Card key={i} className="h-28 animate-pulse">
                <div />
              </Card>
            ))}
          </div>
        ) : (
          <>
            <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-4">
              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Total Registered Users</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums">
                    {formatSats(summary?.total_users)}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(summary?.active_users)} active ·{' '}
                  {formatSats(summary?.suspended_users)} suspended
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Wallets Connected</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-[#F7931A]">
                    {formatSats(summary?.wallets_connected)}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {walletAdoptionPct}% non-custodial onboarding rate
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Total User Confirmed Balance</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums text-emerald-400">
                    {formatBtcFromSats(summary?.total_confirmed_sats)} BTC
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(summary?.total_confirmed_sats)} sats ·{' '}
                  {formatSats(summary?.total_unconfirmed_sats)} mempool
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-1">
                  <CardDescription>Platform Fees Collected</CardDescription>
                  <CardTitle className="text-2xl font-semibold tracking-tight tabular-nums">
                    {formatBtcFromSats(summary?.total_platform_fee_sats)} BTC
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-[var(--fg-muted)] tabular-nums">
                  {formatSats(summary?.total_invoices)} invoices ·{' '}
                  {formatSats(summary?.total_withdrawals)} withdrawals
                </CardContent>
              </Card>
            </div>

            <Card>
              <CardHeader className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <CardTitle>User &amp; Merchant Directory</CardTitle>
                    <CardDescription className="tabular-nums">
                      Showing {startIndex}–{endIndex} of {totalFilteredRows} users
                    </CardDescription>
                  </div>
                </div>

                <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-3">
                  <div className="relative sm:col-span-2 lg:col-span-1">
                    <Search className="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-[var(--fg-muted)]" />
                    <Input
                      value={globalFilter}
                      onChange={(e) => setGlobalFilter(e.target.value)}
                      placeholder="Search email, name, fp..."
                      className="pl-9"
                      aria-label="Search users"
                    />
                  </div>
                  <Select
                    value={statusFilter || 'all'}
                    onValueChange={(v) => {
                      setStatusFilter(v === 'all' ? '' : (v as 'active' | 'suspended'));
                      setPagination((prev) => ({ ...prev, pageIndex: 0 }));
                    }}
                  >
                    <SelectTrigger
                      aria-label="Filter by user status"
                      className="w-full rounded-lg border-[var(--border)] bg-[var(--bg)]"
                    >
                      <SelectValue placeholder="All Statuses" />
                    </SelectTrigger>
                    <SelectContent position="popper">
                      <SelectItem value="all">All Statuses</SelectItem>
                      <SelectItem value="active">Active</SelectItem>
                      <SelectItem value="suspended">Suspended</SelectItem>
                    </SelectContent>
                  </Select>
                  <Select
                    value={walletFilter || 'all'}
                    onValueChange={(v) => {
                      setWalletFilter(v === 'all' ? '' : (v as 'connected' | 'none'));
                      setPagination((prev) => ({ ...prev, pageIndex: 0 }));
                    }}
                  >
                    <SelectTrigger
                      aria-label="Filter by wallet status"
                      className="w-full rounded-lg border-[var(--border)] bg-[var(--bg)]"
                    >
                      <SelectValue placeholder="All Wallets" />
                    </SelectTrigger>
                    <SelectContent position="popper">
                      <SelectItem value="all">All Wallets</SelectItem>
                      <SelectItem value="connected">Wallet Connected</SelectItem>
                      <SelectItem value="none">Not Setup</SelectItem>
                    </SelectContent>
                  </Select>
                  <Select
                    value={String(pagination.pageSize)}
                    onValueChange={(v) =>
                      setPagination({ pageIndex: 0, pageSize: Number(v) })
                    }
                  >
                    <SelectTrigger
                      aria-label="Rows per page"
                      className="w-full rounded-lg border-[var(--border)] bg-[var(--bg)]"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent position="popper">
                      <SelectItem value="10">10 rows / page</SelectItem>
                      <SelectItem value="25">25 rows / page</SelectItem>
                      <SelectItem value="50">50 rows / page</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </CardHeader>

              <CardContent>
                <div className="overflow-x-auto">
                  <table className="w-full text-xs">
                    <thead>
                      {table.getHeaderGroups().map((headerGroup) => (
                        <tr
                          key={headerGroup.id}
                          className="border-b border-[var(--border)] text-left text-[var(--fg-muted)]"
                        >
                          {headerGroup.headers.map((header) => {
                            const canSort = header.column.getCanSort();
                            return (
                              <th key={header.id} className="py-2.5 pr-4 whitespace-nowrap">
                                {header.isPlaceholder ? null : canSort ? (
                                  <button
                                    type="button"
                                    onClick={header.column.getToggleSortingHandler()}
                                    className="inline-flex items-center gap-1 font-medium text-[var(--fg-muted)] hover:text-[var(--fg)] cursor-pointer"
                                  >
                                    {flexRender(
                                      header.column.columnDef.header,
                                      header.getContext()
                                    )}
                                    <SortIcon sorted={header.column.getIsSorted()} />
                                  </button>
                                ) : (
                                  flexRender(
                                    header.column.columnDef.header,
                                    header.getContext()
                                  )
                                )}
                              </th>
                            );
                          })}
                        </tr>
                      ))}
                    </thead>
                    <tbody className="divide-y divide-[var(--border)]">
                      {table.getRowModel().rows.map((row) => (
                        <tr key={row.id} className="hover:bg-[var(--surface-muted)]/40">
                          {row.getVisibleCells().map((cell) => (
                            <td key={cell.id} className="py-3 pr-4 align-middle">
                              {flexRender(cell.column.columnDef.cell, cell.getContext())}
                            </td>
                          ))}
                        </tr>
                      ))}
                    </tbody>
                  </table>

                  {table.getRowModel().rows.length === 0 && (
                    <div className="py-10 text-center text-xs text-[var(--fg-muted)]">
                      No users match the current filters.
                    </div>
                  )}
                </div>

                <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border)] pt-4 text-xs text-[var(--fg-muted)]">
                  <div className="tabular-nums">
                    Page {pagination.pageIndex + 1} of {pageCount}
                  </div>
                  <div className="flex items-center gap-2">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => table.previousPage()}
                      disabled={!table.getCanPreviousPage()}
                    >
                      <ChevronLeft className="h-3.5 w-3.5" /> Previous
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => table.nextPage()}
                      disabled={!table.getCanNextPage()}
                    >
                      Next <ChevronRight className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                </div>
              </CardContent>
            </Card>
          </>
        )}
      </div>

      <Modal
        open={Boolean(statusTarget)}
        onClose={() => {
          if (!statusMutation.isPending) {
            setStatusTarget(null);
            setMutationError('');
          }
        }}
        title={
          statusTarget?.nextStatus === 'suspended'
            ? 'Suspend User Account'
            : 'Reactivate User Account'
        }
      >
        {statusTarget && (
          <div className="space-y-4">
            <Alert tone={statusTarget.nextStatus === 'suspended' ? 'warning' : 'info'}>
              {statusTarget.nextStatus === 'suspended' ? (
                <span>
                  Suspending <strong>{statusTarget.user.email}</strong> immediately revokes all
                  active browser sessions and blocks new Google sign-ins and API key requests until
                  reactivated. Non-custodial funds stay safe on-chain under their own mnemonic.
                </span>
              ) : (
                <span>
                  Reactivating <strong>{statusTarget.user.email}</strong> restores dashboard login
                  and active API key access.
                </span>
              )}
            </Alert>

            {mutationError && <Alert tone="danger">{mutationError}</Alert>}

            <div>
              <Label htmlFor="admin-status-reason">Audit Reason (optional)</Label>
              <Input
                id="admin-status-reason"
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                maxLength={200}
                placeholder={
                  statusTarget.nextStatus === 'suspended'
                    ? 'e.g. Suspicious API traffic / merchant compliance review'
                    : 'e.g. Review completed'
                }
              />
            </div>

            <div className="flex items-center justify-end gap-2 pt-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => setStatusTarget(null)}
                disabled={statusMutation.isPending}
              >
                Cancel
              </Button>
              <Button
                type="button"
                variant={statusTarget.nextStatus === 'suspended' ? 'danger' : 'primary'}
                disabled={statusMutation.isPending}
                onClick={() =>
                  statusMutation.mutate({
                    id: statusTarget.user.id,
                    status: statusTarget.nextStatus,
                    reason
                  })
                }
              >
                {statusMutation.isPending
                  ? 'Saving...'
                  : statusTarget.nextStatus === 'suspended'
                    ? 'Confirm Suspend'
                    : 'Confirm Reactivate'}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </DashboardShell>
  );
}
