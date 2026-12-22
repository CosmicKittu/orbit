import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // The Go daemon serves these files, so nothing may need a Node.js server.
  output: "export",
  trailingSlash: true,
  images: { unoptimized: true },
  turbopack: {
    rules: {
      "*.css": { loaders: ["@tailwindcss/turbopack"], as: "*.css" },
    },
  },
};

export default nextConfig;
