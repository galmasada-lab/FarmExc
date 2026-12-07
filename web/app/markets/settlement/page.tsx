import type { Metadata } from "next";
import Link from "next/link";
import { Settlements } from "@/components/market/Settlements";

export const metadata: Metadata = {
  title: "Daily settlement prices",
  description: "Each FarmExc contract's daily settlement price, with the methodology and a CSV download. Simulated.",
};

export default function SettlementPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Daily settlement prices</h1>
        <p className="mt-3 text-muted">
          The price every contract settled at on each day&apos;s close, in US dollars per unit. These are simulated prices from the
          FarmExc paper exchange. See also the <Link href="/markets/stocks/" className="underline">warehouse stock report</Link>.
        </p>
      </div>
      <Settlements />
    </div>
  );
}
