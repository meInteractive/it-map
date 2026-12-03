CREATE TABLE IF NOT EXISTS yandex_login_links (
  login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
  subject VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS yandex_login_attempts (
  state_hash BINARY(32) PRIMARY KEY,
  verifier CHAR(43) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  session_hash BINARY(32) NOT NULL,
  expires_at BIGINT NOT NULL,
  INDEX(expires_at)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS yandex_login_sessions (
  token_hash BINARY(32) PRIMARY KEY,
  login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  expires_at BIGINT NOT NULL,
  FOREIGN KEY (login) REFERENCES yandex_login_links(login) ON DELETE CASCADE,
  INDEX(expires_at)
) ENGINE=InnoDB;
