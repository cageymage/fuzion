# Raid attunements (#222)

## Research findings (2026-12-23)

The guild's 23 characters at level 55+ were checked against the live `profile-forever-us` completed-quests endpoint:

- Onyxia's Lair is the only raid open on Forever (it launched 2026-12-09). Nobody has the Classic attunement ids for MC (7848), BWL (7761) or Naxx (9121–9123), and those raids have no release date. **Ship Onyxia only.** The others get one map entry each once their raids open and their ids can be checked.
- Horde chain (Classic ids, verified live): 4903, 4941, 4974, 6566, 6567, 6568, 6569, 6570, 6582, 6583, 6584, 6585, 6601, 6602. The 5 characters with 6602 have every earlier step, and the user confirmed all 5 are attuned. kirk-fel stops at 6584.
- Alliance chain (Classic ids, confirmed on Wowhead; the guild has no Alliance characters, so it is not verified live): 4182, 4183, 4184, 4185, 4186, 4223, 4224, 4241, 4242, 4264, 4282, 4322, 6402, 6403, 6501, 6502.
- The four Test of Skulls quests (6582–6585) can be done in any order, so progress counts completed chain quests rather than position in the chain.
- No Forever-specific (8xxxx/9xxxx) id for Onyxia was found.

## Decisions

- Minimum level to ask Blizzard: 55 (characters at 57 are already partway through the chain).
- Track chain progress as well as attuned/not attuned (user's request, beyond the issue).

## Design

- `internal/attunements`: attunement definitions (key, minimum level, one quest chain per faction), the `blizzard-attunements` sync, its repo.
- Migration `000041_create_character_attunements`: `(character_id, attunement, completed_steps, total_steps, attuned_at)`, PK `(character_id, attunement)`, cascade on character delete.
- Progress for a character is taken from whichever chain has the most completed quests. Having the final quest marks the character attuned at full progress.
- Stored values never go backwards: completed steps only rise, and `attuned_at` is kept once set. A failed or not-found lookup leaves stored rows alone.
- Who gets asked: in the guild, real surname, level at or above an attunement's minimum, and not yet attuned to that attunement.
- One failed lookup is logged, counted and skipped. If every lookup fails, the run records an error, which catches bad credentials.
- `attuned_at` comes from `internal/clock`.
- API: `attunements` on each roster character (`/roster` and `/me/characters`): `{attunement, completedSteps, totalSteps, attunedAt}`.
- Frontend: an Attunements column on the roster and a line on the dashboard's "Your characters". Badge "Ony" when attuned, "Ony 11/14" while in progress. The full name and progress are in the accessible name and tooltip.
- Deploy: cron `fuzion-sync-blizzard-attunements` at `45 * * * *`, kill switch `SYNC_BLIZZARD_ATTUNEMENTS_ENABLED`, documented in `.env.example` and the backend README.
- Legal: widen the completed-quests wording to cover raid attunement progress.
