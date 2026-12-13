import { bindings, defineConfig, exports, triggers } from "cf/config";
import * as entrypoint from "./src/index.ts" with { type: "cf-worker" };

export default defineConfig(({ mode }) => {
  const isDev = mode === "development";

  return {
    worker: {
      name: "open-software-factory-ingress",
      entrypoint,
      compatibilityDate: "2026-12-12",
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
      triggers: [
        triggers.scheduled({ schedule: "* * * * *" }),
      ],
      exports: {
        IngressGuardDO: exports.durableObject({
          storage: "sqlite",
        }),
      },
      env: {
        INGRESS_GUARD: bindings.durableObject({
          worker: "open-software-factory-ingress",
          exportName: "IngressGuardDO",
        }),
        GITHUB_WEBHOOK_SECRET: bindings.secret(),
        GITHUB_DISPATCH_TOKEN: bindings.secret(),
        CONTROL_REPO: bindings.text("myorg/my-factory"),
        WEBHOOK_HOST: bindings.text(""),
        DASHBOARD_HOST: bindings.text(""),
        DASHBOARD_ENABLED: bindings.text(isDev ? "true" : "false"),
        DASHBOARD_DEV_BYPASS_ACCESS: bindings.text(isDev ? "true" : "false"),
        ACCESS_TEAM_DOMAIN: bindings.text(""),
        ACCESS_AUD: bindings.text(""),
      },
    },
  };
});
