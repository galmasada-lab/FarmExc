import { call, type Fetch } from "./api";

// Public proofs (server/internal/anchor, api/proofs.go). FarmExc writes the SHA-256 of each
// escrow audit chain and shipment passport into a Merkle tree and stamps the tree's root in
// Bitcoin through the free OpenTimestamps calendars. This module re-checks, in the browser, that
// a record's digest climbs to that root; the root's .ots file is then checked by any
// OpenTimestamps verifier (e.g. opentimestamps.org), independently of FarmExc.

export type ProofKind = "escrow" | "passport";

export interface Leaf {
  kind: ProofKind;
  ref: string;
  digest: string;
}

export interface Step {
  side: "L" | "R";
  hash: string;
}

export interface Batch {
  id: number;
  root: string;
  leaves: number;
  calendars: string[];
  status: "pending" | "confirmed";
  bitcoinHeight?: number;
  createdMs: number;
  confirmedMs?: number;
}

export interface Proof {
  leaf: Leaf;
  leafHash: string;
  path: Step[];
  batch: Batch;
  /** The root's .ots file, base64. */
  ots: string;
}

export interface AnchorStatus {
  enabled: boolean;
  method: string;
  calendars: string[];
  batches: Batch[];
  anchored: number;
  confirmedBatches: number;
  pendingBatches: number;
}

export interface CustomsEntry {
  ts: string;
  country: string;
  direction: "export" | "import";
  ref: string;
  status: "lodged" | "cleared" | "held" | "rejected";
  note?: string;
}

export interface Passport {
  v: number;
  shipmentId: string;
  simulated: boolean;
  product: string;
  variety?: string;
  grade: string;
  kg: number;
  origin: {
    place: string;
    country: string;
    port?: string;
    farmId?: string;
    plotSha256?: string;
    plotPoints?: number;
    coopMember?: boolean;
    harvestedOn?: string;
    storage: string;
  };
  journey: { carrier: string; route?: string; mode?: string; reefer: boolean; days?: number; state: string; tempBreaches: number };
  timeline: { state: string; ts: string; note?: string }[];
  customs: CustomsEntry[];
  spec: { grade?: string; maxDefectBps: number };
  inspection?: { grade: string; defectBps: number; passed: boolean; reason?: string; reportSha256?: string; tsMs: number };
  payment: string;
}

export interface SignedPassport {
  code?: string;
  passport: Passport;
  /** The exact JSON whose SHA-256 is `digest`. */
  body: string;
  digest: string;
}

export interface PassportView extends SignedPassport {
  proof: Proof | null;
  /** The anchored digest is this version of the passport. */
  current: boolean;
}

export const getAnchorStatus = (f?: Fetch) => call<AnchorStatus>("/api/v1/anchor/status", {}, f);
export const getProof = (kind: ProofKind, ref: string, f?: Fetch) =>
  call<Proof>(`/api/v1/proofs/${kind}/${encodeURIComponent(ref)}`, {}, f);
export const getPassport = (code: string, f?: Fetch) => call<PassportView>(`/api/v1/passports/${encodeURIComponent(code)}`, {}, f);
export const issuePassport = (token: string, shipmentId: string, f?: Fetch) =>
  call<SignedPassport>(`/api/v1/rescue/shipments/${encodeURIComponent(shipmentId)}/passport`, { token, method: "POST" }, f);

export const otsUrl = (batchId: number) => `/api/v1/anchor/batches/${batchId}/ots`;
export const passportUrl = (code: string) => `/passport/?code=${encodeURIComponent(code)}`;
export const PASSPORT_CODE = /^[a-z2-7]{26}$/;

const hex = (b: ArrayBuffer | Uint8Array) =>
  Array.from(b instanceof Uint8Array ? b : new Uint8Array(b), (x) => x.toString(16).padStart(2, "0")).join("");

function unhex(h: string): Uint8Array<ArrayBuffer> {
  if (!/^[0-9a-f]{64}$/.test(h)) throw new Error("not a SHA-256 hash");
  const out = new Uint8Array(32);
  for (let i = 0; i < 32; i++) out[i] = parseInt(h.slice(2 * i, 2 * i + 2), 16);
  return out;
}

async function sha256(b: Uint8Array): Promise<Uint8Array<ArrayBuffer>> {
  return new Uint8Array(await crypto.subtle.digest("SHA-256", new Uint8Array(b)));
}

/** SHA-256 of a text's UTF-8 bytes, lowercase hex. */
export async function sha256Hex(text: string): Promise<string> {
  return hex(await sha256(new TextEncoder().encode(text)));
}

/** A leaf's hash: SHA-256 of 0x00 || "kind|ref|digest" (anchor.Leaf.Hash). */
export async function leafHash(l: Leaf): Promise<string> {
  const t = new TextEncoder().encode(`${l.kind}|${l.ref}|${l.digest}`);
  const b = new Uint8Array(t.length + 1);
  b.set(t, 1);
  return hex(await sha256(b));
}

/** Applies a Merkle path: each step hashes 0x01 || left || right. */
export async function climb(leaf: string, path: Step[]): Promise<string> {
  let h = unhex(leaf);
  for (const s of path) {
    const sib = unhex(s.hash);
    const b = new Uint8Array(65);
    b[0] = 1;
    if (s.side === "L") {
      b.set(sib, 1);
      b.set(h, 33);
    } else if (s.side === "R") {
      b.set(h, 1);
      b.set(sib, 33);
    } else throw new Error("bad path");
    h = await sha256(b);
  }
  return hex(h);
}

export interface Check {
  /** The leaf hash recomputed here matches the proof. */
  leaf: boolean;
  /** The Merkle path leads to the stamped root. */
  root: boolean;
  /** The .ots file is for that root. */
  ots: boolean;
  /** For a passport: the text shown hashes to the anchored digest. */
  body?: boolean;
}

/** OpenTimestamps file header: magic, version 1, SHA-256 file-hash operation. */
const OTS_MAGIC = "004f70656e54696d657374616d7073000050726f6f6600bf89e2e884e89294" + "01" + "08";

/** Re-checks a proof in the browser; body (a passport's text) is checked against the leaf's digest. */
export async function verify(p: Proof, body?: string): Promise<Check> {
  const lh = await leafHash(p.leaf);
  const root = await climb(lh, p.path).catch(() => "");
  let ots = false;
  try {
    const raw = atob(p.ots);
    const head = hex(Uint8Array.from(raw.slice(0, OTS_MAGIC.length / 2 + 32), (c) => c.charCodeAt(0)));
    ots = head === OTS_MAGIC + p.batch.root;
  } catch {
    ots = false;
  }
  const out: Check = { leaf: lh === p.leafHash, root: root === p.batch.root, ots };
  if (body !== undefined) out.body = (await sha256Hex(body)) === p.leaf.digest;
  return out;
}

export const verified = (c: Check) => c.leaf && c.root && c.ots && c.body !== false;

/** The .ots file as a download (base64 from the proof). */
export function otsBlobUrl(p: Proof): string {
  const raw = atob(p.ots);
  return URL.createObjectURL(new Blob([Uint8Array.from(raw, (c) => c.charCodeAt(0))], { type: "application/octet-stream" }));
}

export const SHIPMENT_STATE: Record<string, string> = {
  booked: "Booked",
  goods_in_transit: "In transit",
  arrived: "Arrived",
  inspected: "Inspected",
  cancelled: "Cancelled",
};

export const PAYMENT_STATE: Record<string, string> = {
  held: "Held in escrow until inspection",
  released: "Released to the farmer",
  disputed: "Disputed",
  refunded: "Refunded to the buyer",
  settled: "Dispute settled",
};
