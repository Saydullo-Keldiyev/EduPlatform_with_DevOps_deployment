-- +goose Up
-- Rollar: "Sotuv menejeri" -> "Operator", yangi "Sotuv bo'limi boshlig'i",
-- yangi huquqlar (leads.receive — avtomatik lid oladi, students.create — o'quvchi
-- yaratish va guruhga yozish) va lid taqsimlash sozlamasi.

CREATE TABLE crm_settings (
    tenant_id    uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    -- round_robin: yangi lid navbatdagi operatorga; pool: umumiy hovuz, operator o'zi oladi
    distribution text NOT NULL DEFAULT 'round_robin' CHECK (distribution IN ('round_robin', 'pool')),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE crm_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_settings
    USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant());

UPDATE roles r
SET key = 'operator', name = CASE WHEN t.default_locale = 'ru' THEN 'Оператор' ELSE 'Operator' END
FROM tenants t
WHERE r.tenant_id = t.id AND r.is_system AND r.key = 'sales';

INSERT INTO role_permissions (tenant_id, role_id, permission)
SELECT r.tenant_id, r.id, p
FROM roles r CROSS JOIN unnest(ARRAY['leads.receive', 'students.create']) AS p
WHERE r.is_system AND r.key = 'operator'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (tenant_id, role_id, permission)
SELECT r.tenant_id, r.id, 'students.create' FROM roles r WHERE r.is_system AND r.key = 'admin'
ON CONFLICT DO NOTHING;

INSERT INTO roles (tenant_id, key, name, is_system)
SELECT t.id, 'sales_head',
       CASE WHEN t.default_locale = 'ru' THEN 'Руководитель отдела продаж' ELSE 'Sotuv bo''limi boshlig''i' END, true
FROM tenants t
ON CONFLICT (tenant_id, key) DO NOTHING;

INSERT INTO role_permissions (tenant_id, role_id, permission)
SELECT r.tenant_id, r.id, p
FROM roles r CROSS JOIN unnest(ARRAY[
    'leads.read', 'leads.read_all', 'leads.write', 'students.read', 'students.create',
    'groups.read', 'groups.read_all', 'reports.view', 'messages.send', 'users.read']) AS p
WHERE r.is_system AND r.key = 'sales_head'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM roles WHERE is_system AND key = 'sales_head';
DELETE FROM role_permissions WHERE permission IN ('leads.receive', 'students.create');
UPDATE roles r
SET key = 'sales', name = CASE WHEN t.default_locale = 'ru' THEN 'Менеджер по продажам' ELSE 'Sotuv menejeri' END
FROM tenants t
WHERE r.tenant_id = t.id AND r.is_system AND r.key = 'operator';
DROP TABLE IF EXISTS crm_settings;
