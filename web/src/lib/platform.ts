// SuperAdmin (platforma jamoasi) paneli uchun turlar va matnlar. Ichki panel — o'zbekcha.
import type { Feature, Subscription, SubscriptionPayment, UUID } from "./types";

export type Plan = {
  id: UUID; key: string; name: string; price: number; max_students: number | null; max_branches: number | null;
  features: Feature[]; is_active: boolean; position: number;
};

export type PlatformTenant = {
  id: UUID; slug: string; name: string; status: string; created_at: string; plan_id: UUID; plan_name: string; plan_price: number;
  is_trial: boolean; paid_until: string; suspended_reason: string | null; students: number; staff: number;
  leads_30d: number; messages_30d: number; last_login_at: string | null;
  state: Subscription["state"]; days_left: number; grace_left: number;
};

export type TenantDetail = {
  tenant: { id: UUID; slug: string; name: string; status: string; default_locale: string; created_at: string };
  subscription: Subscription;
  feature_overrides: Partial<Record<Feature, boolean>>;
  note: string | null;
  usage: PlatformTenant | null;
  payments: SubscriptionPayment[];
};

export type Stats = {
  tenants: number; by_state: Partial<Record<Subscription["state"], number>>; mrr: number; paid_this_month: number;
  trials_ending: number; students: number;
};

// Yorliqlar i18n'da: pl.f.<feature>, pl.st.<state>, pl.m.<method>.
export const FEATURES: Feature[] = ["telegram", "sms", "automation", "online_payments"];

export const STATE_COLOR: Record<Subscription["state"], "blue" | "green" | "amber" | "red"> = {
  trial: "blue", active: "green", grace: "amber", suspended: "red",
};

export const METHODS = ["bank", "cash", "card", "other"] as const;
