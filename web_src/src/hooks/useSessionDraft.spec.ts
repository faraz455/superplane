import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "bun:test";

import { useSessionDraft } from "./useSessionDraft";

describe("useSessionDraft", () => {
  beforeEach(() => sessionStorage.clear());

  it("restores the value after an unmount and drops it after forget", () => {
    const first = renderHook(() => useSessionDraft("chat:1", ""));
    act(() => first.result.current[1]("Add a header"));
    first.unmount();

    const second = renderHook(() => useSessionDraft("chat:1", ""));
    expect(second.result.current[0]).toBe("Add a header");
    act(() => second.result.current[2]());
    second.unmount();

    expect(renderHook(() => useSessionDraft("chat:1", "")).result.current[0]).toBe("");
  });

  it("keeps one value for each key", () => {
    const view = renderHook(({ id }) => useSessionDraft(id, ""), { initialProps: { id: "chat:1" } });
    act(() => view.result.current[1]("For task 1"));
    view.rerender({ id: "chat:2" });
    expect(view.result.current[0]).toBe("");
    view.rerender({ id: "chat:1" });
    expect(view.result.current[0]).toBe("For task 1");
  });

  it("does not store a value without a key", () => {
    const view = renderHook(() => useSessionDraft("", ""));
    act(() => view.result.current[1]("text"));
    expect(view.result.current[0]).toBe("text");
    expect(sessionStorage.length).toBe(0);
  });
});
