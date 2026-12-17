# Changelog — nex

Generated from git history on 2026-09-15. `git log` stays the source
of truth; this file is the readable summary.

Note: the early history below is the upstream project (Pretendo nex-go and title servers);
OpenPak work starts at the port/fork commit.

## v1.25.8 - 2026-12-17

- `mmlegacy`: implement `MatchmakeExtension::UpdateMatchmakeSessionPart` (`0x6D.0x2C`) (prds#551):
  - Live two-Switch MHGU testing showed hub creation, browsing, joining, and NAT traversal succeeding, with `0x6D.0x2C` as the only `Core::NotImplemented` method when departing on a quest (followed immediately by host-migration/re-sync calls and `2618-0502`).
  - Applies all flagged `UpdateMatchmakeSessionParam` fields (owner/host-authorized) transactionally across `matchmaking.gatherings` and `matchmaking.matchmake_sessions`.
- `titles/monster-hunter-generations-ultimate`: update `docs/provenance.md` and `example.env` with hardware-verified transport (`22121/tcp` TLS/WebSocket PRUDPLite, not UDP) and login/matchmaking observations.

## v1.25.7 - 2026-12-17

- `nexhost`: fix MHGU `2306-0116` (`Core::BufferOverflow`) on `ValidateAndRequestTicketResult` (prds#551):
  - `login.go`: MHGU sends `PlatformTypeForPlatformPID` as a 1-byte `uint8` (`0x03`, Switch) after `APIVersionCustom` (`tail=00020000000300000003`), rather than a 4-byte `uint32`. Recognise the 1-byte non-zero `PlatformTypeForPlatformPID` in `parseSwitchTicketParam` so `ValidateAndRequestTicketResult.PlatformPID` is populated (otherwise MHGU overruns the 6-field response buffer with `2306-0116`).

## v1.25.6 - 2026-12-16

- `nexhost` / `nex-go-patched`: fix silent `2306-0112` (`Core::Timeout`) on Switch `0x0A.0x06` / `0x0A.0x02` fallback logins and add `NEX_SECURE_TRANSPORT=dual` (prds#551):
  - `login.go`: call `nex-protocols-go/v2/globals.Respond` directly when the tolerant fallback parser recovers a `ValidateAndRequestTicketWithParam` (`0x0A.0x06`) or `ValidateAndRequestTicketWithCustomData` (`0x0A.0x02`) login after a strict param decode error — `nex-protocols-go`'s wrapper discards the returned `*nex.RMCMessage` on param extraction errors, causing MHGU's login response to never be transmitted on the wire. Also log the non-secret trailing parameter bytes after `ExtraData`.
  - `host.go` / `nex-go-patched/prudp_server.go`: add `NEX_SECURE_TRANSPORT=dual` so a two-listener title can serve both TLS/WebSocket (`PRUDPLite`) and raw PRUDP UDP concurrently on its secure port, with race-free signature-key initialization (`sync.Once` + `atomic.Bool`).

## v1.25.5 - 2026-12-15

- `nex-go-patched` / `nexhost`: fix Switch `0x0A.0x06` (`ValidateAndRequestTicketWithParam`) `Core::InvalidArgument` (`2306-0111`) on MHGU (prds#546):
  - `types/any_object_holder.go`: enforce `bufferLength` bounds in `AnyObjectHolder.ExtractFrom` and skip unread trailing bytes inside the holder so Switch NEX 4.x `AuthenticationInfo` payloads (e.g. `u32 TokenType` vs `u8`) do not desynchronize subsequent fields in `ValidateAndRequestTicketParam`.
  - `login.go`: add a tolerant fallback parser for Switch `ValidateAndRequestTicketWithParam` and `ValidateAndRequestTicketWithCustomData` when strict struct extraction disagrees with trailing fields, and populate `ValidateAndRequestTicketResult.PlatformPID` when `PlatformTypeForPlatformPID` is requested.
  - `host.go`: register redacted `OnError` logging on `Host` endpoints so RMC errors log protocol, method, result code, and redacted message.

## v1.25.4 - 2026-12-15

- `nex-go-patched`: fix Switch PRUDPLite / WebSocket auth transport (resolves MHGU `2306-0502`, prds#539):
  - `websocket_server.go` / `prudp_server.go`: sniff each TCP/TLS connection's first bytes (`GET ` -> HTTP/1.1 WebSocket upgrade echoing `Sec-WebSocket-Protocol` and framing all writes as RFC 6455 binary messages; otherwise bare `0x80` PRUDPLite framing) instead of combining an HTTP-only `gws` reader with raw `NetConn().Write` output.
  - `prudp_server.go` / `prudp_endpoint.go`: skip RC4 payload encryption on outgoing reliable PRUDPLite (`Version() == 2`) DATA packets and unreliable incoming PRUDPLite packets, matching TLS-carried plaintext PRUDPLite.
  - `prudp_endpoint.go` / `prudp_packet_lite.go`: negotiate PRUDPLite `SYN-ACK`/`CONNECT-ACK` support options (`minorVersion`, `supportedFunctions`, `maximumSubstreamID`, `initialUnreliableSequenceID`), echo `SYN` sequence ID, and add an IPv6 fallback to `CalculateConnectionSignature`.

## v1.25.3 - 2026-12-15

- `nexhost`: emit `[ANOMALY] code=mhgu_health_bridge_refused sev=error audience=dev` when `monster-hunter-generations-ultimate` fails to bind or serve its `/healthz` listener so `openpak-logd` surfaces bridge listener failures in Community Staff → Logs (prds#366).

## v1.25.2 - 2026-12-15

- `nexhost`: support comma-separated private listen addresses in `NEX_HTTP_ADDR` (both `Host.Run` and `ServeHealth`) so host-network titles such as MHGU can bind both loopback and a private bridge interface without exposing `/healthz` on `0.0.0.0` (prds#366).

## v1.25.1 - 2026-12-15

- NAT gating & matchmaking hardening across Wii U / 3DS titles:
  - Bumped `github.com/openpak/nex-protocols-common-go/v2` to `v2.6.2-openpak.4` (NAT classification with Pia flag masking, StationURL NAT preservation on Register/RegisterEx/ReplaceURL/ReportNATProperties, room-wide NAT compatibility gating on search/join/GetSessionURLs, UpdateSessionHost ownership checks, and disconnect/migration fixes).
  - `mmlegacy`: filter `FindByOwner` and `FindMatchmakeSessionByParticipant` results by NAT compatibility (`CanJoinGatheringNAT`).
  - `titles/puyo-puyo-tetris`: restore owner check on `CloseParticipation` and `OpenParticipation` (return `PermissionDenied` for non-owners).
  - `titles/wiiu-chat`: enforce caller ownership on `UnregisterGathering`, verify call participation on `GetSessionUrls`, and nil-check offline caller connections instead of panicking.
  - `titles/mario-kart-8`: enforce password checks alongside NAT-gated `CanJoinMatchmakeSession` in `joinWithExtraParticipants`.
  - `titles/minecraft-wiiu`: enforce NAT compatibility gating in `gameSpecificCanJoinMatchmakeSession` for P2P rooms.
  - `titles/terraria`: advertise open NAT (`natm=1;natf=1`) on cross-play relay StationURLs.

## v1.25.0 - 2026-12-14

- Mario Kart 8 (Wii U) Weekend Cups (`titles/mario-kart-8/`):
  - Added `encodeTournamentMetadata` (`0x5a5a` chunked UTF-16BE), `p.DateTime` active-window filtering in `searchTournaments`, `official` boolean column with player mutation lock, extended read API fields (`official`, `repeat_type`, `gameset_num`, `icon_type`, `battle_time`, `red_team`, `blue_team`, `start_daytime`/`start_time`/`end_daytime`/`end_time`, `team_scores`) + `?official=true` filter, `MK8_TOURNAMENT_ADMIN_KEY`-gated `/internal/v1/tournaments/{validate,,{id},{id}/participants}`, and namespaced Rewards key `mk8:<id>:<season>`.

## v1.24.0 - 2026-12-14

- Splatoon (Wii U) Rewards wiring (`titles/splatoon/nex/competition.go`): namespace `splatfests_joined`
  distinct keys as `s1:<fest>` so Splatoon 1/2/3 festivals never collide on the same OpenPak account,
  and emit `splatfest_matches.s1` keyed by each inserted `ranking_splatoon.results.upload_id`.

## v1.22.0 - 2026-11-29

- Core-backed storage (prds#131 phase 8): wired the remaining custom-ranking titles that map cleanly onto `openpak-leaderboards`
  and `openpak-title-storage` behind `NEX_CORE_STORAGE=rankings` (default off; missing core settings fail fast at startup):
  - `puyo-puyo-tetris`, `sonic-all-stars-racing-transformed-wiiu`, `terraria` (Wii U): wired via `nexhost.ScoreboardRankings` onto
    `internal/coreranking` for both NEX Ranking (0x70) and `RANKINGS_ADDR`.
  - `dr-luigi` (Wii U) and `miracle-cure` (3DS): wired via `nexhost.LegacyCoreRankings` (`Order: "desc"`) onto `internal/coreranking`
    and `RANKINGS_ADDR`, preserving the zero-score upload no-op guard.
  - `pikmin-3` (Wii U): wired onto `internal/coreranking` and `RANKINGS_ADDR` (preserving `UploadScore` logging), plus `pikmin-3-histgrm`
    now reads scores from `openpak-leaderboards` via `GenerateFromCore` when `NEX_CORE_STORAGE=rankings` is set.
  - `super-mario-bros-35` (Switch, Ranking2 0x7A): wired Ranking2 common data (`GetCommonData`/`PutCommonData`, the title's only
    persistent Ranking2 state) onto `openpak-title-storage` (`ranking2_common`) via `nexhost.NewCoreTitleStorage` and Switch `Links`
    identity resolution.
  - Skipped `splatoon` Splatfest competition rankings and `mario-kart-8` tournament scores (both require cross-upload/cross-season
    `SUM` aggregates and local foreign-key/match-log semantics not present in `leaderboards` gRPC without core changes).

## v1.21.0 - 2026-11-29

- Core-backed storage (prds#131 phase 8): wired the remaining common Messaging and DataStore titles in `nex` so they are ready for
  env-only flips (`NEX_CORE_STORAGE=messaging` / `NEX_CORE_STORAGE=datastore`), with Switch `Links` identity resolution in `internal/coreid`
  for Switch host titles:
  - Messaging (10 newly wired, 11 total with `monster-hunter-4`): `monster-hunter-3-ultimate` (0x17 + 0x1B), `monster-hunter-xx`,
    `monster-hunter-stories`, `yo-kai-watch-2`, `yo-kai-watch-blasters`, `ice-station-z`, `resident-evil-the-mercenaries-3d`,
    `pokemon-gen6`, `monster-hunter-generations-ultimate`, `super-mario-bros-35`.
  - DataStore (6 newly wired, 7 total with `mario-kart-8`): `mario-kart-7`, `mario-vs-donkey-kong-tipping-stars`, `pokken-tournament`,
    `monster-hunter-generations-ultimate`, `puyo-puyo-tetris`, `animal-crossing-new-leaf`.
  - Default behavior (`NEX_CORE_STORAGE` unset) is unchanged; missing core settings fail fast at startup.

## v1.20.0 - 2026-11-29

- Core-backed storage (prds#131 phase 8): wired all 11 `internal/scoreboard` ranking titles (`super-smash-bros-wiiu`, `pokken-tournament`,
  `puyo-puyo-20th`, `tetris-axis`, `super-smash-bros-3ds`, `monster-hunter-4`, `monster-hunter-xx`, `monster-hunter-stories`,
  `yo-kai-watch-2`, `ice-station-z`, `resident-evil-the-mercenaries-3d`) to `internal/coreranking` via `nexhost.ScoreboardRankings`.
  Default behavior (`NEX_CORE_STORAGE` unset) is unchanged; setting `NEX_CORE_STORAGE=rankings` routes both NEX Ranking hooks and
  `RANKINGS_ADDR` to the leaderboards/title-storage cores and fails fast if required core settings are missing. Ready for env-only flips.

## v1.19.13 - 2026-11-13

- Minecraft Wii U (prds#177): a joiner's RequestProbeInitiationExt for a bridged host now does what it does for the world: the service
  is asked to probe the joiner from the gathering's leg and the joiner is told to probe the bridge's station. Before, the request was only
  logged, nobody answered the joiner, and the first real bridged session (Wii U into a PS3-hosted world, 2026-11-13) ended in 118-0521.

## v1.19.12 - 2026-11-13
- Minecraft: Wii U Edition (prds#177): a Wii U that joins a bridged gathering (a game a player hosts on another console) now makes nex register
  the gathering's PIA leg with common/minecraft (`POST /internal/legs`, the world's route, with `game` = the directory id, `joiner_pid` and
  the gathering's own session key, which the console encrypts its PIA packets with). The service starts the far leg at once: for a
  PS3-hosted game it joins the real room as the joining player and relays the console's game stream. The push runs outside the join reply
  (the console's NAT traversal has 15 s) and is logged on failure (`minecraft bridged leg for ... : ...`); the key is never logged. No new env:
  it uses MINECRAFT_SERVICE_URL and MINECRAFT_INTERNAL_KEY, as the world's leg does. Test: the request is the leg route with game, joiner and key; a
  refusal is an error.

## v1.19.11 - 2026-11-11
- Minecraft: Wii U Edition (prds#177): `FindBySingleID` (the call a friend's presence makes the game send before it lists a game) is logged
  for every gathering (`minecraft FindBySingleID: pid gathering answered`) and kept in the joins feed as `find` for bridged ones. After the first real-console test
  nothing showed whether the console had asked. `GET /internal/minecraft/gatherings` also returns a console gathering's `game_mode`,
  `matchmake_system_type`, `attribs`, `participation_policy` and `flags`, and each distinct row is logged once (`minecraft console gathering N row:`), so a bridged
  gathering can be compared with a real host's (the bridged attribute 0 `{2177,…}` is still a guess).

## v1.19.10 - 2026-11-11
- Minecraft: Wii U Edition: the bridge's sink half (prds#177, common/minecraft docs/session-mapping.md). `PUT/DELETE /internal/minecraft/bridged/{game}`
  keep a gathering owned by the hosting player's Wii U PID for a game hosted on another console (description `openpak-bridge:<game>`, so it is
  never reported back as console-hosted); a Wii U friend joins it through the normal JoinMatchmakeSession, and GetSessionURLs answers the bridge's
  station for the host (RVCID 0xFFF2). `GET /internal/minecraft/joins?after=N` returns, in full, the joins, the station URLs handed out and the
  probe requests (with the joiner's station) that Wii Us sent for bridged gatherings (also logged). `GET /internal/minecraft/gatherings` now
  carries `max_participants`, `open` and `application_buffer` (hex) and leaves bridged gatherings out.

## v1.19.9 - 2026-11-10
- Minecraft: Wii U Edition: internal routes for the cross-play bridge (prds#177) on the title's health listener, bearer
  `MINECRAFT_INTERNAL_KEY`: `GET /internal/minecraft/gatherings` (console-hosted gatherings whose host is online, with host PID
  and station URLs), `POST /internal/minecraft/join` (adds a PID to a gathering's participants, sends the host the 3001
  participation event and InitiateProbe with the joiner's station URL, returns the session key) and `POST /internal/minecraft/leave`.
  `nexhost.HealthMux` lets a Run-shaped title add routes to the health listener.

## v1.19.8 - 2026-11-10
- Minecraft: Wii U Edition: the world gathering keeps its host PID in the participant list (the minute reset no longer empties it).
  A joiner learns the participants only from the 3001 recap NEX sends it at join time (gathering flag 0x800), and its PIA connect
  job drops a host that is not among them before the connection request: real Wii U 2026-11-10 20:46, 118-0502 (prds#162).

## v1.19.7 - 2026-11-09
- Minecraft: Wii U Edition: after a joiner asks for the world host's probes, the server sends the joiner `InitiateProbe` with the
  world's station URL, the call a console host's own `RequestProbeInitiationExt` back would cause. A joiner behind a port-restricted
  NAT only hears the host after it has probed the host itself (prds#162).

## v1.19.6 - 2026-11-09
- Minecraft: Wii U Edition: the joiner's `RequestProbeInitiationExt` targets and station are logged (prds#162).

## v1.19.5 - 2026-11-09
- Minecraft: Wii U Edition: the joiner's `RequestProbeInitiationExt` for the world host is forwarded to the service (`POST /internal/probe`), which probes the joiner as a console host does; without it the game waits 15 s and aborts the join. The world's station URL carries RVCID 0xFFF0 (was 1) so the request cannot be relayed to a live connection (prds#162).

## v1.19.4 - 2026-11-09
- Minecraft: Wii U Edition: the world can be rejoined. A player whose game ended without a NEX leave stayed listed as a participant and got `AlreadyParticipatedGathering` on the next join; the join now removes the pid first and the participant list of the world is cleared every minute (prds#162).

## v1.19.3 - 2026-11-09
- Minecraft: Wii U Edition: the world's station URL declares an open host (`natm=1;natf=1`) instead of unknown NAT types (prds#162).

## v1.19.2 - 2026-11-09
- Minecraft: Wii U Edition: the world's station URL carries `RVCID=1`, as the registered URL of a real host does (prds#162).

## v1.19.1 - 2026-11-09
- Minecraft: Wii U Edition: the console's `SendReport` (why a join failed) is logged (pid, report id, first 256 bytes), nothing stored (prds#162).

## v1.19.0 - 2026-11-09
- **Minecraft: Wii U Edition: the service world** (prds#162): with `MINECRAFT_SERVICE_URL` (+ `MINECRAFT_INTERNAL_KEY`, `MINECRAFT_SERVICE_STATION`) the title keeps one persistent gathering owned by a service PID (`MINECRAFT_WORLD_PID`, default 2000000001), registers its PIA leg and session key with the common/minecraft service every minute, answers `GetSessionURLs` for it with the service's station, lets every player join it and lists it in `BrowseMatchmakeSession` (public matchmaking between players stays off). Unset: nothing changes.

## v1.18.0 - 2026-11-07
- Terraria cross-play: a Wii U join into another console's room registers the relay leg with the Terraria service (`TERRARIA_RELAY_URL`) and is refused if it cannot (prds#145).
- Terraria cross-play: the join guard now also wraps `JoinMatchmakeSessionWithParam` (0x27, the method Terraria actually joins with) and `AutoMatchmakeWithGatheringIDPostpone`. Before, a Wii U joining a PS3 room fell through to the stock handler and failed in GetSessionURLs with "Host client not found", shown on the console as 118-0502 instead of a clean refusal (real Wii U, 2026-11-07).

## v1.17.2 - 2026-11-07
- Terraria cross-play: shadow gatherings and cross-play joiners get a join message row; Pretendo's GetDetailedParticipants lists only participants with one, so the Wii U never learned the shadow's host.

## v1.17.1 - 2026-11-06
- Terraria cross-play join: the host also gets NATTraversal InitiateProbe for the relay station (PID = the joining player), as a NEX joiner's RequestProbeInitiationExt would cause, so its PIA learns where the joiner is.

## v1.17.0 - 2026-11-06
- **Terraria (Wii U): players from other networks join Wii U rooms through the core** (prds#145): when a member from another network
  (a PS3 player through the relay) joins a mirrored Wii U room in the matchmaking core, the title adds that account's Wii U PID to the
  gathering and sends the host the NEX participation event (Participate; Disconnect when it leaves), so the host's PIA accepts the
  relay's station under that PID. Injected PIDs are never mirrored back as Wii U members.

## v1.16.0 - 2026-11-06
- **Terraria (Wii U): cross joins through the relay** (prds#145): with `TERRARIA_RELAY_STATION=ip:port` a Wii U may join a PS3
  room; `GetSessionURLs` for it answers the relay's station URL (PID = the room owner's Wii U PID), so the Wii U's PIA connects to
  the relay as if it were the host. Unset: joins are refused as in v1.15.1. Shadow gatherings keep joined Wii U participants (owner first).

## v1.15.1 - 2026-11-06
- **Terraria (Wii U): cross-play always on** (owner rule, prds#145): PS3 rooms of group `old-gen-1.2.4` are listed by default whenever the
  core mirror runs; `TERRARIA_CROSS_NETWORKS` is gone, `TERRARIA_CROSSPLAY_OFF=1` is an incident kill switch. A join into a PS3 room
  (`JoinMatchmakeSession`, `JoinMatchmakeSessionEx`) is answered with RendezVous `SessionClosed`, logged as "cross-play join not yet
  supported (relay pending)" and counted, until the relay exists.

## v1.15.0 - 2026-11-06
- **Terraria (Wii U): PS3 rooms in the Wii U's own search, flagged** (card openpak/prds#145, cross-play phase 1, listing only):
  `TERRARIA_CROSS_NETWORKS=np` (default empty, needs `TERRARIA_CORE_MIRROR=1`) turns each open core room of network `np` in group
  `old-gen-1.2.4` into a shadow MatchmakeSession in the title's own tables (the observed Wii U host template: game mode 1, attribs
  `[0,1,0,0,0,0]`, system type 2, friends-only policy 98), owned by the PS3 owner's Wii U PID resolved from the account core on every pass.
  The console's own search and friends-only rule apply unchanged; `TERRARIA_CORE_SEARCH` lets shadows through. Shadows are ids only
  (`openpak_crossplay.shadow_gatherings`), are never mirrored back to the core, re-register after a title restart, and are dropped when the
  room ends or the flag is unset. A Wii U that joins one cannot connect yet (no relay; it is dropped from the shadow on the next pass).

## v1.14.0 - 2026-11-05
- **Terraria (Wii U): search through the core** (card openpak/prds#145, phase 2 step 3): `TERRARIA_CORE_SEARCH=1` (default off, needs the mirror)
  restricts the console's matchmaking search (AutoMatchmake and search-criteria calls) to the rooms the matchmaking core lists for the title and
  group (`SearchSessions`, `compat eq old-gen-1.2.4`, unique key `g:<id>`); a core error leaves the search unrestricted. Joins stay on the NEX tables and
  reach the core through the mirror within 5 s. Needs nex-protocols-common-go v2.6.2-openpak.3 (`MatchmakingManager.CandidateGatherings`). Rollback: unset the flag.

## v1.13.0 - 2026-11-05
- **Terraria (Wii U): write-through mirror into the matchmaking core** (card openpak/prds#145, phase 2 of
  prds/repos/terraria-unified-plan.md): `TERRARIA_CORE_MIRROR=1` (default off) copies the title's gatherings into
  `matchmaking.sessions` under the neutral key `terraria` (network `wiiu`, kind room, unique key `g:<gathering id>`) with the
  searchable attributes `compat` (assigned by the server, default `old-gen-1.2.4`, override `TERRARIA_COMPAT_GROUP`), `console`,
  `game_mode` and `attr0..5`; members join and leave with the gathering, the session ends with it, heartbeats every minute.
  The Pretendo NEX layer is untouched and still answers the console from its own tables. Needs `NEX_MATCHMAKING_ADDR` and
  `NEX_MATCHMAKING_KEY` (or `MATCHMAKING_INTERNAL_KEY`) plus nn-account. Rollback: unset the flag and restart; the core
  sessions expire with their TTL. New `internal/coremirror`, `internal/matchmakingpb`, `StartCoreMirror`.

## v1.12.0 - 2026-11-05
- **Messages can live in the core** (card openpak/prds#138, #131 phase 8): `NEX_CORE_STORAGE=messaging` (default off) is built.
  `internal/coremessaging` stores MessageDelivery/Messaging messages as chat v0.3.0 title messages (`SendTitleMessage`,
  `ListTitleMessages`, `DeleteTitleMessages`; title = `NEX_TITLE` name, PID -> account through nn-account, gatherings as the
  room `gathering:<id>`); instant messages are delivered and not stored. `Store.Hook` replaces the manager's `ProcessMessage`,
  `Store.Install` the Messaging (0x17) read/delete handlers. Settings: `NEX_CHAT_ADDR`, key `NEX_CHAT_KEY` or `CHAT_INTERNAL_KEY`;
  a missing one refuses to start. Wired for Monster Hunter 4 only (pilot); other titles need the three-line wiring
  (`docs/core-backed-storage.md`).

## v1.11.2 - 2026-11-05
- **Clean stop (card openpak/prds#131):** SIGTERM/SIGINT now run a bounded (5 s) graceful shutdown (`nexhost.ExitOnSignal`, `OnShutdown` hooks, login DB pool closed) and exit 0. Before, Go's default for an unhandled SIGTERM was exit status 2, so every stop or restart raised a false "unit failed" alert.

## v1.11.1 — 2026-11-05
- **Mario Kart 8 request logs:** its own PRUDP server now writes the same one line per RMC request as every Host title (`nexhost.LogRMC`: title,
  protocol, method, parameter size; never parameters), so DataStore calls on the core show in the logs; its read API (`MK8_API_ADDR`) logs one line
  per request (method, route pattern, status, duration; never the path or query, which carry PIDs).

## v1.11.0 — 2026-11-05
- **DataStore can live in the core** (card openpak/prds#147, #131 phase 8): `NEX_CORE_STORAGE=datastore` (default off) is built. `internal/coredatastore`
  serves the DataStore methods (GetMeta(s), GetMetasMultipleParam, SearchObject, PrepareGet/PreparePost/CompletePost(s), PostMetaBinary, ChangeMeta,
  DeleteObject, RateObject(s)) over title-storage v0.7.0: object id = data id, owner = the PID's account, collection = data type, meta binary = info, the
  rest of the meta (name, permissions and recipient PIDs, period, flag, status, tags, refer id, persistence slot, owner PID) in `meta_json`; permissions
  are core visibility (public / friends / recipients / private / recipients + friends); bodies through the blob tier (S3 POST policy and presigned GET
  on `http://title-storage.openpak.org`); ratings through `InitRating`/`RateObject` and `include_ratings`; ChangeMeta through `UpdateObjectMeta` (body
  and ratings kept); SearchObject through `ListObjects` (scope, exclusions, data types, tags, refer id, time bounds, rating sorts). No DataStore row is
  kept locally; no account link = anonymous reads and refused writes; core down = `Core::SystemError`. Period is kept as metadata, never a core expiry.
  `NewCoreDataStore` refuses to start without `NEX_TITLE_STORAGE_ADDR`/key or nn-account. Design and deviations: docs/core-backed-storage.md.
- **Mario Kart 8 wiring:** with the flag on, its DataStore is the core adapter, its read API (`MK8_API_ADDR`) reads highlights, ghosts, ghost counts,
  thumbnails, ratings and bodies from title-storage, and the MKTV YouTube worker looks up a highlight's owner there. `mk8.mktv_consent` and
  `mk8.mktv_videos` stay local (the feature's own consent and upload state, erased by PID). The title's object cap in title-storage is 8 MiB.
  The read API's Rankings/Courses work with either flag alone.
- `internal/titlestoragepb` regenerated from title-storage v0.7.0.
- Tests: a fake title-storage with visibility, blob tier (a real HTTP bucket the test uploads to and downloads from), ratings and metadata updates;
  the full upload/download/rate/change-meta/search/delete round trip, every permission, no link and core down, upload mismatch, persistence slots,
  meta-only posts, update permission, every search translation and the read API; `TestLiveRoundTrip` runs the same round trip against a real
  title-storage when `NEX_LIVE_TITLE_STORAGE_ADDR` is set.

## v1.10.0 — 2026-11-05
- `internal/coreranking` uses the leaderboards v0.3.0 API (card openpak/prds#131, gaps L1-L3) and drops its workarounds: group bytes are stored in the entry's
  `groups` and the Ranking group filter is the core's `groups_filter` (no more reading up to 10 000 rows and filtering in the adapter); `UpdateModeDeleteOld`
  is one `Submit` with `aggregation_override: "latest"` instead of `Delete` + `Submit`; the info blob no longer carries groups (rows written by v1.9.0 are still
  read through their info tail). Gap L2 is decided as policy: one score per player per category. Flag semantics and the `corestore.pending_*` drain are
  unchanged. Needs leaderboards >= v0.3.0.

## v1.9.0 — 2026-11-05
- **Rankings can live in the core** (card openpak/prds#131, phase 8): per-title flag `NEX_CORE_STORAGE=rankings` (default off). The Ranking protocol's
  eight storage hooks are served by `internal/coreranking`: scores in the leaderboards service (board = category, one score per player per category,
  best kept, `UpdateModeDeleteOld` replaces; pid, unique id, param and groups ride in the entry's info), common data in title-storage (collection
  `ranking_common`, public). Per-network titles (`cross_network` false), registered in both services at start. PIDs map to accounts through
  nn-account's Resolution service (`internal/coreid`, 5 min cache, 30 s for "no link"). A score the core cannot take yet (no link, core down) waits in
  `corestore.pending_*` in the title's database and is moved every ten minutes; nothing is dropped. A flag that is on with a setting missing refuses
  to start. New settings: `NEX_LEADERBOARDS_ADDR`, `NEX_TITLE_STORAGE_ADDR` (keys default to the shared `LEADERBOARDS_INTERNAL_KEY` /
  `TITLE_STORAGE_INTERNAL_KEY`). Design, gaps and rollout order: [docs/core-backed-storage.md](docs/core-backed-storage.md).
- **Mario Kart 8 is the pilot:** with the flag on, its time trials, the rankings contract (`RANKINGS_ADDR`) and the MKTV read API's rankings,
  player standings and course counts come from the core. Tournaments, ghosts and highlights stay local.
- DataStore and messaging are not moved: title-storage and chat lack recipient lists, presigned bodies, rating locks, search ranges, group and
  per-title messages (gap list in the design note).
- Erasure reaches the pending tables by its PID-column rule (`TestScrubDatabaseCorePendingRows`).
- Tests: fake leaderboards/title-storage for every ranking mode, group filter, 1224/1234 order, delete-old, common data join, contract source, empty
  and unknown boards; Postgres-backed pending rows that drain once linked (`NEX_TEST_DSN`); cache TTLs.

## v1.8.4 — 2026-11-05
- **Pikmin 3 histogram job no longer fails on a registered task:** nn-boss answers a duplicate RegisterTask with InvalidArgument and an `ALREADY_EXISTS:` message instead of codes.AlreadyExists, so every hourly run exited 1 after the first. Both forms now count as success. Test: `TestAlreadyRegistered`.

## v1.8.3 — 2026-11-05
- **Account erasure no longer fails in production** (openpak/prds#120): the erase route scanned every `*_DATABASE_URL` in the environment, and the production containers load the shared deploy `.env` with every other service's URL (account, website, demonware on loopback, no `sslmode`). The first such URL made every title answer 502 ("SSL is not enabled on the server" or a refused connection on 127.0.0.1:5432), found by the end-to-end erasure test. A title now erases only from its own database: the configured URL, else `NEX_DATABASE_URL`, else `DATABASE_URL`; the environment scan is only the last resort. Test: `TestOwnDatabaseURLs`.

## v1.8.2 — 2026-11-04
- **Fix Wii U error 106-0502 (Mario Kart 8) and the same bug in Mario vs. Donkey Kong: Tipping Stars:** the login response named the secure
  server with `prudp:` instead of `prudps:`. The console still connected to the secure port but sent an empty CONNECT with no Kerberos
  ticket, which the server rejects. Both now hand out `prudps:` like every other Wii U/3DS title. Regression test per title.

## v1.8.1 — 2026-11-04
- **Permanent state** (openpak/prds#85): Super Mario Bros. 35 Ranking2 common data (name, Mii, binary data per PID and NEX unique id) moved from
  memory to Postgres (`smb35.common_data`, created on start; the `pid` column is what account erasure's schema scan deletes by). Test:
  `SMB35_TEST_DATABASE_URL`.

## v1.8.0 — 2026-11-04
- **Account erasure** (card openpak/prds#120): `DELETE /internal/accounts/{account_id}/data` with `Authorization: Bearer $ACCOUNT_ERASE_KEY`, served by every title
  container on its `/healthz` listener (`NEX_HTTP_ADDR`, base+2, container network only). Env unset: 503; wrong key 401; not a UUID 400; PIDs unresolvable 502.
  Answers `{"service":"nex-<title>","rows":N}` and logs one line `account erased`. Idempotent. The website must call every title container (one container is one title with its own database).
- The account's PIDs come from the account core (`NEX_CORE_ADDR` + `NEX_CORE_KEY`; links in the wiiu, 3ds and switch namespaces) and, when `NEX_ACCOUNT_GRPC_ADDR/_KEY` are set,
  from nn-account's resolution service (a Wii U/3DS id that was never linked). `internal/resolutionpb` is the vendored contract (same copy as nn-friends).
- The databases are scrubbed by schema, not by a title list (every Postgres URL in the container: `NEX_DATABASE_URL`, `<TITLE>_DATABASE_URL`, `PN_*_POSTGRES_URI`, `DATABASE_URL`): every table with a PID column
  (`pid`, `*_pid`, `owner`, `principal_id`, `recipient_id`) loses the account's rows, children first by foreign key; PIDs leave participant/recipient arrays; objects removed take their ratings/records
  (everything in the schema keyed by `data_id`) and their bodies in the bucket (`<key base>/<data id>.bin`, buckets found from the `*_S3_*` variables) with them.
  Kept and credited to nobody (PID 0): `mk8.tournaments` created by the player, the world-record holders on other people's `datastore.course_records`, and for Super Mario Maker and Super Mario Maker 2 the player's
  published (public, completed, not deleted) courses. Private messages (both directions), matchmaking and tracking rows, rankings, profile and common data, login names are deleted. See docs/erasure.md.

## v1.7.0 — 2026-11-03
- Per-RMC logging: one always-on line per RMC request (title, protocol, method, parameter size) on stderr. Never the parameters. NEX_PACKET_LOG=1 still adds the verbose packet trace.

## v1.6.0 — 2026-11-03

- Persistence audit: rewards-emit v0.3.0. The rewards outbox goes to Postgres when `REWARDS_EMIT_DATABASE_URL_BRIDGE` (all NEX units are on openpak.network) or `REWARDS_EMIT_DATABASE_URL` is set; unset keeps the memory queue.
- The session counting clock is saved to the rewards-emit state (`sessions.<metric>`) on every poll and restored at start, so a restart no longer restarts the 3-minute windows.
- Login names (NSA id to PID) are written through to Postgres (`nexhost.login_names`, the title's own database) and looked up on a miss, so a title asking after a restart still resolves. `UseLoginStore(db)` for titles whose database is not `NEX_DATABASE_URL`.
- monster-hunter-4, monster-hunter-xx, monster-hunter-stories, tetris-axis, ice-station-z, resident-evil-the-mercenaries-3d: `UserDataCache` is now mutex-guarded (concurrent map write crash risk). It is a 24 h cache of account lookups, nothing to persist. A fresh lookup now also returns its own result instead of the stale empty entry.

## v1.5.2 — 2026-11-03

- Monster Hunter Generations Ultimate reports online sessions (`game_sessions.monster-hunter-generations-ultimate`), card #80.
  `PlayerOf("switch", pid)` names a Switch player as the 16-hex PID, the subject switch-nex sends.

## v1.5.1 — 2026-11-03

- The session watcher holds one connection only while it polls (max open 1, no idle): Postgres is capped at 100 connections and the 29 new watchers must not use them up.

## v1.5.0 — 2026-11-03

- rewards: online sessions (`WatchSessions`, two players sharing a gathering for 3 minutes) for every title on the
  common Postgres matchmaking (`matchmaking.gatherings`), metric `game_sessions.<title>`. Wii U (namespace `wiiu`):
  bayonetta-2, dr-luigi, monster-hunter-3-ultimate, minecraft-wiiu, pokken-tournament, puyo-puyo-tetris,
  sonic-all-stars-racing-transformed-wiiu, terraria. 3DS (`3ds`): animal-crossing-new-leaf, f1-2011, ice-station-z,
  ironfall-invasion, kid-icarus-uprising, luigis-mansion-2, metroid-prime-federation-force, monster-hunter-4,
  monster-hunter-4-ultimate, monster-hunter-generations, monster-hunter-stories, monster-hunter-xx, pokemon-gen6,
  puyo-puyo-20th, resident-evil-the-mercenaries-3d, steel-diver-sub-wars, super-street-fighter-iv, tetris-axis,
  tri-force-heroes, yo-kai-watch-2, yo-kai-watch-blasters. MK7, MK8, Splatoon and Smash keep their family metrics.
  No matchmaking, so no session metric: miracle-cure, wiiu-chat (own handlers), pikmin-3, super-mario-3d-world,
  super-mario-maker, team-kirby-clash-deluxe, pokemon-rumble-world, tipping-stars. No Pokemon GTS exists in this
  repo, so no `trades_completed`.
- rankings: new shared store `internal/scoreboard` (the Puyo Puyo Tetris / Sonic implementation in one place:
  ranking.scores, categories, common_data; global, nearby, friends, nearby-friends and own boards; common data
  read and write). Tetris Axis, Puyo Puyo!! 20th (Ranking is now registered; StorageManager stays unregistered),
  Pokken (the two stubs are gone), Smash 3DS, Smash Wii U, Yo-kai Watch 2, MH4, MH Stories, MHXX, Ice Station Z and
  RE Mercenaries 3D now keep uploaded scores and serve them on the rankings contract (`RANKINGS_ADDR`). Category
  ids are not documented for these games, so boards are named `Board N`; no capture was available, so the
  response layouts are the shared ones.
- rankings: Super Mario Maker serves "Course stars", "Maker stars" and "Fastest clears" from the datastore
  tables (`CombineRankings` joins SQLRankings sources).
- Pokemon X/Y/OR/AS: Ranking is not registered by the server (Rating `Unk1/Unk2` only); nothing stored or served.

## v1.4.12 — 2026-11-02

- rankings: the OpenPak rankings contract (`internal/rankingsapi`, read-only JSON on the container network) for every
  Wii U / 3DS title that already stores ranking rows, on `RANKINGS_ADDR` (for example `:9090`; unset = off). Network
  `wiiu`; rows carry the stored pid. Shared plumbing in `rankings.go`. Titles: dr-luigi, miracle-cure (`rankings`),
  puyo-puyo-tetris, sonic-all-stars-racing-transformed-wiiu, terraria (`ranking.scores`), mario-kart-7, mario-kart-8
  (time trials; the per-course `/api/v1/courses/{course}/rankings` API stays), pikmin-3 (category boards) and splatoon
  (one board per Splatfest). No new storage.

## v1.4.11 — 2026-11-02

- mario-kart-7: stores what the game uploads. Time-trial rankings on the legacy Ranking protocol (0x70; the
  upstream "legacy ranking" TODO) in Postgres schema `mk7`, ghosts on DataStore with bodies in S3 (`MK7_S3_*`),
  and a read-only JSON API on `MK7_API_ADDR` (courses, rankings, ghosts, objects, players; same shape as MK8).
  Communities stay the common persistent-gathering matchmaking. Response layouts and the course id are inferred
  (the NintendoClients wiki has no MK7 pages); every ranking/DataStore request is logged in hex for the console
  test. See `titles/mario-kart-7/docs/`.

## v1.4.10 — 2026-11-02

- rewards: online sessions (two players sharing a matchmaking gathering for 3 minutes, `REWARDS_SESSION_MIN`) are reported for Splatoon, Mario Kart 7, Mario Kart 8 and Smash 3DS / Wii U. The finished-race/match events are dropped.

## v1.4.9 — 2026-11-01

- rewards: Mario Kart 8 tournament runs, Splatoon Splatfest match uploads and Super Mario Maker course clears and
  uploads are reported to the rewards service (`REWARDS_EVENTS_URL` / `REWARDS_EVENTS_KEY`; unset = off). Async,
  never blocks a NEX call.

## v1.4.8 — 2026-11-01

- deps: nex-protocols-go and nex-protocols-common-go now come from the OpenPak forks
  (github.com/openpak/nex-protocols-go v2.3.8-openpak.2, github.com/openpak/nex-protocols-common-go
  v2.6.2-openpak.2, full upstream history, module paths unchanged, two replace lines). The forks add
  the Ubisoft/Quazal Rendez-Vous definitions and handlers, hook-driven common handlers for ranking 2,
  rating, subscription, storage manager, matchmake referee, persistent store, account management,
  friends, screening, AA user, subscriber and the Pokemon Bank shop, matchmaking Find* and block-list
  methods, ranking UseEmptyBoards() and a TestConnectivity hook. No title is changed; a handler a
  title assigns before NewCommonProtocol is kept.

## v1.4.7 — 2026-11-01

- splatoon (Wii U): Splatfest competition ranking (GetCompetitionRankingScore, UploadCompetitionRankingScore) with a
  per-team vote and win tally in `ranking_splatoon`; Splatfest lobbies opened for the opposing team (upstream
  feat/fests); at each rotation phase boundary, lobbies from the earlier phase are closed, from Rotationator's
  `schedule.json` (optional, `SPLATOON_ROTATION_FILE`); `SPLATOON_TRACE_MATCHMAKING=1` traces request shapes.
  Not console-verified. See titles/splatoon/docs/splatfest.md.

## v1.4.6 — 2026-11-01

- pikmin-3: rankings rewritten. One row per player and category, UpdateMode and OrderBy honoured,
  tie handling (113/123), group filter, and every GetRanking mode (range, near, friends, friends near, own);
  common data stored. UploadScore is logged so the category map can be learnt.
- pikmin-3: `nexd job pikmin-3-histgrm` registers the `histgrm` BOSS tasks and publishes a score
  histogram for all four Pikmin 3 BOSS apps. The file layout is provisional and the upload is guarded
  (see titles/pikmin-3/docs/histgrm.md).

## v1.4.5 — 2026-11-01

- super-mario-maker (Wii U): the internal API also serves GET /v1/makers/{id} and matches tags in q, as the course
  site expects (common/mario-maker docs/api-contract.md).

## v1.4.4 — 2026-11-01

- super-mario-maker (Wii U): GameplayConfig from Pretendo PR 29 (100 Mario bands and counts, ranking timeframe,
  upload notice); course lists (Latest, GetCustomRanking, ScoreRangeCascaded, BestScoreRate); difficulty
  filtering in RecommendedCourseSearchObject from clear and attempt ratings; course queries bounded to course
  data types (Pretendo issue 21). Internal read and bookmark API (SMM_API_ADDR, SMM_API_KEY), Dothub pickup
  list (SMM_DOTHUB_ADDR, off by default), datastore.bookmarks, maker medals, course codes. Not console-verified;
  see titles/super-mario-maker/OPENPAK.md.

## v1.4.3 — 2026-11-01

- mario-kart-8: read-only JSON API for the OpenKart site (openpak/mktv), off unless MK8_API_ADDR is set:
  Mario Kart TV highlights, ghosts per course, course rankings, per-player standings, tournaments with
  season leaderboards, and object bodies (images served as images, everything else as attachments).
  Includes the YouTube id the upload worker stores. Unit tests plus a Postgres-backed test
  (MK8_TEST_DATABASE_URL). Documented in titles/mario-kart-8/docs/read-api.md.

## v1.4.2 — 2026-11-01

- mario-kart-8: tournament create/modify/delete hardened and tested: owner-guarded SQL writes (only the
  creator modifies or deletes; the owner is the authenticated connection), bounded name/description/metadata,
  start-before-end, 50 tournaments per player, community code fixed at create. Postgres-backed unit tests.
- mario-kart-8: Mario Kart TV to YouTube worker (off unless MK8_YT_ENABLED=1; needs the owner-created Google
  credentials) with per-player opt-in and the YouTube video id stored for the MKTV site. Findings on how the
  game uploads to YouTube are in titles/mario-kart-8/docs/mktv-youtube.md.

## v1.4.0 — 2026-11-01

- titles: Bayonetta 2, Sonic & All-Stars Racing Transformed, Terraria and Monster Hunter 3
  Ultimate (Wii U), adapted from Pretendo's servers with their history (59 titles).
- deps: nex-protocols-common-go to b5bf44f (v2.6.2 pre-release): per-title MatchmakeSession
  attribute count and buffer length, JoinCommunity, AutoMatchmakeWithGatheringID_Postpone,
  UpdateMatchmakeSessionAttributes, GetDetailedParticipants. MH3U needs the first two.

## v1.2.2 — 2026-10-10

- logs: the login, ban, friend-list and endpoint lines no longer carry pids, account ids,
  login names, nicknames, tokens or client addresses. Where two lines have to be matched they
  carry a short per-process tag (`redact.Tag`: keyed HMAC prefix, key random per start).
- Net and URL errors are logged without their addresses (`redact.Err`).
- Dumps of request bodies, matchmake sessions and RMC parameters are behind
  `NEX_TRACE_BODIES=1`, for a local debug run only.
- `TestLoginLogsCarryNoPersonalData` drives a successful and a refused login and fails if a
  known id, name or token reaches the log.
- Still open: title servers that log a database or gRPC error by its text (`err.Error()`) can
  still show an id that the error itself contains.

## v1.2.1 — 2026-09-24

- deps: grpc 1.83.2 (Dependabot)
- ci: builds only on `v*.*.*` tags; build scratch in the runner temp, cleared after.

## v1.2.0 — 2026-09-23

- Bans (website/docs/ban-lookup.md): an account banned in the OpenPak admin is refused by
  every title with `RendezVous::AccountDisabled` (0x00030067), the NEX result for a disabled
  account, and its live connections are dropped within a minute.
  - Switch titles (the host): nx-baas answers `/internal/switch/identity` with 403
    `account_banned`/`account_deleted` for a locked-out account; login and every PID lookup
    now return AccountDisabled for it instead of a generic failure (never TokenExpired, which
    would send the console round for a new token).
  - Wii U and 3DS titles: nn-account's `GetNEXPassword` already refused a banned owner;
    `PasswordFromPID` in every title now answers `nexhost.NEXPasswordResult(err)`, which is
    AccountDisabled for that refusal and InvalidUsername otherwise, as before.
  - `nexhost.WatchBans`: every 30 s the secure endpoint re-asks its own
    `AccountDetailsByPID` about each connected PID and cleans up connections answered
    AccountDisabled. The host starts it; every Run-shaped title starts it on its secure
    endpoint. nx-baas and nn-account cache an active answer for at most 30 s, so a ban
    lands within 60 s. A lookup outage keeps the session.
  - No new environment variables.

## v1.1.0 — 2026-09-16

- host: `NEX_SECURE_TRANSPORT` splits the secure listener's transport from the auth
  listener's. Monster Hunter Generations Ultimate is the caller: its auth stage is wss
  behind Traefik's SNI passthrough, its secure stage raw PRUDP over UDP. Unset, the secure
  listener takes `NEX_TRANSPORT` as before.
- `titles/monster-hunter-generations-ultimate`: the auth listener is wss, not UDP, and the
  protocol set now matches `titles/monster-hunter-xx` — this title is that game's Switch
  port and runs its NEX code, down to the same access key. Message Delivery `0x1B`, Ranking
  `0x70` registered without an implementation, `EnableInsecureRegister`, `SendReport`
  accepting and discarding, `mmlegacy`, and the station URL type back to Public.
- `mmlegacy`: the five matchmaking methods `nex-protocols-common-go` v2.6.1 does not
  implement and the 3DS-lineage titles call — `FindByOwner` (0x15.0x16),
  `UpdateMatchmakeSessionAttribute` (0x6D.0x0C), `FindMatchmakeSessionBySingleGatheringID`
  (0x6D.0x31), `BrowseMatchmakeSessionNoHolderNoResultRange` (0x6D.0x34) and
  `FindMatchmakeSessionByParticipant` (0x6D.0x33). Lifted from `titles/monster-hunter-xx`
  with the matchmaking manager passed in instead of read from a package global, so the
  Switch port of that game can register the same set.
- fix: the release workflow parses again. `${{ runner.temp }}` in job-level `env` is not a
  valid context there, and an unparseable workflow has no triggers at all — the `v1.0.1`
  and first `v1.1.0` tags produced no run whatsoever, so no image had been published since
  `v0.8.0` while every host auto-updates against `:latest`.
- fix: the image builds again. `go mod download` cannot resolve the vendored nex-go
  `replace` target unless that tree is copied in first.

## v1.0.1 — 2026-09-15 (tagged, never built)

- nex-go: write raw PRUDPLite responses to bare-TCP Switch clients [a4e46e3]
- release: job-scoped registry auth file [7ba65b8]
- release: build on the self-hosted runner with podman; private-repo minutes are metered [7b4b63b]


## v0.7.0 — 2026-09-11



## v0.6.0 — 2026-09-11



## v0.5.1 — 2026-09-11



## v0.5.0 — 2026-09-11



## v0.4.0 — 2026-09-11



## v0.3.0 — 2026-09-10



## v0.2.1 — 2026-09-09



## v0.2.0 — 2026-09-09



## v0.1.0 — 2026-09-09



## v0.1.0 — 2026-09-09

- change: real module path github.com/openpak/nex [7c2ef78]
- fix: apply the Switch byte-stream profile in the host [0a48923]
- feat: expose the SecureConnection common protocol on Host [0c13f33]
- fix: Switch source key is 32 bytes, not 16, or the console rejects the ticket [d8d9eb2]
- fix: FriendPIDs must not truncate a 64-bit PID into another account [3c52fb4]
- change: default NEX_TRANSPORT to websocket [d9d3f57]
- feat: TLS on the websocket listener; nex-protocols-go 2.3.7 [f17788c]
- feat: websocket transport, one listener with two streams, secure PID [7479047]
- fix: correct the Switch login against the facts; expose DataStore [87b4cda]
- feat: the shared NEX host on Pretendo's nex-go [7f334db]
- seed: empty nex, AGPL-3.0-only, clean-room gate [9160fb5]

