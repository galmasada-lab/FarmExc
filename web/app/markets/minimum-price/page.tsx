import type { Metadata } from "next";
import { InstrumentsProvider } from "@/components/market/InstrumentsContext";
import { MinimumPrice } from "@/components/market/MinimumPrice";

export const metadata: Metadata = {
  title: "Minimum price for your harvest",
  description: "Lock in a minimum selling price for a future harvest and keep the upside: put option quotes. Simulated.",
};

export default function MinimumPricePage() {
  return (
    <InstrumentsProvider>
      <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
        <div className="max-w-3xl">
          <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">A minimum price for your harvest</h1>
          <p className="mt-3 text-muted">
            Pay a small amount now and you are guaranteed at least the protected price for your crop, whatever the market does
            before harvest. If prices rise, you sell higher and only the cost is spent. This is a put option on the futures month;
            FarmExc shows simulated quotes only.
          </p>
        </div>
        <MinimumPrice />
      </div>
    </InstrumentsProvider>
  );
}
