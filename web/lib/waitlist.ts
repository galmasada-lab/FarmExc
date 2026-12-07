import { call, type Fetch } from "./api";
import { COUNTRIES } from "./countries";

/** The launch waitlist (server: internal/waitlist). The same rules as the server, so the form explains problems before sending. */

export const ROLES = [
  { value: "farmer", label: "Farmer or grower" },
  { value: "cooperative", label: "Cooperative or farmer group" },
  { value: "buyer", label: "Buyer or trader" },
  { value: "processor", label: "Processor or food company" },
  { value: "other", label: "Something else" },
] as const;
export type Role = (typeof ROLES)[number]["value"];

export interface WaitlistInput {
  email: string;
  name: string;
  country: string;
  role: Role | "";
  produce: string;
  consent: boolean;
  /** Hidden from people; a bot that fills it is answered as usual and dropped by the server. */
  website: string;
}

const EMAIL_RE =
  /^[a-z0-9.!#$%&'*+/=?^_{|}~-]+@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$/;
const NAME_RE = /^[\p{L}\p{M}\p{N} .,'&()/-]{2,80}$/u;
const PRODUCE_RE = /^[\p{L}\p{M}\p{N} .,'&()/;+-]{0,120}$/u;
const CODES = new Set(COUNTRIES.map(([c]) => c));

const tidy = (v: string) => v.trim().replace(/\s+/g, " ");

export function waitlistProblems(f: WaitlistInput): Partial<Record<keyof WaitlistInput, string>> {
  const p: Partial<Record<keyof WaitlistInput, string>> = {};
  const email = tidy(f.email).toLowerCase();
  if (/[\n\r\t\0]/.test(f.email) || email.length > 254 || !EMAIL_RE.test(email) || email.includes("..")) {
    p.email = "Enter a valid email address.";
  }
  if (/[\n\r\t\0]/.test(f.name) || !NAME_RE.test(tidy(f.name))) p.name = "Enter your name (2–80 letters).";
  if (!CODES.has(f.country)) p.country = "Choose your country.";
  if (!ROLES.some((r) => r.value === f.role)) p.role = "Choose what describes you best.";
  if (/[\n\r\t\0]/.test(f.produce) || !PRODUCE_RE.test(tidy(f.produce))) p.produce = "Up to 120 letters, commas and spaces.";
  if (!f.consent) p.consent = "Tick the box so we may email you when FarmExc opens.";
  return p;
}

export function joinWaitlist(f: WaitlistInput, fetchImpl?: Fetch): Promise<{ status: string }> {
  const body = { ...f, email: tidy(f.email).toLowerCase(), name: tidy(f.name), produce: tidy(f.produce) };
  return call("/api/v1/waitlist", { method: "POST", body: JSON.stringify(body) }, fetchImpl);
}

// ---- Operator ------------------------------------------------------------------------------------

export interface Signup {
  id: number;
  email: string;
  name: string;
  country: string;
  role: string;
  produce: string;
  createdMs: number;
}

export interface WaitlistView {
  total: number;
  byCountry: Record<string, number>;
  byRole: Record<string, number>;
  signups: Signup[];
}

export function getWaitlist(token: string, f?: Fetch): Promise<WaitlistView> {
  return call<WaitlistView>("/api/v1/admin/waitlist", { token }, f);
}

export function removeSignup(token: string, id: number, f?: Fetch): Promise<{ deleted: number }> {
  return call(`/api/v1/admin/waitlist/${id}`, { method: "DELETE", token }, f);
}

/** Most common first, ties by key; at most n. */
export function topCounts(m: Record<string, number>, n: number): [string, number][] {
  return Object.entries(m)
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .slice(0, n);
}

/**
 * The sign-ups as CSV (RFC 4180) for a spreadsheet or a mail tool. Cells that a spreadsheet would
 * run as a formula (starting =, +, -, @, tab or CR) are prefixed with an apostrophe.
 */
export function signupsCsv(xs: Signup[]): string {
  const cell = (v: string | number) => {
    let s = String(v);
    if (/^[=+\-@\t\r]/.test(s)) s = `'${s}`;
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
  };
  const rows = [["email", "name", "country", "role", "produce", "joined_utc"]];
  for (const x of xs) {
    rows.push([x.email, x.name, x.country, x.role, x.produce, new Date(x.createdMs).toISOString()]);
  }
  return rows.map((r) => r.map(cell).join(",")).join("\r\n") + "\r\n";
}
