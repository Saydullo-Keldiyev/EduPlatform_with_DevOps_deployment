-- +goose Up
-- Administrator xodim qo'sha va tahrirlay oladi (o'zida yo'q huquqni bera olmaydi).
INSERT INTO role_permissions (tenant_id, role_id, permission)
SELECT r.tenant_id, r.id, 'users.write' FROM roles r WHERE r.is_system AND r.key = 'admin'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions rp USING roles r
WHERE rp.role_id = r.id AND r.is_system AND r.key = 'admin' AND rp.permission = 'users.write';
