import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "bun:test";
import { MemoryRouter } from "react-router";

const permissions = { canAct: (_resource: string, _action: string) => true };

vi.mock("@/contexts/usePermissions", () => ({ usePermissions: () => permissions }));
vi.mock("@/hooks/useIntegrations", () => ({
  useConnectedIntegrations: () => ({
    data: [
      {
        metadata: { id: "gh-1", name: "github-main", integrationName: "github" },
        status: { state: "error", stateDescription: "App was uninstalled" },
      },
    ],
  }),
}));

import { useBrokenIntegrationsBanner } from "./useBrokenIntegrationsBanner";

function Banner() {
  return <>{useBrokenIntegrationsBanner("org-1", "factory-1", "SP") ?? null}</>;
}

function renderAt(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <Banner />
    </MemoryRouter>,
  );
}

describe("useBrokenIntegrationsBanner", () => {
  beforeEach(() => {
    permissions.canAct = () => true;
  });

  it("shows the banner on the board and on the integration settings", () => {
    renderAt("/org-1/workspaces/SP");
    renderAt("/org-1/workspaces/SP/settings/organization/integrations");
    expect(screen.getAllByTestId("broken-integrations-banner")).toHaveLength(2);
  });

  it("does not put a banner behind the setup wizard", () => {
    renderAt("/org-1/workspaces/SP/setup");
    renderAt("/org-1/workspaces/SP/onboarding");
    expect(screen.queryByTestId("broken-integrations-banner")).not.toBeInTheDocument();
  });

  it("keeps the banner on the setup route for a person who does not get the wizard", () => {
    permissions.canAct = (resource) => resource !== "factories";
    renderAt("/org-1/workspaces/SP/setup");
    expect(screen.getByTestId("broken-integrations-banner")).toBeInTheDocument();
  });
});
