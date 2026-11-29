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
| PM | The PM agent | Intake, triage, breakdown, tracking, reconciliation, decision records, status summaries; no code, no merge |
| Executor | Development agents and Bill | Take ready items and deliver them; receive work from the PM as briefs |
| Collaborators | None yet | Raise requests and ideas; own the items assigned to them |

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
| Ideas | Directions, proposals, and meeting notes. Original words first, then the PM's reading; no work item until decided |
| Decisions | One "Decision record" per decision: who, when, what, quoting the original words |
| Project overview | Core goal, core spirit, current state, themes, next release. Drafted for the decision maker to revise; the agreed summary is kept at the tracker's entry point |
| Status summary | On track, at risk, or off track, with a short explanation |
| PM working notes | The PM's own pending actions and cached IDs. Not a record; not shown to others |

Relation to swallow's existing documents:

- `docs/decisions/` (ADRs) keeps architecture decisions that constrain later work. PM decision records hold product
  and scheduling decisions (whether to do something, what comes first). They do not overlap.
- `docs/plans/` keeps implementation plans. The PM reads them to draft the project overview and themes; it does not
  edit them.

## Status Flow

Inbox → Backlog → Ready → In progress → In review → Verify → Done, plus Blocked.

| Status | Entry condition |
| --- | --- |
| Inbox | Just received, not triaged |
| Backlog | Triaged: type, area, theme, size |
| Ready | Acceptance criteria and scope present, and priority set by the decision maker; an executor can start without asking |
| In progress | An owner started |
| Blocked | Waiting for a decision, for information, or on something external |
| In review | Change submitted for review |
| Verify | Handed to the decision maker for acceptance; work that needs a lab drill follows `skills/lab-verification/SKILL.md` |
| Done | Accepted, or integrated and delivered |

Classifications:

- Type: `epic` (theme epic), `feature`, `bug`, `docs`, `chore`.
- Area: the five areas above.
- Theme: long-lived areas of work. The PM drafts the first set from the roadmaps in `docs/plans/` on its first run;
  the decision maker decides.
- Size: S, M, L, as technical complexity, never time.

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

Authority history:

- 2026-11-29: initial grant (the table above).

## Cadence

- Reconcile on every PM wake. No scheduled reconciliation for now; revisit when the workload grows or
  collaborators join.
- Status summary: weekly.
- Notify the decision maker only for a decision, a completion, a failure, or a party that stopped responding.
  Milestones are recorded, not announced.

## Tools and Platforms

| Concern | Binding |
| --- | --- |
| Work items | GitHub Issues in `maple52046/swallow` (public), tracked in the private GitHub Project "Swallow" owned by `maple52046`; status, priority, theme, size, requester, and executor are Project fields |
| Ideas | GitHub Discussions in `maple52046/swallow` (public): Ideas for directions, General for meeting notes |
| Decisions | A comment on the related issue or discussion |
| Project overview | A discussion as the draft; the agreed summary in the Project README |
| Status summary | A GitHub Project status update |
| PM working notes | The PM agent's notes in the Cursor Project store (`internal/`) |
| PM identity | Bill's classic personal access token (`repo`, `project`, `read:org`), stored on the PM's host. Everything the PM writes ends with the line `— PM bot (manage-project)` |
| PM agent platform | A long-lived agent in the Cursor Project "swallow", running on a self-hosted worker |
| Executor platforms | The Cursor Project's coordinator and its workers; Claude Code and Codex used directly |
| Handoff | Within Cursor: the PM sends the coordinator an issue link with a brief. Across platforms: the Ready issue is the brief |

Records in Issues and Discussions are public, including quoted original words. Keep secrets and private details out
of them.
