# Adding a tool or platform reference

This skill keeps methods and tools apart. Each tool and each agent platform has one reference file, and no file assumes
another, so a project can combine several tools and run its roles on different platforms. When a project uses a tool or
platform without a reference, write one before binding the policy to it; the methods do not change.

## Tool reference: `references/tools/<tool>.md`

Answer each of these, with the date the facts were checked:

1. **Mapping:** which feature holds each kind of record the methods use (work items, ideas, decisions, overview, status
   reports, releases, epics); say plainly which kinds the tool cannot hold, so the project puts them elsewhere.
2. **Fields:** what carries status, type, area, theme, size, priority, requester, executor.
3. **Identities:** the feasible combinations of credential type and account, with their conditions, trade-offs, and a
   suggestion; how to run commands as that identity without touching a person's own login; how to check its access.
4. **Structure:** commands to create and verify the structure, and to reuse what exists.
5. **Daily commands:** reconcile, add and edit items, comment, link changes, read CI results.
6. **Limits:** what the API cannot do, what only a person can do in a web interface, and what triggers automation.

## Platform reference: `references/platforms/<platform>.md`

Answer each of these, with the date the facts were observed:

1. **Project assistant role:** whether the coordinator can hold it (credentials, ability to run this skill) or a dedicated agent should.
2. **Waking:** how an agent is woken, whether it can be woken on a schedule or by events, and who pays.
3. **Notes:** where the project assistant keeps notes so a new or restarted agent can continue.
4. **Messages:** how signals reach the project assistant, what the receiver can see, and what each message costs.
5. **Standing settings:** where handoff rules live so every agent reads them on every run, and who may write there.
6. **Changes:** whether agents can open pull requests and which branches they can push.
7. **Credentials:** whether the project assistant's machine can hold the tools' credentials safely.
8. **Dispatch board:** whether the platform keeps its own list of dispatched tasks, and how the project assistant reads it when
   reconciling.
