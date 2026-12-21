import type { Metadata } from "next";
import { StandardContract } from "@/components/contracts/StandardContract";

export const metadata: Metadata = {
  title: "Standard sale contract (draft)",
  description:
    "FarmExc's standard agricultural sale contract, filled from a deal on the offer board: goods, quality, quantity, price, delivery, inspection, payment through escrow, documents, risk, force majeure and disputes. A draft for lawyer review.",
};

export default function StandardContractPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl print:hidden">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Standard sale contract</h1>
        <p className="mt-3 text-muted">
          One contract for every deal agreed on the offer board, so both sides know the rules before they start: quality and how it is checked, what
          happens if goods are rejected, when the money is released from escrow, and what happens if a crop fails. Signed in, pick one of your deals and
          its terms are filled in.
        </p>
      </div>
      <StandardContract />
    </div>
  );
}
