const LAST_LOGIN_STORAGE_KEY = 'btc_gateway_last_login';

export interface LastLoginInfo {
  email: string;
  fullName: string;
  updatedAt: string;
}

export function saveLastLogin(input: { email: string; fullName: string }): void {
  if (typeof window === 'undefined') return;
  const email = input.email.trim();
  if (!email || !email.includes('@')) return;
  const payload: LastLoginInfo = {
    email,
    fullName: input.fullName.trim(),
    updatedAt: new Date().toISOString()
  };
  try {
    window.localStorage.setItem(LAST_LOGIN_STORAGE_KEY, JSON.stringify(payload));
  } catch {
    // ignore storage quota / privacy mode errors
  }
}

export function getLastLogin(): LastLoginInfo | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = window.localStorage.getItem(LAST_LOGIN_STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<LastLoginInfo> | null;
    if (!parsed || typeof parsed.email !== 'string' || !parsed.email.includes('@')) {
      return null;
    }
    return {
      email: parsed.email.trim(),
      fullName: typeof parsed.fullName === 'string' ? parsed.fullName.trim() : '',
      updatedAt: typeof parsed.updatedAt === 'string' ? parsed.updatedAt : ''
    };
  } catch {
    return null;
  }
}

export function clearLastLogin(): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.removeItem(LAST_LOGIN_STORAGE_KEY);
  } catch {
    // ignore
  }
}
