---
enabled: true
project: my-app
runtime: local
harness: codex
concurrency: queue
timeout: 30m
triggers:
  - type: github
    event: issue_labeled
    label: "autopilot"
  - type: manual
---
Investigate the requested issue in `myorg/my-app`, implement a minimal verified fix,
run all relevant tests and checks, and open a draft pull request on a `factory/*` branch.
