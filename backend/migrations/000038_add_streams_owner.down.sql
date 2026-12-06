-- Declined rows can share a channel with another row, which the full unique indexes below would reject.
DELETE FROM streams WHERE status = 'declined';

DROP INDEX streams_twitch_login_key;
DROP INDEX streams_twitch_user_id_key;
DROP INDEX streams_youtube_channel_id_key;
CREATE UNIQUE INDEX streams_twitch_login_key ON streams (twitch_login);
CREATE UNIQUE INDEX streams_twitch_user_id_key ON streams (twitch_user_id);
CREATE UNIQUE INDEX streams_youtube_channel_id_key ON streams (youtube_channel_id);

DROP INDEX streams_owner_platform_key;

ALTER TABLE streams DROP COLUMN reviewed_at;
ALTER TABLE streams DROP COLUMN reviewed_by;
ALTER TABLE streams DROP COLUMN decline_reason;
ALTER TABLE streams DROP COLUMN owner_user_id;
