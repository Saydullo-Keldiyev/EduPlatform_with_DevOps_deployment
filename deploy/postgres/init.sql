-- Ilova rollari (faqat dev). Prod'da DevOps shu rollarni kuchli parollar bilan yaratadi.
--   edu_owner  - migratsiyalar egasi (superuser, faqat migratsiya uchun)
--   edu_app    - API: RLS ga bo'ysunadi, faqat joriy markaz qatorlarini ko'radi
--   edu_worker - fon worker: outbox'ni barcha markazlar bo'yicha o'qiydi (BYPASSRLS)
CREATE ROLE edu_app LOGIN PASSWORD 'edu_app_dev' NOSUPERUSER NOBYPASSRLS;
CREATE ROLE edu_worker LOGIN PASSWORD 'edu_worker_dev' NOSUPERUSER BYPASSRLS;

-- Testlar uchun alohida baza: dev worker test markazlariga tegmasin (scripts/test.sh migratsiya qiladi).
CREATE DATABASE eduplatform_test OWNER edu_owner;
