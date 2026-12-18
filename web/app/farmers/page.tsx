import type { Metadata } from "next";
import Link from "next/link";
import { FarmerJoin } from "@/components/farmer/FarmerJoin";
import { RUNGS } from "@/lib/farmer";

export const metadata: Metadata = {
  title: "For farmers: join in one minute",
  description: "Join FarmExc with your phone number. Free official prices and weather alerts from the first minute, then sell your harvest as a verified seller.",
};

export default function FarmersPage() {
  return (
    <div className="mx-auto grid max-w-page gap-10 px-4 py-10 md:py-12 lg:grid-cols-[1fr_1.4fr]">
      <div>
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Join in one minute</h1>
        <p className="mt-3 text-muted">
          Your phone number, your main crop and where your farm is. That&apos;s all. From the first minute you get free official prices for your crop and weather
          alerts for your fields. Free for farmers in the first year.
        </p>
        <ol className="mt-8 space-y-5">
          {RUNGS.map((r) => (
            <li key={r.rung} className="flex gap-4">
              <span
                aria-hidden="true"
                className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full border border-line bg-raised font-mono text-sm font-semibold"
              >
                {r.rung}
              </span>
              <div>
                <h2 className="font-semibold">{r.title}</h2>
                <p className="text-sm text-muted">{r.gives}</p>
              </div>
            </li>
          ))}
        </ol>
        <p className="mt-8 text-sm text-muted">
          <Link href="/farmers/guide/" className="text-fg underline underline-offset-2 hover:no-underline">
            How to join, in 7 languages
          </Link>
        </p>
        <p className="mt-2 text-sm text-muted">
          Co-op, farmer organisation or ministry?{" "}
          <Link href="/farmers/org/" className="text-fg underline underline-offset-2 hover:no-underline">
            Enroll your farmers and get your invite link
          </Link>
        </p>
      </div>
      <div>
        <FarmerJoin />
      </div>
    </div>
  );
}
