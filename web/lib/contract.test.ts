import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import type { Deal } from "./board";
import { buildContract, contractText, CONTRACT_VERSION, DRAFT_NOTICE, LAWYER_QUESTIONS } from "./contract";

const DOC = join(__dirname, "..", "..", "docs", "legal", "standard-sale-contract.md");

/** The markdown master copy, generated from the blank template. */
function markdown(): string {
  const c = buildContract();
  const out = [
    `# ${c.title}`,
    "",
    `Version: ${CONTRACT_VERSION}. Generated from \`web/lib/contract.ts\` (run \`UPDATE_CONTRACT=1 npx vitest run lib/contract.test.ts\` after changing it).`,
    "",
    `> **${DRAFT_NOTICE}**`,
    "",
    "Fields marked [____] are filled from the deal on FarmExc, or left for the parties or the lawyer.",
    "",
  ];
  for (const s of c.sections) {
    out.push(`## ${s.n}. ${s.heading}`, "");
    for (const b of s.body) out.push(b, "");
  }
  out.push("## Questions for the lawyer", "");
  LAWYER_QUESTIONS.forEach((q, i) => out.push(`${i + 1}. ${q}`));
  out.push("");
  return out.join("\n");
}

const deal: Deal = {
  id: "bd_1",
  listingId: "bl_1",
  bidId: "bb_1",
  seller: "farmer-amina",
  buyer: "mill-co",
  fao: 56,
  product: "Maize (corn)",
  qtyKg: 20_000,
  priceMinorPerT: 4_200_000,
  currency: "KES",
  amountMinor: 84_000_000,
  terms: {
    incoterm: "FCA",
    place: "Nakuru farm gate",
    packaging: "bag90",
    deliverFrom: "2027-06-05",
    deliverTo: "2027-07-05",
    paymentMethod: "advance_balance",
    advancePct: 20,
    payDays: 2,
    inspectionHours: 72,
    tolerancePct: 5,
    remedy: "price_discount",
    grade: "Grade 2",
    quality: { moisture_pct: 1350 },
    origin: "KE",
    destination: "UG",
  },
  forward: true,
  escrowId: "esc_9",
  documents: ["certificate_of_origin", "phytosanitary_certificate"],
  createdAt: "2026-12-21T09:00:00Z",
};

const nb = (s: string) => s.replace(/\u00a0/g, " ");

describe("standard contract", () => {
  it("fills every deal term into the clauses", () => {
    const c = buildContract(deal);
    const text = nb(contractText(c));
    expect(c.reference).toBe("FX-SC1/bd_1");
    for (const want of [
      "FarmExc account farmer-amina",
      "FarmExc account mill-co",
      "Maize (corn) (FAOSTAT item 56)",
      "Origin: Kenya.",
      "Grade 2. Moisture at most 13.5 %.",
      "20 tonnes (20,000 kg), 5% more or less",
      "KES 42,000.00 per tonne, FCA Nakuru farm gate",
      "KES 840,000.00",
      "from 2027-06-05 to 2027-07-05",
      "Destination: Uganda.",
      "within 72 hours",
      "20% is released to the Seller when the escrow is funded",
      "within 2 days",
      "Certificate of origin, Phytosanitary certificate",
      "handed to the carrier nominated by the Buyer",
      "(forward sale)",
      "reduced quantity it actually harvested",
      "allowance schedule",
    ])
      expect(text).toContain(want);
    expect(text.startsWith("FARMEXC STANDARD SALE CONTRACT FX-SC1")).toBe(true);
    expect(text).toContain("DRAFT FOR LAWYER REVIEW");
  });
  it("leaves blanks without a deal", () => {
    const c = buildContract();
    expect(c.filled).toBe(false);
    expect(c.sections).toHaveLength(17);
    expect(contractText(c)).toContain("Seller: [____]");
  });
  it("words each remedy and payment method", () => {
    for (const [remedy, want] of [
      ["return", "reject them by written notice"],
      ["arbitration", "independent inspector, and then to arbitration"],
    ] as const)
      expect(contractText(buildContract({ ...deal, terms: { ...deal.terms, remedy } }))).toContain(want);
    expect(contractText(buildContract({ ...deal, terms: { ...deal.terms, paymentMethod: "escrow_on_inspection", advancePct: undefined } }))).toContain(
      "after the inspection period ends",
    );
    expect(contractText(buildContract({ ...deal, forward: false }))).toContain("Crop failure does not excuse");
  });
  it("the markdown master copy in docs/legal matches the template", () => {
    if (process.env.UPDATE_CONTRACT) writeFileSync(DOC, markdown());
    expect(readFileSync(DOC, "utf8")).toBe(markdown());
  });
});
