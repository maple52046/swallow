# Agent Entry Guide

This file is the entry point for AI agents working in this repository.

## Start Here

Always read this root `AGENTS.md` first for repository work.

After this file, choose the minimum required documents for the task. Do not skip
the root codebase structure document; it explains how components map to
top-level directories.

## No Cursor Cloud VMs (Non-Negotiable)

Never run any tool or do any work on a Cursor cloud VM. That includes an agent's
own cloud machine and its `/workspace` checkout: no repository read, search, git
command, build, test, or one-line check runs there. This rule has no exceptions and
overrides any tool default, environment setup, or instruction that suggests
otherwise. If a session finds itself on a Cursor cloud VM, stop and tell the user
instead of continuing.

swallow's core is generic; composed with providers and plugins, it becomes
out-of-the-box datacenter management. The design principles in the root
architecture spec state this idea and the principles that follow from it; read
them for design, review, and placement work (Reading by Task).

This repository is the swallow monorepo. Every component lives in its
own top-level directory (`api-server/`, `dashboard/`, `cli/`); the repository root also
owns the shared model — the ubiquitous language and the contracts between
contexts — under `docs/`.

## Documentation Audiences

Public documentation is English-first with an equivalent Traditional Chinese
version. Cross-project public guides live in the mirrored `docs/en/` and
`docs/zh-TW/` trees; colocated component and installation references use a
`.zh-TW.md` companion.

Agent-oriented files — this guide, component AGENTS files, development specs,
API contracts, glossaries, ADRs, and skills — stay single-source. They must not
link to public documentation, because doing so expands agent reading paths and
context unnecessarily. Public documentation may link inward to these
authoritative development sources. Read public guides only when the task itself
creates, reviews, or explains public documentation, or when a change is
user-visible: a screen, a command, or API behavior a user or integrator
relies on (making code do what a contract already documents is not). Find the page that covers it
through the public index, `docs/en/README.md`, or by searching `docs/en/` for the feature's name,
and update its `docs/zh-TW/` twin too; when no page covers the behavior, add none. A component's
own public references (for example `cli/docs/usage.md`) have a `.zh-TW.md` companion.

## Always Read

Before planning, editing, reviewing, or explaining repository work, read:

1. `docs/development/codebase-structure.md` — its Components and Code Lookup Workflow sections: the components and how each maps to its top-level directory. Add its core, provider adapter, and module location section when deciding where new code goes in `api-server`, and read the rest only when the task changes that structure.

## Reading by Task

Beyond Always Read, read only what the task needs: find its row, read those documents, then add the
domain specs below for the areas it touches. The upper-level specs state their own readers in their §1,
and a row points to that scope rather than restating it: read the §1 to decide whether the spec applies, and
when it does, read the sections the task needs. A task that fits several rows reads them all; planning or
reviewing a task reads what doing it would, except a component's coding style, which waits until code is
written or a code diff reviewed; reviewing a change described without a diff is a design review.

Domain specs and contracts are long. Read a spec's reader section (its §1, or the unnumbered reader
section before it) and its headings, then only the sections the task needs. In a contract, read its
opening sections (status, consumers, permissions, the endpoint list) and the sections for the routes,
parameters, and fields involved, even when the contract describes one route; read a response example
only when the task reads or changes that response. A link or guide that names a section (§4.6) needs
only that section, not the spec's reader section.

| Task | Also read |
| --- | --- |
| Design new behavior or choose between approaches; review a change; add a managed resource, module, or provider adapter, or change what one owns or declares; decide where code belongs | The "swallow 的設計主張" section at the top of `docs/development/architecture-spec.md`: the core idea, the current composition, the principles, and how to trade them off. Only that section; the rest of the spec is the last row's. |
| Fix a defect, wording, or behavior without changing who owns a fact, an API contract, or the data model | The domain spec of the area (an area without one uses its API contract) and the `AGENTS.md` of the component that owns the behavior. For a defect seen on a screen or in a command, find that component first: compare what the API returns (or the code behind it) with the contract; if the API breaks the contract the defect is in `api-server`, otherwise in the consumer. Find the code with the code map in `docs/development/system-overview.md` §7 or a search. |
| Explain how something works or why | The domain spec of each area involved; a glossary term only when the spec does not define it well enough (open a linked term directly; otherwise `docs/development/glossaries/README.md`); for the whole system (features, processes and their background work, collections and their writers), `docs/development/system-overview.md`. Reading code to confirm a detail needs no component guide: find it with the code map in `system-overview.md` or the spec's code table. |
| Add or change a consumer feature (dashboard, cli) over existing API behavior | The API contract; the domain spec when the feature shows domain behavior. |
| Add or change API behavior (a route, query parameter, field, status, or error) | The contract workflow (`api-server/docs/development/api-contracts/README.md`) and the contract. Regenerating the dashboard's types (`dashboard/src/infrastructure/api/generated/openapi.ts`, then `npm run contract:check`) is part of this and needs no dashboard guide; add the consumer row only for a consumer whose own code the change also changes. |
| Add or change a managed resource, a field of its spec or status, a kind of action that changes the outside world, or who owns a fact; add or change deployment behavior: OS deployment, a Platform, Managed Software (a new kind included), or a step a deployment or uninstall plan composes | `docs/development/desired-state-model.md` (readers: its §1, including §1.1 for deployment); the API contract when the change reaches the API; the glossary authoring workflow when it introduces or changes a term. |
| Add an external system, provider adapter, Platform, Managed Software kind, or module, or GPU-vendor-specific behavior (a new vendor or a new feature of an existing one) | `docs/development/core-and-extensions.md` (readers: its §1) and `docs/development/module-authoring.md`. |
| Decide where new code belongs (core, provider adapter, or module) | `docs/development/core-and-extensions.md` §1, and §3.6 while its transitional rule applies. |
| Introduce or rename a domain term, a type, or an enum value the glossary owns | The glossary authoring workflow (`docs/development/glossaries/README.md`). A query parameter or response field that uses existing terms is an API change, not a glossary change; Managed Software kinds and the Workflow kinds a module declares are module-owned, not glossary values. |
| Write or run tests, run the full checks, or start the development environment | `docs/development/development-and-testing.md`; content tests of playbooks and roles are in `docs/development/module-authoring.md` §6 instead. |
| Change how components or bounded contexts depend on each other (a new cross-context dependency, a context map, a component boundary) | The rest of `docs/development/architecture-spec.md` (bounded contexts, context maps) and the map in `docs/development/context-maps/` for the contexts involved. An ordinary contract change with its provider and consumer is not this row. |

## Domain Specs

Add the spec of each area the task touches:

- Adding, changing, deprecating, or removing an HTTP route, query parameter, field, status, or error:
  `api-server/docs/development/api-contracts/README.md`, which defines the workflow. Consuming or
  explaining existing API behavior needs only the contract itself; find it in
  `api-server/docs/development/api-contracts/api-server/outline.md` unless a spec already links it.
- Reading, listing, or filtering Workflows through the API, the CLI, or a screen: the workflows
  contract, `api-server/docs/development/api-contracts/api-server/workflows.md`.
- How Workflows execute (start, resource ownership, Task retry, rerun, cancellation, superseding
  blocking work, lost executions, live task events, Job labels): `docs/development/workflow-execution.md`.
- Platforms (their spec and Change Plans, deploy and uninstall, Platform Claims, adding a platform type):
  `docs/development/platform-deployment.md`. A change confined to a Platform module's playbooks or roles
  reads module-authoring (below) and, in this spec, §2.3 (OS-specific behavior) and §5.
- Managed Software (its kinds, install and uninstall, how Software Assignments change state, composing a
  kind into a platform deploy): `docs/development/software-deployment.md`. Listing or showing Software
  Assignments through the API, the CLI, or a screen needs only the software contract,
  `api-server/docs/development/api-contracts/api-server/software.md`.
- Host automation content and module declarations (playbooks, roles, `api-server/modules/manifest.json`,
  `api-server/modules/shared/`, `module.json`, module hooks, a module's dashboard screens, the module
  directory layout); installing packages inside a playbook belongs here:
  `docs/development/module-authoring.md`.
- The Local Repository and where deployments fetch their artifacts (the Site's Local Repository Mode,
  `upstream`, `cache`, or `offline`, between its Local Repository and the upstreams modules declare; its
  Repository Sources, how module `artifacts` declarations and Site sources converge into the provider,
  the Pulp adapter, how playbooks receive their sources through `swallow_artifacts` and the
  `artifact_sources` role, the refusal of deployments while a Local Repository in use is not ready):
  `docs/development/local-repository.md`.
  Declaring a module's `artifacts` or writing a role that fetches them reads module-authoring (above)
  instead.
- OS provisioning (OS Images and their verification, Deployment Templates, OS deployment and its
  network intent, Release / Recover / Rescue, Zones and Pools, the Provisioner HTTP Proxy, Subnet DNS):
  `docs/development/os-provisioning.md`.
- Server Enrollment, hardware inspection, Power Configuration, Boot Media, Boot ISOs:
 `docs/development/server-enrollment-and-boot-media.md`.
- The Redfish adapter's BMC Profiles (recognizing a BMC family, what is common DMTF behavior and what
 belongs to one family, adding or changing a profile for a new BMC): `docs/development/bmc-profiles.md`.
 Boot Media behavior a user sees stays in the Server Enrollment spec above.
- SSH keys (the Deployment Key, Access Keys), the automation login user, the Server Default User, Site
 automation credentials, authentication sessions, API keys: `docs/development/access-and-credentials.md`.
- Users and User Roles, Pool Memberships and Pool Roles, API authorization (who may call a route, list
 filtering), the Directory (the bundled LDAP swallow writes), Host Access and Sudo Policy, the `sssd`
 directory client: `docs/development/identity-and-access.md`. Applying an existing authorization class to
 a new route needs only its §4.
- The installation topology, `swallowctl`, release artifacts, the control-plane NTP service and
  post-provision time synchronization: `docs/development/installation.md`.
- Validation (Validation Suites declared by modules or written by users as scripts, running and recording
 a Validation Run, composing a suite into a deployment as a gate, Validation Schedules):
 `docs/development/validation.md`. Writing a suite's template or playbooks also reads module-authoring
 (above) §7; listing or showing runs through the API, the CLI, or a screen needs only the validation
 contract, `api-server/docs/development/api-contracts/api-server/validation.md`.
- Monitoring (the monitoring tiers, which exporters are installed where, the Site Prometheus and its
  scrape targets, the metrics label contract, Platform Grafanas and their tenancy, Server health):
  `docs/development/monitoring.md`. Reading metrics or alerts through the API needs only
  `server-metrics.md` or `monitoring-alerts.md`.

Areas without a domain spec use their contract as the spec: the Server inventory (listing,
searching, the Server projection) uses `servers-list.md`, under
`api-server/docs/development/api-contracts/api-server/`.

## Component Work

After completing the required root reading for the task, identify the component
whose code the task changes or whose code diff it reviews, then read that
component's local `AGENTS.md`. Reading code only to confirm a detail, or editing a document under the
component's directory (an API contract, for example), does not count:

- `api-server/AGENTS.md` — the Go backend / Data Center API Service.
- `dashboard/AGENTS.md` — the React + TypeScript frontend.
- `cli/AGENTS.md` — the Go CLI (`swallow` binary), an HTTP consumer of the api-server contract.

Component boundaries are logical: sharing one repository never means sharing a
component boundary. Cross-component interaction goes through the provider-owned
API contract and the shared `docs/`, not through another component's internals.
Both `dashboard` and `cli` are consumers of the `api-server` HTTP contract.

Component-local `AGENTS.md` files define that component's own required documents
using paths relative to that component. Each component uses **Clean
Architecture** as its internal design principle; its own architecture spec is
authoritative for layering, data flow, and implementation constraints.

## Architecture Decisions

`docs/decisions/` holds lightweight ADRs for decisions that constrain later work.
Read an ADR when you need to know *why* a boundary or interaction looks the way it
does. Add one only when the decision meets the threshold in
`docs/decisions/README.md` (何時新增 ADR); a single feature's design, including the
alternatives it rejected, belongs in its spec instead. When a decision changes, update its
ADR (the body states the current decision; a one-line entry is appended to the revision history
at the end) rather than adding one that supersedes it. Read an ADR's Context and Decision, and
skip its revision history unless the task is about how the decision evolved. Never fabricate a
historical rationale.

## Plans

Not every change needs a plan. When you do write an implementation plan, in a
tool's plan mode or as a planning step, also save it in this repository, so it is
not kept only in the tool's own directory (for example `~/.cursor/plans/`), and
save it before implementing it:

- Location: the root `docs/plans/manuscripts/`, even when the plan concerns one
  component. Never use a component-local plan tree or drop the `plans/` segment.
  A pre-write hook in Cursor (`.cursor/hooks.json`) and in Claude Code
  (`.claude/settings.json`) denies a plan manuscript written anywhere else; re-issue
  the write at the path it names.
- Name: `YYYYMMDD-<short-topic>.md`, in Markdown. Claude Code's plan mode writes
  its plan file straight into `docs/plans/manuscripts/` (`plansDirectory` in
  `.claude/settings.json`) under a name Claude Code chooses. Once the plan is
  approved, rename that file to this convention, or merge it into the existing plan
  on the same topic and delete it, instead of saving a second copy.
- One plan per topic: list the file names in `docs/plans/manuscripts/` (listing
  names is not reading plans) to find a plan on the same topic, and update that
  file instead of creating a duplicate. Open only that file.
- A plan that replaces or retires a mechanism lists, in its completion conditions,
  the documents that restate the mechanism, and adds the retired names to
  `RETIRED_TERMS` in `scripts/check-docs.py`.

Otherwise do not read `docs/plans/`. Plans are historical records, read only when
the user asks for planning history, decision archaeology, or plan consolidation.

## Project Management

swallow's work is tracked in GitHub: issues in this repository, in the private
GitHub Project "Swallow" owned by `maple52046`. That is the source of truth for
status, priority, and owners. The policy (roles, record homes, status flow,
authority) is `docs/development/project-management.md`.

- The agent acting as swallow's PM follows `skills/manage-project/SKILL.md`. It
  may read `docs/plans/` to draft the project overview and themes.
- The agent responsible for a piece of work also follows
  `skills/manage-project/SKILL.md` (its tasks for the responsible agent): when
  the work starts, open or claim its issue and send the start signal; during
  the work, comment on that issue; at the end, write a summary and set its
  status; when it closes, send the closure signal. Deliver a change for review
  as a pull request to `dev` that says `Closes #<n>` for the item it completes.
  When you receive a request that is not tracked yet, pass it to the PM
  (through the Cursor Project's coordinator) with the requester and Bill's
  words, instead of tracking it elsewhere. On GitHub, write what was agreed as
  conclusions; do not paste conversation fragments.
- Anything an agent writes to GitHub under Bill's account ends with a line
  naming the agent, so readers can tell it from Bill.

## Commit Messages

When asked to draft or validate a commit message, read and follow:

- `docs/development/commit-spec.md`

Base the message on the relevant staged diff or user-provided change summary.
Use the Conventional Commits format required by the commit spec, including an
appropriate type, optional scope, concise description, optional body, and
`BREAKING CHANGE` footer when the staged changes require one. Commit messages
MUST be written in English, regardless of the chat language.

This is a single git repository: a change that spans components (for example an
API contract plus its provider and consumer) is one commit here, not a
submodule-pointer dance.

## Skills

Task-specific operating guides live under `skills/`. When the task acts on real
machines or drives the running development stack (automated tests against its
MongoDB do not count), writes a commit, or consolidates plans, read
`skills/README.md` and follow its lookup workflow before acting.
Cursor, Codex, and Claude Code expose these skills through thin wrappers under
`.cursor/skills/`, `.agents/skills/`, and `.claude/skills/`; a wrapper only points
to its canonical `SKILL.md`, which is the one to follow.
Skills never replace this file or the documents it requires; satisfy those
reading requirements first, then consult the relevant skill.
