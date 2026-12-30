/** Key of the check and of the report artifact that the Verification step publishes. */
export const VERIFICATION_KEY = "verification";

export interface VerificationGap {
  passed: number;
  total: number;
}

type VerificationScore = { key?: string; score?: number; maxScore?: number };

/** The verification result when at least one requirement did not pass. */
export function verificationGap(checks: readonly VerificationScore[] | undefined): VerificationGap | undefined {
  const check = checks?.find((candidate) => candidate.key === VERIFICATION_KEY);
  const total = check?.maxScore ?? 0;
  const passed = check?.score ?? 0;
  return total > 0 && passed < total ? { passed, total } : undefined;
}

export function verificationGapText({ passed, total }: VerificationGap): string {
  return `Verification passed ${passed} of ${total} ${total === 1 ? "requirement" : "requirements"}`;
}
