import { useLocation } from "react-router";

import { usePermissions } from "@/contexts/usePermissions";
import { useConnectedIntegrations } from "@/hooks/useIntegrations";

import { BrokenIntegrationsBanner } from "../BrokenIntegrationsBanner";
import { isWorkspaceSetupRoute } from "../pages/onboarding/onboardingGateState";
import { factorySettingsSectionPath } from "./factoryPagePaths";
import { findBrokenIntegrations } from "./brokenIntegrations";

/**
 * Surfaces workspace integrations that broke after setup (an error
 * state) or were left half-configured (stuck pending). Runs that depend on
 * these integrations fail silently otherwise, so this gives operators a
 * workspace-level signal and a link to the repair step.
 *
 * The setup wizard fills the window and covers the layout, so a banner there is
 * a link that nobody can see or click. The board shows it after setup.
 */
export function useBrokenIntegrationsBanner(
  organizationId: string,
  factoryId: string,
  factoryKey: string,
  webhookFailuresInPage = false,
) {
  const { canAct } = usePermissions();
  // Without this permission the setup route shows a short message, not the wizard.
  const wizardCoversLayout = isWorkspaceSetupRoute(useLocation().pathname) && canAct("factories", "update");
  const canReadIntegrations = canAct("integrations", "read");
  const { data: integrations = [] } = useConnectedIntegrations(organizationId, {
    enabled: canReadIntegrations,
    factoryId,
  });

  if (!canReadIntegrations || wizardCoversLayout) {
    return undefined;
  }

  // The board lists relevant GitHub webhook failures beside its retry action.
  const broken = findBrokenIntegrations(integrations).filter(
    (integration) =>
      !webhookFailuresInPage || integration.reason !== "webhook" || integration.integrationName !== "github",
  );
  if (broken.length === 0) {
    return undefined;
  }

  return (
    <BrokenIntegrationsBanner
      integrations={broken}
      canManageIntegrations={canAct("integrations", "update")}
      integrationsBasePath={factorySettingsSectionPath(organizationId, factoryKey, "organization", "integrations")}
    />
  );
}
