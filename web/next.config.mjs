/** @type {import('next').NextConfig} */
const nextConfig = {
  // Static export: Caddy serves the files; there is no Node server in production (ARCHITECTURE.md D6).
  output: "export",
  trailingSlash: true,
  images: { unoptimized: true },
  poweredByHeader: false,
  reactStrictMode: true,
};

export default nextConfig;
