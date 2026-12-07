import type { Metadata } from "next";
import { Admin } from "@/components/admin/Admin";

export const metadata: Metadata = {
  title: "Operator desk",
  description: "FarmExc exchange operator desk (simulation mode): market controls and deliveries.",
  robots: { index: false, follow: false },
};

export default function AdminPage() {
  return <Admin />;
}
