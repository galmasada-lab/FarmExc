import type { Metadata } from "next";
import { Portfolio } from "@/components/portfolio/Portfolio";

export const metadata: Metadata = {
  title: "Portfolio",
  description: "Your FarmExc paper account: margin health, positions, open orders and spot deliveries. Simulated money only.",
};

export default function PortfolioPage() {
  return <Portfolio />;
}
