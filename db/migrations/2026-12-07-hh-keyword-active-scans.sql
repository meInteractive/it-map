-- Расписание по ролям и два направления поиска по фразам используют
-- отдельные значения существующего уникального ключа активной очереди.
ALTER TABLE scheduler_jobs
  MODIFY COLUMN `_d1_active_scan` TINYINT GENERATED ALWAYS AS (
    CASE WHEN type = 'scan_source' AND status IN ('pending', 'running') THEN
      CASE WHEN source_id = 'hh' THEN
        CASE BINARY JSON_UNQUOTE(JSON_EXTRACT(payload, '$.hhKeyword.direction'))
          WHEN BINARY 'root-it-manager' THEN 2
          WHEN BINARY 'root-journalist' THEN 3
          ELSE 1
        END
      ELSE 1 END
    ELSE NULL END
  ) VIRTUAL INVISIBLE;
