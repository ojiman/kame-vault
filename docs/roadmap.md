# Roadmap

What is built in which order. Each milestone gets its own plan when it starts. What the
product does is decided in the [design](superpowers/specs/2026-12-19-product-design.md).

| Milestone | Delivers | Design sections | Status |
|---|---|---|---|
| M1 Core rules | period, money, pluginkit, plugin safety check, `mf_me` plugin | §5, §6.5 (conversion), §7 | Done ([plan](superpowers/plans/2026-12-19-m1-core-rules.md)) |
| M2 Store and import | SQLite schema, import pipeline, duplicates, ME migration with cutover, `kv verify` | §6.1–§6.4, §6.7, §9 | Done ([plan](superpowers/plans/2026-12-26-m2-store-import.md)) |
| M3 Categories | category tree, mapping of ME categories, `kv review`, `kv categorize`, learned categories | §6.8, §6.10, §9 | In progress ([plan](superpowers/plans/2026-12-26-m3-categories.md)) |
| M4 Web views | V0–V4 and V6, three write actions, owner's key, cross-site and Host checks, balances, `kv status`, `kv export` | §10, §6.5, §6.6, §6.9 | |
| M5 First institution plugins | `smbc_card`, `sony_bank`, `nomura`, hand-written rules (transfers), exchange rates | §5.5, §6.5, §6.8 | |
| M6 Help from an AI | share flow, `kv agent`, skills | §8 | |

Something is built when there is a use for it: balances with the first page that shows
them, exchange rates with the first plugin that reads foreign money, and the help from an
AI when it is known how many rows stay uncategorized.
