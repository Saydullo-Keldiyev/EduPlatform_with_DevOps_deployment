# EduPlatform (ishchi nom)

O'quv markazlari uchun multi-tenant SaaS: lid → o'quvchi → to'lov jarayonini avtomatlashtirish.
To'liq talablar — loyiha hujjatida («O'quv markazlari uchun avtomatlashtirilgan platforma — Loyiha hujjati»).

## Holat

**Bosqich 1 — poydevor (tayyor):**

- Go modular monolith (`chi`, `pgx v5`, `sqlc`, `goose`), Redis sessiyalar
- Multi-tenancy: subdomen → markaz, PostgreSQL **RLS** (`app.tenant_id`), `FORCE ROW LEVEL SECURITY`
- 3 ta DB roli: `edu_owner` (migratsiya), `edu_app` (API, RLS ostida), `edu_worker` (outbox, BYPASSRLS)
- Auth: argon2id, Redis sessiya (token xeshi saqlanadi), login rate-limit, cookie + Bearer
- RBAC: tizim rollari (egasi, administrator, sotuv, o'qituvchi, kassir), `modul.amal` huquqlari
- Outbox pattern + relay worker (SKIP LOCKED, qayta urinish, backoff)
- Audit log, i18n xatolar (uz/ru), SuperAdmin: markazni onboarding qilish

**Bosqich 2 — CRM / lidlar (tayyor):**

- Sozlanadigan voronka (Yangi → Aloqa → Sinov dars → Shartnoma → O'quvchi / Rad etildi), har markazga avtomatik
- Lid manbalari: qo'lda, sayt formasi (ommaviy API, CORS, honeypot, IP limit), Telegram, Instagram va b.
- Avtomatik biriktirish: navbatdagi "sales" menejeriga (round-robin, advisory lock) + 15 daqiqalik qo'ng'iroq vazifasi
- Dublikat: takroriy murojaat yangi lid ochmaydi — mavjud lidga yoziladi va menejerga yana vazifa; qo'lda kiritilsa 409
- Ko'rinish: `leads.read` — faqat o'ziga biriktirilganlar, `leads.read_all` — hammasi va qayta biriktirish
- Lid tarixi (timeline), vazifalar, birinchi javob vaqti, manbalar bo'yicha konversiya hisoboti
- Eventlar: `lead.created`, `lead.assigned`, `lead.stage_changed`, `lead.repeat_inquiry`

**Bosqich 3 — O'quv jarayoni (tayyor):**

- Xonalar, kurslar (oylik narx), guruhlar (o'qituvchi, xona, sanalar, sig'im, guruh narxi)
- Haftalik jadval va **to'qnashuv tekshiruvi**: xona yoki o'qituvchi shu vaqtda boshqa faol guruhda bandmi (409 + qaysi guruh)
- O'quvchilar (o'z telefoni yoki ota-ona telefoni), **liddan o'quvchiga** o'tkazish — lid avtomatik "O'quvchi bo'ldi" ga o'tadi
- Guruhga yozish (sig'im, takroriy yozish), muzlatish, ko'chirish (shaxsiy narx saqlanadi), chiqarish (sabab bilan)
- Davomat va dars bahosi (0–100): jadvaldan dars vaqti avtomatik, kalendar (rejadagi + o'tilgan darslar), o'quvchi tarixi
- O'qituvchi faqat o'z guruhlari va o'quvchilarini ko'radi (`groups.read_all` — hammasi)
- Eventlar: `student.created`, `enrollment.created/frozen/left`, `attendance.absent` (ota-onaga xabar uchun)

**Bosqich 4 — Moliya (tayyor):**

- Oylik fiks narx (shaxsiy → guruh → kurs narxi). Har oyning **5-sanasida** barcha o'quvchilarga hisob-faktura, to'lov muddati **10-sana**, keyin qarzdor
- Proporsional hisob: `narx × o'quvchi darslari / oydagi jami darslar` (jadval bo'yicha; muzlatish, qo'shilish/chiqish sanasi hisobga olinadi), 1000 so'mga yaxlitlanadi
- Oy o'rtasida (5-sanadan keyin) qo'shilgan o'quvchiga hisob-faktura **darhol** (qolgan darslar bo'yicha, muddat 5 kun), keyingi oydan — hamma bilan
- To'lovlar: naqd, karta, o'tkazma — avval tanlangan, keyin eng eski hisob-fakturaga; ortiqchasi balansda qolib keyingi oyga yoziladi
- Egasi: summani tuzatish (chegirma, sabab majburiy), hisob-fakturani yoki xato to'lovni bekor qilish (`invoices.adjust`)
- Qarzdorlar, o'quvchi balansi, xarajatlar, kassa hisoboti
- **Click** (Prepare/Complete): markaz o'z merchant kalitini ulaydi (AES-GCM bilan shifrlanadi), to'lov havolasi, imzo tekshiruvi, takroriy so'rovlar idempotent, jurnal
- Worker har 10 daqiqada: oylik hisob-fakturalar va muddati o'tganlar (`invoice.overdue`); `enrollment.created` — birinchi oy hisobi
- Eventlar: `invoice.issued`, `invoice.overdue`, `payment.received`, `payment.cancelled`
- Sozlamalar (`PUT /finance/settings`): billing_day, due_day, birinchi hisob muddati, yaxlitlash

**Bosqich 5 — Web panel (tayyor):** `web/` — Next.js 15 (App Router, TypeScript, Tailwind 4), uz/ru

- Bitta ilova, rolga qarab ikki panel: **admin** (egasi, administrator, operator, kassir) va **o'qituvchi** (telefon uchun)
- Admin: bosh sahifa, lidlar voronkasi (sudrab o'tkazish, lid kartasi: qo'ng'iroq/izoh, bosqich, mas'ul, sinov dars, o'quvchiga aylantirish), vazifalar,
  o'quvchilar (o'zi kelgan yoki liddan; guruhlar, to'lovlar, davomat), guruhlar (jadval, to'qnashuv, kalendar, davomat), kurslar va xonalar,
  moliya (hisob-fakturalar, qarzdorlar, to'lovlar, xarajatlar, kassa, sozlamalar, Click), xodimlar
- O'qituvchi: bugungi darslar → bir bosishda davomat (katta tugmalar, baho), guruhlar, kalendar, o'quvchilar
- Menyu va tugmalar huquqlarga qarab ko'rinadi; haqiqiy tekshiruv API'da
- Dev'da `/api/v1/*` Next proksi orqali Go API'ga ketadi (cookie bir domenda); markaz subdomendan: `demo.localhost:3100`

**Bosqich 6 — Rollar va operatorlar (tayyor):**

- Tizim rollari: Markaz egasi, Administrator, **Sotuv bo'limi boshlig'i**, **Operator** (avvalgi "Sotuv menejeri"), O'qituvchi, Kassir
- Lid taqsimlash (markaz sozlamasi): **navbat bilan** (standart) yoki **umumiy hovuz** — operator "Olaman" bosadi, ikkitasi bir vaqtda bossa faqat bittasi oladi
- Avtomatik lid faqat `leads.receive` huquqi berilgan faol xodimlarga (egasiga emas)
- Rollar sahifasi: maxsus rol yaratish, huquqlar jadvali (modullar bo'yicha); egasi roli himoyalangan
- Xodimni tahrirlash: rollar, til, parolni tiklash, faolsizlantirish — ishdan ketgan operatorning ochiq lidlari avtomatik qayta taqsimlanadi
- Himoya: o'zida yo'q huquqni berib bo'lmaydi, oxirgi egasini o'chirib bo'lmaydi, o'zini faolsizlantirib bo'lmaydi
- Xodim qo'shish va rol berish: `users.write` (egasi va administrator). Administrator o'zida bor huquqlar doirasidagi rollarni beradi
  (o'qituvchi, operator, sotuv boshlig'i, administrator), egasi va kassirni faqat egasi qo'shadi; `leads.read_all` bo'lgan xodim operator tayinlay oladi

**Bosqich 7 — Aloqa (tayyor):**

- **Har markazning o'z Telegram boti** (token panelda, shifrlangan). Ota-ona botga kirib telefon raqamini yuboradi → o'quvchi(lar)ga ulanadi
  (raqam o'quvchi yoki ota-ona telefoni bilan solishtiriladi; birovning kontakti qabul qilinmaydi). Botda: davomat, to'lovlar (Click havola), jadval
- **Eskiz.uz SMS** — markaz o'z akkauntini ulaydi
- Avtomatik xabarlar (eventlardan): darsga kelmadi, hisob-faktura chiqdi, to'lov muddati o'tdi, to'lov qabul qilindi; saytdan/reklamadan kelgan lidga SMS
- Shablonlar (uz/ru, o'rinbosarlar bilan), har biri uchun "Telegram" va "Telegram'da bo'lmasa SMS"
- Ommaviy xabarnoma: hammaga / guruhlarga / faqat qarzdorlarga, ixtiyoriy SMS (aka-ukaga bitta SMS)
- Xabarlar navbati va jurnali: qayta urinish, botni bloklagan ota-onaga boshqa yuborilmaydi
- Worker endi ikki ulanishda: markaz ishi RLS ostida (`edu_app`), BYPASSRLS faqat navbatlar uchun

**Bosqich 8 — Avtomatlashtirish (tayyor):**

- Tayyor qoidalar (MVP), har birini markaz yoqadi/o'chiradi va muddatini sozlaydi (Avtomatlashtirish sahifasi, `automation.manage`):
  - **Lid ishlanmadi** — N daqiqa (faqat ish vaqtida) hech kim bog'lanmasa → sotuv boshlig'iga ogohlantirish (standart 15)
  - **Sinov dars eslatmasi** — sinov ertaga bo'lsa, bugun soat H da mijozga SMS (standart 18:00)
  - **Sinovdan keyin qo'ng'iroq** — N soatdan keyin lid hali ochiq bo'lsa → mas'ul operatorga vazifa (standart 24)
  - **Ketish xavfi** — ketma-ket N dars qoldirsa → administratorga vazifa (standart 3)
  - **Qarzdorlik** — muddatdan N kun o'tsa → administratorga qo'ng'iroq vazifasi (standart 3)
- Ish vaqti (kunlar, boshlanish/tugash): kechasi tushgan lid uchun taymer ertalab boshlanadi
- Har qoida bitta holat uchun bir marta ishlaydi (`automation_runs`); worker har daqiqada, RLS ostida
- Xodimlarga bildirishnomalar: panelda qo'ng'iroqcha va xodim markaz botiga raqami bilan ulansa — Telegram'da ham
- Vazifa o'quvchiga ham bog'lanadi (ketish xavfi, qarzdorlik)

**Bosqich 9 — SuperAdmin va obuna (tayyor):**

- **SuperAdmin paneli** — `http://localhost:3100/platform` (subdomensiz, alohida sessiya): ko'rsatkichlar (markazlar holati, MRR,
  shu oy to'lovlari, e'tibor talab qiladiganlar), markazlar ro'yxati (tarif, muddat, o'quvchi/xodim/lid soni, oxirgi kirish),
  yangi markaz qo'shish, markaz sahifasi, tariflar
- **Fiks tariflar** (Start / Standart / Pro): oylik narx, faol o'quvchilar va filiallar limiti, modullar
  (Telegram bot, SMS, avtomatlashtirish, onlayn to'lov). Narx va limitlarni SuperAdmin o'zgartiradi
- Markazga **modul istisnolari** (tarifdan tashqari ochish/yopish), muddatni qo'lda o'zgartirish
- **Yangi markaz — 30 kun bepul sinov**; **obuna to'lovi qo'lda qayd etiladi** (bank/naqd/karta), muddat joriy muddat
  tugaganidan (sinov ham) davom etadi; oxirgi to'lovni bekor qilish mumkin
- Muddat tugagach **7 kun imtiyoz** (panelda ogohlantirish), keyin worker markazni **to'xtatadi**: xodimlar ko'radigan
  to'xtatilgan markaz ekrani, ega obuna va to'lov ma'lumotini ko'radi; to'lov qayd etilsa avtomatik ochiladi
  (qo'lda to'xtatilgan bo'lsa — faqat "Faollashtirish" bilan)
- Markaz panelida "Obuna" sahifasi; tarifda yo'q modullar menyuda yashirin va API'da `403 feature_disabled`;
  o'quvchilar limiti (yangi qo'shish va qayta faollashtirish) — `409 plan_limit`
- **Filiallar**: markaz egasi filial qo'shadi/tahrirlaydi/nofaol qiladi (`branches.manage`); faol filiallar soni
  tarif limitiga kiradi (`409 branch_limit`), oxirgi faol filialni o'chirib bo'lmaydi. Ikki va undan ko'p faol filial
  bo'lsa, guruh va xona formalarida filial tanlanadi
- Markazlar uchun bog'lanish (to'lov rekvizitlari) SuperAdmin panelida tahrirlanadi; bo'sh bo'lsa `.env` dagi
  `PLATFORM_SUPPORT`. SuperAdmin paneli o'zbek va rus tilida

**Bosqich 10 — Instagram/Facebook va sayt lidlari (tayyor):**

- **"Facebook bilan ulash"** (Integratsiyalar sahifasi, `settings.manage`): platformaning bitta Meta ilovasi orqali OAuth,
  markaz sahifalarini tanlaydi; sahifa tokeni shifrlanadi, sahifa leadgen webhook'iga obuna qilinadi, lid formalari olinadi.
  Bitta sahifa faqat bitta markazga ulanadi
- **Webhook** (`/api/v1/meta/webhook`, `X-Hub-Signature-256` tekshiriladi) -> outbox -> worker lidni Graph'dan oladi;
  **zaxira so'rov** har 3 daqiqada (webhook o'tkazib yuborsa ham lid yo'qolmaydi). Har lid bir marta (`meta_leads`)
- Forma javoblari: ism, telefon, email maydonlarga, boshqa savollar izohga; Instagram'dan — `instagram`, qolgani — `facebook`
  manbasi; manba tafsiloti — forma va kampaniya nomi; formaga kurs biriktirish mumkin. Token bekor qilinsa — "qayta ulang"
- **Sayt uchun tayyor forma kodi** (honeypot, UTM teglari `utm_source/medium/campaign` lid manbasiga yoziladi)
- Lokal sinov: `go run ./cmd/devmeta` — soxta Meta (OAuth oynasi, Graph, imzolangan webhook);
  `curl -X POST "http://localhost:8090/dev/lead?name=Ali&phone=901234567&platform=ig"`.
  Haqiqiy ilova uchun `.env`: `META_APP_ID`, `META_APP_SECRET`, `META_VERIFY_TOKEN`; Meta ilovada OAuth redirect
  `https://<BASE_DOMAIN>/api/v1/meta/oauth/callback`, webhook `https://<BASE_DOMAIN>/api/v1/meta/webhook` (Page -> leadgen)

**Keyingi:** Meta App Review (haqiqiy ilova) → Payme/Uzum (markazlar uchun) → obunani onlayn to'lash (Click) →
vizual qoida konstruktori (v2).

## Tuzilma

```
cmd/api       HTTP server
cmd/worker    outbox relay (keyin: avtomatlashtirish, River)
cmd/manage    migratsiya, superadmin, demo ma'lumot
internal/platform   config, db (+dbq — sqlc), tenant, auth, events, audit, httpx, i18n, validate
internal/modules    tenancy (onboarding), iam (kirish, xodimlar, rollar), crm (lidlar, voronka, vazifalar),
                    academic (kurslar, guruhlar, jadval, o'quvchilar, davomat),
                    finance (hisob-faktura, to'lov, qarzdorlar, xarajat, kassa, Click)
db/migrations, db/queries   goose migratsiyalari va sqlc so'rovlari
deploy/       docker-compose (Postgres 17 :5434, Redis 7 :6380)
web/          Next.js panel (admin + o'qituvchi)
```

## Ishga tushirish (lokal)

```bash
cp .env.example .env
docker compose -f deploy/docker-compose.yml up -d
go run ./cmd/manage migrate up
go run ./cmd/manage seed-demo
go run ./cmd/api
go run ./cmd/worker      # alohida terminalda
cd web && npm install && npm run dev -- --port 3100
```

Panel: http://demo.localhost:3100 (egasi, o'qituvchi va sotuv menejeri akkauntlari `.env` dagi `DEV_DEMO_*`).

So'rovlarni sinash (dev rejimda `X-Tenant` sarlavhasi subdomen o'rnini bosadi; brauzerda `http://demo.localhost:8080`):

```bash
curl -s -X POST localhost:8080/api/v1/auth/login -H "X-Tenant: demo" -H "Content-Type: application/json" -d '{"phone":"<DEV_DEMO_OWNER_PHONE>","password":"<DEV_DEMO_OWNER_PASSWORD>"}'
curl -s localhost:8080/api/v1/auth/me -H "X-Tenant: demo" -H "Authorization: Bearer <token>"
```

## API (v1)

| Metod | Yo'l | Huquq |
|---|---|---|
| POST | `/api/v1/auth/login` | — |
| POST | `/api/v1/auth/logout` | kirgan |
| GET | `/api/v1/auth/me` | kirgan |
| GET/POST | `/api/v1/users` | `users.read` / `users.write` |
| GET | `/api/v1/roles`, `/api/v1/branches` | `users.read` |
| GET | `/api/v1/crm/stages` | `leads.read` (bosqichlar + lidlar soni) |
| GET/POST | `/api/v1/crm/leads` | `leads.read` / `leads.write` (filtr: `stage_id`, `assigned_to`, `source`, `q`) |
| GET/PATCH | `/api/v1/crm/leads/{id}` | `leads.read` / `leads.write` |
| POST | `/api/v1/crm/leads/{id}/stage`, `/notes` | `leads.write` |
| POST | `/api/v1/crm/leads/{id}/assign` | `leads.write` + `leads.read_all` |
| GET/POST | `/api/v1/crm/tasks`, POST `/tasks/{id}/complete`, `/cancel` | `leads.read` / `leads.write` |
| GET | `/api/v1/crm/reports/sources?from=&to=` | `reports.view` |
| POST | `/api/v1/public/leads` | — (sayt formasi: `full_name`, `phone`, `course`, `comment`, `form`) |
| GET/POST, PATCH `{id}` | `/api/v1/academic/rooms`, `/courses` | `groups.read` / `groups.write` |
| GET/POST, GET/PATCH `{id}` | `/api/v1/academic/groups` | `groups.read` / `groups.write` |
| PUT | `/api/v1/academic/groups/{id}/schedule` | `groups.write` |
| POST | `/api/v1/academic/groups/{id}/students` | `students.write` |
| GET | `/api/v1/academic/groups/{id}/lessons?from=&to=` | `groups.read` (kalendar) |
| GET/PUT | `/api/v1/academic/groups/{id}/attendance/{YYYY-MM-DD}` | `groups.read` / `attendance.write` |
| GET/POST, GET/PATCH `{id}` | `/api/v1/academic/students` (`lead_id`, `group_id` bilan yaratish mumkin) | `students.read` / `students.write` |
| GET | `/api/v1/academic/students/{id}/attendance` | `students.read` |
| POST | `/api/v1/academic/enrollments/{id}/freeze`, `/unfreeze`, `/leave`, `/transfer` | `students.write` |
| GET/PUT | `/api/v1/finance/settings` | `payments.read` / `settings.manage` |
| GET | `/api/v1/finance/invoices?student_id=&status=&period=&overdue=1` | `payments.read` |
| POST | `/api/v1/finance/invoices/generate` | `invoices.manage` |
| POST | `/api/v1/finance/invoices/{id}/pay` | `payments.write` (to'landi deb belgilash) |
| POST | `/api/v1/finance/invoices/{id}/adjust`, `/cancel` | `invoices.adjust` (egasi) |
| GET | `/api/v1/finance/invoices/{id}/click-link` | `payments.read` |
| GET/POST | `/api/v1/finance/payments`, POST `/payments/{id}/cancel` | `payments.read` / `payments.write` / `invoices.adjust` |
| GET | `/api/v1/finance/students/{id}`, `/debtors` | `payments.read` |
| GET/POST/DELETE | `/api/v1/finance/expenses` | `expenses.manage` |
| GET | `/api/v1/finance/reports/cash?from=&to=` | `reports.view` |
| GET/PUT | `/api/v1/finance/providers/click` | `settings.manage` |
| POST | `/api/v1/pay/click/prepare`, `/complete` | — (Click serveri, imzo bilan) |
| GET | `/api/v1/roles`, `/api/v1/permissions` | `users.read` |
| POST/PATCH/DELETE | `/api/v1/roles[/{id}]` | `roles.manage` |
| PATCH | `/api/v1/users/{id}`, POST `/users/{id}/password` | `users.write` (faqat o'zida bor huquqli rollarni beradi) |
| POST | `/api/v1/crm/leads/{id}/claim` | `leads.receive` (hovuzdan olish) |
| GET/PUT | `/api/v1/crm/settings` | `leads.read` / `settings.manage` |
| GET | `/api/v1/comms/channels` | `messages.send` / `settings.manage` |
| PUT | `/api/v1/comms/channels/telegram`, `/channels/sms`, POST `/channels/sms/test` | `settings.manage` |
| GET/PUT | `/api/v1/comms/templates[/{key}/{locale}]` | `messages.send` / `settings.manage` |
| GET/POST | `/api/v1/comms/broadcasts`, GET `/messages` | `messages.send` |
| GET/PUT | `/api/v1/automation/settings` | `automation.manage` |
| GET, POST `/read` | `/api/v1/notifications` | har bir xodim (faqat o'ziniki) |
| POST | `/api/v1/tg/{secret}` | — (Telegram webhook, prod) |
| POST | `/api/v1/platform/auth/login` | — (SuperAdmin) |
| GET | `/api/v1/platform/stats`, `/platform/tenants[/{id}]`, `/platform/plans` | SuperAdmin |
| PUT/POST | `/api/v1/platform/tenants/{id}/subscription`, `/payments`, `/suspend`, `/activate`; POST `/platform/payments/{id}/cancel` | SuperAdmin |
| POST/PUT | `/api/v1/platform/plans[/{id}]` | SuperAdmin |
| GET | `/api/v1/subscription` | markaz xodimi (to'xtatilgan markazda ham) |
| GET | `/api/v1/branches` | markaz xodimi |
| GET, GET `/meta/connect`, POST `/meta/pages`, DELETE `/meta/pending`, DELETE/POST `/meta/pages/{id}[/sync]`, PUT `/meta/forms/{form_id}` | `/api/v1/integrations` | `settings.manage` |
| GET | `/api/v1/meta/oauth/callback` | — (Meta OAuth qaytishi, state imzolangan) |
| GET/POST | `/api/v1/meta/webhook` | — (Meta; tasdiqlash tokeni / imzo) |
| POST/PATCH | `/api/v1/branches[/{id}]` | `branches.manage` |
| GET/PUT | `/api/v1/platform/settings` | SuperAdmin |
| GET/POST | `/api/v1/platform/tenants` | SuperAdmin |

Xato formati: `{"error":{"code":"...","message":"...","fields":{...}}}` — `message` `Accept-Language` (uz/ru) bo'yicha.

## Ishlab chiqish

## Docker (3-kun amaliyoti)

Go servislar uchun ildizdagi `Dockerfile` multi-stage build ishlatadi: `api`, `worker` va `manage`
binary'lari Go 1.26 Alpine builder'da kompilyatsiya qilinadi, runtime esa distroless image'da
`nonroot` user bilan ishlaydi. `web/Dockerfile` Next.js standalone build'ni Node 22 Alpine image'ida
ishga tushiradi; runner user'i `nextjs`.

Mahalliy build va tekshiruv natijalari (2026-12-22):

| Image | Disk usage | Content size | Runtime user | Tekshiruv |
|---|---:|---:|---|---|
| `eduplatform-api:latest` | 62.1 MB | 15.3 MB | `nonroot:nonroot` | `/healthz` HTTP 200, status `ok` |
| `eduplatform-web:day3` | 351 MB | 87.4 MB | `nextjs` | HTTP 307, `/login` ga yo'naltirdi |

Docker versiyasida `docker images` ikki hajm ko'rsatadi. Web image'ning `DISK USAGE` qiymati
250 MB maqsadidan katta, `CONTENT SIZE` esa kichik; mezon qaysi ustunga tegishli ekanini alohida
qayd qilish kerak. API image ikkala ko'rsatkichda ham 40 MB maqsadidan past.

`deploy/docker-compose.yml` mahalliy Postgres, Redis va API xizmatlarini boshqaradi. Fedora'da
Postgres init SQL bind mount'i uchun `:ro,Z` ishlatiladi. `SECRET_KEY` Compose'ga `.env` orqali
beriladi; `deploy/.env` Git tomonidan ignore qilinishi kerak.

```bash
sqlc generate     # db/queries/*.sql o'zgargandan keyin
scripts/test.sh   # testlar alohida bazada (eduplatform_test): migratsiya + go test ./...
scripts/test.sh ./internal/modules/finance/ -run TestFinanceFlow -v
```

Testlar `TEST_*_DATABASE_URL` (alohida `eduplatform_test` bazasi) bilan ishlaydi, shuning uchun dev worker ishlab tursa
ham ta'sir qilmaydi; skript test bazasi dev bazasi bilan bir xil bo'lsa ishlamaydi. Docker volume avvaldan bor bo'lsa,
bazani bir marta qo'lda yarating: `docker exec eduplatform-postgres-1 psql -U edu_owner -d postgres -c "CREATE DATABASE eduplatform_test OWNER edu_owner"`.

Qoida: markaz ma'lumotiga tegadigan har bir so'rov `db.WithTenant(...)` ichida. Yangi markaz jadvali uchun migratsiyada
`tenant_id` + `ENABLE/FORCE ROW LEVEL SECURITY` + `tenant_isolation` siyosati majburiy.

Prod'dagi `edu_app`/`edu_worker` rollari migratsiyadan oldin DevOps tomonidan yaratiladi (`deploy/postgres/init.sql` — namunasi).
