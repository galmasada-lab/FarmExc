// Money and price helpers. Every amount is an integer number of cents (ARCHITECTURE.md D3); these
// functions only move digits around as strings and never do floating-point arithmetic on money.

function assertCents(cents: number): void {
  if (!Number.isSafeInteger(cents)) {
    throw new RangeError(`amount must be a safe integer number of cents, got ${cents}`);
  }
}

function groupThousands(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

export interface FormatOptions {
  /** Prefix such as "$" (default) or "" for a bare number. */
  symbol?: string;
  /** Show "+" for positive amounts (P&L). */
  signed?: boolean;
}

/** formatCents(123456) === "$1,234.56"; formatCents(-5) === "-$0.05". */
export function formatCents(cents: number, opts: FormatOptions = {}): string {
  assertCents(cents);
  const symbol = opts.symbol ?? "$";
  const neg = cents < 0;
  const abs = String(Math.abs(cents)).padStart(3, "0");
  const whole = groupThousands(abs.slice(0, -2));
  const frac = abs.slice(-2);
  const sign = neg ? "-" : opts.signed && cents > 0 ? "+" : "";
  return `${sign}${symbol}${whole}.${frac}`;
}

/** Compact form for tiles: $1.23M, $45.6K, $999.00. Truncates toward zero, never rounds up. */
export function formatCentsCompact(cents: number): string {
  assertCents(cents);
  const neg = cents < 0;
  const dollars = Math.trunc(Math.abs(cents) / 100);
  const units: [number, string][] = [
    [1_000_000_000, "B"],
    [1_000_000, "M"],
    [1_000, "K"],
  ];
  for (const [size, suffix] of units) {
    if (dollars >= size) {
      const whole = Math.trunc(dollars / size);
      const tenths = Math.trunc((dollars % size) / (size / 10));
      const body = whole >= 100 ? String(whole) : `${whole}.${tenths}`;
      return `${neg ? "-" : ""}$${body}${suffix}`;
    }
  }
  return formatCents(cents);
}

/** Price in cents per unit as a plain number with two decimals: 23025 -> "230.25". */
export function formatPrice(cents: number): string {
  return formatCents(cents, { symbol: "" });
}

/**
 * Parses a user-typed price such as "230.25", "1,234.5" or "230" into integer cents. Returns null
 * for anything that is not a non-negative amount with at most two decimals.
 */
export function parsePriceToCents(input: string): number | null {
  const s = input.trim().replace(/,/g, "");
  const m = /^(\d+)(?:\.(\d{0,2}))?$/.exec(s);
  if (!m) return null;
  const whole = m[1] ?? "0";
  const frac = (m[2] ?? "").padEnd(2, "0");
  const cents = Number(whole) * 100 + Number(frac);
  return Number.isSafeInteger(cents) ? cents : null;
}

/** True when cents lies on the instrument's tick grid. */
export function onTick(cents: number, tickCents: number): boolean {
  assertCents(cents);
  assertCents(tickCents);
  return tickCents > 0 && cents % tickCents === 0;
}

/** Signed change in basis points (1/100 of a percent), integer: (to - from) / from. */
export function changeBps(from: number, to: number): number {
  assertCents(from);
  assertCents(to);
  if (from === 0) return 0;
  return Math.trunc(((to - from) * 10_000) / from);
}

/** 123 -> "+1.23%", -5 -> "-0.05%". */
export function formatBps(bps: number): string {
  assertCents(bps);
  const neg = bps < 0;
  const abs = String(Math.abs(bps)).padStart(3, "0");
  return `${neg ? "-" : bps > 0 ? "+" : ""}${abs.slice(0, -2)}.${abs.slice(-2)}%`;
}
