import type { Metadata } from "next";
import Link from "next/link";
import { MyDeals } from "@/components/buyers/MyDeals";

export const metadata: Metadata = {
  title: "My deals and documents",
  description: "Your escrowed deals on FarmExc and their trade documents: hand in certificates as the seller, accept or send them back as the buyer.",
};

export default function DealsPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">My deals and documents</h1>
        <p className="mt-3 text-muted">
          A cross-border deal is paid against documents. The seller hands in each certificate the lane needs (phytosanitary, origin, health,
          laboratory analysis); the buyer checks it and accepts it or sends it back. The escrow pays the seller only when every required document is
          accepted. FarmExc keeps a fingerprint of each file, never the file itself. Want to know what a lane needs before you deal? Try the{" "}
          <Link href="/landed-cost/" className="underline underline-offset-2 hover:no-underline">
            landed cost and documents check
          </Link>
          .
        </p>
      </div>
      <MyDeals />
    </div>
  );
}
