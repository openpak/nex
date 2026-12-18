# Mario Kart 7 read API (for OpenKart)

Read-only JSON on `MK7_API_ADDR` (production `:22738`, bridged internally at `:22855`, never published).
Same shape as the Mario Kart 8 API (`titles/mario-kart-8/docs/read-api.md`): lists are
`{total, offset, limit, items}`, `limit` default 20 and capped at 100, PIDs are decimal strings,
errors are `{"error": "..."}` with 400/404/503/501.
When the existing account-core settings `NEX_CORE_ADDR` (or `ACCOUNT_GRPC_ADDR`) and `NEX_CORE_KEY`
(or `ACCOUNT_INTERNAL_KEY`) are set, the API resolves optional OpenPak display names (falling back
to handle when empty) for `3ds` PIDs with an in-process cache (5-minute positive TTL, 60-second
negative TTL for unlinked/not-found/empty, bounded to 4096 entries), bounded concurrency (8 workers),
and a 1.5-second per-request timeout; errors and timeouts leave `owner_name` omitted so reads never
fail.

| Endpoint | Returns |
| --- | --- |
| `GET /api/v1/tournaments`, `GET /api/v1/tournaments/{id}` | Public community list and detail with ID, name, owner, optional `owner_name`, participant count and creation time (`created`, from `started_time` when set); `?official=true` on the list returns an empty page (`total: 0`) |
| `GET /api/v1/courses` | `{items:[{course, ranked, ghosts}]}` |
| `GET /api/v1/courses/{n}/rankings` | fastest first, `{rank, player, time_ms, time, updated}` (also `score` = time_ms) |
| `GET /api/v1/courses/{n}/ghosts?owner=` | ghost objects of a course (optional `owner_name`; `name` remains the object's own name) |
| `GET /api/v1/objects/{id}`, `/body` | ghost metadata (optional `owner_name`; `name` remains the object's own name); attachment from title-storage when NEX_CORE_STORAGE includes datastore, otherwise S3 (501 if neither is set) |
| `GET /api/v1/players/{pid}/rankings` | `{items:[{course, rank, of, time_ms, time}]}` |

An object is `{id, owner, owner_name, name, size, data_type, slot, tags, meta_size, meta_hex, thumbnail, rating,
youtube_id, created, updated}` (`owner_name` omitted when unset/unavailable) plus, for ghosts, `course` (= `data_type`), and `time_ms`/`time`
on the legacy store when the owner has a ranking time on that course. Core ghosts omit unverified times. No `name` on rankings: the player's display
name is in the common data blob, whose layout is unknown (see `README.md`).

`course` is the ranking category the game sends (INFERRED to be the course; a console capture
settles it). The tournament routes return registered open communities and official communities with no password. They have no season leaderboard.
