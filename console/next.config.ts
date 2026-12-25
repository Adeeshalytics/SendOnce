import type { NextConfig } from "next";

const config: NextConfig = {
  output: "standalone", // a small server bundle for the Docker image
  poweredByHeader: false,
  headers: async () => [{
    source: "/:path*",
    headers: [
      { key: "X-Frame-Options", value: "DENY" }, // no click-jacking the release button
      { key: "X-Content-Type-Options", value: "nosniff" },
      { key: "Referrer-Policy", value: "no-referrer" },
    ],
  }],
};

export default config;
