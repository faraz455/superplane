import { describe, expect, it, vi } from "bun:test";

const { toastMock } = vi.hoisted(() => ({
  toastMock: {
    error: vi.fn(),
    success: vi.fn(),
  },
}));

vi.mock("sonner", () => ({
  toast: toastMock,
}));

import { showErrorToast, showSuccessToast } from "@/lib/toast";

describe("toast", () => {
  it("delegates each toast helper to sonner", () => {
    showErrorToast("error");
    showSuccessToast("success");

    expect(toastMock.error).toHaveBeenCalledWith("error");
    expect(toastMock.success).toHaveBeenCalledWith("success", undefined);
  });

  it("passes the button for the next step to sonner", () => {
    const action = { label: "Open", onClick: vi.fn() };
    showSuccessToast("Task created", { action });

    expect(toastMock.success).toHaveBeenLastCalledWith("Task created", { action });
  });
});
