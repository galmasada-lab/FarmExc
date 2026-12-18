import type { Metadata } from "next";
import { OrgDesk } from "@/components/farmer/OrgDesk";

export const metadata: Metadata = {
  title: "Enroll your farmers",
  description: "Co-ops, farmer organisations and ministries: one invite link for all your farmers, enrollment from a list, and vouching for your members.",
};

export default function OrgPage() {
  return (
    <div className="mx-auto max-w-page space-y-6 px-4 py-10 md:py-12">
      <div className="max-w-3xl">
        <h1 className="text-3xl font-bold tracking-tight sm:text-4xl">Enroll your farmers</h1>
        <p className="mt-3 text-muted">
          For co-ops, farmer organisations and ministries. Share one invite link with all your farmers, or enroll hundreds at once from your member list. When you
          vouch for a farmer, they become a verified seller on FarmExc as soon as they have told us what they grow.
        </p>
      </div>
      <OrgDesk />
    </div>
  );
}
