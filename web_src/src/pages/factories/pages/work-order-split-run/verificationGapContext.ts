import { createContext } from "react";

import type { FactoriesWorkOrderArtifact } from "@/api-client";

import type { VerificationGap } from "../../lib/verificationResult";

/** Set by the summary panel, so each review strip in it can warn and link the report. */
export const VerificationGapContext = createContext<
  { gap: VerificationGap; report?: FactoriesWorkOrderArtifact } | undefined
>(undefined);
