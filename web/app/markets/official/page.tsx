import type { Metadata } from "next";
import Link from "next/link";
import { OfficialPrices } from "@/components/official/OfficialPrices";

export const metadata: Metadata = {
  title: "Official market prices",
  description:
    "Official agricultural prices and crop data from FAO, WFP, the World Bank, the European Commission, USDA and India's Agmarknet, with history going back decades.",
};

export default function OfficialPricesPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Official market prices</h1>
        <p className="mt-3 text-muted">
          Real prices and crop figures published by governments and international organisations: world reference prices, local market prices in more than 30 countries,
          weekly EU port prices, US crop condition and world supply. FarmExc keeps every figure it collects, so the history grows every day. These are published figures, not
          FarmExc prices; FarmExc&apos;s own contracts are still <Link href="/simulation/" className="underline">simulated</Link>.
        </p>
      </div>
      <OfficialPrices />
    </div>
  );
}
