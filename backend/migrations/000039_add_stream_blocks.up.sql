CREATE TABLE stream_blocks (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        REFERENCES users (id) ON DELETE CASCADE,
    platform      text        CHECK (platform IN ('twitch', 'youtube')),
    channel_key   text,
    channel_label text        NOT NULL DEFAULT '',
    reason        text        NOT NULL DEFAULT '',
    created_by    uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stream_blocks_user_xor_channel CHECK ((user_id IS NOT NULL) <> (channel_key IS NOT NULL)),
    CONSTRAINT stream_blocks_channel_has_platform CHECK ((channel_key IS NULL) = (platform IS NULL))
);

CREATE UNIQUE INDEX stream_blocks_user_key ON stream_blocks (user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX stream_blocks_channel_key ON stream_blocks (platform, channel_key) WHERE channel_key IS NOT NULL;
