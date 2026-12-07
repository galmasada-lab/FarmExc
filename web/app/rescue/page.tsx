import type { Metadata } from "next";
import { Rescue } from "@/components/rescue/Rescue";

export const metadata: Metadata = {
  title: "No Harvest Wasted",
  description:
    "Report surplus produce and see where it can go before it spoils: buyers elsewhere, processors, humanitarian buyers, food banks, feed or compost. Simulated.",
};

export default function RescuePage() {
  return <Rescue />;
}
