import type { Metadata } from "next";
import Link from "next/link";
import { Rulebook } from "@/components/market/Rulebook";

export const metadata: Metadata = {
  title: "Exchange rules",
  description: "How FarmExc sets settlement prices, daily and position limits, trading hours, holidays and delivery terms. Simulated.",
};

export default function RulesPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Exchange rules</h1>
        <p className="mt-3 text-muted">
          The rules every contract follows: how the daily settlement price is set, how far prices may move in a day, how much
          one account may hold, when each market trades and what may be delivered where. FarmExc is a simulated exchange; these
          are its design rules.
        </p>
        <nav aria-label="Related pages" className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-sm">
          <Link href="/markets/settlement/" className="underline">
            Daily settlement prices
          </Link>
          <Link href="/markets/minimum-price/" className="underline">
            Minimum-price protection
          </Link>
        </nav>
      </div>
      <Rulebook />
    </div>
  );
}
