import type { HealthGetInstallationHealthResponse, HealthHealthProblem } from "@/api-client/types.gen";
import { formatDate, formatRelative } from "@/lib/datetime";

const BYTES_PER_GIGABYTE = 1_000_000_000;

type ProblemMessage = (health: HealthGetInstallationHealthResponse) => string;

const PROBLEM_MESSAGES: Partial<Record<HealthHealthProblem, ProblemMessage>> = {
  HEALTH_PROBLEM_DATABASE_UNAVAILABLE: () =>
    "SuperPlane cannot read the database. Make sure that the database service is running.",
  HEALTH_PROBLEM_MESSAGE_BROKER_UNAVAILABLE: () =>
    "SuperPlane cannot connect to RabbitMQ, so tasks do not continue. Make sure that the RabbitMQ service is running.",
  HEALTH_PROBLEM_FLEET_MANAGER_SILENT: (health) =>
    `New agent tasks do not start. The last contact with the Fleet Manager was ${formatRelative(health.fleetManagerLastContactAt ?? "")}. Run "make dev.runners" on the SuperPlane computer.`,
  HEALTH_PROBLEM_LOW_DISK_SPACE: (health) =>
    `The disk for uploaded files has only ${(Number(health.filesFreeBytes) / BYTES_PER_GIGABYTE).toFixed(1)} GB of free space. Remove files or Docker images that you do not use.`,
  HEALTH_PROBLEM_CLAUDE_TOKEN_EXPIRES: (health) => {
    const expiresAt = health.claudeTokenExpiresAt ?? "";
    const verb = new Date(expiresAt).getTime() <= Date.now() ? "expired" : "expires";
    return `Your Claude connection ${verb} on ${formatDate(expiresAt)}. Connect Claude again in your account settings.`;
  },
};

/** Returns one message with the next action for each problem. */
export function installationHealthMessages(health: HealthGetInstallationHealthResponse | undefined): string[] {
  if (!health) {
    return [];
  }
  return (health.problems ?? []).flatMap((problem) => PROBLEM_MESSAGES[problem]?.(health) ?? []);
}
