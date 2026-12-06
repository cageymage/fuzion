ALTER TABLE streams ADD COLUMN owner_user_id uuid REFERENCES users (id) ON DELETE SET NULL;
ALTER TABLE streams ADD COLUMN decline_reason text NOT NULL DEFAULT '';

CREATE UNIQUE INDEX streams_owner_platform_key ON streams (
    owner_user_id,
    (CASE WHEN youtube_channel_id IS NOT NULL THEN 'youtube' ELSE 'twitch' END)
) WHERE owner_user_id IS NOT NULL;
