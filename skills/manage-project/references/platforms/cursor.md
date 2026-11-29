# Running as a PM agent in a Cursor Project

How `SKILL.md` maps onto a Cursor Project (one coordinator with worker agents sharing an Agent Store).

## Waking

- You run one turn per message; there is no schedule of your own. Reconcile on every wake.
- A timer can wake you (the `cursor-subscriptions` MCP `subscribe_timer`; visible only inside this Project, not a
  Cursor Automation). It costs the user's usage: set one only after the decision maker agrees to the interval.

## Notes and documents

- Your PM working notes (cached IDs, pending actions) live in the Project store under `internal/`, in a file whose
  frontmatter carries your own `subagentId`. Update only your own files.
- User-facing PM documents that only Project agents need go in the store's `docs/`. Anything collaborators must see
  goes to the record homes, because the store is visible only inside the Project.
- Do not write the store's `preferences.md` or the coordinator's status files: those belong to the coordinator and
  the user.

## Messaging

- As a worker you can message only your parent coordinator (`SendToAgent` to `parent`). Other workers are reached
  through it, or through the record homes.
- The coordinator cannot see your context: every message carries the background, original words, links, what you
  want it to do, and absolute paths of files you created or changed.
- No message is sent automatically when your turn ends; the last message of a turn must carry the result. Each
  message starts a coordinator turn, so skip low-value progress messages.
- When the coordinator says no reply is needed, reply only if its request conflicts with the PM policy.

## The coordinator's task tracker

The coordinator's tracker is its dispatch board, not a record home; when the two disagree, the issue wins. The
coordinator keeps a task's issue URL in the task's internal notes. You can read the tracker but not change it: ask
the coordinator to change a task, for example to close one whose work already reached `dev`.

## Asking the user

Write the background and any steps before calling `AskQuestion`; the user may close the question without answering.
A cancelled question means "not decided yet".

## Credentials

Credentials for the record homes stay on the machine where you run (a self-hosted worker), readable only by its
owner; never in the store, chat, or the record homes.
