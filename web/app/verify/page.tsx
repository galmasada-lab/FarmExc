import type { Metadata } from "next";
import { Verify } from "@/components/proofs/Verify";

export const metadata: Metadata = {
  title: "Verify a record",
  description: "Check that a FarmExc escrow log or shipment passport was not changed, against its fingerprint in Bitcoin (OpenTimestamps). Free, no account needed.",
};

export default function VerifyPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Verify a record</h1>
        <p className="mt-3 text-muted">
          Every escrow audit log and shipment passport on FarmExc has a fingerprint (SHA-256). About once an hour FarmExc gathers the new fingerprints into
          one tree and stamps its root in Bitcoin through the free, public OpenTimestamps calendars. Nobody, FarmExc included, can then change a record
          without the check below failing. No data leaves FarmExc, only fingerprints, and no coins or tokens are involved. In simulation the records
          themselves are simulated.
        </p>
      </div>
      <Verify />
    </div>
  );
}
