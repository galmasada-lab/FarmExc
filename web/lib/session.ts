// The paper-money session token from POST /api/v1/session, kept in localStorage so it survives a
// reload or a new tab. Storage can be missing or throw (private windows, blocked site data), so
// every access is guarded and the site works without it: the visitor just opens a new session.

import type { Session } from "./api";

export const SESSION_KEY = "farmexc-session";

/** Same rule as the server (server/internal/auth): 3–32 of a-z 0-9 _ -, starting with a letter or digit. */
const ACCOUNT_RE = /^[a-z0-9][a-z0-9_-]{2,31}$/;
export const RESERVED_PREFIX = "mm-sim-";

/** Explains what is wrong with an account name, or returns null when the server will accept it. */
export function accountNameProblem(name: string): string | null {
  if (name.length < 3) return "Use at least 3 characters.";
  if (name.length > 32) return "Use at most 32 characters.";
  if (name.startsWith(RESERVED_PREFIX))
    return `Names starting with “${RESERVED_PREFIX}” are reserved for the simulated market maker.`;
  if (!ACCOUNT_RE.test(name)) return "Use lowercase letters, digits, “-” or “_”, starting with a letter or digit.";
  return null;
}

/** Same rule as the server (server/internal/credentials.PolicyProblem), or null when acceptable. */
export function passwordProblem(account: string, password: string): string | null {
  const chars = [...password].length;
  if (chars < 10) return "Use at least 10 characters.";
  if (new TextEncoder().encode(password).length > 256) return "Use at most 256 bytes.";
  if (account.length >= 3 && password.toLowerCase().includes(account.toLowerCase()))
    return "Don't put the account name in the password.";
  return null;
}

type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;

function storage(): Store | null {
  try {
    return typeof window === "undefined" ? null : window.localStorage;
  } catch {
    return null;
  }
}

export function saveSession(s: Session, store: Store | null = storage()): void {
  try {
    store?.setItem(SESSION_KEY, JSON.stringify(s));
  } catch {
    /* storage full or blocked: the session lasts for this page only */
  }
}

/** The stored session if it is well-formed and not expired at `now`. */
export function loadSession(now: Date = new Date(), store: Store | null = storage()): Session | null {
  let raw: string | null = null;
  try {
    raw = store?.getItem(SESSION_KEY) ?? null;
  } catch {
    return null;
  }
  if (!raw) return null;
  try {
    const s = JSON.parse(raw) as Partial<Session>;
    if (typeof s.token !== "string" || typeof s.account !== "string" || typeof s.expires !== "string") return null;
    const exp = Date.parse(s.expires);
    if (!Number.isFinite(exp) || exp <= now.getTime()) return null;
    return {
      token: s.token,
      account: s.account,
      role: typeof s.role === "string" ? s.role : "trader",
      expires: s.expires,
    };
  } catch {
    return null;
  }
}

export function clearSession(store: Store | null = storage()): void {
  try {
    store?.removeItem(SESSION_KEY);
  } catch {
    /* nothing to clear */
  }
}
