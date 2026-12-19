import type { Metadata } from "next";
import { Countries } from "@/components/regions/CountryPage";
import { CATALOGUE, ref } from "@/lib/catalogue";

export const metadata: Metadata = {
  title: "Countries",
  description:
    "One page per country: official crop prices, weather and crop risk, FarmExc exchange contracts, surplus to rescue, what the country produces and the organisations farmers can join through.",
};

export default function CountriesPage() {
  return (
    <div className="mx-auto max-w-page px-4 py-10 md:py-12">
      <Countries catalogue={CATALOGUE.map(ref)} />
    </div>
  );
}
