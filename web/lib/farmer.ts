import { call, type Fetch, type Session } from "./api";

/**
 * Easy farmer onboarding (server: internal/onboard, docs/farmer-onboarding.md). A farmer joins with a
 * phone number and a one-time code, names a crop and shares a location, and climbs a three-rung
 * ladder to verified seller. The rules here mirror the server so the forms explain problems first.
 */

export interface Crop {
  id: string;
  name: string;
}

export interface Farmer {
  account: string;
  phone: string;
  phoneVerified: boolean;
  name: string;
  village: string;
  country: string;
  lat?: string;
  lon?: string;
  lang: string;
  crops: string[];
  farmHaE1: number;
  channel: string;
  enrolledBy?: string;
  vouchedBy?: string;
  invite?: string;
  optedOut: boolean;
  createdMs: number;
}

export interface Supply {
  product: string;
  harvestMonth: string; // YYYY-MM
  kg: number;
  storage: "" | "cold" | "ambient" | "field";
}

export interface Check {
  id: string;
  rung: number;
  done: boolean;
  points: number;
  label: string;
}

export interface Ladder {
  rung: 0 | 1 | 2 | 3;
  rungName: "" | "joined" | "supplier" | "verified";
  score: number;
  canSell: boolean;
  next?: string;
  nextHint?: string;
  checks: Check[];
}

export interface FarmerView {
  farmer: Farmer;
  supply: Supply[];
  ladder: Ladder;
}

export interface Reply {
  text: string;
  asked?: string;
  ladder: Ladder;
}

export interface Member {
  account: string;
  name: string;
  village: string;
  phone: string; // masked
  phoneVerified: boolean;
  crops: string[];
  vouched: boolean;
  invited: boolean;
  rung: number;
  score: number;
  next?: string;
}

export interface Invite {
  code: string;
  link: string;
  /** wa.me link with "JOIN <code>" typed in, once FarmExc's WhatsApp number is connected. */
  whatsappLink?: string;
  orgName: string;
  country?: string;
  ref?: string;
  orgAccount?: string;
  active: boolean;
  joined: number;
  confirmed: number;
  createdMs: number;
}

export interface PublicInvite {
  code: string;
  orgName: string;
  country?: string;
}

export interface EnrollRow {
  phone: string;
  name: string;
  village: string;
  crop: string;
  lat: string;
  lon: string;
}

export interface EnrollResult {
  row: number;
  account?: string;
  status: "added" | "updated" | "invalid";
  error?: string;
}

/** The rungs, as farmers read them. */
export const RUNGS = [
  {
    rung: 1,
    title: "Joined",
    gives:
      "Free official prices for your crop and weather alerts for your farm.",
  },
  {
    rung: 2,
    title: "Supplier",
    gives:
      "Your harvest counts on the FarmExc supply board, where buyers look for produce.",
  },
  {
    rung: 3,
    title: "Verified seller",
    gives:
      "List your harvest for sale. Buyers see your verified badge and score.",
  },
] as const;

/** Same rule as the server (onboard.NormalizePhone): digits with the country code. */
export function normalizePhone(p: string): string | null {
  let s = p.trim().replace(/[\s\-.()]/g, "");
  if (s.startsWith("00")) s = "+" + s.slice(2);
  return /^\+[1-9][0-9]{7,14}$/.test(s) ? s : null;
}

/** Same rule as the server (onboard codeRe). */
export const INVITE_RE = /^[a-z0-9]{8}$/;

/** "2027-03" → "March 2027". */
export function monthLabel(ym: string): string {
  const m = /^(\d{4})-(\d{2})$/.exec(ym);
  if (!m) return ym;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, 1));
  return d.toLocaleString("en", {
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  });
}

/** 2500 → "2.5 t", 500 → "500 kg". */
export function kgLabel(kg: number): string {
  if (kg >= 1000)
    return `${(kg / 1000).toLocaleString("en", { maximumFractionDigits: 3 })} t`;
  return `${kg} kg`;
}

/** The next twelve harvest months from `now`, as YYYY-MM. */
export function nextMonths(now: Date = new Date()): string[] {
  const out: string[] = [];
  for (let i = 0; i < 12; i++) {
    const d = new Date(
      Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + i, 1),
    );
    out.push(
      `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, "0")}`,
    );
  }
  return out;
}

/**
 * Reads a pasted list: one farmer per line, comma- or tab-separated, columns
 * phone, name, village, crop, lat, lon (only the phone is required). A header row is skipped.
 */
export function parseEnrollList(text: string): EnrollRow[] {
  const rows: EnrollRow[] = [];
  for (const line of text.split(/\r?\n/)) {
    if (!line.trim()) continue;
    const c = line
      .split(line.includes("\t") ? "\t" : ",")
      .map((x) => x.trim().replace(/^"|"$/g, ""));
    if (/phone|simu|téléphone|טלפון/i.test(c[0] ?? "")) continue;
    rows.push({
      phone: c[0] ?? "",
      name: c[1] ?? "",
      village: c[2] ?? "",
      crop: c[3] ?? "",
      lat: c[4] ?? "",
      lon: c[5] ?? "",
    });
  }
  return rows;
}

const json = (b: unknown) => JSON.stringify(b);

export const getCrops = (f?: Fetch) =>
  call<{
    crops: Crop[];
    langs: string[];
    bagKg: number;
    whatsappLink?: string;
  }>("/api/v1/farmer/crops", {}, f);
export const sendCode = (phone: string, lang: string, f?: Fetch) =>
  call<{ sent: boolean; demoCode?: string }>(
    "/api/v1/farmer/code",
    { method: "POST", body: json({ phone, lang }) },
    f,
  );
export const farmerSignIn = (
  phone: string,
  code: string,
  invite: string,
  f?: Fetch,
) =>
  call<Session>(
    "/api/v1/farmer/session",
    {
      method: "POST",
      body: json(invite ? { phone, code, invite } : { phone, code }),
    },
    f,
  );
export const getMe = (token: string, f?: Fetch) =>
  call<FarmerView>("/api/v1/farmer/me", { token }, f);
export const joinFarm = (
  token: string,
  crop: string,
  lat: string,
  lon: string,
  f?: Fetch,
) =>
  call<FarmerView>(
    "/api/v1/farmer/join",
    { token, method: "POST", body: json({ crop, lat, lon }) },
    f,
  );
export const updateProfile = (
  token: string,
  p: { name?: string; village?: string; farmHaE1?: number; lang?: string },
  f?: Fetch,
) =>
  call<FarmerView>(
    "/api/v1/farmer/profile",
    { token, method: "PATCH", body: json(p) },
    f,
  );
export const putSupply = (token: string, s: Supply, f?: Fetch) =>
  call<FarmerView>(
    "/api/v1/farmer/supply",
    { token, method: "PUT", body: json(s) },
    f,
  );
export const chat = (token: string, text: string, f?: Fetch) =>
  call<Reply>(
    "/api/v1/farmer/chat",
    { token, method: "POST", body: json({ text }) },
    f,
  );
export const getInvite = (code: string, f?: Fetch) =>
  call<PublicInvite>(
    `/api/v1/farmer/invites/${encodeURIComponent(code)}`,
    {},
    f,
  );
export const claimInvite = (token: string, code: string, f?: Fetch) =>
  call<PublicInvite>(
    "/api/v1/farmer/invite",
    { token, method: "POST", body: json({ code }) },
    f,
  );
export const getOrgInvite = (token: string, f?: Fetch) =>
  call<Invite>("/api/v1/org/invite", { token }, f);
export const getMembers = (token: string, f?: Fetch) =>
  call<Member[]>("/api/v1/org/farmers", { token }, f);
export const enroll = (token: string, farmers: EnrollRow[], f?: Fetch) =>
  call<{ results: EnrollResult[]; counts: Record<string, number> }>(
    "/api/v1/org/farmers",
    { token, method: "POST", body: json({ farmers }) },
    f,
  );
export const vouch = (token: string, account: string, v: boolean, f?: Fetch) =>
  call<Member>(
    `/api/v1/org/farmers/${encodeURIComponent(account)}/vouch`,
    { token, method: "POST", body: json({ vouch: v }) },
    f,
  );

/** An organisation listed on a country page with its join link. */
export interface CountryOrg {
  orgName: string;
  code: string;
  link: string;
  whatsappLink?: string;
  joined: number;
}

export const getCountryOrgs = (country: string, f?: Fetch) =>
  call<CountryOrg[]>(
    `/api/v1/farmer/orgs?country=${encodeURIComponent(country)}`,
    {},
    f,
  );

/** FAO product code for each crop a farmer can pick (server onboard.Crops), for prices and the board. */
export const CROP_FAO: Record<string, number> = {
  maize: 56,
  wheat: 15,
  rice: 27,
  sorghum: 83,
  millet: 79,
  barley: 44,
  beans: 176,
  soybeans: 236,
  groundnuts: 242,
  cassava: 125,
  potatoes: 116,
  tomatoes: 388,
  onions: 403,
  bananas: 486,
  oranges: 490,
  dates: 577,
  coffee: 656,
  cocoa: 661,
  tea: 667,
  cotton: 328,
  sugar: 156,
  canola: 270,
  olive_oil: 260,
  milk: 882,
  eggs: 1062,
  beef: 867,
  chicken: 1058,
  lamb: 977,
  pork: 1035,
};
