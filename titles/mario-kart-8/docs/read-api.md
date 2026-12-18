# Mario Kart 8 read API (for OpenKart)

This title serves a read-only JSON API when `MK8_API_ADDR` is set (production: `:22853`, container network only, never published). Every list is `{total, offset, limit, items}`; `limit` defaults to 20 and is capped at 100. PIDs are strings. Errors are `{"error": "..."}` with 400 (bad parameter), 404, 503 (store down; no detail leaked), 501 (no object store configured).
Configuration: `MK8_API_ADDR` (listen address; unset = off), `MK8_MKTV_DATA_TYPE` (optional), and the `MK8_S3_*` variables for object bodies. When the existing account-core settings `NEX_CORE_ADDR` (or `ACCOUNT_GRPC_ADDR`) and `NEX_CORE_KEY` (or `ACCOUNT_INTERNAL_KEY`) are set, the API resolves optional OpenPak display names (falling back to handle when empty) from the account core with an in-process cache (5-minute positive TTL, 60-second negative TTL for unlinked/not-found/empty, bounded to 4096 entries), bounded concurrency (8 workers), and a 1.5-second per-request timeout; errors and timeouts leave the fields omitted so reads never fail. With `NEX_CORE_STORAGE` naming `datastore`, highlights, ghosts, ghost counts, thumbnails, ratings and bodies come from title-storage (public objects only, bodies fetched through their presigned URL) and only the YouTube id is joined from `mk8.mktv_videos`; with `rankings`, the rankings come from leaderboards. The site that consumes it is [openpak/mktv](https://github.com/openpak/mktv) (openkart.openpak.org).


| Endpoint | Returns |
| --- | --- |
| `GET /api/v1/mktv?owner=` | Mario Kart TV highlights, newest first (optional `owner_name`; `name` remains the object's own name) |
| `GET /api/v1/objects/{id}` | one highlight or ghost (optional `owner_name`; `name` remains the object's own name) |
| `GET /api/v1/objects/{id}/body` | the object's bytes from S3; PNG/JPEG are served as images, everything else as an attachment |
| `GET /api/v1/courses` | `[{course, ranked, ghosts}]` |
| `GET /api/v1/courses/{n}/ghosts?owner=` | ghosts for a course (includes `course` = `data_type` on objects with a persistence slot, and optional `owner_name`; `name` remains the object's own name) |
| `GET /api/v1/courses/{n}/rankings` | time-trial ranking, `{rank, player, time_ms, time, updated}` |
| `GET /api/v1/players/{pid}/rankings` | one player's `{course, rank, of, time}` per course |
| `GET /api/v1/players/{pid}/tournaments` | paged `{id, name, official, season, rank, score, team, updated}` standings for one player, newest first (`limit` defaults to 50, capped at 100) |
| `GET /api/v1/tournaments` | tournaments, newest first (optional `owner_name` on non-official tournaments; omitted on official cups) |
| `GET /api/v1/tournaments/{id}?season=&limit=&offset=&player=` | one tournament with a page of a season's leaderboard (`limit` defaults to 100, capped at 100; `total_scores` gives the season's score count). `current_season` preserves the active season and `participants` counts the requested season when `?season=` is given; optional `?player=<pid>` populates `my_score` with the player's standing (even when outside the current page). Non-official tournaments include optional `owner_name` (skipped on official cups), and each entry in `scores` plus `my_score` includes optional `name` |

## What is a fact and what is inferred

Facts (NintendoClients by Kinnay, MIT: `ranking_mk8d.py`, `matchmaking_mk8.proto`): rankings are the Ranking protocol with the category as the course and ascending scores; time-trial scores are milliseconds; tournaments are `SimpleSearchObject` rows with competition leaderboards (higher score first).

Inferred, because no retail console has uploaded to this server yet (the production DataStore holds no objects): a ghost is a DataStore object with a persistence slot (key scheme `ghosts/<pid>/<slot>.bin`) whose `data_type` is the course; a highlight is a public finished object with no persistence slot that refers to no other object (`MK8_MKTV_DATA_TYPE` narrows it to one `data_type` once it is known); a thumbnail is an object whose `refer_data_id` is the highlight. Every object carries its raw `data_type`, `tags` and metadata size so the site can be corrected without a server change.

`youtube_id` on an object is reserved for the highlight upload feature and is empty until it exists; the site embeds it only when it is an 11-character id.
