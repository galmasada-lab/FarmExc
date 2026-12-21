import type { Metadata, Viewport } from "next";
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "@fontsource-variable/space-grotesk";
import "./globals.css";
import { SiteHeader } from "@/components/SiteHeader";
import { SiteFooter } from "@/components/SiteFooter";
import { themeBootScript } from "@/lib/theme";
import { simpleBootScript } from "@/lib/simple";
import { RegisterSW } from "@/components/RegisterSW";

export const metadata: Metadata = {
  metadataBase: new URL("https://www.farmexc.com"),
  title: {
    default: "FarmExc — simulated agricultural commodity exchange",
    template: "%s · FarmExc (simulated)",
  },
  description:
    "FarmExc is a simulated global exchange for agricultural commodities: grains, softs, livestock, farm inputs, water and freight. Paper money only.",
  applicationName: "FarmExc",
  icons: { icon: "/favicon.svg", apple: "/icons/icon-192.png" },
  manifest: "/manifest.webmanifest",
  appleWebApp: { capable: true, title: "FarmExc", statusBarStyle: "default" },
  openGraph: { siteName: "FarmExc (simulated market)", type: "website" },
};

export const viewport: Viewport = {
  width: "device-width",
  initialScale: 1,
  themeColor: "#ffffff",
};

export default function RootLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <html lang="en" suppressHydrationWarning>
      <head>
        <meta name="farmexc-mode" content="simulation" />
        <script
          dangerouslySetInnerHTML={{
            __html: themeBootScript + simpleBootScript,
          }}
        />
      </head>
      <body className="flex min-h-screen flex-col">
        <a
          href="#main"
          className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[60] focus:rounded focus:bg-surface focus:px-3 focus:py-2"
        >
          Skip to content
        </a>
        <SiteHeader />
        <main id="main" className="flex-1">
          {children}
        </main>
        <SiteFooter />
        <RegisterSW />
      </body>
    </html>
  );
}
