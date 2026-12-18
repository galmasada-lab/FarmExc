import type { Metadata } from "next";
import Link from "next/link";
import { ContractDirectory } from "@/components/market/ContractDirectory";
import { InstrumentsProvider } from "@/components/market/InstrumentsContext";
import { MarketNotice } from "@/components/market/MarketNotice";

export const metadata: Metadata = {
  title: "Contract directory",
  description: "Specifications and listed contracts for all 21 FarmExc products, with simulated prices.",
};

export default function MarketsPage() {
  return (
    <InstrumentsProvider>
      <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
        <div className="max-w-3xl">
          <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Contract directory</h1>
          <p className="mt-3 text-muted">
            Every product with its contract specification, and each listed spot and futures contract. All contracts are
            in US dollars; prices are simulated.
          </p>
          <p className="mt-2 text-sm">
            <Link href="/markets/settlement/" className="underline">
              Daily settlement prices
            </Link>{" "}
            ·{" "}
            <Link href="/markets/stocks/" className="underline">
              Warehouse stock report
            </Link>{" "}
            ·{" "}
            <Link href="/markets/official/" className="underline">
              Official market prices (FAO, WFP, World Bank, EU, USDA)
            </Link>
          </p>
        </div>
        <MarketNotice />
        <ContractDirectory />
      </div>
    </InstrumentsProvider>
  );
}
