import type { Metadata } from "next";
import Link from "next/link";

export const metadata: Metadata = {
  title: "Your data",
  description: "How FarmExc treats your data: it is yours, only aggregated and anonymised data is ever shared, everything else is opt-in.",
};

const RULES: { title: string; body: string }[] = [
  {
    title: "Your data is yours",
    body: "What you enter and trade on FarmExc belongs to you. We use it to run the exchange for you: matching your orders, settling, delivering and keeping the records the law asks an exchange to keep.",
  },
  {
    title: "Only aggregated, anonymised data is shared",
    body: "FarmExc may publish or sell market data built from many participants together, such as prices, volumes and how much surplus was rescued per country. It never names you, and no one can work back to you from it.",
  },
  {
    title: "Everything else is your choice, and off until you turn it on",
    body: "Two choices are yours, both off by default: whether buyers see who is selling (otherwise you sell as an anonymous seller), and whether logistics, finance and insurance partners may contact you. Change them at any time on your portfolio.",
  },
  {
    title: "We keep a record of your choices",
    body: "Every change to your choices is kept with its date, so it is always clear what you agreed to and when.",
  },
  {
    title: "We never sell your contact details",
    body: "No list of names, emails or phone numbers is sold or given to anyone. The launch list is used once, to tell you when FarmExc opens, and you can ask to be removed.",
  },
  {
    title: "No deposits, no documents",
    body: "In simulation mode FarmExc holds no money and asks for no identity documents or ID numbers. Do not enter them.",
  },
];

export default function DataPage() {
  return (
    <div className="mx-auto max-w-3xl px-4 py-12">
      <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Your data</h1>
      <p className="mt-4 text-lg text-muted">The rules FarmExc follows with the data of farmers, buyers and everyone else who uses it.</p>
      <ul className="mt-10 space-y-4">
        {RULES.map((r) => (
          <li key={r.title} className="rounded-xl border border-line bg-surface p-5">
            <h2 className="font-semibold">{r.title}</h2>
            <p className="mt-1 text-muted">{r.body}</p>
          </li>
        ))}
      </ul>
      <ul className="mt-8 space-y-2 text-sm">
        <li>
          <Link href="/portfolio/" className="underline underline-offset-2 hover:no-underline">
            Change your choices on your portfolio
          </Link>
        </li>
        <li>
          <Link href="/fees/" className="underline underline-offset-2 hover:no-underline">
            Fee schedule
          </Link>
        </li>
      </ul>
    </div>
  );
}
