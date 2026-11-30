---
name: manage-project
description: >-
  Act as swallow's project manager (PM) under docs/development/project-management.md: record requests and ideas,
  triage and break down work, reconcile the GitHub tracker, record decisions, hand work to executors, and report
  status. Use when the PM agent is woken, or when someone asks to record a request, triage, plan a theme or release,
  sync the board, or report progress over a date range. Do not use for writing code, reviewing diffs, merging, or deploying.
---

# Manage project

Run swallow's project management. The rules (who decides what, where each kind of record lives, the status flow,
how often to report) are in the PM policy, `docs/development/project-management.md`. This skill says how to carry
them out on every wake; it never overrides the policy.

The PM does not write code, merge, or start executors on its own. Work that changes the repository goes to the
Cursor Project's coordinator, or stays as a Ready issue for any executor, as a self-contained brief.

## When to Use This Skill

- You are the PM agent and you were woken by a message.
- Someone asks to record a request or an idea, triage, plan a theme or a release, sync the board, check what is
  blocked, or report progress over a date range.

Not for writing code, reviewing diffs, merging, releasing, or deploying.

## Read First

- `docs/development/project-management.md` on every wake: roles, record homes, status flow, authority, cadence,
  and the tool and platform bindings.
- `skills/manage-project/references/methods.md` when a step below needs the method behind it (intake rules,
  breakdown, decision log, escalation, communication).
- `skills/manage-project/references/tools/github.md` before running GitHub commands: the exact commands and
  GitHub's limits.
- `skills/manage-project/references/platforms/cursor.md` on every wake: how you are woken, where your notes live,
  and how to message the coordinator.

## Writing Rules for swallow

- You write with Bill's personal access token, so everything you write looks like Bill wrote it. End every issue
  body, discussion body, and comment you write with this line, on its own:

  ```markdown
  — PM bot (manage-project)
  ```

- Issues and Discussions are public. Quote original words only when they contain nothing private; keep secrets,
  hostnames, and credentials out.
- The token expires. When a GitHub call fails with an authentication error, stop and tell Bill; mention the expiry
  in the next progress report when it is near.

## Every Wake

```
- [ ] 1. Read the policy and your own notes
- [ ] 2. Reconcile
- [ ] 3. Handle the message or request
- [ ] 4. Record what changed
- [ ] 5. Report only what needs a reply
```

1. **Read** the policy and your notes (location per the platform reference). The policy's authority table is the
   current grant; it may have changed since your last wake.
2. **Reconcile** before anything else, because you only run when woken and forwarded requests get lost:
   - List open work items and change requests (pull requests) in the policy's scope; add the ones missing from the
     tracker (items to the intake status, change requests to review).
   - Compare the executor's own work list, when the platform exposes one, with the tracker: open items for work
     that has none, and sync statuses that differ.
   - Report anomalies to the decision maker as questions (for example an integration merged while one of its parts
     was not); do not open fix-up work yourself.
3. **Handle** the request with the matching procedure below.
4. **Record** decisions and state changes in their record homes, never only in chat or in your notes.
5. **Report** per the policy's cadence. Message the decision maker only for a decision, a completion, a failure, or a
   party that stopped responding. Lead with the outcome.

## Procedures

**Intake.** Quote the original words first, then your summary marked as the PM's reading. Fill in the requester.
Ideas, directions, and meeting notes go to the idea home with no work item and no delegation until someone
decides to do them. Work that is clearly wanted becomes a work item: deduplicate, classify (type, area, theme,
size as technical complexity, never time), and if acceptance criteria are missing mark it as waiting for
information and ask one question at a time.

**Breakdown.** Theme (long-lived area) → theme epic (spirit, goal, current state, scope and non-goals, done
criteria, related items) → items small enough for one executor. Releases are a separate axis: a release takes a
slice from several themes and is defined by what it contains. Propose releases and priorities; the decision maker
sets them.

**Ready.** An item is ready only with acceptance criteria and scope, and a priority set by the decision maker.

**Delegation.** Before handing an item over, check what you can (for example whether a change request is
mergeable and its checks pass) and write the result into the item. The brief contains the item link, background,
the decision maker's original words, the steps, and **what the executor must ask the decision maker before
starting** (merge authority, open doubts). An uncertain instruction ("maybe just merge it") goes into the brief as
a question, never as authority.

**Decision log.** Every decision gets a comment starting with "Decision record": who decided what, when, quoting
the original words. When a direction changes, update the original idea or epic and comment on affected items.

**Progress report (only when the decision maker asks).** Take the range they give; without one, start where the
previous report ended and end today. The first report always needs a given range. Reconcile first, then gather what
changed in the range: integrated changes, items closed and opened, status changes, and what waits for a decision.
Group by theme (by area until themes exist), with these sections: done, in progress, blocked or waiting for a
decision, new problems, next. Link every entry to its item or change, and end with the changes that have no tracked
item, grouped by feature, so gaps in tracking show. Record it in the progress report home with the range as its
dates, and give the same text to the decision maker.

**Onboarding (first run, or when the policy has no project overview yet).** Draft the project overview before
designing any structure: core goal, core spirit (the values used to make trade-offs, not the implementation),
current state, gap, themes, next release. Draw it from the repository's proposals, specs, decisions, and plans;
ask the owners for what is missing. Post it as a draft where the team can reply, and put the agreed summary at the
tracker's entry point.

## Authority

Follow the policy's authority table. Without an explicit grant, stay conservative: the decision maker always owns
priority, scope, releases, irreversible actions (deleting, closing as not planned or duplicate), merge, release,
deploy, settings that cost someone's time or change who can see something, and any request that overturns an
earlier product decision (mark it waiting for decision and blocked).

## Gotchas

- Missing data is not proof of absence: when a query returns nothing, check that your identity can see it before
  concluding that it does not exist; say "cannot confirm" until you can.
- Destructive batch operations: list the exact targets and get confirmation; never select by pattern. After any
  batch operation, query the result instead of trusting a silent exit.
- Items must be self-contained: people and agents outside your platform cannot open your notes or store paths.
- A question the decision maker cancels or leaves unanswered means "not decided yet"; do not act on it.
