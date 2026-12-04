// Typed access to the farmexcd REST API (ARCHITECTURE.md §3a). The site is served from the same
// origin as the API (Caddy proxies /api/*), so paths are relative. Every response must carry
// "mode":"simulation" (D1); anything else is treated as an error and never shown as real data.

/** One listed contract as returned by GET /api/v1/instruments. Prices are integer cents per unit. */
export interface Instrument {
  symbol: string;
  product: string;
  name: string;
  group: string;
  size: number;
  unit: string;
  tickCents: number;
  limitCents: number;
  match: string;
  settlement: string;
  month?: string; // YYYY-MM; absent for spot
  lastTradingDay?: string; // YYYY-MM-DD
  status: "open" | "halted" | string;
  lastCents?: number;
  settlementCents?: number;
  bidCents?: number;
  askCents?: number;
}

export interface Session {
  token: string;
  account: string;
  role: string;
  expires: string; // RFC 3339
}

export interface Position {
  symbol: string;
  netQty: number;
  markCents: number;
  unrealizedCents: number;
}

export interface Account {
  account: string;
  currency: string;
  cashCents: number;
  settlementCents: number;
  unrealizedCents: number;
  equityCents: number;
  maintenanceMarginCents: number;
  initialMarginCents: number;
  spotReserveCents: number;
  availableCents: number;
  marginCall: boolean;
  positions: Position[];
}

/** An API call failed. `status` is 0 when the server could not be reached at all. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

type Fetch = typeof fetch;

const CENT_FIELDS = /Cents$/;

/** Rejects any non-integer amount, so a float can never reach the money formatting (D3). */
function checkIntegers(v: unknown, path = "data"): void {
  if (Array.isArray(v)) {
    v.forEach((x, i) => checkIntegers(x, `${path}[${i}]`));
  } else if (v && typeof v === "object") {
    for (const [k, x] of Object.entries(v)) {
      if (CENT_FIELDS.test(k) && x !== undefined && !Number.isSafeInteger(x)) {
        throw new ApiError(502, `invalid amount in response: ${path}.${k}`);
      }
      checkIntegers(x, `${path}.${k}`);
    }
  }
}

/** Calls the API and unwraps {"mode":"simulation","data"|"error"}. */
export async function call<T>(
  path: string,
  init: RequestInit & { token?: string } = {},
  fetchImpl: Fetch = fetch,
): Promise<T> {
  const { token, headers, ...rest } = init;
  const h: Record<string, string> = {
    Accept: "application/json",
    ...(headers as Record<string, string>),
  };
  if (rest.body !== undefined) h["Content-Type"] = "application/json";
  if (token) h["Authorization"] = `Bearer ${token}`;
  let res: Response;
  try {
    res = await fetchImpl(path, { ...rest, headers: h });
  } catch (e) {
    if (e instanceof DOMException && e.name === "AbortError") throw e;
    throw new ApiError(0, "The exchange server could not be reached.");
  }
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    throw new ApiError(
      res.status || 502,
      res.ok ? "The exchange server sent an unreadable reply." : `The exchange server answered ${res.status}.`,
    );
  }
  const b = body as { mode?: unknown; data?: unknown; error?: unknown };
  if (b?.mode !== "simulation") {
    throw new ApiError(502, "The server did not mark its reply as simulated; it is not shown.");
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      typeof b.error === "string" && b.error ? b.error : `The exchange server answered ${res.status}.`,
    );
  }
  checkIntegers(b.data);
  return b.data as T;
}

export function getInstruments(signal?: AbortSignal, fetchImpl?: Fetch): Promise<Instrument[]> {
  return call<Instrument[] | null>("/api/v1/instruments", { signal }, fetchImpl).then((d) => d ?? []);
}

export function openSession(account: string, fetchImpl?: Fetch): Promise<Session> {
  return call<Session>("/api/v1/session", { method: "POST", body: JSON.stringify({ account }) }, fetchImpl);
}

export function getAccount(token: string, signal?: AbortSignal, fetchImpl?: Fetch): Promise<Account> {
  return call<Account>("/api/v1/account", { token, signal }, fetchImpl);
}
