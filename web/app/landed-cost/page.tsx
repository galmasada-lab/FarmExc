import type { Metadata } from "next";
import { ImportCheck } from "@/components/buyers/ImportCheck";

export const metadata: Metadata = {
  title: "Landed cost and import documents",
  description:
    "What a tonne really costs delivered to your door, in your currency: price, freight, insurance, duty, tax, port charges and fees. Plus the certificates the seller must hand over for the lane.",
};

export default function LandedCostPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Landed cost and import documents</h1>
        <p className="mt-3 text-muted">
          A cheap price is only cheap if it stays cheap at your door. Enter an offer and your quotes: FarmExc adds what the delivery term leaves to
          you, converts everything into your currency at today&apos;s official rates and lists the certificates the seller must hand over before
          the escrow pays them.
        </p>
      </div>
      <ImportCheck />
    </div>
  );
}
