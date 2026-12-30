import { type ComponentProps } from "react";

import { OwnerTimeCostRow } from "../work-order-popup-redesign/popupShared";
import { useLiveHeaderSpendOverlay, useSpendSubscriptionLabel } from "./liveHeaderSpendContext";

export function LiveOwnerTimeCostRow(props: ComponentProps<typeof OwnerTimeCostRow>) {
  const liveSpend = useLiveHeaderSpendOverlay();
  const subscriptionLabel = useSpendSubscriptionLabel(props.usageByModel);
  return <OwnerTimeCostRow {...props} liveSpend={liveSpend} subscriptionLabel={subscriptionLabel} />;
}
