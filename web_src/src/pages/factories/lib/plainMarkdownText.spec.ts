import { describe, expect, it } from "bun:test";

import { plainMarkdownText } from "./plainMarkdownText";

describe("plainMarkdownText", () => {
  it.each([
    ["Fix [comment](https://example.com/1) in `ledger.ts`", "Fix comment in ledger.ts"],
    ["**Checks** failed", "Checks failed"],
    ["2 * 3 and snake_case", "2 * 3 and snake_case"],
  ])("reads %s as %s", (value, text) => {
    expect(plainMarkdownText(value)).toBe(text);
  });
});
