import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "bun:test";

import type { HealthGetInstallationHealthResponse } from "@/api-client/types.gen";
import { InstallationHealthBanner } from "./InstallationHealthBanner";

const { accountRef, getHealth } = vi.hoisted(() => ({
  accountRef: { current: null as Record<string, unknown> | null },
  getHealth: vi.fn(),
}));

vi.mock("@/contexts/useAccount", () => ({
  useAccount: () => ({ account: accountRef.current }),
}));

vi.mock("@/api-client/sdk.gen", () => ({
  installationHealthGetInstallationHealth: getHealth,
}));

function renderBanner(health: HealthGetInstallationHealthResponse) {
  getHealth.mockResolvedValue({ data: health });
  const client = new QueryClient();
  render(
    <QueryClientProvider client={client}>
      <InstallationHealthBanner />
    </QueryClientProvider>,
  );
  return { client };
}

const silentFleetManager: HealthGetInstallationHealthResponse = {
  problems: ["HEALTH_PROBLEM_FLEET_MANAGER_SILENT"],
  fleetManagerLastContactAt: new Date(Date.now() - 600_000).toISOString(),
};

describe("InstallationHealthBanner", () => {
  beforeEach(() => {
    sessionStorage.clear();
    getHealth.mockReset();
    accountRef.current = { installation_admin: true };
  });

  it("stays hidden when the installation has no problem", async () => {
    renderBanner({ problems: [], databaseAvailable: true });
    await waitFor(() => expect(getHealth).toHaveBeenCalled());
    expect(screen.queryByTestId("installation-health-banner")).toBeNull();
  });

  it("shows each problem to an installation administrator", async () => {
    renderBanner({
      ...silentFleetManager,
      problems: ["HEALTH_PROBLEM_FLEET_MANAGER_SILENT", "HEALTH_PROBLEM_LOW_DISK_SPACE"],
      filesFreeBytes: "2500000000",
    });
    const banner = await screen.findByTestId("installation-health-banner");
    expect(banner).toHaveTextContent("make dev.runners");
    expect(banner).toHaveTextContent("2.5 GB");
  });

  it("does not ask for the health when the account is not an administrator", () => {
    accountRef.current = { installation_admin: false };
    renderBanner(silentFleetManager);
    expect(getHealth).not.toHaveBeenCalled();
  });

  it("shows a dismissed problem again when it returns", async () => {
    const { client } = renderBanner(silentFleetManager);
    await screen.findByTestId("installation-health-banner");
    fireEvent.click(screen.getByRole("button", { name: "Dismiss installation notice" }));

    act(() => void client.setQueryData(["installation", "health"], { problems: [] }));
    await waitFor(() => expect(sessionStorage.length).toBe(0));
    act(() => void client.setQueryData(["installation", "health"], silentFleetManager));
    expect(await screen.findByTestId("installation-health-banner")).toBeInTheDocument();
  });

  it("shows a dismissed banner again when a new problem starts", async () => {
    const { client } = renderBanner(silentFleetManager);
    await screen.findByTestId("installation-health-banner");
    fireEvent.click(screen.getByRole("button", { name: "Dismiss installation notice" }));
    expect(screen.queryByTestId("installation-health-banner")).toBeNull();

    client.setQueryData(["installation", "health"], { problems: ["HEALTH_PROBLEM_MESSAGE_BROKER_UNAVAILABLE"] });
    expect(await screen.findByTestId("installation-health-banner")).toHaveTextContent("RabbitMQ");
  });
});
