/* eslint-disable react-refresh/only-export-components -- provider and hooks share one context module */
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import type { FactoriesFactoryOnboarding } from "@/api-client";
import { EMPTY_LIVE_HEADER_SPEND, sumLiveHeaderSpend, type LiveHeaderSpend } from "@/lib/overlayHeaderSpend";
import { subscriptionName, type SubscriptionProvider } from "@/lib/subscriptionAssignment";

import { subscriptionPaidModelUse, type WorkOrderUsageByModel } from "../../lib/workOrderUsage";
import { useWorkspaceSubscription } from "../../subscriptions/subscriptionActionContext";

type LiveHeaderSpendContextValue = {
  report: (phaseId: string, spend: LiveHeaderSpend) => void;
  overlay: LiveHeaderSpend;
  byPhase: Record<string, LiveHeaderSpend>;
  subscription?: SubscriptionProvider;
};

const LiveHeaderSpendContext = createContext<LiveHeaderSpendContextValue>({
  report: () => undefined,
  overlay: EMPTY_LIVE_HEADER_SPEND,
  byPhase: {},
});

/**
 * Collects the spend of the active runs. An agent on a subscription still reports
 * a list price, but nobody pays it, so only its tokens count.
 */
export function LiveHeaderSpendProvider({
  onboarding,
  children,
}: {
  onboarding?: FactoriesFactoryOnboarding;
  children: ReactNode;
}) {
  const subscription = useWorkspaceSubscription(onboarding);
  const [byPhase, setByPhase] = useState<Record<string, LiveHeaderSpend>>({});
  const report = useCallback(
    (phaseId: string, spend: LiveHeaderSpend) => {
      const next = { tokens: spend.tokens, cents: subscription ? 0 : spend.cents };
      setByPhase((prev) => {
        const current = prev[phaseId] ?? EMPTY_LIVE_HEADER_SPEND;
        return current.tokens === next.tokens && current.cents === next.cents ? prev : { ...prev, [phaseId]: next };
      });
    },
    [subscription],
  );
  const overlay = useMemo(() => sumLiveHeaderSpend(Object.values(byPhase)), [byPhase]);
  const value = useMemo(() => ({ report, overlay, byPhase, subscription }), [byPhase, overlay, report, subscription]);

  return <LiveHeaderSpendContext.Provider value={value}>{children}</LiveHeaderSpendContext.Provider>;
}

/** Reports spend that is not recorded yet. Report zero when the run ends: the recorded spend then has it. */
export function useReportLiveHeaderSpend(phaseId: string, tokens: number, cents: number) {
  const { report } = useContext(LiveHeaderSpendContext);
  useEffect(() => {
    report(phaseId, { tokens, cents });
  }, [cents, phaseId, report, tokens]);
  useEffect(() => () => report(phaseId, EMPTY_LIVE_HEADER_SPEND), [phaseId, report]);
}

/** Names the subscription when it paid for the model use of this task, such as "Claude subscription". */
export function useSpendSubscriptionLabel(usageByModel: WorkOrderUsageByModel[] | undefined): string | undefined {
  const { subscription, overlay } = useContext(LiveHeaderSpendContext);
  if (!subscription || !subscriptionPaidModelUse(usageByModel, overlay.tokens)) {
    return undefined;
  }
  return `${subscriptionName[subscription]} subscription`;
}

export function useLiveHeaderSpendOverlay(): LiveHeaderSpend {
  return useContext(LiveHeaderSpendContext).overlay;
}

/** Live tokens and cents reported for this run, including per-agent keys. */
export function useLivePhaseSpend(phaseId: string): LiveHeaderSpend {
  const { byPhase } = useContext(LiveHeaderSpendContext);
  return useMemo(() => {
    if (!phaseId) {
      return EMPTY_LIVE_HEADER_SPEND;
    }
    const prefix = `${phaseId}:`;
    return sumLiveHeaderSpend(
      Object.entries(byPhase)
        .filter(([id]) => id === phaseId || id.startsWith(prefix))
        .map(([, spend]) => spend),
    );
  }, [byPhase, phaseId]);
}
