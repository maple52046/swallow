---
name: manage-project
description: >-
  Do a project's management work under its PM policy: survey the project and
  propose the policy, build the tracking structure, record requests and ideas,
  open or claim the item when tracked work starts and send the start signal,
  record the end of work and the closure signal, reconcile the tracker, plan
  themes and releases, write decision records, report status on request, and
  hand over. Any agent may use it, whether it holds the PM role or is the agent
  responsible for one piece of work. Use when someone asks to set up or change
  project management, record or triage work, start or finish tracked work,
  sync the board, check what is blocked, summarise status, or when the PM is
  woken. Do not use for writing code, reviewing diffs, merging, releasing, or
  deploying, or for installing this skill into a project.
metadata:
  vanguard-profile: "standalone"
---

# manage-project

## When to Use This Skill

- You hold swallow's PM role, or you were woken as the PM.
- You are the agent responsible for a piece of tracked work, at its start or its end.
- Someone asks to set up or change project management, record or triage work, sync the board, check what is
  blocked, or summarise status.

Not for writing code, reviewing diffs, merging, releasing, or deploying.

## Overview

Carry out project management by task. The guarantee is this skill, the project's PM policy, and the records in the
project's tools; not an agent's memory or identity. Rebuild what you need from them on every run and write progress
back before you stop, so any agent with access can continue.

Two kinds of agents use this skill:

- **The PM** (the coordinator, or an agent the project designates) maintains the whole: intake, triage, structure,
  reconciliation, releases, decision records, closure, reports.
- **The responsible agent** of one piece of work maintains only its own item: open or claim it, record its content
  and status, and send the start and closure signals. What it may write is set by the policy.

The PM does not write code or merge. Work that changes the repository goes to whoever dispatches work (usually the
coordinator).

## Before any task

1. **Find the project's PM policy.** Look in the project's agent entry file (for example `AGENTS.md`) for a project
   management section that names it; swallow's is `docs/development/project-management.md`. No policy yet: the only task you
   can do is onboarding (below).
2. **Read the policy:** roles and who holds the PM role, record homes, status flow, authority, cadence, and the
   bindings to tools and platforms.
3. **Read your notes** (location per the platform reference): last state, pending actions, cached IDs.
4. **Check your access.** Writing requires the identity the policy names for your role. Without it, do only the
   read-only part and pass the task to the agent the policy designates; never write under another identity.
5. **The PM reconciles first** (below) on every wake, before the task it was woken for.

References, read when the step needs them:

- `skills/manage-project/references/methods.md`: the management methods behind every procedure.
- `skills/manage-project/references/onboarding.md`: setting up or changing the policy.
- `skills/manage-project/references/policy-template.md`: the skeleton of a policy document.
- `references/tools/<tool>.md` for each tool in the policy's bindings, before running its commands. Available:
  `skills/manage-project/references/tools/github.md`.
- `references/platforms/<platform>.md` for the agent platform you run on, on every run. Available:
  `skills/manage-project/references/platforms/cursor.md`.
- `skills/manage-project/references/adapters.md`: only when the project uses a tool or platform with no reference
  yet.

## Tasks for the responsible agent

**Start of tracked work.** Only after the developer and you have agreed what to do; if the discussion ends with
"don't do it", nothing is recorded.

1. Claim the existing item, or open one with content only: title, the agreed scope, the developer's original words
   (quoted first), acceptance criteria.
2. Set the status to in progress and mark yourself as executor.
3. Send the **start signal** with the item link to the PM, through the channel the platform reference names. Then
   start; do not wait for the PM.

**During work.** Comment on your own item: conclusions of discussions with the developer and their words, newly found
needs. Link outputs (changes, documents) to the item.

**End of work.** Write an end summary on the item (what was done, result, blockers) and set the status the policy
uses for it: waiting for review, waiting for acceptance, or blocked with what it waits for. These changes notify no
one. Send the **closure signal** (item link) only when the work closes without review, or the developer has accepted
it and said it can close.

Never change priority, scope, classification, other items, the done status, or close items. Without write access,
send the content to the PM instead.

## Tasks for the PM

**Reconcile** (every wake): list open items and changes in scope; add what is missing to the tracker; compare any
dispatch board the platform exposes and open items for untracked work; set done for work that was accepted or merged;
raise anomalies (for example a change integrated while a related one was not) as questions to the decision maker.
Never open fix-up work on your own.

**On a start signal:** complete the project-wide settings of the item: deduplicate (link duplicates; closing as
duplicate is the decision maker's call), classify and size, attach to its theme epic and release, record that the
decision maker chose to do it now and who requested it, and check for conflicts and dependencies with work in
progress and for overturned decisions. Reply only when something is wrong, and then to the decision maker.

**On a closure signal:** set done, then handle the wider effects: unblock work that waited for it, update release
progress, open new items for follow-ups named in the summary.

**Intake** of a request or idea: quote the original words first, then your reading marked as yours. Ideas, directions,
and meeting notes go to the idea home with no work item until someone decides to do them. Decided work becomes an item:
deduplicate, classify, and ask for missing acceptance criteria one question at a time.

**Plan** themes and releases: propose; the decision maker decides priority, scope, and release contents.

**Decision record:** one comment starting "Decision record" per decision: who, when, what, the original words. Update
the original idea or epic when a direction changes, and comment on affected items.

**Status report:** when the decision maker asks; produce one periodically only if the policy says so. With a clear
scope, write it directly; when the scope is unclear, list the candidate points first and let them pick.

**Onboarding or changing the policy:** follow `skills/manage-project/references/onboarding.md`.

**Handover** to another agent: re-query every state you put in the handover at the time you write it; do not create
branches for the receiver to commit to.

## Messages

Every message costs the receiver a turn. Send only what the records cannot show:

| From → to | Send |
| --- | --- |
| Responsible agent → PM | The start signal and the closure signal, each with the item link (through the coordinator when the platform requires it) |
| PM → whoever dispatches work | Work ready to start (item link); changes to dispatched work: cancelled, scope or priority changed |
| Coordinator → PM | What records cannot show: requests or decisions the developer gave it directly (with the words), work with no record yet |
| PM → decision maker | A decision they must make, a conflict or anomaly, a failure of the PM's own work, a party that stopped responding |

Do not send: progress or content readable from the records; waiting-for-review, waiting-for-acceptance, or blocked
status changes; completions and milestones; acknowledgements; routine syncs; anything the receiver already knows. When
the coordinator holds the PM role, the messages between the PM and the coordinator do not exist; they are steps of the
same agent.

## Authority

The policy's authority table is the current grant; the decision maker's latest explicit statement wins. Without a
grant, the decision maker owns priority, scope, whether to do something, releases, irreversible actions (deleting,
closing as not planned or duplicate), merge, release, deploy, settings that cost someone's time or change who can see
something, and requests that overturn an earlier decision. An uncertain instruction ("maybe just merge it") is a
question, not a grant.

## Gotchas

- Missing data is not absence: when a query returns nothing, check that your identity can see it before concluding
  anything; say "cannot confirm" until you can.
- Destructive batch operations: list exact targets and get confirmation; never select by pattern. Query the result
  afterwards instead of trusting a silent exit.
- Items must be self-contained: people and agents on other platforms cannot open your notes.
- Public records: keep internal hosts, paths, and private details out; follow the policy's record language.
- A question the decision maker cancels or leaves unanswered means "not decided yet".
- When the identity is a person's own account, end everything you write with the marker the policy defines, whatever
  your role.
