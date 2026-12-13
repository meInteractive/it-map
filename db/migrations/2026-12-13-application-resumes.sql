-- GO-452. Применять при остановленных записях CRM. Снимок хранит имя
-- на момент отклика. Столбец дублирует только номер для уникального ключа.
ALTER TABLE company_applications
  ADD COLUMN IF NOT EXISTS resume_id TINYINT NOT NULL DEFAULT 1 CHECK (resume_id BETWEEN 1 AND 3);

UPDATE company_applications a
JOIN user_profiles p ON p.user_name=CONCAT('application-resume:',a.id,':',a.user_name)
SET a.resume_id=JSON_VALUE(p.resume_md,'$.id')
WHERE JSON_VALUE(p.resume_md,'$.applicationCreatedAt')=a.created_at
  AND JSON_VALUE(p.resume_md,'$.id') IN ('1','2','3');

ALTER TABLE company_applications
  ADD UNIQUE INDEX IF NOT EXISTS company_applications_resume_unique (user_name,vacancy_id,resume_id) USING HASH,
  DROP INDEX IF EXISTS company_applications_user_vacancy_unique;
