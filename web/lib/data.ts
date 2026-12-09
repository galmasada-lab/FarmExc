import { call, type Fetch } from "./api";

/** Data choices (server: internal/consent) and the public fee schedule (GET /api/v1/fees). */

export interface DataChoices {
  shareWithBuyers: boolean;
  contactByPartners: boolean;
  updatedMs?: number;
}

export const CHOICES: { key: "shareWithBuyers" | "contactByPartners"; label: string; hint: string }[] = [
  {
    key: "shareWithBuyers",
    label: "Show buyers who is selling",
    hint: "Buyers see your account name and organisation on your listings and rescue lots. Off: you sell as an anonymous seller.",
  },
  {
    key: "contactByPartners",
    label: "Let partners contact me",
    hint: "Logistics, finance and insurance partners may get in touch about your trades. Off: no partner receives your details.",
  },
];

export function getDataChoices(token: string, f?: Fetch): Promise<DataChoices> {
  return call<DataChoices>("/api/v1/profile/consent", { token }, f);
}

export function saveDataChoices(token: string, c: DataChoices, f?: Fetch): Promise<DataChoices> {
  const body = { shareWithBuyers: c.shareWithBuyers, contactByPartners: c.contactByPartners };
  return call<DataChoices>("/api/v1/profile/consent", { method: "PUT", token, body: JSON.stringify(body) }, f);
}

/** The fee on escrowed deals and No Harvest Wasted sales (the unified fee engine). */
export interface EscrowFees {
  provider: string;
  live: boolean;
  platformFeeBps: number;
  platformFeeBuyerSharePct: number;
  providerFee: { bps: number; fixedMinor: number; paidBy: "seller" | "buyer" | "platform" };
  farmerWaiver: boolean;
  farmerFreeUntil: string;
}

export interface Fees {
  takerCents: number;
  makerCents: number;
  membershipCents: number;
  farmerFreeYears: number;
  plan: string;
  /** Null when the escrow layer is off. */
  escrow?: EscrowFees | null;
}

export function getFees(f?: Fetch): Promise<Fees> {
  return call<Fees>("/api/v1/fees", {}, f);
}
