-- Журнал решений о выпуске. Исходные операции Apify остаются в apify_runs.
CREATE TABLE IF NOT EXISTS apify_recovery_dispositions (
  event_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  operation_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  generation CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  operation_key CHAR(70) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  operation_updated_at BIGINT NOT NULL,
  action ENUM('abandon','reopen') NOT NULL,
  reference VARCHAR(96) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  operator VARCHAR(288) NOT NULL,
  recorded_at DATETIME(3) NOT NULL,
  INDEX apify_recovery_disposition_operation (operation_id,generation,event_id)
) ENGINE=InnoDB;
