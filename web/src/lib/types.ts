// API javoblari turlari (Go backend JSON'iga mos).

export type UUID = string;

export type User = {
  id: UUID;
  phone: string;
  email: string | null;
  full_name: string;
  locale: "uz" | "ru";
  is_active: boolean;
  last_login_at: string | null;
  roles?: string[];
};

export type Me = {
  user: User;
  roles: { key: string; name: string; branch_id: UUID | null }[];
  permissions: string[];
  tenant: { id: UUID; slug: string; name: string; default_locale: "uz" | "ru"; timezone: string };
  subscription: Subscription | null;
};

// Platforma obunasi
export type Feature = "telegram" | "sms" | "automation" | "online_payments";
export type Subscription = {
  plan_id: UUID; plan_key: string; plan_name: string; plan_price: number;
  state: "trial" | "active" | "grace" | "suspended"; is_trial: boolean; paid_until: string;
  days_left: number; grace_left: number; features: Feature[];
  max_students: number | null; max_branches: number | null; suspended_reason: "unpaid" | "manual" | null;
};
export type SubscriptionPayment = {
  id: UUID; plan_id: UUID; plan_name: string; amount: number; months: number; method: "bank" | "cash" | "card" | "other";
  paid_on: string; period_from: string; period_to: string; note: string | null; cancelled_at: string | null;
  created_at: string; created_by_name?: string | null;
};
export type TenantSubscription = Subscription & { students: number; support: string; payments: SubscriptionPayment[] };

export type Role = {
  id: UUID; key: string; name: string; is_system: boolean; permissions: string[]; user_count: number;
};

export type Branch = { id: UUID; name: string; address: string | null; is_active: boolean };

// CRM
export type Stage = {
  id: UUID; key: string | null; name: string; kind: "open" | "won" | "lost"; position: number; color: string;
  is_active: boolean; lead_count: number;
};

export type Lead = {
  id: UUID; branch_id: UUID | null; full_name: string; phone: string; email: string | null;
  source: string; source_detail: string | null; stage_id: UUID; assigned_to: UUID | null; assigned_at: string | null;
  course_interest: string | null; comment: string | null; trial_at: string | null; lost_reason: string | null;
  first_response_at: string | null; stage_changed_at: string; converted_at: string | null; created_at: string;
  assignee_name?: string | null; stage_name?: string; stage_kind?: string;
};

export type Activity = {
  id: number; lead_id: UUID; actor_id: UUID | null; type: string; body: string | null; data: unknown;
  created_at: string; actor_name: string | null;
};

export type Task = {
  id: UUID; lead_id: UUID | null; assignee_id: UUID; kind: string; title: string; due_at: string;
  status: "open" | "done" | "cancelled"; done_at: string | null; lead_name?: string | null; lead_phone?: string | null;
  student_id?: UUID | null; student_name?: string | null;
};

export type LeadDetail = { lead: Lead; activities: Activity[]; tasks: Task[] };

// O'quv jarayoni
export type Room = { id: UUID; branch_id: UUID; name: string; capacity: number | null; is_active: boolean };
export type Course = {
  id: UUID; name: string; description: string | null; monthly_price: number; duration_months: number | null;
  lesson_duration_min: number; is_active: boolean;
};
export type Slot = { weekday: number; start_time: string; end_time: string; room_id: UUID | null };

export type Group = {
  id: UUID; branch_id: UUID; course_id: UUID; teacher_id: UUID | null; room_id: UUID | null; name: string;
  status: "forming" | "active" | "finished" | "archived"; start_date: string; end_date: string | null;
  capacity: number | null; monthly_price: number | null; course_name: string; effective_price: number;
  teacher_name: string | null; room_name: string | null; student_count: number;
};

export type Enrollment = {
  id: UUID; group_id: UUID; student_id: UUID; status: "active" | "frozen" | "left" | "transferred" | "completed";
  joined_at: string; left_at: string | null; leave_reason: string | null; frozen_from: string | null;
  frozen_until: string | null; monthly_price: number | null;
  student_name?: string; student_phone?: string | null; parent_phone?: string | null;
  group_name?: string; course_name?: string;
};

export type GroupDetail = Group & { schedule: Slot[]; students: Enrollment[] };

export type Student = {
  id: UUID; branch_id: UUID | null; full_name: string; phone: string | null; parent_name: string | null;
  parent_phone: string | null; birth_date: string | null; lead_id: UUID | null; status: "active" | "inactive";
  comment: string | null; created_at: string;
};
export type StudentDetail = Student & { enrollments: Enrollment[] };

export type LessonEntry = {
  date: string; start_time: string; end_time: string; status: "planned" | "held" | "cancelled";
  topic: string | null; lesson_id: UUID | null; present: number; absent: number;
};

export type AttendanceRow = {
  student_id: UUID; full_name: string; phone: string | null; parent_phone: string | null;
  status: "present" | "absent" | "late" | "excused" | null; score: number | null; comment: string | null;
};

export type AttendanceSheet = {
  date: string; start_time: string; end_time: string;
  lesson: { id: UUID; status: "held" | "cancelled"; topic: string | null } | null;
  items: AttendanceRow[];
};

export type StudentAttendance = {
  status: string; score: number | null; comment: string | null; lesson_date: string; start_time: unknown;
  topic: string | null; group_id: UUID; group_name: string;
};

export type Conflict = { group_id: UUID; group_name: string; weekday: number; start_time: string; end_time: string; room: boolean; teacher: boolean };

// Moliya
export type Invoice = {
  id: UUID; number: number; student_id: UUID; enrollment_id: UUID; group_id: UUID; period: string;
  kind: "monthly" | "first_month"; lessons_total: number; lessons_billed: number; base_amount: number;
  amount: number; paid_amount: number; status: "open" | "paid" | "cancelled"; issued_on: string; due_date: string;
  adjustment_reason: string | null; student_name?: string; group_name?: string;
};

export type Payment = {
  id: UUID; number: number; student_id: UUID; amount: number; method: string; status: "completed" | "cancelled";
  paid_at: string; comment: string | null; cancel_reason: string | null; student_name?: string; received_by_name?: string | null;
};

export type StudentFinance = { debt: number; overdue: number; credit: number; invoices: Invoice[]; payments: Payment[] };

export type Debtor = {
  student_id: UUID; full_name: string; phone: string | null; parent_phone: string | null; overdue_amount: number;
  invoice_count: number; oldest_due_date: string; groups: string;
};

export type Expense = { id: UUID; category: string; amount: number; spent_on: string; comment: string | null };

export type CashReport = {
  from: string; to: string; income: { method: string; count: number; total: number }[];
  expenses: { category: string; count: number; total: number }[]; total_in: number; total_out: number; net: number; cash_in_hand: number;
};

export type FinanceSettings = { billing_day: number; due_day: number; first_invoice_due_days: number; round_to: number };
export type ClickConfig = { service_id: number; merchant_id: number; merchant_user_id: number; is_active: boolean; has_secret: boolean };

// Avtomatlashtirish
export type Notification = {
  id: number; kind: string; title: string; body: string | null; lead_id: UUID | null; student_id: UUID | null;
  task_id: UUID | null; read_at: string | null; created_at: string;
};
export type NotificationList = { items: Notification[]; unread: number; telegram_chats: number; bot: string };
export type RuleState = { key: string; enabled: boolean; params: Record<string, number>; limits: Record<string, [number, number]> };
export type AutomationSettings = { work_days: number[]; work_start: string; work_end: string; rules: RuleState[] };
