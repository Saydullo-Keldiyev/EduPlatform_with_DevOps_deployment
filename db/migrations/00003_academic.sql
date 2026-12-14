-- +goose Up
-- O'quv jarayoni: xonalar, kurslar, guruhlar, dars jadvali, o'quvchilar,
-- guruhga a'zolik (yozish/muzlatish/ko'chirish), darslar va davomat.
-- Sanalar va vaqtlar markazning mahalliy vaqtida (tenants.timezone).
-- Pul summalari — so'mda, butun son (bigint).

CREATE TABLE rooms (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    branch_id  uuid NOT NULL,
    name       text NOT NULL,
    capacity   int CHECK (capacity > 0),
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, branch_id, name),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

CREATE TABLE courses (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name                text NOT NULL,
    description         text,
    monthly_price       bigint NOT NULL DEFAULT 0 CHECK (monthly_price >= 0),
    duration_months     int CHECK (duration_months > 0),
    lesson_duration_min int NOT NULL DEFAULT 90 CHECK (lesson_duration_min BETWEEN 15 AND 600),
    is_active           boolean NOT NULL DEFAULT true,
    created_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, name)
);

CREATE TABLE groups (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    branch_id     uuid NOT NULL,
    course_id     uuid NOT NULL,
    teacher_id    uuid,
    room_id       uuid,
    name          text NOT NULL,
    status        text NOT NULL DEFAULT 'forming' CHECK (status IN ('forming', 'active', 'finished', 'archived')),
    start_date    date NOT NULL,
    end_date      date CHECK (end_date IS NULL OR end_date >= start_date),
    capacity      int CHECK (capacity > 0),
    monthly_price bigint CHECK (monthly_price >= 0), -- NULL = kurs narxi
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, name),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, course_id) REFERENCES courses (tenant_id, id),
    FOREIGN KEY (tenant_id, teacher_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (teacher_id),
    FOREIGN KEY (tenant_id, room_id) REFERENCES rooms (tenant_id, id) ON DELETE SET NULL (room_id)
);
CREATE INDEX groups_teacher_idx ON groups (tenant_id, teacher_id);

-- Haftalik jadval: weekday 1 = dushanba ... 7 = yakshanba (ISO).
CREATE TABLE group_schedules (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL,
    group_id   uuid NOT NULL,
    weekday    smallint NOT NULL CHECK (weekday BETWEEN 1 AND 7),
    start_time time NOT NULL,
    end_time   time NOT NULL CHECK (end_time > start_time),
    room_id    uuid,
    FOREIGN KEY (tenant_id, group_id) REFERENCES groups (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, room_id) REFERENCES rooms (tenant_id, id) ON DELETE SET NULL (room_id)
);
CREATE INDEX group_schedules_group_idx ON group_schedules (tenant_id, group_id);
CREATE INDEX group_schedules_weekday_idx ON group_schedules (tenant_id, weekday);

CREATE TABLE students (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    branch_id    uuid,
    full_name    text NOT NULL,
    phone        text CHECK (phone ~ '^\+[0-9]{9,15}$'),
    parent_name  text,
    parent_phone text CHECK (parent_phone ~ '^\+[0-9]{9,15}$'),
    birth_date   date,
    lead_id      uuid,
    status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    comment      text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (phone IS NOT NULL OR parent_phone IS NOT NULL),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id) ON DELETE SET NULL (branch_id),
    FOREIGN KEY (tenant_id, lead_id) REFERENCES leads (tenant_id, id) ON DELETE SET NULL (lead_id)
);
CREATE INDEX students_phone_idx ON students (tenant_id, phone);
CREATE INDEX students_parent_phone_idx ON students (tenant_id, parent_phone);
CREATE UNIQUE INDEX students_lead_uniq ON students (tenant_id, lead_id) WHERE lead_id IS NOT NULL;

-- Guruhga a'zolik. Bir o'quvchi bir guruhda bir vaqtda faqat bitta faol a'zolikka ega.
-- Muzlatish: frozen_from..frozen_until oralig'ida o'quvchi darsda hisobga olinmaydi.
CREATE TABLE enrollments (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id        uuid NOT NULL,
    group_id         uuid NOT NULL,
    student_id       uuid NOT NULL,
    status           text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'frozen', 'left', 'transferred', 'completed')),
    joined_at        date NOT NULL,
    left_at          date CHECK (left_at IS NULL OR left_at >= joined_at),
    leave_reason     text,
    frozen_from      date,
    frozen_until     date CHECK (frozen_until IS NULL OR frozen_until >= frozen_from),
    monthly_price    bigint CHECK (monthly_price >= 0), -- NULL = guruh/kurs narxi
    transferred_from uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, group_id) REFERENCES groups (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, student_id) REFERENCES students (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, transferred_from) REFERENCES enrollments (tenant_id, id) ON DELETE SET NULL (transferred_from)
);
CREATE UNIQUE INDEX enrollments_one_open_idx ON enrollments (group_id, student_id) WHERE status IN ('active', 'frozen');
CREATE INDEX enrollments_student_idx ON enrollments (tenant_id, student_id);

-- O'tilgan (yoki bekor qilingan) dars. Jadvaldan kelib chiqadigan darslar
-- davomat belgilanganda yaratiladi.
CREATE TABLE lessons (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL,
    group_id   uuid NOT NULL,
    lesson_date date NOT NULL,
    start_time time NOT NULL,
    end_time   time NOT NULL CHECK (end_time > start_time),
    teacher_id uuid,
    status     text NOT NULL DEFAULT 'held' CHECK (status IN ('held', 'cancelled')),
    topic      text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (group_id, lesson_date, start_time),
    FOREIGN KEY (tenant_id, group_id) REFERENCES groups (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, teacher_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (teacher_id)
);

-- Davomat va dars bahosi (0..100, ixtiyoriy).
CREATE TABLE attendance (
    tenant_id  uuid NOT NULL,
    lesson_id  uuid NOT NULL,
    student_id uuid NOT NULL,
    status     text NOT NULL CHECK (status IN ('present', 'absent', 'late', 'excused')),
    score      smallint CHECK (score BETWEEN 0 AND 100),
    comment    text,
    marked_by  uuid,
    marked_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (lesson_id, student_id),
    FOREIGN KEY (tenant_id, lesson_id) REFERENCES lessons (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, student_id) REFERENCES students (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX attendance_student_idx ON attendance (tenant_id, student_id, marked_at DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['rooms','courses','groups','group_schedules','students','enrollments','lessons','attendance'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Yangi huquq: barcha guruhlarni ko'rish (o'qituvchi faqat o'z guruhlarini ko'radi).
INSERT INTO role_permissions (tenant_id, role_id, permission)
SELECT r.tenant_id, r.id, 'groups.read_all' FROM roles r WHERE r.is_system AND r.key IN ('admin', 'cashier', 'sales')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'groups.read_all';
DROP TABLE IF EXISTS attendance, lessons, enrollments, students, group_schedules, groups, courses, rooms;
