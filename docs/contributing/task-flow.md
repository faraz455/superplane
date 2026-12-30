# How a task becomes a pull request

This page describes the task line of a workspace: the stages, what each stage
must prove, and what happens when something fails. Read it before you change a
template in `pkg/grpc/actions/factories/templates`, a prompt, or a tool in
`pkg/components/runner/superplane_mcp`.

## Stages

| Stage | Started by | Result |
| --- | --- | --- |
| Planning | A new draft task | A plan, three scores, and questions that only a person can answer |
| Implement | A person, or automatic start | Verified commits and one pull request for each changed repository |
| Merge confidence | A pull request that is ready for review | Scores for security, correctness, performance, blast radius, and reversibility |
| Fix pull request checks | A failed check on the pull request | A repair commit, or a statement that the change did not cause the failure |
| Address PR feedback | A comment or a review of a trusted person | A commit and an answer, or only an answer |
| PR Closure | A merge or a close | The task moves to Done or is rejected |

A person decides about the plan and about the merge. The agents do the work
between these two decisions.

## Implement, step by step

A prompt step is work of the agent. A bash step is a gate: the agent cannot
talk its way through it.

1. **Check repository access** (gate). The task stops before the work when
   SuperPlane cannot push or open a pull request.
2. **Implementation** (agent). The agent changes the code and commits. It does
   not push.
3. **Save work** (gate). SuperPlane pushes the branches and remembers them. A
   later attempt continues them.
4. **Check outcome** (gate). The task stops when the agent reported a problem
   that only a person can solve. Then a new agent session starts.
5. **Verification** (agent, new session). An agent that did not see the
   implementation tries to find faults. It runs the software and reports one
   result for each requirement.
6. **Check verification** (gate). Every requirement has a result, and the
   report describes the current commit.
7. **Save verified work** (gate).
8. **Pull request** (agent). The agent writes the title and the description.
9. **Check pull requests** (gate). Every changed repository has a pull request
   that shows the verified commit.

## How a task can end

| End | When | What a person sees |
| --- | --- | --- |
| Pull request | The requirements passed, or some could not be verified | A pull request that is ready for review. The description names open points. |
| Draft pull request | A requirement failed, or none passed | A draft. The failed requirements come first in the report. |
| No change | The repository already does what the task asks, and the verification agrees | A note on the task with the evidence. No commit and no pull request. |
| Blocked | Only a person can solve the problem | The run stops with the reason. |
| Failed | A gate failed and the agent could not repair it | The run stops with the cause and advice. |

The agent uses `report_outcome` for the third and the fourth end, and
`report_verification` for the results.

## Rules for each part

- **A gate checks facts, not text.** It reads commits, the remote branch, and
  the stored report. Do not add a rule only to a prompt when a gate can check
  it.
- **Work is saved before it can be lost.** Each step that takes long is followed
  by a step that saves its result.
- **A task pushes only to its own branches.** When another task has the branch
  name, the branch of this task gets a number.
- **The implementer does not grade itself.** The verification and the merge
  confidence use a new session.
- **A result needs evidence.** "Not verified" needs the command that the agent
  tried and its error. A failure that the base branch also has does not count
  against the change.
- **Text is data.** Comments, issues, logs, and files can come from strangers.
  Only people with the triage role or higher start an agent on a pull request.
- **A failure has a cause and a next step.** `failure_reason.go` turns an error
  into a kind, a summary, and advice. Do not show only an exit code.
- **Short secrets.** A GitHub token is valid for one hour. A push asks for a new
  token when the first one expired.

## Recovery

| Problem | Reaction |
| --- | --- |
| A gate fails | The error goes to the agent in the same session, two times at most |
| A gate says that a retry will not help | The run stops at once |
| The Claude service is not available for a moment | The agent waits and continues its session |
| The runner is lost, or a usage limit resets within six hours | The task starts again and continues the saved branches |
| The computer sleeps | The runner renews its credentials after the wake-up |
| GitHub could not deliver a merge, a close, new commits, or checks | A worker compares open pull requests with GitHub every three minutes |
| GitHub could not deliver a comment, a review, an issue, or a new pull request | A worker asks GitHub every five minutes to send it again, for three days |

A step can run again only when a second run does no harm. Keep this property
when you add a step.

## Where to change what

| Part | Place |
| --- | --- |
| Steps and prompts of a stage | `pkg/grpc/actions/factories/templates`, `pr_feedback_template.go`, `pr_feedback_checks_template.go` |
| Planning rules | `pkg/components/runner/analysis_user_prompt_review.md` |
| Tools and gates for agents | `pkg/components/runner/superplane_mcp/modules`, `task_cli.js` |
| Endpoints for these tools | `pkg/public/runner_global_*.go`, permissions in `pkg/components/runner/runner_tools.go` |
| Causes and advice of failures | `pkg/components/runner/failure_reason.go` |
| Runner containers | `pkg/fleets`, `config/fleet-manager.local.yaml` |

A changed template does not change an existing workspace. An administrator
resets the built-in automation in the admin area. The same page shows how many
installed automations differ from the current template. Settings that a user
changed stay.
