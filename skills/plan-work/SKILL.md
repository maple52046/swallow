---
name: plan-work
description: >-
  Start a piece of work in swallow (a feature, bug fix, or refactor): pick the backlog issues it can close
  together, split a large theme into stages or an epic, keep any plan as scratch outside git, and write the
  results back to issues and the pull request. Use before implementing new or tracked work in swallow, and
  again when the work ends or stops partway.
---

# Plan Work

Issues and pull requests are the only lasting record of work; a plan is scratch, deleted when the work ends.

## When to Use This Skill

- Before you start implementing a feature, bug fix, or refactor, tracked or not.
- When the work ends or stops partway: step 4 writes the results back.

Opening or claiming the item, its status, and the start and closure signals follow
`skills/manage-project/SKILL.md` (tasks for the responsible agent).

## 1. Pick the issues

Scan the open backlog, one line per issue:

```sh
gh issue list -R maple52046/swallow --search "label:refactor,optimize,bug state:open" -L 200 \
  --json number,title,labels --jq '.[] | "#\(.number) \(.title) [\([.labels[].name] | join(","))]"'
```

From titles and `area:*` labels, pick the issues that touch the same component or code as your work and can
be done in the same change. Read only the picked issues in full (`gh issue view <n> --comments`).

Done when you have the list of issues this work closes or advances, each read in full.

## 2. Size the work

- A theme too large for one pull request goes in stages, one pull request per stage.
- A large theme gets an epic issue with one sub-issue per stage, linked as GitHub sub-issues:
  `gh api -X POST repos/maple52046/swallow/issues/<epic>/sub_issues -F sub_issue_id=<id>`, where `<id>` is
  `gh api repos/maple52046/swallow/issues/<n> --jq .id` (the numeric id, not the issue number).
- Work that retires a mechanism also updates the documents that restate it and adds the retired names to
  `RETIRED_TERMS` in `scripts/check-docs.py`.

## 3. Keep the plan as scratch

Write a plan only when the work needs one, in `docs/plans/manuscripts/` (git ignores it). Delete it when the
work ends; anything that must outlive the work goes into the issue or the pull request.

## 4. Write back

- Pull request description: `Closes #<n>` for each issue it completes, `Part of #<n>` for each it advances.
- Partly done: comment on the issue with what remains. A remainder that is itself a sizeable piece of work
  becomes a sub-issue.
- A new problem found during the work: open an issue right away, with
  - one type label: `feature`, `bug`, `optimize` (improves existing behavior), `refactor` (restructures without
    changing behavior), or `chore` (verification or maintenance);
  - for a design problem only, one origin label: `design:flawed` (the design had a gap), `design:drifted` (the
    code left the documented design), or `design:better` (a better design is now known);
  - its `area:*` labels.
- Titles name the component and the concrete problem or outcome, because the backlog scan reads titles only.
  Severity belongs in the Project's Priority field, which the PM or Bill sets.

Done when every picked issue has `Closes` or `Part of` in the pull request, every partial one has a comment
with what remains, every new problem has an issue, and the plan file is deleted.
