import type { Metadata } from "next";
import { BasisBoard } from "@/components/market/BasisBoard";

export const metadata: Metadata = {
  title: "Regional basis",
  description: "Official local cash prices around the world against the FarmExc futures price, in US dollars per tonne.",
};

export default function BasisPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Regional basis</h1>
        <p className="mt-3 text-muted">
          How far each local market sits above or below the futures price. A positive basis means local buyers pay more than the
          futures price; a negative one means the crop is cheaper there. Cash prices are official government data; the futures
          price is simulated.
        </p>
      </div>
      <BasisBoard />
    </div>
  );
}
