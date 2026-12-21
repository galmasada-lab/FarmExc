import { call, type Fetch } from "./api";

// Daily exchange rates (server/internal/fx, GET /api/v1/fx): ECB reference rates plus
// open.er-api.com. A rate is units of the currency per US$ × 1,000,000 (integers, D3); money is
// always an integer count of the currency's minor unit (cents, fils, yen).

export const MICRO = 1_000_000;

export interface FxRate {
  currency: string;
  day: string;
  perUsd: number;
  source: "ecb" | "erapi" | "fixed" | string;
  digits: number;
}

export interface FxRates {
  rates: Record<string, FxRate>;
  countries: Record<string, string>; // ISO alpha-2 → currency
  attributions: string[];
  updated?: string;
}

export const getFx = (f?: Fetch) => call<FxRates>("/api/v1/fx", {}, f);

const ZERO = new Set(["BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "UYI", "VND", "VUV", "XAF", "XOF", "XPF"]);
const THREE = new Set(["BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND"]);

/** ISO 4217 minor-unit digits (same table as the server). */
export function minorDigits(cur: string): number {
  const c = cur.toUpperCase();
  if (ZERO.has(c)) return 0;
  if (THREE.has(c)) return 3;
  return 2;
}

/** Integer division rounding half away from zero. */
export function divRound(num: bigint, den: bigint): bigint {
  const neg = num < 0n !== den < 0n;
  const n = num < 0n ? -num : num;
  const d = den < 0n ? -den : den;
  let q = n / d;
  if ((n % d) * 2n >= d) q += 1n;
  return neg ? -q : q;
}

/**
 * Converts `amount` minor units of `from` into minor units of `to`. Returns null when either
 * currency has no rate. Integer arithmetic only.
 */
export function convertMinor(amount: number, from: string, to: string, fx: FxRates | null | undefined): number | null {
  const f = from.toUpperCase();
  const t = to.toUpperCase();
  if (f === t) return amount;
  const rf = f === "USD" ? MICRO : fx?.rates[f]?.perUsd;
  const rt = t === "USD" ? MICRO : fx?.rates[t]?.perUsd;
  if (!rf || !rt) return null;
  const num = BigInt(amount) * BigInt(rt) * 10n ** BigInt(minorDigits(t));
  const den = BigInt(rf) * 10n ** BigInt(minorDigits(f));
  return Number(divRound(num, den));
}

/** The currency of a country (ISO alpha-2), from the rates' table, else US$. */
export function currencyOf(country: string | undefined, fx: FxRates | null | undefined): string {
  if (!country) return "USD";
  return fx?.countries[country.toUpperCase()] ?? "USD";
}

/** Formats minor units of a currency in the reader's language, e.g. "KSh 12,925.00". */
export function formatMoney(minor: number, currency: string, lang = "en", opts: { compact?: boolean } = {}): string {
  const d = minorDigits(currency);
  const value = minor / 10 ** d;
  try {
    return new Intl.NumberFormat(lang, {
      style: "currency",
      currency,
      minimumFractionDigits: opts.compact ? 0 : d,
      maximumFractionDigits: opts.compact ? (Math.abs(value) < 10 ? Math.min(d, 2) : 0) : d,
    }).format(value);
  } catch {
    return `${currency} ${value.toFixed(d)}`;
  }
}

/** Parses "12,925.50" typed by a person into minor units of a currency (null if not a number). */
export function parseMoney(input: string, currency: string): number | null {
  const s = input.replace(/[\s,_]/g, "").trim();
  if (!/^\d+(\.\d+)?$/.test(s)) return null;
  const d = minorDigits(currency);
  const [w = "0", f = ""] = s.split(".");
  if (f.length > d) return null;
  return Number(BigInt(w) * 10n ** BigInt(d) + BigInt((f + "0".repeat(d)).slice(0, d) || "0"));
}
