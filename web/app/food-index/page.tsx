import type { Metadata } from "next";
import { FoodIndex } from "@/components/regions/FoodIndex";

export const metadata: Metadata = {
  title: "Global food price index",
  description:
    "The FAO Food Price Index with its five food groups, monthly world food prices from the World Bank and local staple food prices collected by WFP, in seven languages.",
};

export default function FoodIndexPage() {
  return (
    <div className="mx-auto max-w-page px-4 py-10 md:py-12">
      <FoodIndex />
    </div>
  );
}
