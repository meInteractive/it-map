-- Выполнять после обновления воркера: старая версия передаёт все листья модели.
START TRANSACTION;
SELECT id FROM app_runtime_generation WHERE id = 1 FOR UPDATE;
SELECT id FROM vacancy_roles FORCE INDEX (PRIMARY) ORDER BY id FOR UPDATE;

INSERT INTO vacancy_roles (stable_key, name, parent_id, sort_order)
SELECT config.stable_key, config.leaf_name, root.id,
       COALESCE((SELECT MAX(sibling.sort_order) FROM vacancy_roles sibling WHERE sibling.parent_id = root.id), 0) + 10
FROM (
    SELECT 'fallback-it-manager' AS stable_key, 'IT Manager' AS root_name, 'Другое (IT Manager)' AS leaf_name
    UNION ALL
    SELECT 'fallback-journalist', 'Журналист', 'Другое (Журналист)'
) AS config
JOIN vacancy_roles root ON root.parent_id IS NULL AND BINARY root.name = BINARY config.root_name
WHERE NOT EXISTS (
    SELECT 1 FROM vacancy_roles existing
    WHERE BINARY existing.stable_key = BINARY config.stable_key OR LOWER(existing.name) = LOWER(config.leaf_name)
);

COMMIT;
