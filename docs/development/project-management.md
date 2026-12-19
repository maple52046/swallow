# Project Management Policy

This is swallow's project management policy: who decides what, where each kind of record lives, and how work
moves. It does not depend on any tool or agent platform; the last section binds it to the ones swallow uses. The
PM agent carries it out through the `manage-project` skill (`skills/manage-project/SKILL.md`).

Change this file only with the decision maker's approval. The PM proposes changes; it does not edit this file on
its own.

## Mode and Roles

Mode: **team**. Today the decision maker is the only person on the project; collaborators join later without a
policy change.

| Role | Who | Responsibilities |
| --- | --- | --- |
| Decision maker | Bill (`maple52046`) | Priority, scope, whether to do something, releases, merge, release, deploy |
| PM | A dedicated PM agent, because the PM's GitHub token lives only on its host | Maintains the whole: intake, triage, project-wide settings of items, reconciliation, closure, decision records, reports; no code, no merge, no dispatch |
| Coordinator | The Cursor Project's coordinator | Delegates each task to one responsible agent and tracks who owns what; forwards start and closure signals to the PM unchanged |
| Responsible agents | The agent a task is delegated to (or Bill) | Maintain their own item from start to closure (below); may delegate parts to contractors and verify them |
| Collaborators | None yet | Raise requests and ideas; own the items assigned to them |

This project calls the project assistant PM.

## Scope

Only the swallow repository belongs to the project. Other repositories are out of scope until the decision maker
adds them.

Areas follow the components in `docs/development/codebase-structure.md`, plus two cross-cutting areas:

| Area | Covers |
| --- | --- |
| `api-server` | The `api-server/` component |
| `dashboard` | The `dashboard/` component |
| `cli` | The `cli/` component |
| `docs` | Cross-component documents: the shared model, specs, public documentation |
| `deploy` | Installation, release, and deployment assets |

When the components change, that document wins and the areas follow it.

## Record Kinds

Each kind of record has exactly one home (see Tools and Platforms).

| Record | Rule |
| --- | --- |
| Work items | Work that is decided. Status, priority, and owner live only here |
| Ideas | Directions, proposals, and meeting notes: the core sentences that state the idea, then the PM's reading; no work item until decided |
| Decisions | One "Decision record" per decision: who, when, what; quote one sentence only when its wording carries authority (granting authority, setting scope, deciding whether to do something) |
| Project overview | Core goal, core spirit, current state, themes, next release. Drafted for the decision maker to revise; the agreed summary is kept at the tracker's entry point |
| Progress report | Progress over a date range: done, in progress, blocked or waiting for a decision, new problems, next; plus on track, at risk, or off track, and the changes with no tracked item |
| PM working notes | The PM's own pending actions and cached IDs. Not a record; not shown to others |

Relation to swallow's existing documents:

- `docs/decisions/` (ADRs) keeps architecture decisions that constrain later work. PM decision records hold product
  and scheduling decisions (whether to do something, what comes first). They do not overlap.
- Implementation plans are scratch, not records: they stay out of git and are deleted when the work ends
  (`skills/plan-work/SKILL.md`). What lasts is in issues and pull requests.

## Status Flow

Inbox → Backlog → Ready → In progress → In review → Done, plus Blocked.

| Status | Entry condition |
| --- | --- |
| Inbox | Just received, not triaged |
| Backlog | Triaged: type, area, theme, size |
| Ready | Acceptance criteria and scope present, and priority set by the decision maker; an executor can start without asking |
| In progress | An owner started; verification the change needs, including a lab drill under `skills/lab-verification/SKILL.md`, happens here |
| Blocked | Waiting for a decision, for information, or on something external |
| In review | Delivered with its verification evidence and waiting for the decision maker's review, which is also the acceptance |
| Done | Integrated into `dev`, or closed by the decision maker |

Integration: a change reaches `dev` through a pull request that the decision maker merges with rebase merge (a trial
since 2026-11-29; the repository allows only rebase merge). The pull request that completes an item says
`Closes #<n>`; related ones say `Refs: #<n>`. A change the decision maker integrates without a pull request carries
the same words as a commit footer.

Releases are a separate axis from themes: a release takes a slice from several themes, is named after its tag (for
example `v0.1.0-rc.7`), and its scope is set by the decision maker.

Classifications:

- Type: `epic` (theme epic), `feature`, `bug`, `optimize`, `refactor`, `docs`, `chore`.
- Design origin, for design problems only: `design:flawed`, `design:drifted`, `design:better`.
- Area: the five areas above.
- Theme: long-lived areas of work. The PM drafts them from the epics and open issues; the decision maker decides.
- Size: S, M, L, as technical complexity, never time.

## Work From Start to Closure

The responsible agent maintains its own item; the PM maintains the whole. Work starts only after Bill and the
responsible agent agree what to do; work dropped in that discussion leaves no record.

| When | Responsible agent | PM |
| --- | --- | --- |
| Start | Claims the item, or opens one with content only: title, agreed scope, and acceptance criteria, written as conclusions. Sets In progress, names itself as executor, sends the start signal with the item link, and starts without waiting | Completes the project-wide settings: deduplicate, type, area, theme, size, release, requester; checks conflicts and dependencies with work in progress and overturned decisions. Says something only when something is wrong, and then to Bill |
| During | Comments on its own item: conclusions of discussions and Bill's words, newly found needs or problems. Links its outputs (branches, pull requests, documents) | Does not take part |
| End | Writes an end summary on the item (done, result, blockers) and sets In review (waiting for Bill's review and acceptance) or Blocked (with what it waits for); neither sends a message. Sends the closure signal only when Bill has accepted the work and it is integrated, or Bill says it can close | On the closure signal or when reconciliation finds the work integrated: sets Done and handles the wider effects (unblocks waiting work, updates the release, opens items for the needs and problems named on the item) |

Responsible agents never change priority, scope, classification, other items, or Done, and never close items.

Signals and messages: the start and closure signals reach the PM through the coordinator, unchanged. The coordinator
also tells the PM what records cannot show: requests or decisions Bill gave it directly (with his words), and work
with no item yet. Progress, In review, Blocked, milestones, and problems found during work are not messaged; they are
on the item.

## Authority

The decision maker's latest explicit statement wins; record changes below with the date.

| The PM does, then reports | Always goes to the decision maker |
| --- | --- |
| Adjust classifications, fields, views, and the board description | Priority, scope, whether to do something |
| Create work items and ideas, comment, update status | Releases and their scope |
| Set type, area, theme, size, requester, executor | Irreversible or other-affecting actions: deleting, closing as not planned or duplicate |
| Tool choices the decision maker delegated, with reasons | Merge, release, deploy |
| Adjustments derived from principles the decision maker already stated | Requests that overturn an earlier product decision: mark them waiting for decision and Blocked |
| | Settings that cost the decision maker's time or usage, or change who can see something |

An uncertain instruction ("maybe just merge it") is not authority: the PM writes it into the item for the executor
to confirm before starting. Decisions that affect the whole project are shared with every role, whoever raised them.

Responsible agents may write: open or claim their own item (content only), comment on it, set its status except
Done, and link their outputs to it.

Authority history:

- 2026-11-29: initial grant (the table above).
- 2026-11-29: the decision maker let the PM decide how to revise and integrate its own policy and skill; merging
  them still goes to the decision maker.
- 2026-12-02: responsible agents maintain their own items as above (the decision maker adopted the delegation and
  project management patterns).

## Cadence

- Reconcile on every PM wake. No scheduled reconciliation for now; revisit when the workload grows or
  collaborators join.
- Progress report: when the decision maker asks, never on a schedule. The range is the one the decision maker
  gives; without one, it starts where the previous report ended.
- Notify the decision maker only for a decision, a completion, a failure, or a party that stopped responding.
  Milestones are recorded, not announced.

## Tools and Platforms

| Concern | Binding |
| --- | --- |
| Work items | GitHub Issues in `maple52046/swallow` (public), tracked in the private GitHub Project "Swallow" owned by `maple52046`; status, priority, theme, size, requester, and executor are Project fields |
| Ideas | GitHub Discussions in `maple52046/swallow` (public): Ideas for directions, General for meeting notes |
| Changes under review | Pull requests to `dev`, merged with rebase merge |
| Releases | GitHub Milestones named after the release tag |
| Decisions | A comment on the related issue or discussion |
| Project overview | A discussion as the draft; the agreed summary in the Project README |
| Progress report | A GitHub Project status update (private), its start and target dates set to the range; the same text goes to the decision maker |
| PM working notes | The PM agent's notes in the Cursor Project store (`internal/`) |
| PM identity | Bill's classic personal access token (`repo`, `project`, `read:org`) in a `gh` config directory of its own on the PM's host (the path is in the PM's notes), never a developer's own login. Everything the PM writes ends with the line `— PM bot (manage-project)`. The token expires about 2027-02-27: on an authentication error, stop and tell Bill; mention the expiry in a report when it is near |
| Agent signatures | Every agent that writes to GitHub under Bill's account ends what it writes with a line naming itself, so readers can tell it from Bill |
| Language | Titles and bodies in English. Bill's words are written as conclusions, not pasted from the conversation; the one sentence a decision record quotes stays as said. Messages between agents may carry his full words |
| PM agent platform | A long-lived agent in the Cursor Project "swallow", running on a self-hosted worker |
| Responsible agents' identity | Bill's own `gh` login on the machine where the agent works, with the signature line above. Where that machine has no login, the agent sends the content to the PM, which writes it and asks Bill to set up the login |
| Responsible agent platforms | Cursor workers the coordinator delegates to, the contractors they run (Claude Code, Codex), and Claude Code or Codex used directly |
| Signals | Within Cursor: the responsible agent sends its start or closure signal (item link) to the coordinator, which forwards it to the PM unchanged |
| Handoff | Within Cursor: the PM sends the coordinator an issue link for work ready to start. Across platforms: the Ready issue is the brief |

Records in Issues and Discussions are public. Keep secrets and private details out
of them. Records written before 2026-12-02 that paste conversation fragments are rewritten as conclusions when their
item or pull request is next worked on.
