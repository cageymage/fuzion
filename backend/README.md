# Fuzion backend

Go API for the Fuzion guild site: chi router, sqlx over Postgres, migrations
embedded in the binary.

## Prerequisites

- Go 1.23+
- Docker (Postgres for local dev, and testcontainers for the test suite)

## Commands

```
go mod tidy                        # resolve dependencies, write go.sum
go run ./cmd/api                   # needs DATABASE_URL
go test ./...                      # sociable tests, real Postgres via testcontainers
go vet ./...
```

Environment:

| Variable          | Default                 | Notes                              |
| ----------------- | ----------------------- | ---------------------------------- |
| `DATABASE_URL`    | required                | `postgres://user:pass@host:5432/db?sslmode=disable` |
| `ADDR`            | `:8080`                 | listen address                     |
| `ALLOWED_ORIGINS` | `http://localhost:5173` | comma-separated CORS origins       |
| `DISCORD_CLIENT_ID`     | required | from the Discord developer portal (OAuth2 tab) |
| `DISCORD_CLIENT_SECRET` | required | same place; never commit it        |
| `DISCORD_REDIRECT_URL`  | required | must be registered on the Discord app; `http://localhost:5173/api/auth/callback` in dev |
| `DISCORD_GUILD_ID`      | optional | the guild Discord server's ID (Developer Mode, right-click the server, Copy Server ID). When set, login also asks for the `guilds` scope and records whether the user is in that server. Only users in the server count as guild members (`isGuildMember` on `/api/auth/me`), and only guild members can answer surveys; responses also carry the flag for officers. It is read at login and kept on the account, so it is as old as the person's last login (up to 30 days for someone who stays logged in; logging out and in refreshes it). Without it every logged-in user counts as a guild member, the stored flag is false for everyone, and the officer "only people in our Discord server" filter hides every response |
| `DISCORD_RANK_REQUESTS_WEBHOOK_URL` | optional | a Discord channel webhook URL (Edit Channel > Integrations > Webhooks) that gets an embed for each new rank change request, linking to `/officer/rank-requests`; treat it as a secret. Without it officers are not pinged and the API logs that at startup. When set, `SITE_BASE_URL` is required |
| `RAID_HELPER_WEBHOOK_SECRET` | optional | Raid-Helper's webhook key from `/webhooks show`; without it `POST /api/webhooks/raid-helper` is not registered (404) |
| `TWITCH_CLIENT_ID`      | optional | from a dev.twitch.tv app. The API uses it to check a Twitch login when an officer adds or changes a channel (without both values those requests get a 503 saying Twitch is not set up), and `cmd/sync twitch` skips itself unless both are set |
| `TWITCH_CLIENT_SECRET`  | optional | same place, on both the API and the sync job; never commit it |
| `TWITCH_REDIRECT_URL`   | optional | API only, `https://<site>/api/me/streams/twitch-callback`, also registered on the Twitch app. With the two values above it lets a member approve their own pending Twitch submission by signing in on Twitch; without it the "Verify with Twitch" button does not appear |
| `YOUTUBE_API_KEY`       | optional | YouTube Data API v3 key. The API uses it for the suggested video; `cmd/sync youtube` skips itself without it |
| `SYNC_BLIZZARD_ROSTER_ENABLED` | `false` | `cmd/sync` only; the Blizzard roster job does nothing unless this is `true` |
| `BLIZZARD_CLIENT_ID`    | when enabled | from a develop.battle.net client |
| `BLIZZARD_CLIENT_SECRET` | when enabled | same place; never commit it |
| `BLIZZARD_REGION`       | `us` | API host region |
| `BLIZZARD_NAMESPACE`    | `profile-forever-<region>` | the game version's profile namespace; set it only to point at another game version, e.g. `profile-us` for retail |
| `GUILD_NAME_SLUG`       | when enabled | the guild name as a slug (lowercase, spaces to hyphens), e.g. `my-guild` |
| `SUBMISSIONS_ENABLED`   | `true` | emergency switch for art and screenshot submissions: `false` makes uploads return 503 and the submission page show a closed message, while officers keep reviewing, downloading and deleting. Unset means on. Needs a restart or redeploy to change |
| `SUBMISSIONS_STORAGE_LIMIT_MB` | `512` | total MiB all submission originals may hold; past it, new submissions are refused (503) and the page shows the closed message |
| `BATTLENET_REDIRECT_URL` | optional | enables Battle.net account linking on `/dashboard`; must be registered on the Blizzard client, `http://localhost:5173/api/auth/battlenet/callback` in dev. Needs `BLIZZARD_CLIENT_ID` and `BLIZZARD_CLIENT_SECRET` on the API too, and the API reads `BLIZZARD_REGION` and `BLIZZARD_NAMESPACE` to list the member's characters |

Background jobs run from `cmd/sync`, one job per invocation, once and exit
(Render runs `/sync twitch` every minute and `/sync youtube` every 5 minutes). Locally, with the API already run
once so migrations are applied:

```
npx dotenv -e .env -e .env.example -- go run -C backend ./cmd/sync twitch
```

Before each run the job matches approved channels to their Twitch accounts: a
row with a stored `twitch_user_id` follows a renamed login (the stored login and
channel URL are updated), and a row without one gets its ID stored from the
login. The same lookup supplies each channel's avatar. A row whose new account
can't be stored (its new login is already on another row) keeps its old one and
is counted as `Twitch account of N channels not stored` in the `sync_log` message;
if the lookup itself fails, the message says accounts and avatars were not
refreshed, and live status is still updated. It then reads `streams.twitch_login`, marks those channels live or offline, and
writes a row to `sync_log` with the outcome. It asks Twitch for streams in any
game: a guildie live in retail WoW (game id 18122) is `isLive`, one live in
another game is `isLiveOtherGame` (never shown on the home page), and anyone
else has both flags false. It also stores each live stream's title and a
thumbnail URL with a fixed 440x248 size.

`sync youtube` does the same for rows with a `youtube_channel_id` (the `UC...`
ID, not the `@handle`). A row has a Twitch login or a YouTube channel ID, never
both, so a member who streams on both gets two rows and each job only touches
its own. YouTube has no game category, so any live stream counts as `isLive`.
For each channel it reads the 10 most recent uploads from the channel's uploads
playlist and looks them up with `videos.list`: a live stream is one of the
uploads, though Shorts posted during it can push it below the newest. A channel
with no uploads playlist is skipped. Each run costs about one quota unit per
channel plus two; quota errors (`quotaExceeded`) land in `sync_log` like any
other failure.

To try it locally, add a channel that is live now at `/officer/streams`, or insert a row:

```
INSERT INTO streams (streamer_name, game_name, channel_url, youtube_channel_id)
VALUES ('Lofi Girl', '', 'https://www.youtube.com/@LofiGirl', 'UCSJ4gkVC6NrvII8umztf0Ow');
```

then run `npx dotenv -e .env -e .env.example -- go run -C backend ./cmd/sync youtube`.

`sync blizzard-roster` pulls the guild roster from Blizzard once an hour and
is off until `SYNC_BLIZZARD_ROSTER_ENABLED=true`. For each member it adds the
character if the roster lacks it, or refreshes class, level, race and guild rank if
it exists. Every member is first matched on Blizzard's character ID, which is expected to
stay the same through a rename (not yet confirmed against a real rename), so a renamed
character keeps its row with its owner, specs, raid team and rank requests, and the new
name replaces the old one (counted as `N renamed` in the `sync_log` message). If another
row already has the new name, the rename is skipped and listed as
`N rename skipped (Old Name to New Name)` for an officer to sort out. A member whose ID
matches no row is then matched on name and surname, ignoring case (Forever has no realms),
which stores the ID or replaces an old one; a row whose ID belongs to another member in
the same roster is never taken over this way. A row left
with the secondary name `Unset` by an earlier sync takes the surname on first match.
Race is set from the
roster when its id is known (Classic races and Skyborne (Windshaper), id 96; Skyborne
(High Order)'s id is not mapped yet, so those members keep whatever race an officer set and show up as `unmapped race N` in
the `sync_log` message). New characters take Blizzard's surname as the
secondary name and start with no role or spec, which their owner picks on the
Dashboard; the sync never writes role, spec, raid team or owner. Gender is not in the
roster response, so after the upsert the job asks each in-guild character that has none
for its profile (`/profile/wow/character/{name}-{surname}`, with the app token) and
stores `male` or `female`, which `GET /api/roster` returns as `gender` and the roster
page uses to pick the race icon. It asks once per character; a profile Blizzard answers
404 for is counted in the `sync_log` message as `N without a Blizzard profile` and tried
again next run, and any other Blizzard error fails the run. Main/alt
always follows the guild rank: Officer Alt (3) and Alt (5) are alts and every other
rank is a main, on every run, so a rank change in game moves the character. The rank
numbers and their names live in `internal/roster/ranks.go`; Blizzard's roster gives only
the number, so add, remove or rename a rank there when the guild changes it in game. A
rank missing from that list syncs as a main and shows as `Rank N`. `GET /api/roster` and
`GET /api/me/characters` return the name as `rank` (`null` for characters the sync has
never seen). Officers can set main/alt only on those unranked, hand-entered characters.
Members ask for a rank change with a rank change request instead; each run marks an open
request done, with no officer named, once the character's main/alt matches it.
A character the sync saw before and no longer sees gets `left_guild_at` and
drops off `GET /api/roster` and `GET /api/professions`; characters entered by hand that Blizzard never
listed are left alone. Members with a class the site lacks (Death Knight,
Monk, Demon Hunter, Evoker exist on retail only) are skipped and counted in
the `sync_log` message, and an empty or failed Blizzard response changes
nothing.

`sync blizzard-professions` reads each roster character's professions from Blizzard
(`/profile/wow/character/{name}-{surname}/professions`, with the app token, so no
Battle.net link is needed) and is off until `SYNC_BLIZZARD_PROFESSIONS_ENABLED=true`.
It uses the same `BLIZZARD_*` settings as the roster sync and skips characters who left
the guild or still have the `Unset` secondary name. Blizzard wins per profession: each
profession it reports is written with its skill level, replacing an officer's number,
while professions it does not report keep the officer's row. A specialization Blizzard
reports is stored with source `blizzard` and replaces any other. When it reports none, the
sync detects one and stores it with source `quest`. A recipe only one specialization can
learn decides first; recipes for two Leatherworking specializations give none, and recipes
for two Weaponsmith sub-specializations give `Weaponsmith`. Without such a recipe, for a
Blacksmithing or Leatherworking skill of 200 or higher, the sync reads the character's
completed quests; quests for two specializations give none. `Axesmith`, `Hammersmith` and
`Swordsmith` are Weaponsmith sub-specializations, detected from recipes only. When neither
source gives one, a stored `blizzard` or `quest` value is cleared. A manual choice,
including none, is never replaced by a quest value or cleared by the sync. If the quest
lookup fails, a stored `quest` value is kept, the run carries on and the failure is counted
in the `sync_log` message. A name the site does not know is logged and treated as none.
Members cannot edit professions, except to set the specialization of their own. A
character whose professions request Blizzard answers with 404 is skipped and counted in the
`sync_log` message; any other error from that request fails the run. The sync never
removes a profession, so a profession a character drops stays until an officer removes it.

`sync blizzard-attunements` reads raid attunement progress from each character's completed
quests (`/profile/wow/character/{name}-{surname}/quests/completed`) and is off until
`SYNC_BLIZZARD_ATTUNEMENTS_ENABLED=true`. It needs `BLIZZARD_CLIENT_ID` and
`BLIZZARD_CLIENT_SECRET` and fails naming whichever is missing. Only Onyxia's Lair is
tracked: the other raids are not open on Forever yet, so their quest ids cannot be checked.
The quest chains live in `internal/attunements/attunements.go`. The sync asks about
characters still in the guild, with a real surname, at level 55 or above and not yet attuned
to everything tracked, so an attuned character is never asked again. Progress is the number
of quests completed from the faction's chain, and the chain's last quest marks the character
attuned in `character_attunements`. Stored progress never goes down and `attuned_at` is kept
once set, so a failed or 404 lookup changes nothing. One failed lookup is counted in the
`sync_log` message and the run carries on; if every lookup fails, the run fails.

Raid-Helper events reach the `raids` table through its webhook (Premium only).
Point `/webhooks set` for `event.create`, `event.update` and `event.delete` at
`https://<site>/api/webhooks/raid-helper` (one URL serves all three: the type is
in the `X-Raidhelper-Event` header) and leave `comp.update` unset. The title
becomes `instance_name` and `startTime` becomes `starts_at`. An update whose
`lastUpdated` is strictly older than the stored one is skipped. A delete keeps the row with `deleted_at` set, which hides it from `/api/raids` and
stops a late create or update from bringing it back. Hand-entered raids (no
`raid_helper_event_id`) are never touched. Payload details and the captures the
tests use are in [plans/integrations/raid-helper.md](../plans/integrations/raid-helper.md).

Every `/api/submissions` response carries `X-Content-Type-Options: nosniff` and
`Cache-Control: private`. Submissions are never publicly readable, unlike
`/api/images`. Originals are kept byte for byte, EXIF data included.

Migrations under `migrations/` are embedded and applied on startup, so there
is no separate migrate step.

## Endpoints

| Method | Path                | Response                                            |
| ------ | ------------------- | --------------------------------------------------- |
| GET    | `/api/health`       | `{"status":"ok"}`                                   |
| GET    | `/api/recipes`      | recipes the `sync blizzard-professions` job stored, each with the characters still in the guild who can craft it, sorted by recipe name; optional `?q=` (name contains, case-insensitive) and `?characterId=` (only that character's recipes; 400 when not a UUID); at most 500 recipes, `[]` when nothing matches |
| GET    | `/api/professions`  | crafting directory with each character embedded, leaving out characters that left the guild, sorted by profession, then skill; optional `?profession=` (case-insensitive, `[]` when nothing matches) |
| POST   | `/api/professions`  | officer only: `{characterId, profession, skillLevel}`; 201 with the same shape the list returns; 400 for an unknown `characterId`, a blank `profession` or a negative `skillLevel`; 409 when the character already has that profession |
| PATCH  | `/api/professions/{id}` | officer only: any of `profession`, `skillLevel`; 200 with the updated row; 404 for an unknown or malformed id; 409 when it would duplicate another of the character's professions |
| PATCH  | `/api/professions/{id}/specialization` | the character's owner or an officer: `{specialization}`, a value valid for the profession or `null` to clear; 200 with the updated row, whose `specializationSource` is `manual` (or `blizzard` when the sync set it); 400 for a missing or invalid value; 403 when the character is not yours; 404 for an unknown or malformed id; 409 when the value comes from Battle.net or the profession changes during the save |
| DELETE | `/api/professions/{id}` | officer only: 204; 404 for an unknown or malformed id |
| GET    | `/api/news`         | one page of news posts as HAL: `{total, _links: {self, first, last, prev?, next?}, _embedded: {news: [...]}}`, newest first (`news` is `[]` when none); `?limit=` 1 to 50 (default 10), `?offset=` 0 or more (default 0), `?category=raid-progress\|recruitment\|guild-news`, else 400; `total` counts the category matches, ignoring limit and offset; links keep the filters and leave out defaults (`offset=0` never appears, `limit` only when you sent it) |
| GET    | `/api/raids/next`   | soonest upcoming raid, or `null` when none scheduled |
| POST   | `/api/webhooks/raid-helper` | Raid-Helper only: needs `Authorization: <webhook key>`, else 401. `X-Raidhelper-Event: webhookeventcreate\|webhookeventupdate` upserts the raid by event id, `webhookeventdelete` tombstones it; any other type is a 200 that writes nothing. 400 when the body has no `id` or `startTime` |
| GET    | `/api/streams`      | every approved channel, live ones first, then offline by name; each has `title` (empty when offline), `isLive` (WoW) and `isLiveOtherGame` |
| GET    | `/api/streams/live` | live approved streamers, most viewers first (`[]` when none); each has `title` |
| GET    | `/api/streams/manage` | officer only: every channel by name, `{id, streamerName, platform: "twitch"\|"youtube", channel, handle, channelUrl, status: "pending"\|"approved"\|"declined", ownerName, declineReason}`; `channel` is the Twitch login or the YouTube channel ID, `handle` is the YouTube `@handle` (`null` when unknown) that `channelUrl` links to, and `ownerName` is the member who submitted it (`null` for officer-entered channels) |
| POST   | `/api/streams` | officer only: `{platform, channel, streamerName}` adds an approved channel. A Twitch login is lowercased and looked up on Twitch, which stores its user ID and avatar; a YouTube value is a `UC...` channel ID or an `@handle`; either way it is looked up with `channels.list` (one quota unit) and stored as the channel ID together with its handle and avatar, so adding a YouTube channel needs `YOUTUBE_API_KEY`. 201 with the channel; 400 for invalid input; 409 when the channel is already listed or waiting for review; 422 when Twitch or YouTube does not know the channel; 502 when Twitch or YouTube cannot be reached or `YOUTUBE_API_KEY` is not set; 503 when the Twitch credentials are not set |
| PUT    | `/api/streams/{id}` | officer only: `{channel, streamerName}` renames the streamer or points the row at another channel on the same platform (the platform cannot change); a new channel clears the live state. 200 with the channel; 400, 409, 422, 502 and 503 as for POST; 404 when unknown |
| DELETE | `/api/streams/{id}` | officer only: removes the channel, 204; 404 when unknown |
| GET    | `/api/me/streams` | login required: the caller's own channels, same fields as `/api/streams/manage` plus `ownerName` and `declineReason` (empty unless declined) and `canVerify` (a pending Twitch channel with Twitch verification configured) |
| POST   | `/api/me/streams` | guild members only (403 otherwise, and 403 when the member or the channel is blocked): `{platform, channel, streamerName}` submits a channel as `pending`, checked against Twitch or YouTube like the officer POST. 201 with the channel; 400, 409 (already listed or waiting for review) and 422/502/503 as for the officer POST; a declined submission does not hold its channel, so another member can submit it; 409 when the caller already has a pending or approved channel on that platform. Submitting again after a decline replaces the declined row |
| DELETE | `/api/me/streams/{id}` | login required: withdraws the caller's own pending or declined channel, 204; 403 when it is not theirs, 404 when unknown, 409 once approved |
| GET    | `/api/me/streams/{id}/twitch-verify` | login required, only when `TWITCH_REDIRECT_URL` is set: starts Twitch sign-in (no scopes) for the caller's own pending Twitch channel. 302 to Twitch; 403 when it is not theirs, 404 when unknown, 409 when it is not a pending Twitch channel |
| GET    | `/api/me/streams/twitch-callback` | login required, same condition: Twitch redirects here. When the account signed in on Twitch is the one the channel was stored with, the channel is approved. 302 to `/dashboard?twitch=verified`, `mismatch`, `not-pending` or `blocked` (blocks still apply); 400 for a state that differs from the cookie; 502 when Twitch cannot be reached |
| GET    | `/api/streams/pending-count` | officer only: `{pending}`, the number of submissions waiting for review |
| PATCH  | `/api/streams/{id}` | officer only: `{status: "approved"\|"declined", reason?}` (reason at most 500 characters, kept only when declining) resolves a pending submission and stamps the deciding officer and time (`reviewed_by`, `reviewed_at`; not returned). 400 for another status, 404 when unknown, 409 when it is no longer pending |
| GET    | `/api/streams/blocks` | officer only: every block, newest first, `{id, kind: "user"\|"channel", userName, platform, channel, reason, createdAt}` (`userName` for a member block, `platform` and `channel` for a channel block) |
| POST   | `/api/streams/blocks` | officer only: `{platform, channel, reason?}` blocks a channel by name. It is looked up like an add and blocked by its Twitch user ID or YouTube channel ID, so a rename does not get around it. 201; 400, 422, 502 and 503 as for adding a channel; 409 when already blocked |
| POST   | `/api/streams/{id}/block` | officer only: `{scope: "user"\|"channel", reason?}` blocks the submitter or the channel of a listed row and declines the pending submissions it covers, stamping them with the officer and time like a decline. A member can only be blocked from a row they own, so one with no listed or submitted channel is blocked from their next submission. 201; 400 for another scope; 404 when unknown; 409 when blocking the submitter of an officer-entered row, when the Twitch row has no stored user ID yet, or when already blocked |
| DELETE | `/api/streams/blocks/{id}` | officer only: lifts the block, 204; 404 when unknown |
| GET    | `/api/applications`  | officer only: applications newest first, `?status=pending\|accepted\|declined` optional (400 on unknown) |
| GET    | `/api/applications/{id}` | officer only: one application in full; 400 for a non-UUID id, 404 when unknown |
| PATCH  | `/api/applications/{id}` | officer only: `{status: "accepted"\|"declined", reviewNote?}`; stamps `reviewedBy` and `reviewedAt`, re-reviewing overwrites |
| GET    | `/api/auth/login`    | 302 to Discord's consent screen; sets a short-lived state cookie |
| GET    | `/api/auth/callback` | Discord lands here; verifies state, upserts the user, sets `fuzion_session`, 302 to `/` |
| POST   | `/api/auth/logout`   | deletes the session server-side, clears the cookie, 204 |
| GET    | `/api/auth/me`       | `{id, username, avatarUrl}` for the cookie's user, or 401 |
| GET    | `/api/auth/battlenet/callback` | Battle.net lands here after `/api/auth/battlenet/link`: stores the Battle.net ID and BattleTag, then reads the account's characters from `/profile/user/wow` and makes the member the owner of the roster characters with the same name and surname (ignoring case; Forever has no realms and the response carries none). Characters another member owns stay theirs, and ones the account no longer has are released. The token is not stored, so linking again refreshes the set. Each link logs one `battle.net link` line with the BattleTag, the account's character count, how many the member now owns, and by name the ones that matched no roster character (`unmatched`, a missing surname shown as `(no surname)`) or belong to another member (`owned_by_others`). 302 to `/dashboard?battlenet=linked`, or `?battlenet=already-linked` / `?battlenet=characters-unavailable` when it could not claim, and plain `/dashboard` when the member cancelled |
| DELETE | `/api/auth/battlenet` | unlinks Battle.net and releases every character the member owns, 204 |
| GET    | `/api/me/characters` | login required: the caller's characters still in the guild, in the roster's shape, mains first (`[]` when none). `role` is `null` until the owner picks one |
| PATCH  | `/api/me/characters/{id}` | login required, owner only: any of `spec`, `role`, `spec2`, `role2`, validated as for officers (specs from the class's list, `spec2` and `role2` set or cleared together, `spec2` different from `spec`); an empty `role` clears it; other fields are ignored. 200 in the roster's shape; 403 when someone else or nobody owns the character, 404 when unknown |
| POST   | `/api/me/characters/{id}/rank-requests` | login required, owner only: `{note?}` (at most 500 characters) asks an officer to move the character to an alt rank in game if it is a main, or to a main rank if it is an alt; `direction` is `to_alt` or `to_main`. 201 with the request; 409 when the character already has an open one; 403 and 404 as above. Posts to `DISCORD_RANK_REQUESTS_WEBHOOK_URL` when set; a failed post is logged and the request still succeeds |
| GET    | `/api/me/rank-requests` | login required: the newest request that was not cancelled for each of the caller's characters, newest first: `{id, characterId, characterName, characterSecondaryName, characterClass, direction, status: "open"\|"done"\|"declined", note, resolutionNote, requestedBy, createdAt, resolvedAt, resolvedBy}`; `resolvedBy` is `null` when the roster sync closed it |
| DELETE | `/api/me/rank-requests/{id}` | login required: the character's current owner cancels its open request (also one an earlier owner filed), 204; 403 when the character is not the caller's, 404 when unknown, 409 once it is no longer open |
| GET    | `/api/rank-requests` | officer only: every open request oldest first, then the 20 most recently done or declined, newest first; cancelled ones are left out |
| GET    | `/api/rank-requests/count` | officer only: `{open}`, the number of open requests |
| PATCH  | `/api/rank-requests/{id}` | officer only: `{status: "done"\|"declined", note?}` (at most 500 characters); stamps the officer and time. Done does not change the character; the next roster sync reads the new rank. 400 for another status, 404 when unknown, 409 once it is no longer open |
| GET    | `/api/submissions/status` | public: `{open, attestationVersion}`; `open` is false when `SUBMISSIONS_ENABLED=false` or storage is full |
| POST   | `/api/submissions`   | guild members only: multipart, a `metadata` JSON part (`{attestationAccepted, attestationVersion, descriptions}`) first, then up to 10 `files` parts (PNG, JPEG, WebP or GIF, sniffed from the bytes, at most 20 MiB each, 50 MiB in total, 25 megapixels). `descriptions[i]` belongs to the i-th file, at most 500 characters. 201 with `{results: [{filename, submission?, error?}]}` when any file was stored; 400 or 409 (all duplicates) when none were. 400 without the attestation or with an out-of-date `attestationVersion`; 413 over 50 MiB; 429 over 20 files or 100 MiB per member per rolling 24 hours; 503 when closed or storage is full, or when two uploads are already in progress (with `Retry-After: 10`). The quota and storage checks and the inserts run under one advisory lock, so parallel uploads cannot overshoot them |
| GET    | `/api/submissions`   | officer only: `{total, limit, offset, items}`, newest first, metadata and URLs only (never image bytes); `?limit=` 1 to 100 (default 48), `?offset=` |
| GET    | `/api/submissions/{id}/thumb` | officer only: an 800px WebP preview |
| GET    | `/api/submissions/{id}/full` | officer only: the exact original, as the type sniffed at upload |
| GET    | `/api/submissions/{id}/download` | officer only: the original as `Content-Disposition: attachment` with its sanitized original filename |
| DELETE | `/api/submissions/{id}` | officer only: hard-deletes the original and thumbnail, 204; 404 when unknown. Works while submissions are closed |
| POST   | `/api/submissions/bulk-delete` | officer only: `{ids}` (1 to 100), 200 with `{deleted}`, the ids that existed; 400 for a malformed id. Every delete is logged with the officer's id |
| GET    | `/api/surveys`       | every survey, latest deadline first: `[{id, title, closesAt, status}]`, `status` being `open` or `closed` |
| GET    | `/api/surveys/{id}`  | the survey with its questions in order (`{id, prompt, type: "single"\|"multi", required, options}`) and `myResponse: {guildName, answers: [{questionId, values}]}` for a logged-in caller who has answered, else `null`; 404 for an unknown or malformed id |
| PUT    | `/api/surveys/{id}/response` | login required: `{guildName?, answers: [{questionId, values}]}` creates or replaces the caller's response, 200 with what was saved; 400 for an unanswered required question, a value that is not an option, two values on a single-choice question, a question from another survey or a guild name over 64 characters; 409 after the deadline; 404 for an unknown survey. Saving over a voided response clears the void |
| GET    | `/api/surveys/{id}/results` | 403 until the deadline passes, then public: `{surveyId, title, turnout, questions: [{id, prompt, type, options: [{label, count}]}]}` with voided responses left out and unchosen options at 0 |
| POST   | `/api/surveys`       | officer only: `{title, description?, closesAt, questions: [{prompt, type, required, options \| preset}]}`, where `preset` is `wow-classes`, `wow-roles` or `weekdays`; 201 with the survey as respondents see it; 400 for a blank or over-long title, a deadline that is missing or not in the future, no questions, a bad `type`, an unknown preset, both `options` and `preset`, or fewer than two distinct options |
| PATCH  | `/api/surveys/{id}`  | officer only: any of `title`, `description`, `closesAt`, `questions`; a `closesAt` of now closes the survey; 409 when `questions` is sent after any response exists; 404 for an unknown survey |
| GET    | `/api/surveys/{id}/responses` | officer only: every response, oldest first, voided ones included, no paging: `{id, discordUsername, guildName, inDiscordServer, submittedAt, updatedAt, voidedAt, voidedBy, voidReason, answers}` |
| PATCH  | `/api/surveys/{id}/responses/{responseId}` | officer only: `{voided, reason?}` with a reason of at most 500 characters; voiding stamps the officer and time, unvoiding clears them and the reason; 404 when the response is not in that survey |
| GET    | `/api/surveys/{id}/responses.csv` | officer only: a CSV attachment with one column per question and multiple values joined by `; `; cells starting with `=`, `+`, `-`, `@`, tab or CR get a leading quote so spreadsheets do not run them as formulas |

These are exactly what the frontend's `src/api/` modules call.

## Sample data

```
psql "$DATABASE_URL" -f seed/dev_seed.sql
```

Fills the three tables so the home page renders populated in local dev.

## Tests

Each feature package owns one sociable test file that drives the real router →
real service → real repo → a migrated Postgres container. `internal/testutil`
starts one container per package run (`testutil.Run` from `TestMain`) and
truncates the tables for each test (`testutil.DB`). The only thing faked is
Discord: `testutil.NewFakeDiscord` is an `httptest.Server` that plays Discord's
OAuth2 token and `/users/@me` endpoints, and `testutil.NewServer` points the
real `auth.Discord` provider at it. `srv.LoginAs(t, discordID, username)`
inserts a user and session directly and drops the cookie in the test client's
jar, so member-only tests do not have to walk the OAuth dance.

Live stream rows are read from Postgres, not from Twitch. A Twitch sync would
be the next provider boundary, built the same way.
