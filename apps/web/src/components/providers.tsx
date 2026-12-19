'use client';

import React, { useEffect, useState } from 'react';
import { QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Toaster } from '@/components/ui/Toaster';
import { ApiError, setCSRFToken } from '@/lib/api/client';
import { useThemeStore } from '@/lib/stores/themeStore';

export function Providers({ children }: { children: React.ReactNode }) {
  const [queryClient] = useState(() => {
    const client = new QueryClient({
      queryCache: new QueryCache({
        onError: (error) => {
          if (error instanceof ApiError && error.status === 401) {
            setCSRFToken('');
            client.setQueryData(['auth-me'], null);
            client.removeQueries({ queryKey: ['auth-me'] });
          }
        }
      }),
      defaultOptions: {
        queries: {
          staleTime: 10_000,
          retry: (failureCount, error) => {
            if (error instanceof ApiError && (error.status === 401 || error.status === 403)) {
              return false;
            }
            return failureCount < 1;
          },
          refetchOnWindowFocus: true
        }
      }
    });
    return client;
  });

  const theme = useThemeStore((s) => s.theme);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', theme === 'dark');
  }, [theme]);

  return (
    <QueryClientProvider client={queryClient}>
      {children}
      <Toaster />
    </QueryClientProvider>
  );
}
