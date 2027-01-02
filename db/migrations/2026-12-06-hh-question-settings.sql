-- MariaDB may assign different names to the original inline kind checks.
-- Keep other checks, including the prompt length and provider constraints.
SET @hh_prompt_old_check = (
  SELECT CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS
  WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'system_prompts'
    AND LOWER(REPLACE(REPLACE(CHECK_CLAUSE, CHAR(96), ''), ' ', ''))
      LIKE '%kindin(''cover_letter'',''relevance'')%'
  LIMIT 1
);
SET @hh_prompt_sql = IF(
  @hh_prompt_old_check IS NOT NULL,
  CONCAT('ALTER TABLE system_prompts DROP CONSTRAINT `',
    REPLACE(@hh_prompt_old_check, '`', '``'),
    '`, ADD CONSTRAINT ck_system_prompts_kind CHECK (kind IN (''cover_letter'',''relevance'',''hh_questions''))'),
  'DO 0'
);
PREPARE hh_prompt_stmt FROM @hh_prompt_sql;
EXECUTE hh_prompt_stmt;
DEALLOCATE PREPARE hh_prompt_stmt;

SET @hh_model_old_check = (
  SELECT CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS
  WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'prompt_model_settings'
    AND LOWER(REPLACE(REPLACE(CHECK_CLAUSE, CHAR(96), ''), ' ', ''))
      LIKE '%kindin(''cover_letter'',''relevance'')%'
  LIMIT 1
);
SET @hh_model_sql = IF(
  @hh_model_old_check IS NOT NULL,
  CONCAT('ALTER TABLE prompt_model_settings DROP CONSTRAINT `',
    REPLACE(@hh_model_old_check, '`', '``'),
    '`, ADD CONSTRAINT ck_prompt_model_settings_kind CHECK (kind IN (''cover_letter'',''relevance'',''hh_questions''))'),
  'DO 0'
);
PREPARE hh_model_stmt FROM @hh_model_sql;
EXECUTE hh_model_stmt;
DEALLOCATE PREPARE hh_model_stmt;
