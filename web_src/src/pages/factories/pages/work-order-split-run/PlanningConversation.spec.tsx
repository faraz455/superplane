import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "bun:test";

import type { CreateWithAgentMessage } from "../createWithAgentTypes";
import { PlanningConversation } from "./PlanningConversation";

vi.mock("@/hooks/useOrgUserLookup", () => ({
  useOrgUserLookup: () => ({ resolveUser: () => null, isLoading: false }),
}));

type Props = Parameters<typeof PlanningConversation>[0];

const MESSAGES: CreateWithAgentMessage[] = [
  { id: "agent-1", role: "agent", kind: "text", text: "Two questions before the plan." },
  { id: "user-1", role: "user", kind: "text", origin: "survey", text: "Which refunds are in scope? Card refunds" },
  { id: "user-2", role: "user", kind: "text", text: "Keep the old endpoint." },
];

function renderConversation(props: Partial<Props> = {}) {
  return render(
    <PlanningConversation
      footerKind="running"
      view={{ messages: MESSAGES, activities: [] }}
      organizationId="org-1"
      {...props}
    />,
  );
}

const toggle = () => screen.getByRole("button", { name: "Toggle planning conversation" });

describe("PlanningConversation", () => {
  it("is collapsed until a person opens it", async () => {
    renderConversation();

    expect(toggle()).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByText("Keep the old endpoint.")).not.toBeInTheDocument();

    await userEvent.setup().click(toggle());

    expect(screen.getByText("Two questions before the plan.")).toBeVisible();
    expect(screen.getByText("Which refunds are in scope?")).toBeVisible();
    expect(screen.getByText("Card refunds")).toBeVisible();
    expect(screen.getByText("Keep the old endpoint.")).toBeVisible();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  });

  it("lists the questions that had no answer when planning ended", async () => {
    renderConversation({
      view: {
        messages: MESSAGES,
        activities: [],
        survey: { questions: [{ prompt: "Which priority?", options: ["High", "Low"] }] },
      },
    });
    await userEvent.setup().click(toggle());

    expect(screen.getByText("Questions without an answer")).toBeVisible();
    expect(screen.getByText("Which priority?")).toBeVisible();
    expect(screen.queryByRole("button", { name: "High" })).not.toBeInTheDocument();
  });

  it("shows nothing for a draft or for a task without a conversation", () => {
    renderConversation({ footerKind: "draft" });
    renderConversation({ view: { messages: [], activities: [] } });

    expect(screen.queryByTestId("planning-conversation")).not.toBeInTheDocument();
  });
});
