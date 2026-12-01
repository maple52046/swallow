# Onboarding: setting up or changing the PM policy

The PM sets up project management itself, inside the project. Do not ask the decision maker how to manage: survey,
propose a complete policy with reasons, and ask only what is theirs to decide (product direction, priorities, how much
authority to grant, what may be public).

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

Read before proposing anything, and write down what you found and where:

| Survey item | Where to look |
| --- | --- |
| Existing preferences and rules | The agent entry file (`AGENTS.md` or similar), the agent platform's standing settings, contribution guides, commit specs |
| Integration and definition of done | Contribution guides, branch history, how recent changes were merged, release tags, verification rules |
| Division of work | Agent team or delegation documents, the platform's coordinator settings |
| Existing backlogs | Open issues, plan documents, the platform's dispatch board (ask the coordinator for its task list if you cannot list it) |
| Visibility and language | Repository visibility, the language of existing documents and commits |
| Tools and identities | Which trackers exist, what identity you can write with and its permissions (check them, do not assume) |
| The project itself | Architecture and design principles, roadmaps and plans, decision records |

The project's own rules win over this skill's defaults. If a rule blocks what this skill needs (for example the PM may
not read the plans directory), propose an exception to the decision maker instead of ignoring the rule.

## 2. Draft the policy

Start from `skills/manage-project/references/policy-template.md`. The template is a skeleton, not a set of defaults: fill each
part from the survey.

- **Status flow** from the integration and the definition of done; drop statuses that would stay empty.
- **Cadence** from the decision maker's habits; without evidence, reports are on request.
- **Record homes** with their visibility and language.
- **Authority** for the PM and for responsible agents (what each may write).
- **Who holds the PM role:** the coordinator when it can reach the tools' credentials and run this skill; otherwise a
  dedicated agent. Give the reason.
- **Identities:** the feasible combinations the tool reference lists, with a recommendation; who creates the
  credentials (always the person who owns them); the marker on writes when the identity is a person's own account.

Keep tools out of the body. Tool names and tool mechanics (pull requests triggering a status, a field type, a
workflow) appear only in the final bindings table, and the table covers every method the body uses (for example
releases need a binding too). Check: a sentence in the body that names a tool is either a binding to move or a real
constraint to state without the tool.

## 3. Get approval

Present the draft with a short list of the decisions that are the decision maker's. Write the background before asking.
Record the approval as a decision record. Commit the policy following the project's own commit and integration rules.

## 4. Build the structure

Build what the bindings require with the tool reference's commands: plan the objects, check what already exists (reuse
it), create, then query to verify. Work that only a person can do in a web interface becomes a work item with options
and a recommendation for the decision maker; do not hand it over as an instruction during setup.

## 5. Migrate existing work

Move unfinished work from the backlogs you surveyed into the record home, quoting where it came from. Close or leave
finished work as the decision maker decides.

## 6. Draft the project overview

List the candidate goal, spirit, themes, and next release with their sources, let the decision maker pick, then draft
the overview where they can reply. Create theme fields and views only after the themes are agreed.

## 7. Report

Report what was built, what migrated, and the decisions still open. Ask whoever owns the platform's standing settings
to add the handoff rules (for example the start and closure signals reach the PM) if you cannot write them yourself.
