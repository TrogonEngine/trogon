# Screens

Choose **UI Design** or press **U** to edit menus, HUDs and other game screens. Each tab represents a `.screen` file in your project.

- [Build a menu with several screens](#build-a-menu-with-several-screens)
- [Try a menu and reorder its entries](#lists-for-game-screens)
- [Build a list or grid](#build-a-list)
- [Test display sizes](#auto-layout-and-dpi) or [position widgets relative to one another](#relative-layout-and-spacing)
- [Open your own screen](#open-a-screen-from-the-command-line) or [check translations and save](#check-and-save)

## Build a menu with several screens

1. Drag **Main menu** from **Ready-made menus** onto an empty screen, or start with your own buttons.
2. Select a button. Click the arrow beside **When clicked** and choose what it does: open a screen, go back, start a scene, go on playing or quit. You can also type a name that your game knows, such as `shop.buy`.
3. Select an image and click the arrow beside **Picture** to choose from small previews. A picture from outside the folder of the screen is copied beside it.
4. Press **F5**. Move with the arrow keys, the mouse or a gamepad (not on macOS). Marks show where the focus goes next. Buttons open the other screens, and **Esc** goes back.

**Play over the scene** runs the open scene under the screen, as the player sees it. It runs in Studio, without your Go program.

**Colours and texts** holds the named colours and text styles of the project. A screen uses the name, so a change shows in all screens. These changes are saved at once, and **Ctrl+Z** does not take them back.

Select widgets, right-click and choose **Make a reusable part** to use them in other screens. The part is in **Add → Screens of the folder**, and a change in it shows everywhere. Values of the game keep working in it, and what it uses of a **List** row or of the enclosing part is passed on to it. A part keeps its places for other screen sizes. Several widgets that each have such places in a Stack cannot become one part: make a part of each.

Point at a row in **Structure** to hide a widget or lock it while you edit. A hidden widget is hidden in the game too, at every screen size. If a value of the game shows it, the file keeps that value in a comment and **Show** puts it back. **How it looks** in the inspector shows a button at rest, under the pointer, pressed, with the focus and turned off.

## Lists for game screens

[Open the example project](getting-started.md#open-the-example-project) and press **U**. The [Expedition screen](../examples/minimal/screens/lists.screen) has a **Destination** list and a **Supplies** grid.

Select **places** or **supplies** in **Structure** to see its properties in the inspector. You can also click a widget on the canvas. With nothing selected, the inspector lists **Named widgets**, the canvas size, widget count and root.

![Expedition in UI Design with the Lists palette, screen tabs, canvas and inspector](images/expedition.png)

### Reorder menu entries and list items

1. Drag **Pine Ridge** directly down the **Destination** list. Watch for a line below **Fox Hollow**.
2. Release to put **Pine Ridge** fourth. The selection follows the item. Try dragging a supply tile too. Its icon moves with its label.
3. Press **Ctrl+Z** to undo one move or **Ctrl+S** to save.

![Dragging Pine Ridge to fourth place on the Expedition canvas](images/reorder.png)

| To do this | In UI Design |
| --- | --- |
| Reorder rows, tiles or radio options | Drag the entry inside its **ListView**, **GridView** or **Radio** group. Scroll over the list or grid to reach more items. |
| Reorder a dropdown menu | Click the **Dropdown** field to open its menu, then drag an entry inside the menu. |
| Cancel a drag | Press **Esc** or release outside the choices. |
| Move the entire widget | Hold **Shift** when you start dragging. |
| Reorder with the keyboard | Select the widget and press **Enter** with the canvas focused. Choose a row with **Up/Down**. Move it with **Alt+Up** or **Alt+Down**. |

Studio can reorder two or more entries written directly in the screen. For an `items` binding or a repeating **List**, change the order in the data source.

### Build a list

Select a container and choose **Add → Lists**.

| Widget | Choose it for | Layout |
| --- | --- | --- |
| **ListView** | One choice in a scrolling column, such as a destination or save slot | Set **Row height**. Toggle **Divider** for lines between rows. |
| **GridView** | One choice in a grid of tiles, such as supplies | Set **Cell width**, **Cell height** and **Gap**. The column count follows the available width. |
| **List** | Repeated game records with their own controls, such as quests with buttons | Bind the collection and design one child as its template. |

For **ListView** or **GridView**, set the following properties in the inspector.

1. Set `width` and `height` for the visible area. The view draws only the rows or tiles in that area.
2. Enter `Water, Rope, Map` in `items`. If a label includes a comma, enter a quoted list such as `["Port, North", "Pier"]`.
3. Set `selected` to `0` for the first choice or `-1` for no selection. Use `label` for an accessible name.
4. For a grid, set `icons` to `["items/key.png", "", "items/map.png"]` to illustrate the first and third tiles. Paths to PNG or JPEG files are relative to the screen. Use an empty string for a text-only tile. For large icons, try a `cellHeight` of 80 points or more.

### Test a menu in Play

Press **F5** and choose a destination and a supply. A check and mint highlight indicate the selection. Amber indicates focus. Use the arrow keys or **End** to reach another choice. Press **Esc** to return to the design with its original selections.

To connect game data, enter bindings such as `{bag.names}` and `{bag.index}` in the inspector. Provide a string slice or a signal of strings for the labels and a writable integer signal for the index. Selecting a different item triggers `onChange`. See the [binding example](https://github.com/TrogonEngine/ui/blob/main/docs/SCREENS.md#lists-and-grids).

### Try game data without running the game

Open the example project's **hud.screen**, press **F5** and click **Use item**. Health starts at 35%. The first berry raises it to 45% and leaves two berries. Choose an individual slot to use a different item. The status bar shows the latest action and how many actions fired. Press **Esc**, then **F5** to reset everything.

Studio reads [hud.preview.json](../examples/minimal/screens/hud.preview.json) beside the screen on each Play. The optional `player` object provides `player.health` (a fraction), `player.healthText` (a percentage), `player.items` and `inventory.use`. Specify health and healing amounts from 0 to 100. Each inventory entry needs a name, a count and an optional healing amount.

For a different screen, place a matching file such as `pause.preview.json` next to `pause.screen`. You can provide these groups independently.

```json
{
  "text": {"menu.title": "Paused"},
  "flags": {"captions.on": true},
  "numbers": {"sound.music": 0.75},
  "actions": ["game.resume", "open.settings", "game.quit"]
}
```

Text, flag and number controls use writable signals inside Play. Listed actions only report their names. They cannot launch programs, quit Studio or modify project files. With a preview file present, Play checks bindings against these values and reports missing names in the screen or its forms. Without a preview file the designer keeps using placeholders. Preview files must be regular JSON files up to 64 KiB.

### Play a screen with game code

The [screen-play example](../examples/screen-play/main.go) uses the same player model, signals and inventory actions in the game and Studio. Run these commands from the editor checkout.

```sh
go run ./examples/screen-play
go run ./examples/screen-play -studio
```

The first command opens the HUD through `ui/screen/game` without a window, focuses **Use item** and sends one press and release. Health rises from 50% to 80% and one herb remains. In the second command, press **U**, then **F5** and click **Use item** to reproduce this in Studio. Press **Esc** and **F5** to start with a fresh player. Other tabs still use sample data or placeholders.

To connect your game, set `studio.Config.PlayScreen` in the host. Studio passes the project-relative path with forward slashes. Return a fresh `*studio.ScreenPlay` for each supported screen, or `nil, nil` for the regular preview. A host error stops Play. Studio opens the current draft with the supplied `screen.Data`, checks bindings and uses the selected locale unless you supply `Data.Text`. Supply every action used on the screen, including any menu navigation you want to test. Studio previews one screen at a time.

Use the optional `Update` callback to advance game state or publish new signal values while playing. An update error ends Play. Studio calls the optional `Close` once per returned session, including on failed startup and shutdown. Callbacks run on Studio's UI thread. Keep them short and isolate test state from saved games. A project can invoke the actions you expose through its screen files. Only the host can register game code.

## Auto layout and DPI

Save any edits, then open **trail.screen** in the example project. The [Field guide](../examples/minimal/screens/trail.screen) shows 15 supplies. Set the resolution to **1280 × 720** and change **Auto DPI** to a percentage.

| Display scale | Expected columns |
| --- | --- |
| 100% | 5 |
| 150% | 3 |
| 200% | 2 |

![Field guide at 150% DPI showing three columns and the Auto layout palette](images/auto-grid.png)

The resolution sets device pixels. **Auto DPI** follows your monitor. At 200%, 1280 × 720 pixels give the layout 640 × 360 points. Studio reevaluates `when` rules at that size. The inspector shows the result in points. **Fit** and zoom only change how you view the canvas.

Press **F5** to scroll through the cards at the selected scale. Switching tabs keeps the preview device for this session. In a game, pass the window to [game.Options.Display](https://github.com/TrogonEngine/ui/blob/main/docs/SCREENS.md#display-scale) to follow the monitor's scale.

### Choose a layout

Select a container, then open **Add**.

| Layout | Behavior |
| --- | --- |
| **Auto layout → AutoGrid** | Fit equal columns to the available width. Set **Column width**, **Gap** and **Space inside**. Use **Most columns** to limit the count. |
| **Auto layout → Wrap** | Keep each child's width and start a new line when the next item would overflow. Try it for labels or action buttons. |
| **Layout → Grid** | Use a fixed number of columns. |
| **Lists → List** | For repeated records, set **Column width** on a vertical list. Use **Columns** to limit the count. |

## Relative layout and spacing

Open **waypoint.screen** in the example project. In **Structure**, select **name** to see how the [Moon Bay title](../examples/minimal/screens/waypoint.screen) lines up with the left edge of **camp** and sits below it.

![Moon Bay waypoint with the title selected and its relative placement settings visible](images/relative.png)

1. Choose **Add → Auto layout → Relative**. Set the container's size and give each reference widget an `id`.
2. Select the child you want to position. In **Position beside others**, choose a sibling for **Beside** or **Above or below**. Each axis can use a different sibling.
3. Set **Side** to place the child to the left or right of its target, or align left edges, centers or right edges. Use **Position** for above, below, top, center or bottom.
4. Set the parent's **Gap** for separation. Use **X** and **Y** for individual offsets. An axis with no target or a hidden target uses the parent anchor. Studio flags unknown IDs and circular links on the same axis.

In **Spacing**, use **Space outside** (`margin`) and **Space inside** (`padding`). Enter values in layout points, then press **Ctrl+S**.

| Value | Meaning |
| --- | --- |
| `8` | 8 points on every side |
| `12, 6` | 12 horizontally and 6 vertically |
| `4, 8, 12, 16` | Left, top, right and bottom, in that order |

Fixed sizes include padding. Margins add to the space a fixed widget occupies. Widgets set to fill share the available space including their margins. `SafeArea.margin` uses a fraction of the screen.

## Make and open screens in Studio

Click **UI Design** in a project without an open screen to choose one from a list, or to make one with **New screen**. **New** beside the screen tabs and **New** in the assets panel do the same. Click a `.screen` file in the assets panel to open it.

## Open a screen from the command line

Create `ui/settings.screen` inside a Studio project that already has a scene. For a small form, use this example.

```qml
Column {
    padding: 24
    gap: 12

    Text { text: "Mail"; style: heading }
    TextField { id: address; placeholder: "Address"; width: fill }
    Checkbox { text: "Tell me about new mail"; checked: mail.notify }
    Button { text: "Save"; action: mail.save }
}
```

Run the [installed editor](getting-started.md#install-studio-with-automatic-updates) from the project root, then press **U**.

```sh
studio -project . -screen ui/settings.screen
```

If the file is missing, Studio shows a template. It creates the file when you edit and save it or explicitly save the open screen. Studio previews names such as `mail.notify` and `mail.save` with placeholders. Your game supplies the values and actions.

## Add widgets

**Add** starts with **Text**, **Button** and **Image**. Click an item to add it to the selected container, or drag it onto the canvas. An Image needs a PNG or JPEG file in the folder of the screen. The assets panel counts it as used. Rename or move it inside that folder and the screen follows. To take it elsewhere, move the screen with it.

While you drag, Studio shows where the widget will land:

- A line and a label such as "In Column, before Row" mark a place between other widgets. Aim at the edge of a container to land beside it, and at its middle to land inside.
- A tinted container places widgets freely. Pink lines appear when edges or centers line up, with the distances to the nearest widgets.
- Orange marks text that would cover other text.

Hold **Ctrl** while you drag a free widget to turn lining up off and to keep it in its container, also over another one.

**Ready-made menus** adds a main menu, pause menu, settings or inventory made of normal widgets. Change the texts, and put your game's names in place of the sample actions and values.

## Edit widgets and switch screens

The inspector shows the properties that people use most and those that have a value. Click **Show more** for the others. Point at a name to see what it does and its name in the file.

Double-click a text to edit it on the canvas. **Enter** keeps the change and **Esc** drops it. A text from a language file such as `locale/en.json` is shared by all screens, so Studio tells you the file. It offers to put a fixed text in this screen instead.

Select several widgets with **Ctrl+click**, or drag a box from an empty part of the canvas. The inspector then shows what they have in common, and one change goes to all of them.

Right-click a widget for a menu to rename, copy, paste, duplicate or delete it, put it in a row or column, or bring it forward or back.

Use **Structure** to select unnamed children. Its header shows the widget count and controls to expand or collapse branches. Selecting a named widget reveals its row even inside a collapsed branch.

Press **Ctrl+S** before switching tabs. Each screen opens with a fresh undo history. Switching tabs keeps your [startup screen](project-settings.md#set-up-a-project) unchanged. Click the refresh icon beside **Screens** after adding or removing files outside Studio.

| Action | Shortcut |
| --- | --- |
| Select a widget or move up to its container | Click or **Esc** |
| Select more widgets | **Ctrl+click**, or drag a box on an empty part. Hold **Shift** to add a box to the selection. |
| Select all widgets in the container | **Ctrl+A** |
| Edit a text on the canvas, also a translated one | Double-click or **Enter** |
| Open the menu of a widget | Right-click or the **Menu** key |
| Resize a widget | Drag a corner or edge |
| Move in a Stack or reorder among siblings | Arrow keys. Hold **Shift** for 10-point moves in a Stack. |
| Duplicate or delete | **Ctrl+D** or **Del** |
| Copy, cut or paste | **Ctrl+C**, **Ctrl+X** or **Ctrl+V** |
| Zoom | **Ctrl+wheel** |
| Try the controls on a copy | **F5** by default. Enable **Save before Play** in [Settings](getting-started.md#settings) to save first. |
| Undo, redo or save all open views | **Ctrl+Z**, **Ctrl+Y** or **Ctrl+S** |
| Next or previous screen | **Ctrl+Tab** or **Ctrl+Shift+Tab** |
| Next language | **Ctrl+L** |
| Return to the scene | **U** when outside a text field |

## Compare variations

Click **Variations** to see **Current**, **Compact** and **Spacious** at the active device size. Each alternative shows the number of changes. The previews adjust spacing, corner radii, explicit font and icon sizes, and button sizes. They also show orange frames around widgets that do not fit.

Select a widget and click **Protect in variations** in the Inspector. Choose **Whole widget and children** or individual properties. A lock marks a protected choice. Click it again to remove protection. Property choices also cover values inside `when` blocks. You can still edit these values by hand. Widgets locked in Structure keep their entire contents.

Double-click a preview to apply it in one undo step. Double-click **Current** or click **Variations** again to close the comparison without applying a design. Save the screen to keep your choices. Studio stores them in `// @keep` comments inside the widget.

## Compare sizes

Click **Compare sizes** in the toolbar to see the screen on a phone, a tablet and a desktop side by side. What does not fit has an orange frame. Click a widget to select it and change it in the inspector. Double-click a screen to edit at that size.

## Check and save

The line below the canvas reports file errors and widgets that do not fit. Studio preserves comments and property order.

- **Check translations.** Set `textKey` on the widget and add `locale/en.json` to the project. **Ctrl+L** cycles through English, a test translation with brackets and about 40% longer text, then your other languages.
- **Edit translations.** Double-click a translated text, or press **Edit text in de.json** in the inspector. A label names the language file that takes the text: the one of the language that shows, or `en.json` for the test translation. **Enter** writes it to that file at once, and every screen with the same key shows it. If the file does not have the key yet, it is added. Everything else in the file stays as it is. Keep placeholders such as `{name}`: Studio refuses a text without them. Texts with plural forms are changed in the file itself.
- **Undo translations.** **Ctrl+Z** and **Ctrl+Y** also cover these edits, in order with those of the screen. The undo steps end when you open another screen, and the language file keeps its text. If another program has changed the same text, its version stays.
- **Check sizes.** Save with **Ctrl+S** in UI Design. Studio checks the preview size plus 16:9, 21:9 and 4:3 in every language. The status line names the first widget that does not fit.
- **Recover edits.** After a pause in input, Studio records edits in `.engine/journal`. Session restore replays unsaved edits by default. If restore is off, [reopen with `-recover`](getting-started.md#recover).
- **Resolve a disk change.** The first **Ctrl+S** warns if another editor changed the file. Check the other version before pressing **Ctrl+S** again to replace it. Autosave never confirms replacement.

### Use screens in a game

Keep reusable forms as `.screen` files in the same folder. Changes appear in the preview. The assets panel counts a form as used by the screens around it. It keeps its name, and moves together with them. The [example HUD](../examples/minimal/screens/hud.screen) includes a health meter and inventory. For game forms such as `Meter` and `PauseMenu`, open files through `game.Files` in `ui/screen/game`.

The [uiscreen package](../uiscreen) opens, checks and journals screens without a window. Its `Picture` function renders a file at the requested game window size. Agent hosts use it for `viewport.capture` with a `screen`.

For the complete widget and property reference, run `go run ./cmd/uiscreen docs` from the root of a [Trogon UI](https://github.com/TrogonEngine/ui) checkout.

### Package the HUD with external assets

Run these commands from the `editor` folder of the checkout. Use a fresh staging directory so the archive contains only the demo's project files.

```sh
mkdir hud-assets
cp -R examples/minimal/screens examples/minimal/locale examples/minimal/scenes examples/minimal/graphs examples/minimal/trogon.project.json hud-assets/
python3 ../packaging/desktop.py build examples/screen-play hud.zip --name screen-play --target linux-amd64 --assets hud-assets
unzip hud.zip -d hud-demo
./hud-demo/screen-play
```

The game finds `assets/` beside its executable or in the Mac app's `Contents/Resources/` directory. The button test prints `Health 80% · Herbs left 1`. To edit a writable copy in Studio, run `./hud-demo/screen-play -studio -project hud-assets`. The packaged files stay untouched.
