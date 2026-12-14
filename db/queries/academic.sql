-- O'qituvchi doirasi: sqlc.narg(teacher) berilsa — faqat shu o'qituvchining guruhlari.

-- Xonalar ----------------------------------------------------------------------

-- name: CreateRoom :one
INSERT INTO rooms (tenant_id, branch_id, name, capacity) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: ListRooms :many
SELECT * FROM rooms ORDER BY is_active DESC, name;

-- name: GetRoom :one
SELECT * FROM rooms WHERE id = $1;

-- name: UpdateRoom :one
UPDATE rooms SET name = $2, capacity = $3, is_active = $4 WHERE id = $1 RETURNING *;

-- Kurslar ----------------------------------------------------------------------

-- name: CreateCourse :one
INSERT INTO courses (tenant_id, name, description, monthly_price, duration_months, lesson_duration_min)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListCourses :many
SELECT * FROM courses ORDER BY is_active DESC, name;

-- name: GetCourse :one
SELECT * FROM courses WHERE id = $1;

-- name: UpdateCourse :one
UPDATE courses
SET name = $2, description = $3, monthly_price = $4, duration_months = $5, lesson_duration_min = $6, is_active = $7
WHERE id = $1
RETURNING *;

-- Guruhlar ---------------------------------------------------------------------

-- name: CreateGroup :one
INSERT INTO groups (tenant_id, branch_id, course_id, teacher_id, room_id, name, status, start_date, end_date, capacity, monthly_price)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetGroupForUpdate :one
SELECT * FROM groups WHERE id = $1 FOR UPDATE;

-- name: GetGroupView :one
SELECT g.*, c.name AS course_name, coalesce(g.monthly_price, c.monthly_price)::bigint AS effective_price,
       u.full_name AS teacher_name, r.name AS room_name,
       (SELECT count(*) FROM enrollments e WHERE e.group_id = g.id AND e.status IN ('active', 'frozen'))::int AS student_count
FROM groups g
JOIN courses c ON c.id = g.course_id
LEFT JOIN users u ON u.id = g.teacher_id
LEFT JOIN rooms r ON r.id = g.room_id
WHERE g.id = $1;

-- name: ListGroups :many
SELECT g.*, c.name AS course_name, coalesce(g.monthly_price, c.monthly_price)::bigint AS effective_price,
       u.full_name AS teacher_name, r.name AS room_name,
       (SELECT count(*) FROM enrollments e WHERE e.group_id = g.id AND e.status IN ('active', 'frozen'))::int AS student_count
FROM groups g
JOIN courses c ON c.id = g.course_id
LEFT JOIN users u ON u.id = g.teacher_id
LEFT JOIN rooms r ON r.id = g.room_id
WHERE (sqlc.narg(teacher)::uuid IS NULL OR g.teacher_id = sqlc.narg(teacher))
  AND (sqlc.narg(status)::text IS NULL OR g.status = sqlc.narg(status))
  AND (sqlc.narg(course_id)::uuid IS NULL OR g.course_id = sqlc.narg(course_id))
  AND (sqlc.narg(branch_id)::uuid IS NULL OR g.branch_id = sqlc.narg(branch_id))
ORDER BY g.status = 'archived', g.start_date DESC, g.name
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: UpdateGroup :one
UPDATE groups
SET name = $2, teacher_id = $3, room_id = $4, status = $5, start_date = $6, end_date = $7,
    capacity = $8, monthly_price = $9, updated_at = now()
WHERE id = $1
RETURNING *;

-- Jadval -----------------------------------------------------------------------

-- Jadval o'zgartirishlari ketma-ket bajariladi (to'qnashuv tekshiruvi poygasiz).
-- name: LockSchedule :exec
SELECT pg_advisory_xact_lock(hashtext('schedule:' || app_current_tenant()::text));

-- name: DeleteGroupSchedules :exec
DELETE FROM group_schedules WHERE group_id = $1;

-- name: InsertGroupSchedule :one
INSERT INTO group_schedules (tenant_id, group_id, weekday, start_time, end_time, room_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListGroupSchedules :many
SELECT * FROM group_schedules WHERE group_id = $1 ORDER BY weekday, start_time;

-- Bir vaqtda bir xonada yoki bir o'qituvchida boshqa faol guruh darsi bormi.
-- name: FindScheduleConflicts :many
SELECT g.id AS group_id, g.name AS group_name, s.weekday, s.start_time, s.end_time,
       (sqlc.narg(room_id)::uuid IS NOT NULL AND coalesce(s.room_id, g.room_id) = sqlc.narg(room_id))::bool AS room_conflict,
       (sqlc.narg(teacher_id)::uuid IS NOT NULL AND g.teacher_id = sqlc.narg(teacher_id))::bool AS teacher_conflict
FROM group_schedules s
JOIN groups g ON g.id = s.group_id
WHERE g.id <> sqlc.arg(group_id)
  AND g.status IN ('forming', 'active')
  AND s.weekday = sqlc.arg(weekday)
  AND s.start_time < sqlc.arg(end_time)::time
  AND sqlc.arg(start_time)::time < s.end_time
  AND g.start_date <= coalesce(sqlc.narg(end_date)::date, 'infinity'::date)
  AND sqlc.arg(start_date)::date <= coalesce(g.end_date, 'infinity'::date)
  AND ((sqlc.narg(room_id)::uuid IS NOT NULL AND coalesce(s.room_id, g.room_id) = sqlc.narg(room_id))
       OR (sqlc.narg(teacher_id)::uuid IS NOT NULL AND g.teacher_id = sqlc.narg(teacher_id)));

-- O'quvchilar ------------------------------------------------------------------

-- name: CreateStudent :one
INSERT INTO students (tenant_id, branch_id, full_name, phone, parent_name, parent_phone, birth_date, lead_id, comment)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetStudent :one
SELECT * FROM students WHERE id = $1;

-- name: GetStudentByLead :one
SELECT * FROM students WHERE lead_id = $1;

-- name: UpdateStudent :one
UPDATE students
SET full_name = $2, phone = $3, parent_name = $4, parent_phone = $5, birth_date = $6,
    branch_id = $7, status = $8, comment = $9, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: ListStudents :many
SELECT s.*
FROM students s
WHERE (sqlc.narg(teacher)::uuid IS NULL OR EXISTS (
          SELECT 1 FROM enrollments e JOIN groups g ON g.id = e.group_id
          WHERE e.student_id = s.id AND e.status IN ('active', 'frozen') AND g.teacher_id = sqlc.narg(teacher)))
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
          SELECT 1 FROM enrollments e
          WHERE e.student_id = s.id AND e.group_id = sqlc.narg(group_id) AND e.status IN ('active', 'frozen')))
  AND (sqlc.narg(status)::text IS NULL OR s.status = sqlc.narg(status))
  AND (sqlc.narg(q)::text IS NULL
       OR s.full_name ILIKE '%' || sqlc.narg(q) || '%'
       OR s.phone LIKE '%' || sqlc.narg(q) || '%'
       OR s.parent_phone LIKE '%' || sqlc.narg(q) || '%')
ORDER BY s.full_name
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: StudentVisibleToTeacher :one
SELECT EXISTS (
    SELECT 1 FROM enrollments e JOIN groups g ON g.id = e.group_id
    WHERE e.student_id = $1 AND g.teacher_id = $2 AND e.status IN ('active', 'frozen')
);

-- A'zolik ----------------------------------------------------------------------

-- name: CreateEnrollment :one
INSERT INTO enrollments (tenant_id, group_id, student_id, joined_at, monthly_price, transferred_from)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetEnrollmentForUpdate :one
SELECT * FROM enrollments WHERE id = $1 FOR UPDATE;

-- name: CountOpenEnrollments :one
SELECT count(*)::int FROM enrollments WHERE group_id = $1 AND status IN ('active', 'frozen');

-- name: ListGroupEnrollments :many
SELECT e.*, s.full_name AS student_name, s.phone AS student_phone, s.parent_phone
FROM enrollments e
JOIN students s ON s.id = e.student_id
WHERE e.group_id = $1 AND (sqlc.arg(include_closed)::bool OR e.status IN ('active', 'frozen'))
ORDER BY s.full_name;

-- name: ListStudentEnrollments :many
SELECT e.*, g.name AS group_name, c.name AS course_name
FROM enrollments e
JOIN groups g ON g.id = e.group_id
JOIN courses c ON c.id = g.course_id
WHERE e.student_id = $1
ORDER BY e.joined_at DESC;

-- name: FreezeEnrollment :one
UPDATE enrollments SET status = 'frozen', frozen_from = $2, frozen_until = $3 WHERE id = $1 RETURNING *;

-- name: UnfreezeEnrollment :one
UPDATE enrollments SET status = 'active', frozen_from = NULL, frozen_until = NULL WHERE id = $1 RETURNING *;

-- name: CloseEnrollment :one
UPDATE enrollments SET status = $2, left_at = $3, leave_reason = $4 WHERE id = $1 RETURNING *;

-- Darslar va davomat -----------------------------------------------------------

-- name: UpsertLesson :one
INSERT INTO lessons (tenant_id, group_id, lesson_date, start_time, end_time, teacher_id, status, topic)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (group_id, lesson_date, start_time) DO UPDATE
    SET end_time = EXCLUDED.end_time, teacher_id = EXCLUDED.teacher_id, status = EXCLUDED.status,
        topic = EXCLUDED.topic, updated_at = now()
RETURNING *;

-- name: GetLesson :one
SELECT * FROM lessons WHERE group_id = $1 AND lesson_date = $2 AND start_time = $3;

-- name: ListLessons :many
SELECT l.*,
       count(a.*) FILTER (WHERE a.status IN ('present', 'late'))::int AS present_count,
       count(a.*) FILTER (WHERE a.status = 'absent')::int AS absent_count
FROM lessons l
LEFT JOIN attendance a ON a.lesson_id = l.id
WHERE l.group_id = $1 AND l.lesson_date >= sqlc.arg(from_date) AND l.lesson_date < sqlc.arg(to_date)
GROUP BY l.id
ORDER BY l.lesson_date, l.start_time;

-- Shu kuni guruhda hisobga olinadigan o'quvchilar (yozilgan, chiqmagan, muzlatilmagan).
-- name: RosterOnDate :many
SELECT e.student_id, s.full_name, s.phone, s.parent_phone
FROM enrollments e
JOIN students s ON s.id = e.student_id
WHERE e.group_id = sqlc.arg(group_id)
  AND e.joined_at <= sqlc.arg(on_date)::date
  AND (e.left_at IS NULL OR e.left_at > sqlc.arg(on_date)::date)
  AND e.status IN ('active', 'frozen', 'left', 'transferred', 'completed')
  AND NOT (e.frozen_from IS NOT NULL AND e.frozen_from <= sqlc.arg(on_date)::date
           AND sqlc.arg(on_date)::date <= coalesce(e.frozen_until, 'infinity'::date))
ORDER BY s.full_name;

-- name: ListLessonAttendance :many
SELECT * FROM attendance WHERE lesson_id = $1;

-- name: UpsertAttendance :exec
INSERT INTO attendance (tenant_id, lesson_id, student_id, status, score, comment, marked_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (lesson_id, student_id) DO UPDATE
    SET status = EXCLUDED.status, score = EXCLUDED.score, comment = EXCLUDED.comment,
        marked_by = EXCLUDED.marked_by, marked_at = now();

-- name: StudentAttendance :many
SELECT a.status, a.score, a.comment, l.lesson_date, l.start_time, l.topic, g.id AS group_id, g.name AS group_name
FROM attendance a
JOIN lessons l ON l.id = a.lesson_id
JOIN groups g ON g.id = l.group_id
WHERE a.student_id = $1 AND l.lesson_date >= sqlc.arg(from_date) AND l.lesson_date < sqlc.arg(to_date)
ORDER BY l.lesson_date DESC, l.start_time DESC;
