import type { Metadata } from "next";
import Link from "next/link";
import { FeeSchedule } from "@/components/policy/FeeSchedule";

export const metadata: Metadata = {
  title: "Fees",
  description: "FarmExc's fees: free membership, a small fee per exchange contract, a percentage fee on escrowed deals split between buyer and seller, and no fee for farmers' rescue sales in year one.",
};

export default function FeesPage() {
  return (
    <div className="mx-auto max-w-3xl px-4 py-12">
      <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Fees</h1>
      <p className="mt-4 text-lg text-muted">
        FarmExc charges two kinds of fee: a fixed fee per contract on the exchange, and a percentage of the goods amount on escrowed deals and No
        Harvest Wasted sales. Both are below, with the payment provider&apos;s own fee shown apart from ours. In simulation mode they are charged in
        paper money.
      </p>
      <div className="mt-8">
        <FeeSchedule />
      </div>
      <p className="mt-6 text-sm text-muted">
        The tables are read live from the exchange, from the same settings its ledger and escrow layer use to charge each deal. Every deal screen
        shows the gross amount, each side&apos;s fee and the net. Your own trading fees are in your{" "}
        <Link href="/portfolio/" className="text-fg underline underline-offset-2 hover:no-underline">
          trade history
        </Link>
        .
      </p>
      <p className="mt-2 text-sm">
        <Link href="/data/" className="underline underline-offset-2 hover:no-underline">
          How we treat your data
        </Link>
      </p>
    </div>
  );
}
