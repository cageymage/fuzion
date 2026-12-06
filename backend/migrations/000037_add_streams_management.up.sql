ALTER TABLE streams ADD COLUMN twitch_user_id text;
ALTER TABLE streams ADD COLUMN youtube_handle text;
ALTER TABLE streams ADD COLUMN status text NOT NULL DEFAULT 'approved'
    CHECK (status IN ('pending', 'approved', 'declined'));

CREATE UNIQUE INDEX streams_twitch_login_key ON streams (twitch_login);
CREATE UNIQUE INDEX streams_twitch_user_id_key ON streams (twitch_user_id);
CREATE UNIQUE INDEX streams_youtube_channel_id_key ON streams (youtube_channel_id);
