# Lift controls

[Run this scene in Studio](../../docs/gameplay.md#connect-a-switch-to-a-lift-and-a-lamp) or edit [the rules](lift.scene). Regenerate the flowchart from the Studio repository with `go run ./cmd/logic graph examples/signals/lift.scene`.

Try the [three-entity proposal](../../docs/gameplay.md#change-several-graphs-together) to move the whole circuit to channel 2 and trace it in Studio or from the command line.

Open **Gameplay → Checks** or run `go run ./cmd/logic test examples/signals/lift.scene` to [test the full round trip](../../docs/gameplay.md#test-a-sequence-of-inputs). The second test case expects the higher lift on channel 1.

```mermaid
flowchart TD
  subgraph G0["Switch"]
    G0N1{"interact"}
    G0N2["send 1"]
    G0N1 -->|yes| G0N2
  end
  subgraph G1["Lift"]
    G1N1{"signal 1"}
    G1N2["toggle"]
    G1N3{"flag"}
    G1N4["approach y 1.6 by 0.025"]
    G1N5["approach y 0.1 by 0.025"]
    G1N1 -->|yes| G1N2
    G1N1 -->|no| G1N3
    G1N2 --> G1N3
    G1N3 -->|yes| G1N4
    G1N3 -->|no| G1N5
  end
  subgraph G2["Lamp"]
    G2N1{"signal 1"}
    G2N2["toggle"]
    G2N3{"flag"}
    G2N4["light 0"]
    G2N5["light 7"]
    G2N1 -->|yes| G2N2
    G2N1 -->|no| G2N3
    G2N2 --> G2N3
    G2N3 -->|yes| G2N4
    G2N3 -->|no| G2N5
  end
  C1(("Channel 1"))
  G0N2 -.-> C1
  C1 -. next tick .-> G1N1
  C1 -. next tick .-> G2N1
```
