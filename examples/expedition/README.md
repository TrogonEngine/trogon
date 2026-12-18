# Pine Crossing

From the integration repository on Linux, run `python3 -B plano-trogon/expedition.py` and press F5 in Studio. The launcher builds a disposable project and prints the two editable paths. Closing Studio removes those copies. Keep permanent changes here.

Click an open tile to dispatch the courier. Space pauses travel, N generates another seed and R restarts stopped workers. Escape stops play. Blue marsh is walkable and pines block movement. The yellow flag marks the destination.

* In the temporary `forest/main.go`, change `density` from 225 to 0. This worker evaluates a seeded scatter and thin graph. It clears a path to a wooden crossing.
* In `scout/main.go`, change `marshCost` from 12 to 1. The navigation grid now prices wading like dry ground. Pause near the start on seed 2 to see the dotted trail switch from the bridge to a shortcut.
* Use Studio's live plugin panel to inspect the workers, rebuild one or change its memory limits. The forest starts with a 64 MiB resident budget and the scout with 48 MiB. Both start with a 1536 MiB virtual address space limit. RSS is monitored periodically. Each replacement consumes a separate budget until the old worker exits.

The game holds the last accepted board, position and route. A forest replacement must produce valid tiles and a complete route using the active scout. A scout replacement must return a legal route on the current board. A failed build or rejected reply leaves the active worker in place. If the scout exits, the courier can still finish its route. New routes require a healthy scout. If the forest exits, the current map remains playable.

[The service contracts](../../plugin/trail/trail.go) use ordinary Go process plugins. The game calls them between frames on demand. A slow worker can delay a request until its timeout. Use trusted sources only. The launcher requires Linux with procfs and prlimit for the configured limits.
