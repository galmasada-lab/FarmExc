import type { Metadata } from "next";
import Link from "next/link";
import { Onboarding } from "@/components/onboarding/Onboarding";

export const metadata: Metadata = {
  title: "Open a paper account",
  description: "Open a FarmExc paper-money account with $1,000,000 to practise trading agricultural commodities.",
};

const STEPS = [
  ["Choose a name and password", "No email needed. The name is how your orders are recorded; the password keeps the account yours."],
  ["Get $1,000,000 paper money", "Credited once to a new account. It cannot be deposited, withdrawn or paid out."],
  ["Explore the markets", "Browse 21 products and their spot and futures contracts, with simulated prices."],
] as const;

export default function StartPage() {
  return (
    <div className="mx-auto grid max-w-page gap-10 px-4 py-10 md:py-12 lg:grid-cols-[1fr_1.2fr]">
      <div>
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Open a paper account</h1>
        <p className="mt-3 text-muted">
          Practise trading farm commodities on a simulated exchange.{" "}
          <Link href="/simulation/" className="text-fg underline underline-offset-2 hover:no-underline">
            How the simulation works
          </Link>
        </p>
        <ol className="mt-8 space-y-5">
          {STEPS.map(([title, body], i) => (
            <li key={title} className="flex gap-4">
              <span
                aria-hidden="true"
                className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full border border-line bg-raised font-mono text-sm font-semibold"
              >
                {i + 1}
              </span>
              <div>
                <h2 className="font-semibold">{title}</h2>
                <p className="text-sm text-muted">{body}</p>
              </div>
            </li>
          ))}
        </ol>
      </div>
      <div>
        <Onboarding />
      </div>
    </div>
  );
}
