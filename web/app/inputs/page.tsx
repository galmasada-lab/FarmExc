import type { Metadata } from "next";
import { InputsDesk } from "@/components/inputs/InputsDesk";
import { COUNTRIES } from "@/lib/countries";

export const metadata: Metadata = {
  title: "Farm inputs and finance",
  description:
    "Seed, fertiliser, crop protection, feed and services from suppliers who deliver to you; input vouchers from sponsors; and input credit repaid from your forward sale.",
};

export default function InputsPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Farm inputs and finance</h1>
        <p className="mt-3 text-muted">
          Order seed, fertiliser, crop protection, feed and services from suppliers who deliver to your area. Sponsors can pay for a farmer&apos;s inputs
          with a voucher, and a farmer can ask for input credit repaid from a forward sale on the offer board, comparing every funder&apos;s full cost
          side by side. Simulated: no money moves and nothing is lent.
        </p>
      </div>
      <InputsDesk countries={COUNTRIES} />
    </div>
  );
}
