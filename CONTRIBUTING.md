# Where to take a Trogon issue

Start with the [feature queue](docs/roadmap.md) or [repository map](docs/repositories.md). For an unexplained failure in a game, open the issue in that game first. If a small standalone example reproduces it, link the example in the responsible module. If you are unsure, use [SDK triage](https://github.com/TrogonEngine/trogon/issues/new).

## Triage a report

1. Search [open issues across Trogon](https://github.com/issues?q=org%3ATrogonEngine+is%3Aissue+is%3Aopen) and the relevant upstream. Add evidence to an existing thread where possible.
2. Choose one owner. A single-repository change needs one issue. For a cross-repository feature, track the user-visible result in the game or SDK and link independent module changes as children. Record which change blocks which. Keep the integration issue open until the consumer actually uses the fixed revisions.
3. Name an observable result. For example, “Keep the selected entity after undoing a prefab move” gives a reviewer an action and an expected outcome.
4. State the smallest reproduction, expected and actual results, the affected revision and what would verify a fix. For playtests include the scenario, seed, first failing tick and hash when available. For hardware issues include the machine, OS, driver, display server and backend. Separate simulation, real hardware and human observations.
5. Remove secrets, private project files, machine paths and prompts before sharing. Review generated reports and attachments yourself.

## Suggested project board

Use one organization view filtered by repository and milestone. These are proposed fields for a future board.

| Field | Choices |
| --- | --- |
| State | Inbox, Ready, In progress, In review, Awaiting evidence, Done |
| Priority | P0 data loss or blocked release, P1 broken core workflow, P2 planned improvement, P3 exploration |
| Kind | Bug, feature, measurement, docs, upstream, release |
| Milestone | M3 character and rooms, M4a documents, M4b editing and play, M5 agents, M6 distribution, M7 validation, later |
| Evidence | Automated test, physical hardware, human review, upstream resolution |

Use GitHub's repository, assignees, linked PRs and blocked-by relationships directly. An item is ready when it has one owner, an observable result, a test and no unresolved blocker. Move a merged change to Awaiting evidence if a device test, playtest or review is still outstanding.

## Example across repositories

A new ledge height makes the player miss a staircase in Waterworks. Start with the failing approach and the last passing height. If a physics query alone reproduces it, link a physics issue with that fixture. Keep the route in Waterworks. Pin the corrected physics revision in the SDK and game where applicable, rerun the route and compare adjacent heights. Close the game issue when the tested build passes. A worse side approach remains a regression even if the original approach now works.

See [working with modules](docs/modules.md) for local builds and the [playtest release procedure](https://github.com/TrogonEngine/waterworks/blob/main/deploy/README.md) for reproducing an exact game package.
