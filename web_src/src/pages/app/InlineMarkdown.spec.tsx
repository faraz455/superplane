import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "bun:test";

import { InlineMarkdown } from "./InlineMarkdown";

function renderInline(content: string, links?: boolean) {
  return render(
    <p>
      <InlineMarkdown content={content} links={links} />
    </p>,
  ).container;
}

describe("InlineMarkdown", () => {
  it("shows emphasis, code, and links in the line", () => {
    const container = renderInline("**Two** calls to `refund()` stay. See [the report](https://example.com/report).");

    expect(container).toHaveTextContent("Two calls to refund() stay. See the report.");
    expect(container.querySelector("strong")).toHaveTextContent("Two");
    expect(container.querySelector("code")).toHaveTextContent("refund()");
    expect(screen.getByRole("link", { name: "the report" })).toHaveAttribute("href", "https://example.com/report");
    expect(container.querySelectorAll("p")).toHaveLength(1);
  });

  it("reduces headings and lists to plain text", () => {
    const container = renderInline("# Result\n\n- first point\n- second point");

    expect(container).toHaveTextContent("Result first point second point");
    expect(container.querySelector("h1, ul, li")).toBeNull();
  });

  it("does not render raw HTML or an unsafe link", () => {
    const container = renderInline('<img src="x" onerror="alert(1)"> and [open](javascript:alert(1))');

    expect(container.querySelector("img, a")).toBeNull();
    expect(container).toHaveTextContent('<img src="x" onerror="alert(1)"> and open');
  });

  it("keeps link text without a link where a link cannot stand", () => {
    renderInline("See [the report](https://example.com/report).", false);

    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.getByText("See the report.")).toBeInTheDocument();
  });

  it("keeps ordinary text as it is", () => {
    expect(renderInline("Uses snake_case_names, 2 * 3 * 4, and ~5 to ~9 files. Issue #482.")).toHaveTextContent(
      "Uses snake_case_names, 2 * 3 * 4, and ~5 to ~9 files. Issue #482.",
    );
  });
});
