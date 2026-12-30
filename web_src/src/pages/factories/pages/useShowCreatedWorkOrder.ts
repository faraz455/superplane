import { useEffect, useRef } from "react";

import type { FactoriesWorkOrder } from "@/api-client";

/** Shows all tasks when the current scope, filters, or search hide a task that was just created. */
export function useShowCreatedWorkOrder(
  createdWorkOrder: FactoriesWorkOrder | undefined,
  isVisible: (order: FactoriesWorkOrder) => boolean,
  showAll: () => void,
) {
  // A task from before this page opened must not change the view.
  const handled = useRef(createdWorkOrder);

  useEffect(() => {
    if (!createdWorkOrder || handled.current === createdWorkOrder) {
      return;
    }
    handled.current = createdWorkOrder;
    if (!isVisible(createdWorkOrder)) {
      showAll();
    }
  }, [createdWorkOrder, isVisible, showAll]);
}
