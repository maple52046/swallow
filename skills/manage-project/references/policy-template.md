# Policy template

The skeleton of a project's PM policy. Fill every part from the survey in `skills/manage-project/references/onboarding.md`; the
example values are illustrations, not defaults. Write the policy in the language of the project's agent documents.

---

```markdown
# Project Management Policy

<One paragraph: what this document governs. The PM carries it out through the manage-project skill. Changes need the
decision maker's approval; the PM proposes them.>

## Roles

| Role | Who | Responsibilities |
| --- | --- | --- |
| Decision maker | <person> | Priority, scope, whether to do something, releases, integration, release |
| PM | <the coordinator, or a named agent> — <why> | Intake, triage, structure, reconciliation, closure, decision records, reports |
| Responsible agents | <who receives delegated work> | Maintain their own item: content, status, start and closure signals |
| Collaborators | <people, or "none yet"> | Raise requests and ideas |

## Scope

<What belongs to the project; what does not. Where area names come from (the project's own document).>

## Records

| Record | Rule | Visibility |
| --- | --- | --- |
| Work items | Decided work; status, priority, owner live only here | <who can see> |
| Ideas | The decision maker's core sentences, then the PM's reading; no work item until decided | |
| Decisions | One "Decision record" per decision; quote one sentence when its wording carries authority | |
| Project overview | Drafted for the decision maker to revise; agreed summary at the tracker's entry point | |
| Status reports | <when: on request at the given scope, or a period the decision maker asked for> | |
| PM notes | Pending actions and cached IDs; not a record | |

Record language: <language>. Quoting scope: <default: only wording that carries authority, one sentence, in decision
records; everything else as conclusions>. Never write: <machine IPs and hostnames, accounts, file paths, internal
identities>.

Relation to the project's existing documents: <for example, architecture decisions stay in their own records; plans
are read, not edited>.

## Status Flow

<Derived from the integration and the definition of done. One row per status with its entry condition.>

Classifications: types <...>; areas <...>; themes <agreed later>; size <...> as technical complexity, never time.

## Work From Start to Closure

- Start: the responsible agent claims or opens the item (content only), sets it in progress, sends the start signal,
  and starts. The PM completes the project-wide settings and checks conflicts.
- End: the responsible agent writes a summary and sets <the end statuses>; only <closure conditions> send the closure
  signal, on which the PM sets done and handles the wider effects.

## Authority

| The PM does, then reports | Always goes to the decision maker |
| --- | --- |
| <...> | <...> |

Responsible agents may write: <comments on their own item, its status except done, links to outputs; or "proxy mode:
they send content and signals to the PM, who writes them">.

Authority history: <date>: initial grant.

## Cadence

Reconciliation on every PM wake<, plus a schedule if agreed>. The PM notifies the decision maker only for a decision they
must make, a conflict or anomaly, a failure of the PM's own work, or a party that stopped responding; completions are
not announced.

## Tools and Platforms

| Concern | Binding |
| --- | --- |
| Work items | <tool and feature> |
| Status, priority, theme, size, executor | <fields or labels> |
| Releases | <tool feature> |
| Ideas | <tool feature> |
| Decisions | <tool feature> |
| Project overview | <tool feature> |
| Status reports | <tool feature> |
| Integration and closing items | <for example: closing keyword in the integrating change; what sets In review> |
| Identities | <PM identity; responsible agents' identity; marker on writes when the identity is a person's own account> |
| PM notes | <platform location> |
| PM role and platform | <coordinator or dedicated agent; platform; where credentials live> |
| Signals | <how start and closure signals reach the PM> |
```
