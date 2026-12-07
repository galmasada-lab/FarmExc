import type { Metadata } from "next";
import Link from "next/link";
import { WaitlistForm } from "@/components/waitlist/WaitlistForm";

export const metadata: Metadata = {
  title: "Join the launch list",
  description: "Be told when FarmExc opens for real trading. Farmers join free for their first year.",
};

const POINTS = [
  ["Free for farmers in year one", "Farmers and farmer groups who join at launch pay no membership fee for their first year."],
  ["One email, at launch", "We write once, when real trading opens in your country. No newsletter, no sharing your address."],
  ["Your data stays yours", "We keep your email, name, country, role and what you grow. Ask and we delete it."],
] as const;

export default function JoinPage() {
  return (
    <div className="mx-auto grid max-w-page gap-10 px-4 py-10 md:py-12 lg:grid-cols-[1fr_1.2fr]">
      <div>
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Join the launch list</h1>
        <p className="mt-3 text-muted">
          FarmExc runs on paper money today. Leave your email and we will tell you when real trading opens.{" "}
          <Link href="/start/" className="text-fg underline underline-offset-2 hover:no-underline">
            Try the simulation now
          </Link>
        </p>
        <ul className="mt-8 space-y-5">
          {POINTS.map(([title, body]) => (
            <li key={title}>
              <h2 className="font-semibold">{title}</h2>
              <p className="text-sm text-muted">{body}</p>
            </li>
          ))}
        </ul>
      </div>
      <div>
        <WaitlistForm />
      </div>
    </div>
  );
}
