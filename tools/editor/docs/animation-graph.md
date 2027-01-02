# Animation graph

Open **Character** with **C** and choose **Graph** or press **G**. The draft starts with idle, run, jump and land when the preset has no machine. Each unassigned state holds the rest pose. The graph uses the engine's fixed 60 Hz animation step. Live values and playback stay in the draft until you capture them.

## Try two inputs at once

1. Open a working copy of the [Beacon example](character-preview.md). Press **C**, **I**, **Down**, **Enter** to put **Little hop** on the greet line.
2. Press **G**, select **jump** and use **+** under **Body clip** to select **greet / Little hop**.
3. Press **Right** once to enter idle. Under **Live values** click **+** twice for speed and once for jump. Press **Right** three more times.
4. The viewport shows jump, three elapsed ticks and a fade at 3 of 6. The any-state jump won ahead of the speed test. Its trigger has already cleared. **Capture** pauses at tick 4.
5. Press **Space** to run. With grounded set, the graph enters land at tick 32 and reports marker 1. After eight ticks in land it returns to idle. Speed is still 0.2 so it then enters run.
6. **Restore** returns to tick 4. **Home** restarts from the initial inputs and keeps the checkpoint. **Apply** writes the graph and the captured tick as one character edit. Press **Ctrl+S** to save. Reopen with **G** to inspect the same pose. **Esc** cancels the draft. **Ctrl+Z** in Character undoes an applied edit.

## Author a machine

- **States** lets you add, rename or remove states and choose the entry. Removing a state removes its incoming and outgoing transitions. Choose a line with an embedded body clip or use the rest pose. Looping is independent for each state. Graph playback uses the line's local joint motion without speech, facial cues or additive dialogue keys.
- **Inputs** sets names, types and initial values. A float changes in tenths, or click it to type a value. For a boolean or trigger, **+** sets and **−** clears. Triggers start clear and stay set until a winning transition consumes them. A type change resets the initial value and tests of that input. Remove its conditions before removing the input.
- **Transitions** lets you select a rule with the numbered stepper. **Order** swaps rules. The first eligible any-state rule wins, followed by rules for the current state in list order. **Min ticks** measures elapsed clip ticks including completed loops. A fade of zero cuts immediately. During a fade, **target** checks the incoming state's rules, **source** checks the outgoing state's rules while present and **never** waits for the fade to end.
- **Conditions** must all hold. Floats use strict above or below comparisons. Booleans use set or unset. A trigger tests set. An unconditional named transition needs a positive minimum time. Add a transition to a new state before applying. Studio reports unreachable states, conflicting guards and cycles of immediate cuts that can repeat on held inputs.
- **Live values** changes runtime inputs. Step with **Right** or toggle playback with **Space**. The viewport shows the winning rule even after a trigger clears. On a short display, select another input to page through its live values.

Changing the graph restarts playback and clears the captured checkpoint. Changing a referenced body clip also invalidates its saved clock. Reassign a state to rest before removing its clip. Renaming a dialogue line updates state references. A checkpoint includes all active playheads, elapsed and local clip times, fade progress, inputs and marker cursors. Restoring it emits no past markers. Only the target emits markers as playback advances. The starter graph declares a marker at the start of land. Additional markers can be authored in the state's `markers` array in the preset, with integer `Tick` and nonzero `ID`.
