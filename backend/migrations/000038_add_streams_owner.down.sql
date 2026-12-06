DROP INDEX streams_owner_platform_key;

ALTER TABLE streams DROP COLUMN decline_reason;
ALTER TABLE streams DROP COLUMN owner_user_id;
