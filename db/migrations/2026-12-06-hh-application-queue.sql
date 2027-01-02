CREATE TABLE IF NOT EXISTS hh_application_queue (
  id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
  user_name VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL,
  hh_vacancy_id VARCHAR(12) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  vacancy_id BIGINT NOT NULL,
  resume_selection INT NOT NULL,
  resume_revision BIGINT NOT NULL,
  input_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  letter_markdown MEDIUMTEXT NOT NULL,
  status VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'waiting_browser',
  created_at DATETIME(3) NOT NULL DEFAULT UTC_TIMESTAMP(3),
  UNIQUE KEY hh_queue_user_vacancy (user_name,hh_vacancy_id),
  KEY hh_queue_ready_order (status,created_at,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_nopad_bin;
