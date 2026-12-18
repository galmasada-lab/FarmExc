import type { Metadata } from "next";
import Link from "next/link";
import { JoinGuide } from "@/components/farmer/JoinGuide";

export const metadata: Metadata = {
  title: "How to join: guide for farmers",
  description: "How a farmer joins FarmExc in one minute, in English, Kiswahili, French, Arabic, Spanish, Portuguese and Hebrew.",
};

export default function GuidePage() {
  return (
    <div className="mx-auto max-w-3xl space-y-6 px-4 py-10 md:py-12">
      <div>
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">How to join, in your language</h1>
        <p className="mt-3 text-muted">
          Five short steps. Print it or share it with your members.{" "}
          <Link href="/farmers/" className="text-fg underline underline-offset-2 hover:no-underline">
            Join now
          </Link>
        </p>
      </div>
      <JoinGuide />
    </div>
  );
}
