# mario-kart-8

Mario Kart 8 (Wii U, `000500001010EB00`) on the shared NEX host. Written in Go for OpenPak on
nex-go and the common protocol set; the title-specific behaviour is ported from Pretendo's Python
server (`mario-kart-8-python`), which is the one Pretendo runs. (Neither Pretendo MK8 repo ships
a LICENSE file, so GitHub reports none: nothing was copied from them for the tournament code,
which follows NintendoClients' wiki (MIT) and was written from the wire layouts.)

| Fact | Value | Source |
| --- | --- | --- |
| Game-server id | `1010EB00` | Kinnay's Wii U game-server list; also `ConfigurePNValidation` here |
| Title ids | `000500001010EB00` / `EC00` / `ED00` | Pretendo nex-viewer title database |
| NEX | 3.5.4, PRUDP v1 over UDP, structure headers | Pretendo's `server_config.py` (`NEX_VERSION = 30504`) |
| Access key | `25dbf96a` | Kinnay's list and Pretendo's config; configuration here (`NEX_ACCESS_KEY`), never a literal in source |
| Build string | `branch:origin/project/wup-amk build:3_5_16_2011_0` | Kinnay's Wii U game-server list |

## What it serves

- **Common:** ticket granting (passwords from nn-account over gRPC), secure connection, NAT
  traversal, MatchMaking / MatchMakingExt / MatchmakeExtension on the library's Postgres
  matchmaking manager, friend lists from nn-friends.
- **Tournaments** (MatchmakeExtension 36–41, `SimpleSearchObject`): create, update, delete,
  search by conditions, search by ids, join with a participant count. Wire layouts follow
  NintendoClients' `matchmaking_mk8.proto` (no liveliness fields in MK8 Wii U's NEX 3.5.16);
  they are read and written directly in `wire.go`.
  Tournament metadata (the game's `0x5a5a` chunk blob) is parsed for validation and the name.
  Only the creator (the authenticated connection, never the PID in the object) may update or
  delete; the owner check is part of the SQL write. Validated: 20 attributes within their sets,
  metadata size and name/description length and characters, 12-digit unique community code,
  start not after end, at most 50 tournaments per player. The community code is fixed at create.
  Official Weekend Cups (`official = true`) are filtered by active `DateTime` window in search,
  locked against non-admin player updates/deletes, exposed on `GET /api/v1/tournaments?official=true`
  with decoded `0x5a5a` metadata and team totals, and managed over `MK8_TOURNAMENT_ADMIN_KEY`-gated
  `/internal/v1/tournaments/{validate,,{id},{id}/participants}` (`X-Internal-Key`, `404` when unset).
  Tournament participation emits `kart_tournaments_entered` to OpenPak Rewards with `mk8:<id>:<season>` keys.
  Tests: `tournaments_test.go` (set `MK8_TEST_DSN` for the Postgres-backed ones).
- **Mario Kart TV to YouTube:** see [docs/mktv-youtube.md](docs/mktv-youtube.md): what the game
  does (the console uploads to YouTube itself), the opt-in worker (`youtube.go`, off by default)
  and what credentials the owner must create.
- **Rankings:** the standard Ranking protocol on Postgres (all categories ascending; time
  trials) plus the competition methods 14–16 (`ranking_mk8d.py` layouts). Pretendo kept team
  totals in Redis; here they are sums over the scores table.
- **DataStore:** ghosts and Mario Kart TV through the common DataStore protocol on the same
  Postgres + MinIO store the Switch titles use (`MK8_S3_*`), or, with `NEX_CORE_STORAGE` naming
  `datastore` (production since nex v1.11.0), in the core's title-storage through
  `internal/coredatastore`: objects, ratings and bodies (presigned to
  `http://title-storage.openpak.org`) live there and no DataStore row is kept here. See
  [docs/core-backed-storage.md](../../docs/core-backed-storage.md).

## Deliberately not ported

- Pretendo's `AmkjService` gRPC (maintenance mode, whitelist, kick, status sync) and its
  restriction collection: OpenPak moderation lives in the core and the website.
- Pretendo's S3 key scheme (`ghosts/<pid>/<slot>.bin`, `mktv/<id>.bin`); a fresh deployment
  uses the common library's `mk8/objects/<dataID>.bin`.
- The MK8-specific `DataStoreChangeMetaParam` / `DataStoreSearchParam` variants Pretendo
  defined for NEX 3.5; the Go library's version-aware types are trusted for them. If a console
  shows a ChangeMeta or SearchObject decode error in the log, this is where to look.

Not console-verified. `OPENPAK.md` in the other Wii U titles explains how consoles find a server
(nn-account's `servers` table); the same row exists for this one.

**Registration (2026-10-27):** rows prepared in [`servers/nex/registration.sql`](../../registration.sql) section A, block 22410 (Wii U game-server id = low 32 bits of the title id; JPN 000500001010EB00, USA 000500001010EC00, EUR 000500001010ED00 from Kinnay's title database; JPN id confirmed in Kinnay's NEX list). Applies with the next deployment pass (container needs NEX_PORT_BASE=22410); not console-verified.
