# Onboarding: setting up or changing the project management policy

The project assistant sets up project management itself, inside the project. Do not ask the decision maker how to manage: survey,
propose a complete policy with reasons, and ask only what is theirs to decide (product direction, priorities, how much
authority to grant, what may be public).

Changing an existing policy: survey only what the change touches, run steps 2 and 3, then the parts of steps 4 to 7
the change affects.

```
- [ ] 1. Survey
- [ ] 2. Draft the policy
- [ ] 3. Get approval
- [ ] 4. Build the structure
- [ ] 5. Migrate existing work
- [ ] 6. Draft the project overview
- [ ] 7. Report
```

## 1. Survey

Survey what the project already has before proposing anything. The policy connects to it instead of replacing it; a
policy drafted without the survey gets redone almost item by item. Write down each finding and where you found it:

| Survey item | Find out | Where to look |
| --- | --- | --- |
| Existing preferences and rules | Standing instructions to participants and agents, and the commit and integration conventions. The policy cannot assume a practice the project lacks (pull request review, for example) | The agent entry file (`AGENTS.md` or similar), the agent platform's standing settings, contribution guides, commit specs |
| Integration and definition of done | How changes reach the main line, who reviews, and what counts as done (for example a deployment that passes on real machines). The status flow follows from this | Contribution guides, branch history, how recent changes were merged, release tags, verification rules |
| Division of work | Who owns what, how agents split work, any outsourcing | Agent team or delegation documents, the platform's coordinator settings |
| Existing backlogs | Unfinished work scattered in lists and boards, to migrate in step 5 | Open issues, plan documents, the platform's dispatch board (ask the coordinator for its task list if you cannot list it) |
| Visibility and language | Who can see each record home; if public, what must stay out (internal hosts, paths, private details); the language of records | Repository visibility, the language of existing documents and commits |
| Tools and identities | What the project already uses, and which identity you can write with and its permissions (check them, do not assume) | The trackers the project has; the identity set up for you, checked as the tool reference shows |
| The project itself | Goal, spirit, themes, and plans, for the overview in step 6 | Architecture and design principles, roadmaps and plans, decision records |

The survey is done when every row has a finding with its source, or "cannot confirm" with what blocked you.

The project's own rules win over this skill's defaults. If a rule blocks what this skill needs (for example agents may
not read the plans directory), ask the decision maker for an exception limited to when you need it (for example only
while drafting the overview or migrating work, read-only), and record it in the project's rules instead of ignoring
the rule.

## 2. Draft the policy

Start from [`policy-template.md`](policy-template.md) and fill each part from the survey; [`methods.md`](methods.md)
gives the default method and the reason for each part.

- **Status flow** from the integration and the definition of done; drop statuses that would stay empty.
- **Cadence** from the decision maker's habits; without evidence, reports are on request.
- **Record homes** with their visibility and language.
- **Authority** for the project assistant and for responsible agents (what each may write).
- **Who holds the project assistant role:** the coordinator when it can reach the tools' credentials and run this skill; otherwise a
  dedicated agent. Give the reason.
- **Role names** the project already uses (for example PM for the project assistant): keep them and say so under the
  roles.
- **Proxy mode or direct writes** for responsible agents, depending on whether they have write access.
- **Quoting scope** of original words, if the project wants something other than the default.
- **Model tiers**, if the platform lets you choose: routine operations (intake, fields, decision records, reconciliation)
  work with a mid-tier model; judgment and drafting (authority, conflicts, uncertain instructions, the policy) are
  better with a higher tier.
- **Identities:** the feasible combinations the tool reference lists, with a recommendation; who creates the
  credentials (always the person who owns them); the marker on writes when the identity is a person's own account.

Keep tools out of the body. Tool names and tool mechanics (pull requests triggering a status, a field type, a
workflow) appear only in the final bindings table, and the table covers every method the body uses (for example
releases need a binding too). Check: a sentence in the body that names a tool is either a binding to move or a real
constraint to state without the tool.

The draft is done when every part of the template is filled from a survey finding or listed as a decision for the
decision maker, and the check above finds no tool in the body.

## 3. Get approval

Present the draft with a short list of the decisions that are the decision maker's. Record the approval as a decision
record. Commit the policy following the project's own commit and integration rules, and make the project management
section of the agent entry file name the policy's path, replacing any wording that says the policy is pending, so
every agent finds it.

## 4. Build the structure

Build what the bindings require with the tool reference's commands: plan the objects, check what already exists (reuse
it), create, then query to verify. Work that only a person can do in a web interface becomes a work item with options
and a recommendation for the decision maker; do not hand it over as an instruction during setup.

## 5. Migrate existing work

Move unfinished work from the backlogs you surveyed into the record home, quoting where it came from. Close or leave
finished work as the decision maker decides.

## 6. Draft the project overview

List the candidates with their sources: the core goal, the core spirit (values used for trade-offs, not the
implementation), the current state, the gap, long-lived themes, and the next release. Let the decision maker pick,
then draft the overview where they can reply, and keep the agreed summary at the tracker's entry point. Create theme
fields and views only after the themes are agreed.

## 7. Report

Report what was built, what migrated, and the decisions still open. Ask whoever owns the platform's standing settings
to add the handoff rules (for example the start and closure signals reach the project assistant) if you cannot write them yourself.
