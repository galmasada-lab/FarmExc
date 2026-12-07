import type { Metadata } from "next";
import Link from "next/link";
import { FeeSchedule } from "@/components/policy/FeeSchedule";

export const metadata: Metadata = {
  title: "Fees",
  description: "FarmExc's fee schedule: free membership for farmers in year one, and a small fee per contract traded. No hidden fees.",
};

export default function FeesPage() {
  return (
    <div className="mx-auto max-w-3xl px-4 py-12">
      <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Fees</h1>
      <p className="mt-4 text-lg text-muted">
        Every fee FarmExc charges is on this page. There are no others. In simulation mode they are charged in paper money.
      </p>
      <div className="mt-8">
        <FeeSchedule />
      </div>
      <p className="mt-6 text-sm text-muted">
        The table is read live from the exchange, from the same schedule its ledger uses to charge each trade. Your own fees are in your{" "}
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
