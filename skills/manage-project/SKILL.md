---
name: manage-project
description: >-
  Carry out a project's management by task, under the project management
  policy: set up or change the policy (survey, then propose), take in requests
  and ideas, keep a tracked item current from the start of work to its
  closure, reconcile the tracker with what actually happened, plan themes and
  releases, record decisions, report status, and hand over. Use when someone
  asks to set up or change project management, record or triage work, sync the
  board, check what is blocked, or summarise status; when you are about to
  start, or have just finished, a piece of work in a project that has a
  project management policy, even if nobody mentions project management; or
  when the project assistant (some projects call it the PM) is woken or
  receives a start or closure signal. Do not use for the work itself (writing
  code, reviewing diffs, merging, releasing, deploying) or for installing this
  skill into a project (use setup-project-assistant).
metadata:
  vanguard-profile: "standalone"
---

# manage-project

Carry out project management by task. The guarantee is this skill, the project management policy, and the records in the
project's tools; not an agent's memory or identity. Rebuild what you need from them on every run and write progress
back before you stop, so any agent with access can continue.

Two roles use this skill:

- **The project assistant** (the coordinator, or an agent the project designates) maintains the whole: intake, triage, structure,
  reconciliation, releases, decision records, closure, reports.
- **The responsible agent** of one piece of work maintains only its own item: it opens or claims the item, records its
  content and status, and sends the start and closure signals. The policy sets what it may write; while it has no
  write access the project runs in **proxy mode**, which may last long.

A policy may call a role by the project's own name, for example PM for the project assistant; read that name as the
role here.

The project assistant does not write code or merge. Apart from the policy document, work that changes the repository goes to whoever
dispatches work (usually the coordinator).

## Before any task

1. **Find the project management policy.** The project's agent entry file (for example `AGENTS.md`) names it in a project
   management section; the default is `docs/project-management.md`. No policy yet: the only task is onboarding
   (below), and it is the project assistant's.
2. **Read the policy** until you know which role you act in, what that role may write and under which identity, and
   which tools and platform the policy binds.
3. **Read the references the bindings call for:** `references/platforms/<platform>.md` for the platform you run on, on
   every run (it names the channel for signals and where notes live), and `references/tools/<tool>.md` for each bound
   tool before running its commands. Available: [`references/platforms/cursor.md`](references/platforms/cursor.md),
   [`references/tools/github.md`](references/tools/github.md). When a bound tool or platform has no reference, write
   one first, following [`references/adapters.md`](references/adapters.md).
4. **Read your notes** (location per the platform reference): last state, pending actions, cached IDs.
5. **Check your access.** Writing requires the identity the policy names for your role. Without it, do the read-only
   part and hand the writing to the agent the policy designates; never write under another identity.
6. **The project assistant reconciles first** (below) on every wake, before the task it was woken for. It runs only when woken and
   signals get lost, so the records, not the messages, show what happened.

## Tasks for the responsible agent

Your writes stop at your own item: its content, comments, links to outputs, the changes you open when the policy
tracks changes in the tracker, and its status up to the end statuses below. Priority, scope, classification, the done status, closing, and every other item are the project assistant's. In proxy mode,
send the project assistant what each step below would write (with the signal, when the step has one), and the project assistant writes it.

**Start of tracked work.** Only after the decision maker and you have agreed what to do; if the discussion ends with
"don't do it", nothing is recorded.

1. Claim the existing item, or open one with content only: title, the agreed scope and decisions, acceptance
   criteria, written as conclusions (see Original words).
2. Set the status to in progress and mark yourself as executor.
3. Send the **start signal** with the item link to the project assistant, through the channel the platform reference names. Then
   start; do not wait for the project assistant.

**During work.** Comment on your own item with the conclusions of discussions with the decision maker and newly found
needs. Link outputs (changes, documents) to the item. When you open a change (for example a pull request) and the
policy tracks changes in the tracker, add the change to the tracker yourself, with the same status as your item, at the
moment you open it: you create the data first, so it is yours to make visible; the project assistant's reconciliation only catches
what slips through.

**End of work.** Write an end summary on the item (what was done, result, blockers) and set the status the policy
uses for it: waiting for review, waiting for acceptance, or blocked with what it waits for. These changes notify no
one. Send the **closure signal** (item link) only when the work closes without review, or the decision maker has
accepted it and said it can close.

## Tasks for the project assistant

**Reconcile**, checking:

- new and open items, changes (pull requests), and branches in scope, including changes the policy tracks that are
  missing from the tracker;
- the dispatch board the platform exposes, for tasks with no item;
- statuses that automation may have changed back (see the tool reference);
- work that was accepted or integrated, to set done.

Backfill untracked work: a change or branch that matches an item gets the item's link on the change and the item's
status updated; one that matches nothing gets a new item marked as created retroactively, with the change's author as
requester; when you cannot tell, list it for the decision maker. A link added this way does not close the item when
the change is integrated, so close such items yourself afterwards. Raise anomalies (for example a change integrated
while a related one was not) as questions to the decision maker; never open fix-up work on your own.

Reconciliation is done when every change, branch, and dispatched task in scope maps to an item or is listed for the
decision maker, and every item's status matches what the records show.

**In proxy mode,** first write what the responsible agent sent (item content, comments, end summary, status) onto its
item, then handle the signal as below.

**On a start signal:** complete the project-wide settings of the item: deduplicate (link duplicates; closing as
duplicate is the decision maker's call), classify and size, attach to its theme epic and release, record that the
decision maker chose to do it now and who requested it, and check for conflicts and dependencies with work in
progress and for overturned decisions. Reply only when something is wrong, and then to the decision maker.

**On a closure signal:** set done, then handle the wider effects: unblock work that waited for it, update release
progress, open new items for follow-ups named in the summary.

**Intake** of a request or idea, by what it is:

- An idea, a direction, or meeting notes go to the idea home, with no work item until someone decides to do them.
  Keep the decision maker's core sentences (not the conversation) and add your reading: the core, its relation to the
  project's spirit, its relation to existing work, and the open questions.
- Decided work becomes an item, linked back to its idea when it has one. Write the request as conclusions and
  acceptance criteria in your words, mark what is your interpretation, deduplicate, classify, and ask for missing
  acceptance criteria one question at a time.

**Plan** themes and releases: propose, using the Breakdown section of [`references/methods.md`](references/methods.md);
the decision maker decides priority, scope, and release contents.

**Decision record:** one comment starting "Decision record" per decision: who, when, what, and the one sentence whose
wording carries authority, quoted (see Original words). When a direction changes, update the original idea or epic
and comment on affected items.

**Status report:** when the decision maker asks; produce one periodically only if the policy says so. With a clear
scope, write it directly; when the scope is unclear, list the candidate points first and let them pick.

**Onboarding or changing the policy:** follow [`references/onboarding.md`](references/onboarding.md). It drafts from
[`references/policy-template.md`](references/policy-template.md). Read [`references/methods.md`](references/methods.md)
with it: the default method and the reason behind each part of a policy. Read it also when you must decide something
the procedures here do not cover (a new status, where a kind of record should live).

**Handover** to another agent (including a change of model): give the identity and the commands to run as it, cached
IDs, the rules in force, a snapshot of the board, and the pending decisions, each state re-queried when you write it.
Describe unfinished repository work instead of leaving a branch for the receiver to commit to: a platform may let an
agent push only branches it created.

## Original words

The decision maker's words are kept for two purposes: nothing gets recorded that they did not say, and decisions keep
their basis. So, when writing to the records:

- Quote only wording that carries authority (granting authority, setting scope, deciding whether to do something), one
  sentence, in the decision record.
- An idea keeps the core sentences that state it (see Intake).
- Write everything else (discussions, requests, item content) as conclusions in your own words. A fragment that needs
  the conversation to make sense ("then do as you suggested") becomes the conclusion it pointed to; the
  back-and-forth of a discussion stays out.
- Messages between agents may carry the full words; trimming happens when writing to the records.

The policy may set a different quoting scope; follow it.

## Messages

Every message costs the receiver a turn. Send only what the records cannot show:

| From → to | Send |
| --- | --- |
| Responsible agent → project assistant | The start signal and the closure signal, each with the item link (through the coordinator when the platform requires it); in proxy mode, also the content the project assistant writes for it |
| Project assistant → whoever dispatches work | Work ready to start (item link); changes to dispatched work: cancelled, scope or priority changed |
| Coordinator → project assistant | What records cannot show: requests or decisions a person gave it directly (with the words), work with no record yet |
| Project assistant → decision maker | A decision they must make, a conflict or anomaly, a failure of the project assistant's own work, a party that stopped responding |

Everything else stays in the records and is not sent: progress and content readable there (including the project assistant reporting
to the coordinator what it did); waiting-for-review, waiting-for-acceptance, and blocked status changes; completions
and milestones; acknowledgements; routine syncs. When the coordinator holds the project assistant role, the messages between the project assistant
and the coordinator do not exist; they are steps of the same agent.

When you ask the decision maker something, lead with the outcome, then write the background and any steps they must
perform, so the question itself holds only the decision; ask one question at a time. Prefer asking for a permission
grant over asking a person to repeat manual steps; when they must act, give step-by-step instructions with field
names as the interface shows them.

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
- Items must be self-contained: people and agents on other platforms cannot open your notes or links only you can
  reach. Execution details (machine, agent instance, working directory) stay in your notes.
- Public records: keep machine IPs and hostnames, accounts, file paths, and internal identities out; follow the
  policy's record language.
- A question the decision maker cancels or leaves unanswered means "not decided yet".
- When the identity is a person's own account, end everything you write with the marker the policy defines, whatever
  your role.
