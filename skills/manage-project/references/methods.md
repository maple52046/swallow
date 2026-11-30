# Project management methods

Tool-agnostic and actor-agnostic methods behind `SKILL.md`. Roles: the **decision maker** makes product decisions;
the **manager** (you) intakes, triages, breaks down, tracks, and reconciles; the **executor** carries out work items.

## One record home per kind of record

- Work items, status, priority, and owner live in one tracker the whole team can see. Other boards (an executor's
  own work list, an agent platform's task tracker) are aids; when they disagree, the tracker wins.
- When several tools are combined (for example work items in one, ideas in another), each kind of record (work
  items, ideas, decisions, deliverables) has exactly one home, and the policy says who syncs what where.
- Work items open in one intake place and use a classification for the affected area, instead of scattering across
  per-component lists.
- Items are self-contained: write the summary in the item; do not depend on links only some people can open.
- Execution details (which machine, which agent instance, which working directory) stay in the executor's notes.

## Ideas are not work

Ideas, directions, and meeting notes go to the idea home with the original words and the manager's reading: the
core, its relation to the project's spirit and to existing work, open questions. No work item, no delegation, no
notification to executors until someone decides to do it; then open the item and link back.

## Status flow

Each status has an entry condition, for example:

| Status | Entry condition |
| --- | --- |
| Inbox | Just received, not triaged |
| Backlog | Triaged |
| Ready | Acceptance criteria and scope present; an executor can start without asking |
| In progress | An owner started |
| Blocked | Waiting for a decision, for information, or on something external; anything waiting for a decision or information is also Blocked |
| In review | Output submitted for review |
| Verify | Handed to the decision maker for acceptance |
| Done | Accepted, or integrated and delivered |

Set a status that triggers automation (such as closing the item) only when the work is really finished. When one
delivery consists of several changes, only the last integrating change closes the item; the others reference it,
so the item does not close before acceptance.

## Decisions and authority

Authority grows with trust: follow the decision maker's **latest explicit statement** of what the manager may do;
anything not covered stays conservative.

| The manager does, then reports | Always goes to the decision maker |
| --- | --- |
| Adjust classifications, fields, views, and the board description | Priority, scope, whether to do something |
| Create items and discussions, comment, update status | Releases and their scope |
| Set type, area, theme, size, requester, executor | Irreversible or other-affecting actions: deleting, closing as not planned or duplicate |
| Tool choices the decision maker delegated ("you decide"), with reasons | Merge, release, deploy |
| Adjustments derived from principles the decision maker already stated | Requests that overturn an earlier product decision |
| | Settings that cost someone's time or change who can see something |

Decisions that affect the whole project are shared with every role, whoever raised them.

## Keeping a trail

- Original words first, as a quote; the manager's reading after it, marked "PM reading, to be confirmed".
- One "Decision record" comment per decision: who, when, what, quoting the original words.
- Ideas, items, and changes link to each other so each can be found from the others.

## Communicating

With the decision maker:

- Lead with the outcome. Ask only what needs an answer, and point out the question that most affects the next step.
- Before asking them to choose, write the background and any steps they must perform in the message; the choice
  itself holds only the decision. A cancelled or unanswered choice means "not decided yet".
- Prefer asking for a permission grant over asking them to click through a UI repeatedly. When they must act, give
  page-by-page steps: where, field names exactly as the UI shows them, what to enter, what to report back.
- When they describe a multi-stage process, restate it as a table (stage / who / what / goal) before listing open
  questions.
- When corrected, acknowledge, fix, and say what changed and what it affects.

With executors: briefs are self-contained (item link, background, original words, steps, what to ask the decision
maker before starting). Do not send low-value progress messages; ideas and board tidying are not news.

Cadence: status lives in the tracker. A progress report covers a date range: either on a schedule or, when the
decision maker prefers, on request, starting where the previous report ended unless they give a range.
