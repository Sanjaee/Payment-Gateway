'use client';

import { useEffect } from 'react';
import { useRouter } from 'next/navigation';
import { fetchAuthMe } from '@/lib/api/client';

export default function HomePage() {
  const router = useRouter();

  useEffect(() => {
    fetchAuthMe()
      .then((me) => {
        if (me.has_wallet) {
          router.replace('/dashboard');
        } else {
          router.replace('/onboarding');
        }
      })
      .catch(() => {
        router.replace('/login');
      });
  }, [router]);

  return (
    <div className="min-h-screen flex items-center justify-center bg-[var(--bg)] text-sm text-[var(--fg-muted)]">
      Redirecting to BTC Gateway...
    </div>
  );
}
