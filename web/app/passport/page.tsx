import type { Metadata } from "next";
import Link from "next/link";
import { PassportPage } from "@/components/proofs/PassportView";

export const metadata: Metadata = {
  title: "Shipment passport",
  description: "Where a shipment comes from, its journey, customs and quality inspection, with a proof in Bitcoin that the record was not changed. Simulated.",
  robots: { index: false },
};

export default function Passport() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Shipment passport</h1>
        <p className="mt-3 text-muted">
          The record that travels with a shipment: origin, weight, journey, customs and the arrival inspection. Its fingerprint is written into Bitcoin,
          so anyone can check it was not changed afterwards. Prices and the parties&apos; names are not shown. See{" "}
          <Link href="/verify/" className="underline">
            how verification works
          </Link>
          .
        </p>
      </div>
      <PassportPage />
    </div>
  );
}
