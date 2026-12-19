import { saveLastLogin } from '@/lib/auth/lastLogin';
import { AuthMeSchema, type AuthMeResponse } from './schemas';

const API_BASE = process.env.NEXT_PUBLIC_API_BASE_URL ?? '';

let cachedCSRFToken = '';

export function setCSRFToken(token: string): void {
  cachedCSRFToken = token;
}

export function getCSRFToken(): string {
  return cachedCSRFToken;
}

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

export async function apiRequest<T>(
  path: string,
  options: RequestInit = {}
): Promise<T> {
  const method = (options.method ?? 'GET').toUpperCase();
  const headers = new Headers(options.headers);
  if (!headers.has('Content-Type') && options.body) {
    headers.set('Content-Type', 'application/json');
  }
  if (
    cachedCSRFToken &&
    ['POST', 'PUT', 'PATCH', 'DELETE'].includes(method) &&
    !headers.has('X-CSRF-Token')
  ) {
    headers.set('X-CSRF-Token', cachedCSRFToken);
  }

  const res = await fetch(`${API_BASE}${path}`, {
    ...options,
    method,
    headers,
    credentials: 'include'
  });

  const text = await res.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = { message: text };
    }
  }

  if (!res.ok) {
    const errObj = (parsed as { error?: { code?: string; message?: string }; message?: string })
      ?.error;
    throw new ApiError(
      res.status,
      errObj?.code ?? 'api_error',
      errObj?.message ??
        (parsed as { message?: string })?.message ??
        `Request failed with status ${res.status}`
    );
  }

  return parsed as T;
}

export async function fetchAuthMe(): Promise<AuthMeResponse> {
  try {
    const raw = await apiRequest<unknown>('/api/v1/auth/me');
    const parsed = AuthMeSchema.parse(raw);
    setCSRFToken(parsed.csrf_token);
    if (!parsed.user.email.endsWith('@wallet.local')) {
      saveLastLogin({ email: parsed.user.email, fullName: parsed.user.full_name });
    }
    return parsed;
  } catch (err) {
    if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
      setCSRFToken('');
    }
    throw err;
  }
}
