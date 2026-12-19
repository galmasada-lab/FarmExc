import type { Metadata } from "next";
import { ProductIndex } from "@/components/products/ProductIndex";
import { CATALOGUE, grouped, ref } from "@/lib/catalogue";

export const metadata: Metadata = {
  title: "Farm products: prices, production and producing countries",
  description: `Every crop, farm animal and farm product FAO tracks (${CATALOGUE.length} products), each with world production, top producing countries, prices farmers receive, official market prices and FarmExc contracts.`,
};

export default function ProductsPage() {
  const groups = grouped().map((g) => ({ group: g.group, items: g.items.map((i) => ({ ...ref(i), n: i.countries.length })) }));
  return (
    <div className="mx-auto max-w-page px-4 py-10 md:py-12">
      <ProductIndex groups={groups} total={CATALOGUE.length} />
    </div>
  );
}
