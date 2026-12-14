# Open Software Factory Control Repository

This repository is the signed `osfs/0.1` source of truth for your Open Software Factory automation control plane.

## Instructions for Local Coding Assistants

- Before creating or modifying `factory.yaml`, `secrets/`, `triggers/`, `runtimes/`, `automations/`, or `skills/`, read [`.agents/skills/configure-factory/SKILL.md`](./.agents/skills/configure-factory/SKILL.md).
- Keep repository skills strictly separated by purpose:
  - `.agents/skills/` contains skills for **you** (the local operator assistant authoring this factory repository).
  - `skills/<slug>/SKILL.md` contains **global skills** propagated read-only into **target application repositories** during automated VM runs.
- Never write plaintext secrets, `.env` files, private keys, or API tokens into `factory.yaml`, `secrets/`, or `triggers/`. Store only URI pointers (`<provider>://<path>`), SOPS-encrypted `secrets/*.enc.yaml` bundles (`sops:` + `ENC[...]`), or Cloudflare `auth.secretBinding` names.
- Run `osf validate .` after any configuration edit (and `osf compile . --out manifest.json` if triggers or automations changed) before committing.
