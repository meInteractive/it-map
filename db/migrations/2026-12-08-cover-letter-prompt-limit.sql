-- Сохраняем действующие лимиты остальных промтов.
SET @old_cover_letter_check = (
  SELECT CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS
  WHERE CONSTRAINT_SCHEMA = DATABASE() AND TABLE_NAME = 'system_prompts'
    AND LOWER(REPLACE(REPLACE(CHECK_CLAUSE, CHAR(96), ''), ' ', ''))
      LIKE 'char_length(markdown)<=case%''cover_letter''then15000%else5000end'
  LIMIT 1
);
SET @cover_letter_limit_sql = IF(
  @old_cover_letter_check IS NULL, 'DO 0',
  CONCAT('ALTER TABLE system_prompts DROP CONSTRAINT `', REPLACE(@old_cover_letter_check, '`', '``'),
    '`, ADD CONSTRAINT ck_system_prompts_markdown_length CHECK (CHAR_LENGTH(markdown) <= ',
    'CASE kind WHEN ''cover_letter'' THEN 30000 WHEN ''hh_questions'' THEN 20000 ELSE 5000 END)')
);
PREPARE cover_letter_limit_stmt FROM @cover_letter_limit_sql;
EXECUTE cover_letter_limit_stmt;
DEALLOCATE PREPARE cover_letter_limit_stmt;
