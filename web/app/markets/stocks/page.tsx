import type { Metadata } from "next";
import Link from "next/link";
import { StockReport } from "@/components/market/StockReport";

export const metadata: Metadata = {
  title: "Warehouse stock report",
  description: "Weekly report of FarmExc warehouse receipts outstanding by product, grade and location. Simulated.",
};

export default function StocksPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Warehouse stock report</h1>
        <p className="mt-3 text-muted">
          How much deliverable stock sits in FarmExc warehouses this week. Published weekly so every buyer sees the same
          picture. See also the <Link href="/markets/settlement/" className="underline">daily settlement prices</Link>.
        </p>
      </div>
      <StockReport />
    </div>
  );
}
