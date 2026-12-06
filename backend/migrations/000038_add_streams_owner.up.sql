ALTER TABLE streams ADD COLUMN owner_user_id uuid REFERENCES users (id) ON DELETE SET NULL;
ALTER TABLE streams ADD COLUMN decline_reason text NOT NULL DEFAULT '';
ALTER TABLE streams ADD COLUMN reviewed_by uuid REFERENCES users (id) ON DELETE SET NULL;
ALTER TABLE streams ADD COLUMN reviewed_at timestamptz;

CREATE UNIQUE INDEX streams_owner_platform_key ON streams (
    owner_user_id,
    (CASE WHEN youtube_channel_id IS NOT NULL THEN 'youtube' ELSE 'twitch' END)
) WHERE owner_user_id IS NOT NULL;

-- A declined submission must not hold the channel, or a member could reserve
-- someone else's channel by submitting it.
DROP INDEX streams_twitch_login_key;
DROP INDEX streams_twitch_user_id_key;
DROP INDEX streams_youtube_channel_id_key;
CREATE UNIQUE INDEX streams_twitch_login_key ON streams (twitch_login) WHERE status <> 'declined';
CREATE UNIQUE INDEX streams_twitch_user_id_key ON streams (twitch_user_id) WHERE status <> 'declined';
CREATE UNIQUE INDEX streams_youtube_channel_id_key ON streams (youtube_channel_id) WHERE status <> 'declined';
