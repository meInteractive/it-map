-- Старые ограничения длины могли получить разные имена в MariaDB.
SET @old_prompt_length = (
  SELECT CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS
  WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'system_prompts'
    AND LOWER(REPLACE(REPLACE(CHECK_CLAUSE, CHAR(96), ''), ' ', ''))
      LIKE 'char_length(markdown)<=case%then15000else5000end'
  LIMIT 1
);
SET @length_sql = IF(
  @old_prompt_length IS NULL, 'DO 0',
  CONCAT('ALTER TABLE system_prompts DROP CONSTRAINT `', REPLACE(@old_prompt_length, '`', '``'),
    '`, ADD CONSTRAINT ck_system_prompts_markdown_length CHECK (CHAR_LENGTH(markdown) <= ',
    'CASE kind WHEN ''cover_letter'' THEN 15000 WHEN ''hh_questions'' THEN 20000 ELSE 5000 END)')
);
PREPARE length_stmt FROM @length_sql;
EXECUTE length_stmt;
DEALLOCATE PREPARE length_stmt;

SET @old_resume_length = (
  SELECT CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS
  WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'user_profiles'
    AND LOWER(REPLACE(REPLACE(CHECK_CLAUSE, CHAR(96), ''), ' ', '')) = 'char_length(resume_md)<=20000'
  LIMIT 1
);
SET @length_sql = IF(
  @old_resume_length IS NULL, 'DO 0',
  CONCAT('ALTER TABLE user_profiles DROP CONSTRAINT `', REPLACE(@old_resume_length, '`', '``'),
    '`, ADD CONSTRAINT ck_user_profiles_resume_length CHECK (CHAR_LENGTH(resume_md) <= ',
    'CASE WHEN LEFT(user_name, 4) = ''faq:'' THEN 40000 ELSE 20000 END)')
);
PREPARE length_stmt FROM @length_sql;
EXECUTE length_stmt;
DEALLOCATE PREPARE length_stmt;
