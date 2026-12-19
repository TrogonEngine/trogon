# Salvage

The prowler stole the Tide key. Recover it and finish Iara's ferry run to
claim the treasure on the dock.

Run these commands from the game directory. Skip any mods already installed.

```sh
go build -o mygame .
./mygame mods install examples/courier
./mygame mods install examples/longroad
./mygame mods install examples/signal
./mygame mods install examples/runes
./mygame mods install examples/salvage
./mygame mods enable-tree salvage
./mygame mods verify
./mygame -follow -loot-seed 912 -save salvage.json
```

On Windows, build `mygame.exe` and use `.\mygame.exe` in PowerShell.
[Riverkin](../riverkin/README.md) is optional. Install it before starting
the save if you want to play as the hooded mage.

## Open the Tide chest

1. Walk right with **D** to the round green seal. Iara offers the ferry
   quest. Wait here for the prowler. Combat is automatic. **Q** casts a ward.
2. The seal brightens when you collect the key. Continue right to the
   violet bell, then return with **A** to finish the quest.
3. Stand on the seal beside the chest and press **F**. The lock slides
   down, the lid springs up and three sparks rise. Check the terminal for
   the items you received. The chest stays empty after you take them.

Run the last command again to resume. To try another loot seed, use a new
save path. The seed and enabled content must match when loading a save.

## Change the rewards

In [records.json](records.json), the prowler's `salvage:spoils` table
always awards one key. The chest checks both the key and the completed
`courier:ring` quest. Opening it leaves the key in your inventory.

The `salvage:cache` table guarantees the Ring of the Breakwater at river
magic level 2, reached by completing the ferry run. The ring adds two
armor and occupies the ring slot. One additional draw gives either
1–3 river pearls (weight 3) or 1–2 pieces of blue amber (weight 1).
Change the weights on `salvage:common` and `salvage:rare` to tune the odds.

[game.tmod](game.tmod) lights the seal on `dropped`. The `looted` handler
equips the ring and plays the chest clips after a successful pickup.
The lid and straps share keyframes so their positions stay aligned.
The chest uses only the starter's cube and sphere meshes.
