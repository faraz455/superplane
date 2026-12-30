import { renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "bun:test";

import type { FactoriesFactoryIntake } from "@/api-client";

const intakes = { data: [] as FactoriesFactoryIntake[], isSuccess: true, isError: false };
const runs = { data: [], isError: false };

vi.mock("@/hooks/useBacklogAnalysisRuns", () => ({ useBacklogAnalysisScoredOrderIds: () => new Set() }));
vi.mock("@/hooks/useFactoryIntakeData", () => ({
  useFactoryIntakes: () => intakes,
  useFactoryIntakeRuns: () => runs,
  useFactoryIntakeRunsWebsocket: () => undefined,
}));

import { useFirstRunAnalysis } from "./useFirstRunAnalysis";

function analysisFor(intake: Partial<FactoriesFactoryIntake>) {
  intakes.data = [{ id: "github-1", source: "SOURCE_GITHUB_ISSUES", ...intake }];
  return renderHook(() => useFirstRunAnalysis("org-1", "factory-1")).result.current;
}

describe("useFirstRunAnalysis", () => {
  beforeEach(() => {
    runs.isError = false;
  });

  it("tells a failed import apart from progress that cannot be read", () => {
    expect(analysisFor({ initialImportStatus: "INITIAL_IMPORT_STATUS_FAILED" })).toMatchObject({
      failed: false,
      importFailed: true,
      sourceName: "GitHub issues",
    });

    runs.isError = true;
    expect(analysisFor({ initialImportStatus: "INITIAL_IMPORT_STATUS_COMPLETED" })).toMatchObject({
      failed: true,
      importFailed: false,
    });
  });

  it("reports an empty source, not a failure, when the source has no open tickets", () => {
    const analysis = analysisFor({
      initialImportStatus: "INITIAL_IMPORT_STATUS_COMPLETED",
      initialImportItemCount: 0,
    });
    expect(analysis).toMatchObject({ failed: false, importFailed: false, progress: { empty: true } });
  });
});
