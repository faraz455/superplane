import type { FactoriesWorkOrder } from "@/api-client";
import { useCallback, useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router";

import { showSuccessToast } from "@/lib/toast";
import { createWorkOrderPath, factoryHomePath, workOrderDetailPath } from "../lib/factoryPagePaths";
import { isBoardPath } from "./factoriesRail";

export function useCreateWorkOrderDialogState(
  organizationId: string,
  factoryKey: string,
  canCreate: boolean,
  firstLineId?: string,
) {
  const navigate = useNavigate();
  const location = useLocation();
  const isCreateWorkOrderRoute = location.pathname === createWorkOrderPath(organizationId, factoryKey);
  const [createWorkOrderOpen, setCreateWorkOrderOpen] = useState(false);
  const [createdWorkOrder, setCreatedWorkOrder] = useState<FactoriesWorkOrder>();

  const openCreateWorkOrder = useCallback(() => {
    if (!canCreate) {
      return;
    }
    setCreateWorkOrderOpen(true);
  }, [canCreate]);

  useEffect(() => {
    setCreateWorkOrderOpen(canCreate && isCreateWorkOrderRoute);
  }, [canCreate, factoryKey, isCreateWorkOrderRoute, location.pathname]);

  const closeCreateWorkOrder = useCallback(() => {
    setCreateWorkOrderOpen(false);
    if (isCreateWorkOrderRoute) {
      navigate(factoryHomePath(organizationId, factoryKey), { replace: true });
    }
  }, [factoryKey, isCreateWorkOrderRoute, navigate, organizationId]);

  const completeCreateWorkOrder = useCallback(
    (orderNumber: string, order?: FactoriesWorkOrder) => {
      setCreateWorkOrderOpen(false);
      const openTask = () =>
        navigate(workOrderDetailPath(organizationId, factoryKey, orderNumber, firstLineId), {
          replace: isCreateWorkOrderRoute,
          state: order?.id ? { peekOrder: order } : undefined,
        });
      if (isBoardPath(location.pathname) && !isCreateWorkOrderRoute) {
        setCreatedWorkOrder(order);
        showSuccessToast(`Task ${orderNumber} created`, { action: { label: "Open", onClick: openTask } });
        return;
      }
      openTask();
    },
    [factoryKey, firstLineId, isCreateWorkOrderRoute, location.pathname, navigate, organizationId],
  );

  return {
    createWorkOrderOpen,
    openCreateWorkOrder,
    closeCreateWorkOrder,
    completeCreateWorkOrder,
    createdWorkOrder,
  };
}
