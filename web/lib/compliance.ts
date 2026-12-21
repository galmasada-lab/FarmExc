// Participant profiles, the operator's identity (KYC) review and surveillance alerts
// (ARCHITECTURE.md §8; server/internal/kyc, server/internal/surveillance, api/compliance.go).
// Simulation mode: a profile holds no identity documents or ID numbers.
import { call, type Fetch } from "./api";
import { COUNTRIES } from "./countries";

export type AccountType = "farmer" | "cooperative" | "trader" | "institution" | "broker" | "landowner" | "investor" | "input_supplier";
export type ProfileStatus = "none" | "submitted" | "approved" | "rejected";

export interface Profile {
  account: string;
  accountType: AccountType | "";
  legalName: string;
  country: string;
  organisation: string;
  beneficialOwner: string;
  plan: string;
  status: ProfileStatus;
  submittedMs?: number;
  decidedMs?: number;
  decidedBy?: string;
  note?: string;
}

export interface ProfileInput {
  accountType: AccountType;
  legalName: string;
  country: string;
  organisation: string;
  beneficialOwner: string;
}

export type AlertKind = "wash_trade" | "spoofing" | "layering" | "order_to_trade" | "large_trader";

export interface Alert {
  id: number;
  ref: string;
  kind: AlertKind;
  symbol?: string;
  accounts: string[];
  timeMs: number;
  summary: string;
  detail: Record<string, number>;
  status: "open" | "dismissed" | "escalated";
  closedBy?: string;
  closedMs?: number;
  note?: string;
}

export const ACCOUNT_TYPES: { value: AccountType; label: string; hint: string }[] = [
  { value: "farmer", label: "Farmer or producer", hint: "You grow crops or raise livestock and sell what you produce." },
  { value: "cooperative", label: "Cooperative or aggregator", hint: "You sell for member farmers and register lots on their behalf." },
  { value: "trader", label: "Buyer or trader", hint: "You buy, process, export or trade agricultural products." },
  { value: "institution", label: "Institution", hint: "Bank, food bank, NGO, government or research body." },
  { value: "broker", label: "Broker", hint: "You arrange trades for clients." },
  { value: "landowner", label: "Landowner", hint: "You sell or lease farmland." },
  { value: "investor", label: "Investor", hint: "You put capital into farms or fund farmers' inputs." },
  { value: "input_supplier", label: "Input supplier", hint: "You sell seed, fertiliser, feed, equipment hire or farm services." },
];

export const PROFILE_STATUS: Record<ProfileStatus, string> = {
  none: "Not submitted",
  submitted: "Waiting for review",
  approved: "Approved",
  rejected: "Changes needed",
};

export const ALERT_KINDS: Record<AlertKind, { label: string; explain: string }> = {
  wash_trade: {
    label: "Wash trade",
    explain: "Two accounts with the same beneficial owner traded with each other, so no real change of ownership took place.",
  },
  spoofing: {
    label: "Spoofing",
    explain: "Large orders were placed shortly before the account's own fill on the other side and pulled soon after it.",
  },
  layering: {
    label: "Layering",
    explain: "Orders at several price levels were placed before the account's own fill on the other side and pulled soon after it.",
  },
  order_to_trade: {
    label: "Order-to-trade ratio",
    explain: "The account cancelled far more orders than it traded in one day.",
  },
  large_trader: {
    label: "Large trader",
    explain: "The account's position reached the product's reportable level. Check who the trader is and why they hold it; position limits stop it growing past the limit.",
  },
};

/** Labels for the integer figures in an alert's detail (lots, cents, milliseconds, counts). */
export const DETAIL_LABELS: Record<string, string> = {
  qty: "Quantity (lots)",
  priceCents: "Price",
  tradeId: "Trade",
  fillQty: "Filled (lots)",
  cancelledQty: "Cancelled (lots)",
  cancelledOrders: "Orders cancelled",
  priceLevels: "Price levels",
  msPlacedBeforeFill: "Placed before the fill",
  msCancelledAfterFill: "Cancelled after the fill",
  cancels: "Cancels today",
  position: "Position (contracts)",
  productPosition: "All months (contracts)",
  reportLevel: "Reportable level",
  fills: "Fills today",
  ratioLimit: "Ratio limit",
};

const COUNTRY_NAMES = new Map(COUNTRIES.map(([code, name]) => [code, name]));
export function countryName(code: string): string {
  return COUNTRY_NAMES.get(code) ?? code;
}

// ---- Validation (mirrors server/internal/kyc and server/internal/surveillance) -------------------

/** The server's rule for names (legal name, organisation, beneficial owner), after spaces collapse. */
export const NAME_RE = /^[\p{L}\p{M}\p{N} .,'&()/-]{2,80}$/u;
/** The server's rule for operator notes. */
export const NOTE_RE = /^[\p{L}\p{N} .,:;()/'&+_-]{3,120}$/u;

export function collapse(v: string): string {
  return v.trim().replace(/\s+/g, " ");
}

/** The beneficial owner's comparison key, as the server computes it. */
export function ownerKey(name: string): string {
  return collapse(name).toLowerCase();
}

export function nameProblem(label: string, v: string, required: boolean): string | null {
  if (/[\n\r\t\0]/.test(v)) return `${label} must be on one line.`;
  const c = collapse(v);
  if (!c) return required ? `${label} is required.` : null;
  if ([...c].length < 2) return `${label} needs at least 2 characters.`;
  if ([...c].length > 80) return `${label}: 80 characters at most.`;
  if (!NAME_RE.test(c)) return `${label}: letters, digits, spaces and . , ' & ( ) / - only.`;
  return null;
}

/** Returns field → problem for a profile form; an empty object means it can be sent. */
export function profileProblems(p: { accountType: string; legalName: string; country: string; organisation: string; beneficialOwner: string }) {
  const out: Partial<Record<keyof ProfileInput, string>> = {};
  if (!ACCOUNT_TYPES.some((t) => t.value === p.accountType)) out.accountType = "Choose what describes you best.";
  const n = nameProblem("Legal name", p.legalName, true);
  if (n) out.legalName = n;
  if (!COUNTRY_NAMES.has(p.country)) out.country = "Choose a country.";
  const o = nameProblem("Organisation", p.organisation, false);
  if (o) out.organisation = o;
  const b = nameProblem("Beneficial owner", p.beneficialOwner, false);
  if (b) out.beneficialOwner = b;
  return out;
}

export function noteProblem(v: string, required: boolean): string | null {
  const t = v.trim();
  if (!t) return required ? "Write a short note (it is kept with the decision)." : null;
  if ([...t].length < 3) return "The note needs at least 3 characters.";
  if ([...t].length > 120) return "Keep the note to 120 characters.";
  if (!NOTE_RE.test(t)) return "Use letters, digits, spaces and basic punctuation only.";
  return null;
}

/** Accounts sharing a beneficial owner with each profile (other accounts only). */
export function sharedOwners(list: Pick<Profile, "account" | "beneficialOwner">[]): Map<string, string[]> {
  const by = new Map<string, string[]>();
  for (const p of list) {
    const k = ownerKey(p.beneficialOwner);
    by.set(k, [...(by.get(k) ?? []), p.account]);
  }
  const out = new Map<string, string[]>();
  for (const p of list) out.set(p.account, (by.get(ownerKey(p.beneficialOwner)) ?? []).filter((a) => a !== p.account).sort());
  return out;
}

/** Formats a millisecond duration from an alert ("850 ms", "4.2 s", "3 min"). */
export function formatMs(ms: number): string {
  if (ms < 1000) return `${ms} ms`;
  if (ms < 60_000) return `${Math.floor(ms / 1000)}.${Math.floor((ms % 1000) / 100)} s`;
  return `${Math.round(ms / 60_000)} min`;
}

// ---- API ------------------------------------------------------------------------------------------

export function getProfile(token: string, f?: Fetch): Promise<Profile> {
  return call<Profile>("/api/v1/profile", { token }, f);
}

export function submitProfile(token: string, p: ProfileInput, f?: Fetch): Promise<Profile> {
  const body: ProfileInput = {
    accountType: p.accountType,
    legalName: collapse(p.legalName),
    country: p.country,
    organisation: collapse(p.organisation),
    beneficialOwner: collapse(p.beneficialOwner),
  };
  return call<Profile>("/api/v1/profile", { method: "PUT", token, body: JSON.stringify(body) }, f);
}

export function getKycQueue(token: string, status = "", f?: Fetch): Promise<Profile[]> {
  const q = status ? `?status=${encodeURIComponent(status)}` : "";
  return call<Profile[] | null>(`/api/v1/admin/kyc${q}`, { token }, f).then((d) => d ?? []);
}

export function decideKyc(token: string, account: string, decision: "approve" | "reject", note: string, f?: Fetch): Promise<Profile> {
  return call<Profile>(
    `/api/v1/admin/kyc/${encodeURIComponent(account)}/decide`,
    { method: "POST", token, body: JSON.stringify({ decision, note: note.trim() }) },
    f,
  );
}

export function getAlerts(token: string, status = "", f?: Fetch): Promise<Alert[]> {
  const q = status ? `?status=${encodeURIComponent(status)}` : "";
  return call<Alert[] | null>(`/api/v1/admin/alerts${q}`, { token }, f).then((d) => d ?? []);
}

export function reviewAlert(token: string, id: number, outcome: "dismissed" | "escalated", note: string, f?: Fetch): Promise<Alert> {
  return call<Alert>(`/api/v1/admin/alerts/${id}/review`, { method: "POST", token, body: JSON.stringify({ outcome, note: note.trim() }) }, f);
}
