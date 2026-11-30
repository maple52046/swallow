# GitHub as a record home

How to carry out `SKILL.md` on GitHub: Projects for the tracker, Issues for work items, Discussions for ideas.
The project's own values (owner, project number, repositories, field names) are in the PM policy.

Run every command through `GH_CONFIG_DIR=~/.config/swallow-pm-gh gh` so it uses the PM's own identity, never a developer's login.

## Lookups (cache the IDs in your notes)

```sh
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh project view <NUMBER> --owner <OWNER> --format json --jq .id                  # project node ID
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh project field-list <NUMBER> --owner <OWNER> --format json                     # field and option IDs
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh api graphql -f query='query($o:String!,$r:String!){repository(owner:$o,name:$r){id discussionCategories(first:20){nodes{id name}}}}' -f o=<OWNER> -f r=<REPO>
```

## Reconcile

```sh
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh issue list -R <OWNER>/<REPO> --state open --limit 500 --json number,title,url,labels
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh pr list -R <OWNER>/<REPO> --state open --limit 200 --json number,title,url,body
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh project item-list <NUMBER> --owner <OWNER> --format json --limit 1000
```

Add what is missing, then set its status:

```sh
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh project item-add <NUMBER> --owner <OWNER> --url <ISSUE_OR_PR_URL> --format json --jq .id
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh project item-edit --id <ITEM_ID> --project-id <PROJECT_ID> --field-id <FIELD_ID> --single-select-option-id <OPTION_ID>
```

An open pull request that says `Closes #<n>` moves that item to In review. Add the pull request itself to the
project too, so the board shows what waits for review. Also read the commits that reached `dev` since your last
wake (`git log` on a fresh fetch): a `Closes: #<n>` or `Refs: #<n>` footer there means the item was integrated
without a pull request.

Check the built-in workflows on every wake; report any change in which ones are enabled:

```sh
GH_CONFIG_DIR=~/.config/swallow-pm-gh gh api graphql -f query='{node(id:"<PROJECT_ID>"){... on ProjectV2{workflows(first:20){nodes{name enabled}}}}}'
```

## Work items

- Create: `GH_CONFIG_DIR=~/.config/swallow-pm-gh gh issue create -R <OWNER>/<REPO> --title ... --body-file <FILE> --label <LABEL>`; then add it to
  the project and set its fields.
- Sub-issues (epic → item): GraphQL `addSubIssue`, or REST
  `GH_CONFIG_DIR=~/.config/swallow-pm-gh gh api -X POST repos/<OWNER>/<REPO>/issues/<EPIC_NUMBER>/sub_issues -F sub_issue_id=<ISSUE_ID>` where
  `<ISSUE_ID>` is the numeric `id` of the child, not its number. An issue has at most one parent; an item that
  already belongs to another epic gets only the theme field and is listed under "Related" in the theme epic.
- Labels for "waiting for decision" and "waiting for information" always go with the Blocked status.

## Ideas and decisions

- New idea: GraphQL `createDiscussion` with the repository ID and the category ID (Ideas for directions, General
  for meeting notes). Categories cannot be created through the API; use the built-in ones.
- Decision record: `GH_CONFIG_DIR=~/.config/swallow-pm-gh gh issue comment <N> -R <OWNER>/<REPO> --body-file <FILE>`, or GraphQL
  `addDiscussionComment` on a discussion.
- Progress report: GraphQL `createProjectV2StatusUpdate` with `projectId`, `startDate` and `targetDate` (the range,
  `YYYY-MM-DD`), `status` (`ON_TRACK`, `AT_RISK`, `OFF_TRACK`), and `body`. The previous report's range:
  `GH_CONFIG_DIR=~/.config/swallow-pm-gh gh api graphql -f query='{node(id:"<PROJECT_ID>"){... on ProjectV2{statusUpdates(last:1){nodes{startDate targetDate createdAt}}}}}'`.
- Report inputs for a range: issues closed and opened (`gh issue list --search "closed:<FROM>..<TO>"`, `created:`),
  pull requests merged into `dev` (`gh pr list --state merged --search "merged:<FROM>..<TO>"`), and the commits on
  `dev` in the range (`git log --since --until` on a fresh fetch).

## Delivery and checks

- Only the last integrating pull request carries `Closes #<n>`; others write `Refs: #<n>`. Closing keywords take
  effect when the pull request merges into the default branch (`dev`), including a rebase merge.
- Releases: `GH_CONFIG_DIR=~/.config/swallow-pm-gh gh api -X POST repos/<OWNER>/<REPO>/milestones -f title=<TAG> -f description=...`;
  set an issue's milestone with `gh issue edit <N> -R <OWNER>/<REPO> --milestone <TAG>`.
- Read CI with REST: `GH_CONFIG_DIR=~/.config/swallow-pm-gh gh api repos/<OWNER>/<REPO>/commits/<SHA>/check-runs --jq '.check_runs[] | {name, status, conclusion}'`.
  `gh pr checks` uses a GraphQL field that GitHub App tokens cannot read.

## Limits

- A GitHub App cannot be an assignee; record the executor in a project field.
- Built-in project workflows (auto-add, auto-close) cannot be configured through the API, only read or deleted;
  reconciliation covers what they would do. With auto-close on, moving an item to Done closes the issue, so set Done
  only when the work is finished.
- Views can be changed through GraphQL (`createProjectV2View`, `updateProjectV2View`); check the mutation list
  before telling a human that the API cannot do something:
  `GH_CONFIG_DIR=~/.config/swallow-pm-gh gh api graphql -f query='{__schema{mutationType{fields{name}}}}' --jq '.data.__schema.mutationType.fields[].name'`.
- Issue types and organization Issue Fields (such as Priority) exist only for organizations.
