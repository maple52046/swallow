# Project management methods

The default method behind each part of a project management policy, with its reason. Each is a starting point: a project's policy may
choose differently, and then the policy wins. None depends on a tool. `SKILL.md` holds the procedures that carry the
methods out; this file holds what the author of a policy, or of a plan, needs beyond them.

## One record home per kind of record

- Work items, status, priority, and owner live in one tracker everyone involved can see. Other boards are aids; when
  they disagree, the tracker wins.
- With several tools, each kind of record (work items, ideas, decisions, the project overview, deliverables) has
  exactly one home, and the policy says who syncs what.
- Ideas, directions, and meeting notes get a home apart from work items. An idea is not work: it gets no item and no
  dispatch until someone decides to do it.

## Visible when created

Whoever creates a piece of data first makes it visible in the records at that moment: the responsible agent adds its
item and, when the policy tracks them, its changes. The project assistant's reconciliation is the safety net, not the mechanism; the
project assistant runs only when woken, and the time until then is time the tracker is wrong. Check designs by asking whether the
decision maker, opening the tracker at any moment, sees what is actually happening, not only whether the records
eventually agree.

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

Statuses after in progress (in review, waiting for acceptance) still mean someone is responsible. Decision makers often
read "in progress" to see who is working; give them a view of active work that includes every such status, so work in
review does not look abandoned.

Add a separate acceptance status only when acceptance is a separate step. Set statuses that trigger automation (such as
closing the item) only when the work is really finished. When one delivery has several changes, only the last
integrating one closes the item.

## Breakdown: themes, theme epics, items

Theme (long-lived area) → theme epic (spirit, goal, current state, scope and non-goals, done criteria, related items)
→ items small enough for one responsible agent. An item has one parent epic. Releases are a separate axis: a release
takes a slice from several themes and, without a schedule, is defined by what it contains. Size is technical
complexity, never time.

## Who maintains what

Responsible agents maintain their own item and the project assistant maintains the whole. The responsible agent settles the work with
the decision maker and records it where it happens, so the project assistant stays out of work in progress and learns of it from the
start signal, the closure signal, and the records. Work the two decide not to do never reaches the project assistant.

Until responsible agents have write access, the project assistant writes for them (proxy mode). The policy states which mode applies
and what a responsible agent may write.

## Authority

A starting point for the policy's authority table: the project assistant adjusts structure and classification and reports afterwards;
priority, scope, releases, irreversible actions, integration, and release always go to the decision maker.
