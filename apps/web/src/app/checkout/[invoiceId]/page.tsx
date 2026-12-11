'use client';

import React from 'react';
import { PublicInvoicePage } from '@/components/invoice/PublicInvoicePage';

export default function HostedCheckoutPage({
  params
}: {
  params: Promise<{ invoiceId: string }>;
}) {
  return <PublicInvoicePage params={params} />;
}
