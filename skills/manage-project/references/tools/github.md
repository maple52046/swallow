# Tool reference: GitHub

How to carry out the methods on github.com: a Project as the tracker, Issues for work items, Discussions for ideas.
Facts checked in November 2026; re-check anything that fails.

Read by task: maintaining your own item needs "Running commands as the identity" (under Identities), Daily commands,
and Gotchas; drafting the policy's bindings adds the mapping and the identity table; "Building the structure" is for
onboarding and for reconciling statuses that automation changed.

## Mapping methods to features

| Method | Feature | Notes |
| --- | --- | --- |
| Tracker | A GitHub Project (owned by the organization or the user) | One Project across the project's repositories |
| Work items | Issues in the main repository | Areas as labels; do not transfer issues to component repositories |
| Ideas | Discussions (built-in Ideas; General for meeting notes) | The repository must have Discussions enabled; categories cannot be created through the API |
| Decisions | Issue or discussion comments starting "Decision record" | |
| Status | The Project's Status single-select field | Options follow the policy's status flow |
| Type | Organization issue types, or labels on user-owned repositories | |
| Priority | Organization Issue Field if it exists; otherwise a Project single-select field | |
| Theme, size, requester, executor | Project fields | A GitHub App cannot be an assignee |
| Epic → item | Sub-issues | One parent per issue |
| Releases | Milestones | Defined by contents when there is no date |
| Status reports | Project status updates (`createProjectV2StatusUpdate`) | Private when the Project is private |
| Project overview | A discussion draft; the agreed summary in the Project README | |
| Closing on delivery | Closing keywords (`Closes #<n>`) in the integrating pull request, or in the commit message when changes land without pull requests | Keywords act only in the repository where the change merges, when it reaches the default branch. With several repositories (for example component changes merged before a root change), only the last integrating change writes `Closes`; earlier ones write `Refs <OWNER>/<REPO>#<n>`. A link added in a comment never closes anything |

## Identities

Identity combines a credential type with an account. Offer the feasible combinations with a recommendation; the owner
of the account creates the credential.

| | GitHub App | Fine-grained PAT | Classic PAT |
| --- | --- | --- | --- |
| Shown as | `<app-slug>[bot]` | The token's account | The token's account |
| Organization Projects | Yes | Yes | Yes (`project` scope) |
| User-owned Projects | **No** (Projects permission exists only at organization level) | **No** (documented limitation) | Yes |
| Checks API | Yes | **No** (documented limitation) | Yes |
| Granularity | Per permission, per repository | Per permission, per repository | Per scope |

Suggestions: an organization with collaborators, a GitHub App; a user-owned repository and Project, a classic PAT
(`repo` covers issues, pull requests, and Discussions; `project` covers Projects; `read:org` lets `gh` log in), from the
owner's account with a marker on every write, or from a dedicated account when others must tell the writers apart.

### Running commands as the identity

Run every command as the policy's identity, never as a person's own login:

- **Provided by the environment:** on some hosts the project's workspace already hands `gh` the identity, a fresh
  token on each call made there. Run plain `gh` from inside the workspace; do not log in or set `GH_CONFIG_DIR`, since
  a token in the environment takes precedence over any stored login.
- **PAT:** log in once into a separate config directory, file storage so it cannot overwrite the person's keyring
  entry for the same account:
  `GH_CONFIG_DIR=<DIR> gh auth login --hostname github.com --insecure-storage --with-token < <TOKEN_FILE>`; then delete
  the token file. Run commands as `GH_CONFIG_DIR=<DIR> gh ...` or `export GH_CONFIG_DIR=<DIR>` first.
- **GitHub App:** `scripts/gh-app.sh` (in this skill) signs the app's JWT, exchanges it for an
  installation token, and runs `gh` with it; secrets never go to argv. Configuration: `app.pem` (mode 600) and
  `app.env` (`GH_APP_ID`, `GH_APP_INSTALLATION_ID`) in `$PM_GH_APP_DIR` (default `~/.config/pm-gh-app`).
  `scripts/gh-app.sh installations` finds the installation ID; `scripts/gh-app.sh identity` prints the permissions.

Check the identity before concluding that something does not exist: a token without `project` scope sees no Projects.
For a PAT, `gh api user --jq .login` and `gh auth status` (scopes). A GitHub App token gets HTTP 403 ("Resource not
accessible by integration") from `user`; check it with `gh api /installation/repositories --jq .total_count`.

## Building the structure

```sh
gh project list --owner <OWNER> --format json                   # existing Projects (needs project scope)
gh project create --owner <OWNER> --title "<TITLE>"
gh project link <NUMBER> --owner <OWNER> --repo <OWNER>/<REPO>
gh project field-list <NUMBER> --owner <OWNER> --format json    # field and option IDs
gh project field-create <NUMBER> --owner <OWNER> --name Size --data-type SINGLE_SELECT --single-select-options "S,M,L"
gh api -X PATCH repos/<OWNER>/<REPO> -F has_discussions=true    # enable Discussions (repository admin)
```

**Status options:** `updateProjectV2Field` with `singleSelectOptions` replaces the whole option set. Send the `id` of
every existing option you keep; an option without `id` is recreated, which clears the values on items and breaks
built-in workflows that pointed to it.

```graphql
mutation($f:ID!){updateProjectV2Field(input:{fieldId:$f,singleSelectOptions:[
  {id:"<EXISTING_OPTION_ID>",name:"Inbox",color:GRAY,description:"Received, not triaged"},
  {name:"Blocked",color:RED,description:"Waiting for a decision, information, or something external"}]}){projectV2Field{... on ProjectV2SingleSelectField{options{id name}}}}}
```

**Labels:** create from an exact list with an array, then list them to check the names. Never delete by pattern;
default labels (`bug`, `documentation`, `good first issue`, ...) can serve as types.

**Views:** `createProjectV2View` (name, layout), then `updateProjectV2View` sets `filter`, for example `status:Inbox`,
`status:"In review"`, `-status:Done`, `label:epic`. Include an active-work view that covers every status after in
progress, for example `status:"In progress","In review"`.

**Pull requests on the board:** a Project adds pull requests only when its auto-add workflow's filter includes them,
and that filter can be set only in the web interface; do not assume it does. When the policy tracks pull requests on
the board, the agent that opens one adds it (`gh project item-add <N> --owner <OWNER> --url <PR_URL>`) and sets its
status; reconciliation adds any that are still missing.

**Built-in workflows** (auto-add, item added, item closed, auto-close issue, ...): the API can read `enabled` and delete
them, nothing else:

```sh
gh api graphql -f query='{user(login:"<OWNER>"){projectV2(number:<N>){workflows(first:20){nodes{name enabled}}}}}'
```

Changing a workflow's target needs a person in the web interface; open that as a work item with options (leave as is
and let reconciliation cover it; the person retargets it; delete with approval). Enabled workflows can overwrite
statuses (for example "pull request linked" sets an item back to in progress while the pull request is open);
reconciliation corrects them. With auto-close on, setting Done closes the issue, so set Done on a backfilled item only
after its change has merged.

## Daily commands

```sh
gh issue list -R <OWNER>/<REPO> --state open --limit 500 --json number,title,url,labels
gh pr list -R <OWNER>/<REPO> --state open --limit 200 --json number,title,url,body
gh project item-list <NUMBER> --owner <OWNER> --format json --limit 1000
gh project item-add <NUMBER> --owner <OWNER> --url <ISSUE_URL> --format json --jq .id
gh project item-edit --id <ITEM_ID> --project-id <PROJECT_ID> --field-id <FIELD_ID> --single-select-option-id <OPTION_ID>
gh issue create -R <OWNER>/<REPO> --title "<TITLE>" --body-file <FILE>
gh issue comment <N> -R <OWNER>/<REPO> --body-file <FILE>
gh api -X POST repos/<OWNER>/<REPO>/issues/<EPIC>/sub_issues -F sub_issue_id=<CHILD_ISSUE_ID>   # numeric id, not number
gh api repos/<OWNER>/<REPO>/commits/<SHA>/check-runs --jq '.check_runs[] | {name, status, conclusion}'
```

New ideas and comments on discussions use GraphQL `createDiscussion` (repository ID and category ID) and
`addDiscussionComment`. Before telling a person the API cannot do something, list the mutations:
`gh api graphql -f query='{__schema{mutationType{fields{name}}}}' --jq '.data.__schema.mutationType.fields[].name'`.

## Gotchas

- `gh pr checks` reads a GraphQL field that GitHub App tokens cannot access; use the REST check-runs call above.
- zsh does not split an unquoted variable: `G="env GH_CONFIG_DIR=... gh"; $G ...` fails. Use `export`, or arrays for
  batches. `status` is read-only in zsh; do not use it as a variable name.
- When `git push` over ssh hangs, push over HTTPS with `gh` as the credential helper:
  `git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/<OWNER>/<REPO>.git HEAD:<BRANCH>`.
- Introspection queries may use `__Type.inputFields` at most twice per request.
