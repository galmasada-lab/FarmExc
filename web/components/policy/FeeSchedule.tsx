"use client";

import { useEffect, useState } from "react";
import { getFees, type EscrowFees, type Fees } from "@/lib/data";
import { formatCents } from "@/lib/money";

type Row = [what: string, fee: string, note: string];

/** Basis points as a percent: 50 → "0.5%". */
export function pct(bps: number): string {
  return `${(bps / 100).toLocaleString("en-US", { maximumFractionDigits: 2 })}%`;
}

/** The rows for escrowed deals and No Harvest Wasted sales, from the server's fee policy. */
export function escrowRows(e: EscrowFees): Row[] {
  const buyer = e.platformFeeBuyerSharePct;
  const who = buyer === 0 ? "Paid by the seller, out of the payout." : buyer === 100 ? "Paid by the buyer, on top of the price." : `Split: the buyer pays ${buyer}% of it, the seller ${100 - buyer}%.`;
  const p = e.providerFee;
  const providerFee =
    p.bps === 0 && p.fixedMinor === 0
      ? "None"
      : [p.bps ? `${pct(p.bps)} of the goods amount` : "", p.fixedMinor ? `${formatCents(p.fixedMinor)} per deal` : ""].filter(Boolean).join(" + ");
  const providerWho = p.paidBy === "platform" ? "FarmExc absorbs it." : `Paid by the ${p.paidBy}.`;
  return [
    ["Escrowed deal: platform fee", `${pct(e.platformFeeBps)} of the goods amount`, `${who} Charged only on the part paid out to the seller.`],
    [
      "No Harvest Wasted: farmers",
      e.farmerWaiver ? "Free" : `${pct(e.platformFeeBps)} (seller's part)`,
      e.farmerWaiver
        ? `Farmers pay no platform fee on rescue sales in their first year${e.farmerFreeUntil ? ` (until ${e.farmerFreeUntil})` : ""}. A buyer's part, if any, still applies.`
        : "The farmers' first year has ended; the escrowed-deal fee applies.",
    ],
    [
      "Payment and escrow provider",
      providerFee,
      `Charged by the provider that holds the money${e.live ? "" : " (today a sandbox: no real money)"}, shown separately from FarmExc's fee. ${p.bps || p.fixedMinor ? providerWho : ""}`.trim(),
    ],
    ["Refund or cancellation", "No platform fee", "An agreed refund, a refund after a dispute or a cancelled shipment returns the goods amount and the buyer's fees. Only a provider fee already charged is kept, and shown."],
    ["Partial release or settlement", "Fee on the paid part only", "Fees are worked out on the part of the goods amount paid to the seller; the part refunded to the buyer carries no platform fee."],
  ];
}

/** The fee tables, read from the exchange server: the same schedules its ledger and escrow layer charge. */
export function FeeSchedule() {
  const [fees, setFees] = useState<Fees | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    getFees()
      .then(setFees)
      .catch((e) => setError(e instanceof Error ? e.message : "The fee schedule is unavailable."));
  }, []);

  if (error) {
    return (
      <p role="alert" className="rounded-xl border border-line bg-surface p-5 text-sm" data-testid="fees-error">
        The fee schedule could not be loaded from the exchange: {error}
      </p>
    );
  }
  if (!fees) {
    return (
      <p className="text-sm text-muted" aria-busy="true">
        Loading the fee schedule…
      </p>
    );
  }
  const exchange: Row[] = [
    ["Membership", fees.membershipCents === 0 ? "Free" : `${formatCents(fees.membershipCents)} a year`, `Every account is on the ${fees.plan} plan. Farmers who join at launch keep it free for their first ${fees.farmerFreeYears === 1 ? "year" : `${fees.farmerFreeYears} years`}.`],
    ["Taking an order (taker)", `${formatCents(fees.takerCents)} per contract`, "When your order trades against one already on the book."],
    ["Resting order filled (maker)", `${formatCents(fees.makerCents)} per contract`, "When your order was on the book and someone traded against it."],
    ["Spot delivery refunded", "Trading fee kept", "The per-contract fee is charged when the trade executes and is not returned if the delivery is later refunded."],
    ["Deposits, withdrawals, cancelling or amending", "Free", "Placing, changing and cancelling orders costs nothing. Paper money cannot be deposited or withdrawn."],
  ];
  return (
    <div className="space-y-8">
      <FeeTable title="Exchange (futures and spot contracts)" caption="FarmExc exchange fees (simulated, paper money)" rows={exchange} testId="fee-schedule" />
      {fees.escrow && (
        <FeeTable
          title="Escrowed deals and No Harvest Wasted sales"
          caption="FarmExc escrow and rescue-sale fees"
          rows={escrowRows(fees.escrow)}
          testId="escrow-fee-schedule"
        />
      )}
    </div>
  );
}

function FeeTable({ title, caption, rows, testId }: { title: string; caption: string; rows: Row[]; testId: string }) {
  return (
    <section>
      <h2 className="mb-2 text-lg font-semibold">{title}</h2>
      <div className="overflow-hidden rounded-xl border border-line bg-surface" data-testid={testId}>
        <table className="w-full text-left text-sm">
          <caption className="sr-only">{caption}</caption>
          <thead className="border-b border-line text-xs uppercase tracking-wide text-muted">
            <tr>
              <th scope="col" className="px-4 py-2 font-medium">
                What
              </th>
              <th scope="col" className="px-4 py-2 font-medium">
                Fee
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map(([what, fee, note]) => (
              <tr key={what} className="border-b border-line align-top last:border-0" data-testid="fee-row">
                <th scope="row" className="px-4 py-3 font-normal">
                  <span className="block font-medium">{what}</span>
                  <span className="block text-xs text-muted">{note}</span>
                </th>
                <td className="tabular px-4 py-3 font-mono font-semibold sm:whitespace-nowrap">{fee}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
