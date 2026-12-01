# Project management methods

The methods behind `SKILL.md`. They do not depend on tools, and they hold whether the manager and executors are people
or agents. Roles: the **decision maker** makes product decisions; the **manager** (the PM) intakes, tracks, and
reconciles; **executors** (responsible agents) carry out items.

## Survey before proposing

Before proposing any policy, survey what the project already has; the policy connects to it instead of replacing it.
Skipping this means nearly every item must be redone:

- **Existing preferences and rules:** standing instructions to participants and agents, contribution guides, commit
  and integration conventions. If the project does not use pull requests, the policy cannot assume pull request
  review.
- **Integration and definition of done:** how changes reach the main line, who reviews, what counts as done (for
  example a deployment that passes on real machines). The status flow follows from this.
- **Division of work:** who owns what, including how agents split work and any outsourcing.
- **Existing backlogs:** unfinished work scattered in lists and dispatch boards. Move it into the record home once the
  policy is approved; close finished work as the decision maker decides.
- **Visibility and language of records:** who can see each record home; if public, what must not be written
  (internal hosts, paths, private details); which language records use (quote original words as said).
- **Tools and identities available:** what the project already uses and which identities the manager can write with.

## Project overview

Before designing structure, write the core goal, the core spirit (values used for trade-offs, not the
implementation), the current state, the gap, long-lived themes, and the next release. Draft it where the decision
maker can reply; keep the agreed summary at the tracker's entry point.

## One record home per kind of record

- Work items, status, priority, and owner live in one tracker everyone involved can see. Other boards are aids; when
  they disagree, the tracker wins.
- With several tools, each kind of record (work items, ideas, decisions, deliverables) has exactly one home, and the
  policy says who syncs what.
- Items are self-contained: no links only some participants can open. Execution details (machine, agent instance,
  working directory) stay in the executor's notes.

## Ideas are not work

Ideas, directions, and meeting notes keep the original words plus the manager's reading. No item and no dispatch until
someone decides to do them; then open the item and link back.

## Status flow

Derive it from the integration and the definition of done; each status has an entry condition. An example:

| Status | Entry condition |
| --- | --- |
| Inbox | Received, not triaged |
| Backlog | Triaged: type, area, theme, size |
| Ready | Acceptance criteria, scope, and a priority set by the decision maker |
| In progress | An owner started |
| Blocked | Waiting for a decision, information, or something external |
| In review | Delivered, waiting for the decision maker's review |
| Done | Accepted, or integrated and delivered |

Add a separate acceptance status only when acceptance is a separate step. Set statuses that trigger automation (such as
closing the item) only when the work is really finished. When one delivery has several changes, only the last
integrating one closes the item.

## Breakdown: themes, theme epics, items

Theme (long-lived area) → theme epic (spirit, goal, current state, scope and non-goals, done criteria, related items)
→ items small enough for one executor. An item has one parent epic. Releases are a separate axis: a release takes a
slice from several themes and, without a schedule, is defined by what it contains. Size is technical complexity, never
time.

## Executors maintain their own item, the manager maintains the whole

1. After delegation the executor discusses with the decision maker; if they decide not to do it, the manager never
   hears of it.
2. **Start:** the executor claims or opens the item with content only, sets it in progress, signals "start" with the
   link, and starts. The manager completes the project-wide settings and checks conflicts; it speaks up only when
   something is wrong.
3. **During work:** the executor records conclusions, the decision maker's words, and new needs on its item.
4. **End:** the executor writes a summary and sets waiting-for-review, waiting-for-acceptance, or blocked, notifying no
   one. Only work that closes without review, or that the decision maker accepted for closure, signals "closed"; the
   manager sets done and handles the wider effects.

## Reconciliation

The manager works only when woken, and the agent that should forward something may have forgotten. So every wake starts
with reconciliation: add untracked work, sync differing statuses, and ask about anomalies instead of fixing them.

## Authority and decisions

- Follow the decision maker's latest explicit statement of what the manager may do; stay conservative otherwise.
- The manager may adjust structure and classification and report afterwards. Priority, scope, releases, irreversible
  actions, integration, and release always go to the decision maker.
- One "Decision record" per decision, quoting the original words.

## Communication

- Lead with the outcome; ask only what needs an answer, one question at a time.
- Before asking for a choice, write the background and any steps they must perform; the choice holds only the decision.
- Prefer asking for a permission grant over asking a person to repeat manual steps; when they must act, give
  step-by-step instructions with field names as the interface shows them.
- Status reports follow the decision maker's habit: by default on request. With a clear scope, produce the report
  directly; only when the scope is unclear, list candidate points first and let them pick.
- Every message costs the receiver a turn, so messages carry only what the records cannot show: the start and closure
  signals, work ready to dispatch and changes to dispatched work, and, to the decision maker, decisions they must make,
  conflicts or anomalies, failures of the manager's own work, or a party that stopped responding. Completions and
  milestones are not announced.
- Handover documents re-query every state at the time of writing.
