import { useAccount } from "@/contexts/useAccount";
import { useInstallationHealth } from "@/hooks/useInstallationHealth";
import { installationHealthMessages } from "@/lib/installationHealth";
import { X } from "lucide-react";
import { useEffect, useState } from "react";

const DISMISSED_KEY = "superplane:installation-health-banner-dismissed";

/** Tells an installation administrator what is wrong and what to do. */
export function InstallationHealthBanner() {
  const { account } = useAccount();
  const canSeeHealth = Boolean(account?.installation_admin && !account.support_session?.active);
  const { data: health } = useInstallationHealth(canSeeHealth);
  const [dismissed, setDismissed] = useState(() => sessionStorage.getItem(DISMISSED_KEY));

  const messages = installationHealthMessages(health);
  // A new problem shows the banner again.
  const dismissalKey = (health?.problems ?? []).join(",");
  const healthy = health !== undefined && messages.length === 0;

  // The banner must show again when a problem ends and then returns.
  useEffect(() => {
    if (healthy) {
      sessionStorage.removeItem(DISMISSED_KEY);
      setDismissed(null);
    }
  }, [healthy]);

  if (!canSeeHealth || messages.length === 0 || dismissed === dismissalKey) {
    return null;
  }

  const dismiss = () => {
    sessionStorage.setItem(DISMISSED_KEY, dismissalKey);
    setDismissed(dismissalKey);
  };

  return (
    <div
      className="flex shrink-0 items-center justify-center gap-3 bg-amber-100 px-4 py-2 text-center text-sm text-amber-900 dark:bg-amber-950/60 dark:text-amber-100"
      role="status"
      data-testid="installation-health-banner"
    >
      <div>
        {messages.map((message) => (
          <p key={message}>{message}</p>
        ))}
      </div>
      <button
        type="button"
        onClick={dismiss}
        aria-label="Dismiss installation notice"
        className="rounded p-0.5 transition-colors hover:bg-amber-200 dark:hover:bg-amber-900"
      >
        <X size={14} />
      </button>
    </div>
  );
}
