import { useQuery } from "@tanstack/react-query";

import { installationHealthGetInstallationHealth } from "@/api-client/sdk.gen";

const REFRESH_INTERVAL_MS = 60_000;

export function useInstallationHealth(enabled: boolean) {
  return useQuery({
    queryKey: ["installation", "health"] as const,
    enabled,
    retry: false,
    refetchInterval: REFRESH_INTERVAL_MS,
    queryFn: async () => (await installationHealthGetInstallationHealth()).data,
  });
}
