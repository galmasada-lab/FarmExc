import type { Metadata } from "next";
import { LandDesk, type CropRef } from "@/components/land/LandDesk";
import { CATALOGUE } from "@/lib/catalogue";
import { COUNTRIES } from "@/lib/countries";

export const metadata: Metadata = {
  title: "Farmland and investors",
  description:
    "Farmland for sale or lease and farms looking for an investor: area, water, title, the crops the land suits and the price, with inquiries through FarmExc.",
};

const crops: CropRef[] = CATALOGUE.filter((i) => i.group !== "totals")
  .map((i) => ({ code: i.code, name: i.names.en }))
  .sort((a, b) => a.name.localeCompare(b.name));

const STEPS = [
  ["Landowners", "List land for sale or lease with its area, water, soil, title and the crops it suits. Your phone and the exact plot stay private."],
  ["Farmers", "Find land to rent near your market, or list your farm's plan and the capital it needs for a share of the crop or the business."],
  ["Investors", "Browse farms that want a partner by country and crop, see what the money is for and what you get, and ask the farm directly."],
] as const;

export default function LandPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Farmland and investors</h1>
        <p className="mt-3 text-muted">
          Land for sale or lease, and farms looking for an investor. Every listing shows the area, water, title as the owner states it, the crops the
          land suits and the price or the capital wanted. You contact the owner through FarmExc. FarmExc does not check land title, hold deposits or
          sell investments: check title with the land registry and a lawyer before you pay anything. Simulated: no money moves.
        </p>
      </div>
      <ul className="grid gap-3 sm:grid-cols-3">
        {STEPS.map(([t, b]) => (
          <li key={t} className="rounded-xl border border-line bg-surface p-4">
            <h2 className="font-semibold">{t}</h2>
            <p className="mt-1 text-sm text-muted">{b}</p>
          </li>
        ))}
      </ul>
      <LandDesk crops={crops} countries={COUNTRIES} />
    </div>
  );
}
