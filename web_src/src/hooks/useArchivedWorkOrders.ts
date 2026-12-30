import { factoriesListWorkOrders, type FactoriesWorkOrderSummary } from "@/api-client";
import { withOrganizationHeader } from "@/lib/withOrganizationHeader";
import { useInfiniteQuery } from "@tanstack/react-query";

import { historicalWorkOrdersKey } from "./workOrderListCache";

const ARCHIVED_PAGE_SIZE = 20;

/** Archived tasks, last changed first. The board and the task lists leave these tasks out. */
export function useArchivedWorkOrders(organizationId: string, factoryId: string, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: [...historicalWorkOrdersKey(organizationId, factoryId), "archived-only"],
    queryFn: async ({ pageParam, signal }) => {
      const response = await factoriesListWorkOrders(
        withOrganizationHeader({
          organizationId,
          path: { factoryId },
          signal,
          query: {
            states: ["STATE_CLOSED"],
            results: ["RESULT_ARCHIVED"],
            includeArchived: true,
            limit: ARCHIVED_PAGE_SIZE,
            ...(pageParam ? { beforeId: pageParam } : {}),
          },
        }),
      );
      return { orders: response.data?.orders ?? [], hasNextPage: Boolean(response.data?.hasNextPage) };
    },
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page: { orders: FactoriesWorkOrderSummary[]; hasNextPage: boolean }) =>
      page.hasNextPage ? page.orders.at(-1)?.id : undefined,
    enabled: enabled && Boolean(organizationId && factoryId),
    staleTime: 0,
  });
}
