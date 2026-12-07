# Platform reference: Cursor Projects

How the methods map onto a Cursor Project: one coordinator with worker agents (focused threads) sharing an Agent Store.
Facts observed in November 2026.

## Who holds the project assistant role

The coordinator usually runs on a cloud machine that does not hold the project's tool credentials, so a dedicated worker
on a self-hosted worker (the user's machine, where the credentials live) holds the project assistant role. If the coordinator can reach
the credentials and run this skill, it can hold the role itself; the start and closure signals then need no forwarding.

## Waking

- An agent runs one turn per incoming message or per subscribed event (`cursor-subscriptions`, for example pull request
  events). Comments other agents leave on an issue do not wake it. There is no schedule of its own.
- A timer (`subscribe_timer`) can wake it periodically; it is visible only inside the Project and costs the user's
  usage. Set one only after the decision maker agrees to the interval.

## Messages

- A worker's `SendToAgent` reaches only its parent coordinator. A responsible agent's start and closure signals reach a
  dedicated project assistant through the coordinator; the coordinator forwards them as they are.
- When a turn began with the coordinator's message and the worker sends nothing, its final output goes back to the
  coordinator automatically; other turns notify no one when they end. A worker the coordinator just created is in such a
  turn: the brief says whether to start or wait for the developer, and when the returned output is only an
  acknowledgement, the coordinator ends its turn without replying.
- The coordinator cannot see a worker's context: messages carry background, original words, links, the request, and
  absolute paths of files created or changed.

## Notes and standing settings

- Project assistant notes (pending actions, cached IDs) live in the Project store under `internal/`, in a file whose frontmatter carries
  the project assistant's own `subagentId`; agents update only their own reports. The store is visible only inside the Project, so
  anything collaborators need goes to the record homes.
- The store's `preferences.md` holds standing guidance for every agent. Workers may not infer or save preferences, so
  the coordinator or the user writes the handoff rules there, for example:

```markdown
## Project management

- Record homes are defined in <POLICY_PATH>; the tracker is <TRACKER>. The Cursor task tracker is for dispatch only.
- <The coordinator | AGENT NAME> holds the project assistant role and follows the manage-project skill.
- Responsible agents open or claim their item, keep it updated, and send a start signal when work starts and a closure
  signal when it closes; the coordinator forwards both to the project assistant unchanged.
- The coordinator tells the project assistant what records cannot show: requests or decisions a person gave it directly (with the
  words), and work that has no record yet.
```

## Dispatch board

The coordinator's task tracker can hold code review, document, and agent links. A worker cannot list all tasks, only
read known keys; to migrate existing work, ask the coordinator for the task list or keys.

## Pull requests and branches

- `ManagePullRequest` depends on the user's pull request settings and may answer that the user must create the pull
  request; ask the user to change the setting.
- A worker can push only branches it created, named by the run's prefix and suffix rule, so a branch prepared for
  another agent to commit to cannot be used; hand over a description or a merged change instead.

## Asking the user

Write background and steps before `AskQuestion`; the user may close it unanswered (treat as "not decided yet"). Write
non-ASCII text directly: questions written with `\u` escape sequences may be rejected as placeholders.

## Visibility of agents

`run-info` may show `visibility: team`, yet other people (even the owner) may be unable to open an agent's link. Do not
promise that collaborators can reach an agent directly; they reach the project assistant through the records or the coordinator.

## Reading other agents

`cursor-cloud` `batch-fetch-details` reads only agents of the same environment (or the same repository when there is no
saved environment). To learn from an agent in another Project, ask it to write its notes to a file both can read.
