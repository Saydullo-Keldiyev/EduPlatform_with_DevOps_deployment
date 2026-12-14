"use client";

import { SubscriptionDetails } from "@/components/Subscription";
import { Loader, PageHeader } from "@/components/ui";
import { useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { TenantSubscription } from "@/lib/types";

export default function SubscriptionPage() {
  const { t } = useI18n();
  const res = useApi<TenantSubscription>("/subscription");
  return (
    <>
      <PageHeader title={t("nav.subscription")} />
      <Loader {...res}>{(d) => <SubscriptionDetails data={d} />}</Loader>
    </>
  );
}
