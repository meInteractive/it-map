CREATE TABLE IF NOT EXISTS telegram_login_lock (
  id TINYINT PRIMARY KEY
) ENGINE=InnoDB;
INSERT IGNORE INTO telegram_login_lock (id) VALUES (1);

CREATE TABLE IF NOT EXISTS telegram_login_links (
  login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
  phone_key BINARY(32) NOT NULL UNIQUE,
  phone_cipher VARBINARY(128) NOT NULL,
  phone_suffix CHAR(4) CHARACTER SET ascii NOT NULL,
  version BINARY(32) NOT NULL,
  consent_at BIGINT NOT NULL
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS telegram_login_attempts (
  id BINARY(32) PRIMARY KEY,
  browser BINARY(32) NOT NULL,
  peer BINARY(32) NOT NULL,
  phone_key BINARY(32) NULL,
  phone_cipher VARBINARY(128) NULL,
  phone_suffix CHAR(4) CHARACTER SET ascii NULL,
  login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  binding BINARY(32) NULL,
  purpose ENUM('bind','login') NOT NULL,
  created_at BIGINT NOT NULL,
  expires_at BIGINT NOT NULL,
  request_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NULL,
  tries TINYINT UNSIGNED NOT NULL DEFAULT 0,
  superseded BOOLEAN NOT NULL DEFAULT FALSE,
  spent BOOLEAN NOT NULL DEFAULT FALSE,
  reserved BOOLEAN NOT NULL DEFAULT FALSE,
  INDEX(created_at),
  INDEX(purpose, login, created_at),
  INDEX(peer, created_at),
  INDEX(phone_key, created_at)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS telegram_login_sessions (
  id BINARY(32) PRIMARY KEY,
  login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  binding BINARY(32) NOT NULL,
  expires_at BIGINT NOT NULL,
  INDEX(login),
  INDEX(expires_at)
) ENGINE=InnoDB;
