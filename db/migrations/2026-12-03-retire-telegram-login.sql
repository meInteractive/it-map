DROP TABLE IF EXISTS telegram_login_sessions, telegram_login_attempts, telegram_login_links, telegram_login_lock;

ALTER TABLE IF EXISTS auth_users
  DROP COLUMN IF EXISTS pending_phone_key,
  DROP COLUMN IF EXISTS pending_phone_suffix;
