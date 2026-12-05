import type { Metadata } from "next";
import { Terminal } from "@/components/terminal/Terminal";

export const metadata: Metadata = {
  title: "Trade",
  description: "FarmExc trading screen: live simulated order book, trades and order entry with margin preview. Paper money only.",
};

export default function TradePage() {
  return <Terminal />;
}
