import type { Deal } from "./board";
import { CERTIFICATIONS, documentName, PACKAGING, qualityText } from "./board";
import { countryName } from "./compliance";
import { formatMoney } from "./fx";

// FarmExc standard sale contract (FX-SC1), a DRAFT for a lawyer to review. Built from a deal on
// the offer board, or blank with placeholders. The same clauses are in
// docs/legal/standard-sale-contract.md (a unit test checks the headings match).
//
// Nothing here is legal advice. The arbitration seat, governing law and several clauses are
// deliberately left for the lawyer (LAWYER_QUESTIONS).

export const CONTRACT_CODE = "FX-SC1";
export const CONTRACT_VERSION = "draft 0.1 (21 Dec 2026)";

export const DRAFT_NOTICE =
  "DRAFT FOR LAWYER REVIEW. This template has not been reviewed by a lawyer and is not legal advice. Do not sign it for a real trade until a qualified lawyer in the parties' countries has reviewed and adapted it. FarmExc runs in simulation mode: no goods or money move.";

export interface Section {
  n: number;
  heading: string;
  body: string[];
}

export interface Contract {
  title: string;
  reference: string;
  filled: boolean;
  sections: Section[];
}

const BLANK = "[____]";

const INCOTERM_RISK: Record<string, string> = {
  EXW: "when the goods are placed at the Buyer's disposal at the named place, not loaded",
  FCA: "when the goods are handed to the carrier nominated by the Buyer at the named place",
  CPT: "when the goods are handed to the first carrier; the Seller pays carriage to the named place",
  CIP: "when the goods are handed to the first carrier; the Seller pays carriage and all-risks insurance to the named place",
  DAP: "when the goods arrive at the named place, ready for unloading",
  DPU: "when the goods are unloaded at the named place",
  DDP: "when the goods arrive at the named place cleared for import, ready for unloading",
  FAS: "when the goods are placed alongside the vessel at the named port of shipment",
  FOB: "when the goods are on board the vessel at the named port of shipment",
  CFR: "when the goods are on board the vessel; the Seller pays freight to the named port of destination",
  CIF: "when the goods are on board the vessel; the Seller pays freight and minimum insurance to the named port of destination",
};

const tonnes = (kg: number) => `${(kg / 1000).toLocaleString("en", { maximumFractionDigits: 3 })} tonnes (${kg.toLocaleString("en")} kg)`;

/** Builds the contract for a deal, or the blank template when there is none. */
export function buildContract(d?: Deal | null): Contract {
  const t = d?.terms;
  const v = <T,>(x: T | undefined | null, f: (y: T) => string = String) => (x === undefined || x === null || x === "" ? BLANK : f(x));
  const money = (minor: number | undefined) => (d && minor !== undefined ? formatMoney(minor, d.currency) : BLANK);
  const origin = t?.origin || undefined;
  const destination = t?.destination || undefined;
  const quality = t?.quality ? Object.entries(t.quality).map(([k, h]) => qualityText(k, h)) : [];
  const certs = t?.certifications?.map((c) => CERTIFICATIONS[c] ?? c) ?? [];
  const docs = d?.documents?.map(documentName) ?? [];

  const sections: Omit<Section, "n">[] = [
    {
      heading: "Parties",
      body: [
        `Seller: ${d ? `FarmExc account ${d.seller}` : BLANK}, legal name and address ${BLANK}.`,
        `Buyer: ${d ? `FarmExc account ${d.buyer}` : BLANK}, legal name and address ${BLANK}.`,
        `The parties agreed this contract on the FarmExc offer board${d ? ` (deal ${d.id}, ${d.createdAt.slice(0, 10)})` : ""}. FarmExc is not a party to it; it records the deal and operates the escrow described in clause 9.`,
      ],
    },
    {
      heading: "Goods",
      body: [
        `Product: ${v(d?.product)}${d ? ` (FAOSTAT item ${d.fao})` : ""}.`,
        `Origin: ${v(origin, countryName)}.`,
        `Quality: ${t?.grade ? `${t.grade}. ` : ""}${quality.length ? quality.join("; ") + "." : `${BLANK} (each parameter with its limit and test method).`}`,
        `Certifications the Seller must hold and show: ${certs.length ? certs.join(", ") : d ? "none agreed" : BLANK}.`,
        !d
          ? `Forward sale (crop not yet harvested at the date of this contract): ${BLANK} (yes / no). If yes, clause 12 applies to crop failure.`
          : d.forward
            ? "The goods are from a crop not yet harvested at the date of this contract (forward sale); clause 12 applies to crop failure."
            : "The goods exist and are in the Seller's possession at the date of this contract.",
      ],
    },
    {
      heading: "Quantity",
      body: [
        `Quantity: ${d ? tonnes(d.qtyKg) : BLANK}, ${t ? `${t.tolerancePct}% more or less at the Seller's option` : `${BLANK}% more or less`}, settled at the contract price.`,
        "Quantity is the net weight established at the place of delivery by a calibrated weighbridge or the inspector named under clause 7; the weight certificate is final unless shown to be wrong by obvious error.",
      ],
    },
    {
      heading: "Price",
      body: [
        `Price: ${d ? `${formatMoney(d.priceMinorPerT, d.currency)} per tonne` : `${BLANK} per tonne`}, ${t ? `${t.incoterm} ${t.place}` : `${BLANK} (Incoterms 2020 rule and place)`}.`,
        `Contract value: ${money(d?.amountMinor)} for the contract quantity, adjusted for the quantity delivered within the tolerance and any quality allowance under clause 8.`,
        `Currency: ${v(d?.currency)}. Taxes and duties are for the party the Incoterms rule places them on.`,
      ],
    },
    {
      heading: "Delivery",
      body: [
        `Delivery term: ${t ? `${t.incoterm} ${t.place}` : BLANK}, Incoterms 2020.`,
        `Delivery period: ${t ? `from ${t.deliverFrom} to ${t.deliverTo}` : `${BLANK} to ${BLANK}`}. The Seller gives the Buyer at least 3 days' notice of the delivery date.`,
        `Destination: ${v(destination, countryName)}.`,
      ],
    },
    {
      heading: "Packaging and marking",
      body: [
        `Packaging: ${v(t?.packaging, (p) => PACKAGING[p] ?? p)}, sound and fit for the transport agreed, each unit marked with the product, lot number and origin.`,
      ],
    },
    {
      heading: "Inspection",
      body: [
        `The Buyer may inspect the goods within ${t ? t.inspectionHours : BLANK} hours after they arrive at the place of delivery. Samples are drawn under ${BLANK} (sampling standard) by ${BLANK} (independent inspector, or the parties jointly).`,
        "The inspector's certificate of quality and weight is final and binding on both parties as to the goods' condition at delivery, except for fraud or obvious error.",
      ],
    },
    {
      heading: "Quality claims and rejection",
      body: [
        t?.remedy === "price_discount"
          ? `If the goods are outside the agreed quality but fit for their normal use, the Buyer takes them and the price is reduced by the allowance schedule in the annex (${BLANK}).`
          : t?.remedy === "return"
            ? "If the goods are outside the agreed quality, the Buyer may reject them by written notice within the inspection period; the Seller takes them back at its cost and the escrow is refunded for the rejected part."
            : t?.remedy === "arbitration"
              ? "If the parties disagree whether the goods meet the agreed quality, the question goes to the independent inspector, and then to arbitration under clause 15; the escrow stays held until it is decided."
              : `Remedy if the goods are outside the agreed quality: ${BLANK} (price allowance, rejection and return, or decision by an independent inspector).`,
        "A claim not made in writing within the inspection period is waived. Goods that are unsafe for food or feed under the law of the destination may always be rejected.",
      ],
    },
    {
      heading: "Payment and escrow",
      body: [
        `Before delivery the Buyer pays the contract value into the escrow account named in the FarmExc deal${d?.escrowId ? ` (${d.escrowId})` : ""}. ${
          t?.paymentMethod === "advance_balance"
            ? `${t.advancePct}% is released to the Seller when the escrow is funded; the balance is released on delivery.`
            : t?.paymentMethod === "escrow_on_inspection"
              ? "The money is released to the Seller after the inspection period ends without a claim, or when the Buyer accepts the goods."
              : t?.paymentMethod === "escrow_on_delivery"
                ? "The money is released to the Seller when the goods arrive at the place of delivery."
                : `Release: ${BLANK}.`
        }`,
        `Released money reaches the Seller's account within ${t ? t.payDays : BLANK} days. Release also waits for the documents in clause 10.`,
        "In simulation mode the escrow is a sandbox and holds no real money; a real escrow needs a licensed payment partner.",
      ],
    },
    {
      heading: "Documents",
      body: [
        `The Seller provides: ${docs.length ? docs.join(", ") : `${BLANK} (for example certificate of origin, phytosanitary certificate, certificate of analysis)`}. Each is uploaded to the FarmExc deal, where only its fingerprint is stored, and the Buyer accepts or returns it within 2 working days.`,
      ],
    },
    {
      heading: "Title and risk",
      body: [
        `Risk passes ${t ? INCOTERM_RISK[t.incoterm] ?? "as the Incoterms 2020 rule provides" : "as the Incoterms 2020 rule agreed in clause 5 provides"}.`,
        "Title passes when the Seller has received the full price, unless the law of the place of delivery provides otherwise.",
      ],
    },
    {
      heading: "Force majeure and crop failure",
      body: [
        "Neither party is liable for failing to perform because of an event beyond its control that it could not reasonably foresee or avoid (such as war, epidemic, government ban on export or import, or natural disaster), if it notifies the other within 7 days and takes reasonable steps to limit the effect. If the event lasts more than 30 days beyond the delivery period, either party may cancel the unperformed part without penalty and the escrow is refunded for it.",
        !d || d.forward
          ? "For a forward sale, if drought, flood, frost, pest or disease shown by an official or independent report reduces the Seller's harvest, the Seller may deliver the reduced quantity it actually harvested from the named farm, and the rest is cancelled without penalty; any advance for the undelivered part is repaid."
          : "Crop failure does not excuse delivery of goods that already exist at the date of this contract.",
      ],
    },
    {
      heading: "Default",
      body: [
        "If a party fails to deliver or take delivery, and does not cure the failure within 7 days of written notice, the other party may cancel the contract and claim the difference between the contract price and the market price on the day of cancellation, as shown by a published price source the parties name in the annex, plus direct costs. Neither party is liable for indirect or consequential loss.",
      ],
    },
    {
      heading: "Sanctions and compliance",
      body: [
        "Each party confirms it is not named on, owned or controlled by anyone named on, the United Nations, European Union or United States sanctions lists, and that the goods are not destined for an embargoed country or person. FarmExc screens both parties before the escrow is released. If a party becomes so named, the other may suspend and cancel without liability.",
      ],
    },
    {
      heading: "Disputes and arbitration",
      body: [
        `The parties first try to settle a dispute by talking for 14 days. If they cannot, it is finally settled by arbitration under the rules of ${BLANK}, seated in ${BLANK}, in the English language, by one arbitrator.`,
      ],
    },
    {
      heading: "Governing law",
      body: [`This contract is governed by the law of ${BLANK}. The United Nations Convention on Contracts for the International Sale of Goods (CISG) ${BLANK} (applies / is excluded).`],
    },
    {
      heading: "Notices and signatures",
      body: [
        "Notices are in writing through the FarmExc deal page or to the addresses in clause 1. This contract is the whole agreement on the goods; changes must be in writing and accepted by both parties on FarmExc.",
        `Signed for the Seller: ${BLANK}  Date: ${BLANK}`,
        `Signed for the Buyer: ${BLANK}  Date: ${BLANK}`,
      ],
    },
  ];
  return {
    title: `FarmExc standard sale contract ${CONTRACT_CODE}`,
    reference: d ? `${CONTRACT_CODE}/${d.id}` : CONTRACT_CODE,
    filled: !!d,
    sections: sections.map((s, i) => ({ ...s, n: i + 1 })),
  };
}

/** What FarmExc needs the lawyer to decide before the template is used for real trades. */
export const LAWYER_QUESTIONS = [
  "Governing law and arbitration: which law, seat and rules (for example GAFTA, FOSFA, ICC or a national chamber) suit trades between the countries FarmExc starts in, and should CISG apply?",
  "Is a FarmExc click-through acceptance a valid signature in those countries, or is a wet or qualified electronic signature needed?",
  "Are the default clause (market difference) and the crop-failure clause for forward sales enforceable as written, and should the crop-failure clause require crop insurance?",
  "Does the escrow and the advance on forward sales make FarmExc or its payment partner a regulated payment or lending business anywhere?",
  "What must change for consumer-protection or smallholder-protection laws where the seller is an individual farmer?",
  "Which quality allowance schedule, sampling standard and inspection bodies should be the defaults per product group?",
];

/** The contract as plain text (for copying into a word processor). */
export function contractText(c: Contract): string {
  const lines = [c.title.toUpperCase(), `Reference ${c.reference} · ${CONTRACT_VERSION}`, "", DRAFT_NOTICE, ""];
  for (const s of c.sections) {
    lines.push(`${s.n}. ${s.heading}`);
    for (const b of s.body) lines.push(b);
    lines.push("");
  }
  return lines.join("\n");
}
