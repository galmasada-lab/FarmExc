import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { ProductView } from "@/components/products/ProductView";
import { bySlug, CATALOGUE, ref } from "@/lib/catalogue";

// One static page per FAOSTAT product (299). The product in one country is the same page with
// ?c=XX (as /countries/?c=XX), listed in the sitemap for every country FAO counts as a producer.

export const dynamicParams = false;

export function generateStaticParams() {
  return CATALOGUE.map((i) => ({ slug: i.slug }));
}

export async function generateMetadata({ params }: { params: Promise<{ slug: string }> }): Promise<Metadata> {
  const it = bySlug((await params).slug);
  if (!it) return {};
  const n = it.names.en;
  const what = it.animals ? "animal numbers" : "production, yield";
  return {
    title: `${n}: prices, ${what} and top producing countries`,
    description: `${n} worldwide: ${what} and producer prices for ${it.countries.length} countries from FAO, official market prices, world supply and demand, contracts on the FarmExc exchange and surplus to rescue. In 7 languages.`,
  };
}

export default async function ProductPage({ params }: { params: Promise<{ slug: string }> }) {
  const it = bySlug((await params).slug);
  if (!it) notFound();
  const related = CATALOGUE.filter((i) => i.group === it.group && i.code !== it.code).map(ref);
  return (
    <div className="mx-auto max-w-page px-4 py-10 md:py-12">
      <ProductView item={ref(it)} countries={it.countries} related={related} />
    </div>
  );
}
