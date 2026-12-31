# Roadmap

What is built in which order. Each milestone gets its own plan when it starts. What the
product does is decided in the [design](superpowers/specs/2026-12-19-product-design.md).

| Milestone | Delivers | Design sections | Status |
|---|---|---|---|
| M1 Core rules | period, money, pluginkit, plugin safety check, `mf_me` plugin | §5, §6.5 (conversion), §7 | Done ([plan](superpowers/plans/2026-12-19-m1-core-rules.md)) |
| M2 Store and import | SQLite schema, import pipeline, duplicates, ME migration with cutover, `kv verify` | §6.1–§6.4, §6.7, §9 | Done ([plan](superpowers/plans/2026-12-26-m2-store-import.md)) |
| M3 Categories | category tree, mapping of ME categories, `kv review`, `kv categorize`, learned categories | §6.8, §6.10, §9 | Done ([plan](superpowers/plans/2026-12-26-m3-categories.md)) |
| M4 Card statements | `smbc_card` plugin, the real move from Money Forward ME, then the other cards | §5.5, §6.4, §6.7 | In progress ([plan](superpowers/plans/2026-12-28-m4-card-statements.md)) |
| M5 Transactions page | `kv serve`, owner's key, cross-site and Host checks, V6, spending to check, three write actions | §10, §6.9 | Done ([plan](superpowers/plans/2026-12-30-m5-transactions-page.md)) |
| M6 Bank and securities | `sony_bank` and `nomura` (holdings) plugins, balances that check the rows, marking transfers, exchange rates, then the other banks and pension accounts | §5.5, §6.5, §6.6, §6.8 | In progress ([plan](superpowers/plans/2026-12-31-m6-bank-and-securities.md)) |
| M7 Assets pages | V0, V3, V4, `kv status` | §10, §6.6 | |
| M8 Income and spending pages | V1, V2, dividends from the history of `nomura`, `kv export`, running on a home server (Docker, HTTPS for other devices) | §10, §6.5, §12 | |
| M9 Help from an AI | share flow, `kv agent`, skills | §8 | |

New files come first, because without them the pages have nothing new to show. The card
is before the bank, because the first question is if there is spending that the user did
not intend. A plugin can only be written when its file format is known, so the other
cards and banks come one by one and do not hold up the next milestone. The plans of M1
to M3 were written before this order and use older numbers.

M4 needs no exchange rates: it takes the amount in yen that the card company charges. A
card whose file has only the foreign amount waits until M6.

The real move in M4 fixes the cutover for all accounts, also for the banks that come in
M6. Their files can be imported later and count from the cutover date. What can no longer
be downloaded then stays missing (see the [setup guide](setup.md)).

Something is built when there is a use for it: balances with the first plugin that reads
them, exchange rates with the first plugin that reads foreign money, and the help from
an AI when it is known how many rows stay uncategorized.
