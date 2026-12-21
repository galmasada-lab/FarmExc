import type { Metadata } from "next";
import { BoardDesk, type ProductRef } from "@/components/board/BoardDesk";
import { CATALOGUE } from "@/lib/catalogue";
import { COUNTRIES } from "@/lib/countries";

export const metadata: Metadata = {
  title: "Buy and sell produce",
  description:
    "Offers and requests for all 299 farm products, now or before harvest: price in your currency and unit, delivery, quality, payment timing and what happens if goods are rejected, with counter-offers and escrow.",
};

const products: ProductRef[] = CATALOGUE.filter((i) => i.group !== "totals")
  .map((i) => ({ code: i.code, slug: i.slug, group: i.group, name: i.names.en }))
  .sort((a, b) => a.name.localeCompare(b.name));

export default function BoardPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Buy and sell produce</h1>
        <p className="mt-3 text-muted">
          List what you have or what you need, for any farm product, now or before harvest. Every listing carries a full deal card: delivery term and
          place, packaging, quality by the product&apos;s own measures, when the money arrives and what happens if the goods are rejected. Bid, counter
          and agree in one place; the payment waits in escrow until delivery. Prices show in your currency and unit. Simulated: no goods or money move.
        </p>
      </div>
      <BoardDesk products={products} countries={COUNTRIES} />
    </div>
  );
}
