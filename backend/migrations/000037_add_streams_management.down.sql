DROP INDEX streams_youtube_channel_id_key;
DROP INDEX streams_twitch_user_id_key;
DROP INDEX streams_twitch_login_key;

ALTER TABLE streams DROP COLUMN status;
ALTER TABLE streams DROP COLUMN youtube_handle;
ALTER TABLE streams DROP COLUMN twitch_user_id;
