CREATE TABLE IF NOT EXISTS apify_rotation_keys (
  slot TINYINT UNSIGNED PRIMARY KEY CHECK (slot BETWEEN 1 AND 5),
  key_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
  encrypted VARCHAR(2048) NOT NULL,
  suffix CHAR(4) CHARACTER SET ascii NOT NULL,
  name VARCHAR(100) NOT NULL,
  rotation_day TINYINT UNSIGNED NOT NULL CHECK (rotation_day BETWEEN 1 AND 31),
  blocked_until BIGINT NOT NULL DEFAULT 0,
  account_json TEXT NOT NULL
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS apify_rotation_legacy (
  profile ENUM('free','starter') PRIMARY KEY,
  name VARCHAR(100) NOT NULL,
  rotation_day TINYINT UNSIGNED NOT NULL CHECK (rotation_day BETWEEN 1 AND 31),
  credential_version CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  blocked_until BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB;
