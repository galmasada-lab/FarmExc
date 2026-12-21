import type { Metadata } from "next";
import { SupplierProfile } from "@/components/buyers/SupplierProfile";

export const metadata: Metadata = {
  title: "Supplier profile",
  description: "A FarmExc supplier's identity verification, sanctions screening, escrow track record and the certificates buyers accepted.",
};

export default function SupplierPage() {
  return (
    <div className="mx-auto max-w-page px-4 py-10 md:py-12">
      <SupplierProfile />
    </div>
  );
}
