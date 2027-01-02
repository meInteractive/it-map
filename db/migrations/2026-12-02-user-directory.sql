CREATE TABLE IF NOT EXISTS auth_user_admin_lock (
  id TINYINT PRIMARY KEY,
  initialized BOOLEAN NOT NULL DEFAULT FALSE
) ENGINE=InnoDB;
INSERT IGNORE INTO auth_user_admin_lock (id) VALUES (1);

CREATE TABLE IF NOT EXISTS auth_users (
  login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
  name VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  role ENUM('admin','user') NOT NULL,
  password_hash VARBINARY(64) NOT NULL,
  active BOOLEAN NOT NULL DEFAULT TRUE,
  pending_phone_key BINARY(32) NULL,
  pending_phone_suffix CHAR(4) CHARACTER SET ascii NULL
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS auth_user_audit (
  id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  actor VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  target VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  action ENUM('create','delete','phone_propose','phone_reset') NOT NULL,
  created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
) ENGINE=InnoDB;
