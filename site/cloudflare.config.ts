import { defineConfig } from "cf/config";

export default defineConfig({
  worker: {
    name: "open-software-factory-site",
    compatibilityDate: "2026-12-15",
    domains: ["open-software-factory.dev"],
    observability: {
      enabled: true,
      logs: {
        enabled: true,
        invocationLogs: true,
      },
      traces: {
        enabled: true,
        headSamplingRate: 1,
      },
    },
    assets: {
      htmlHandling: "auto-trailing-slash",
      notFoundHandling: "none",
    },
  },
});
