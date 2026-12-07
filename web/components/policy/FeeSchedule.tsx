"use client";

import { useEffect, useState } from "react";
import { getFees, type Fees } from "@/lib/data";
import { formatCents } from "@/lib/money";

/** The fee table, read from the exchange server: the same schedule its ledger charges. */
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
  const rows: [string, string, string][] = [
    ["Membership", fees.membershipCents === 0 ? "Free" : `${formatCents(fees.membershipCents)} a year`, `Every account is on the ${fees.plan} plan. Farmers who join at launch keep it free for their first ${fees.farmerFreeYears === 1 ? "year" : `${fees.farmerFreeYears} years`}.`],
    ["Taking an order (taker)", `${formatCents(fees.takerCents)} per contract`, "When your order trades against one already on the book."],
    ["Resting order filled (maker)", `${formatCents(fees.makerCents)} per contract`, "When your order was on the book and someone traded against it."],
    ["Deposits, withdrawals, cancelling or amending", "Free", "Placing, changing and cancelling orders costs nothing. Paper money cannot be deposited or withdrawn."],
  ];
  return (
    <div className="overflow-hidden rounded-xl border border-line bg-surface" data-testid="fee-schedule">
      <table className="w-full text-left text-sm">
        <caption className="sr-only">FarmExc fee schedule (simulated, paper money)</caption>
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
              <td className="tabular whitespace-nowrap px-4 py-3 font-mono font-semibold">{fee}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
