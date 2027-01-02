package ui

import "testing"

func TestPanelAction(t *testing.T) {
	for _, tc := range []struct {
		kind Kind
		want string
	}{
		{Button, "go"}, {Toggle, "go"}, {Slider, "go"},
		{Progress, ""}, {RichText, ""}, {Label, ""}, {Kind(255), ""},
	} {
		var panel Panel
		panel.Add(Item{Kind: tc.kind, Key: "go", Text: "Go"})
		panel.Add(Item{Kind: tc.kind, Key: "disabled", Disabled: true})
		panel.Items[2] = Item{Kind: Button, Key: "stale"}
		for _, row := range []int{-1, 1, 2, len(panel.Items)} {
			if key := panel.Action(row); key != "" {
				t.Fatalf("kind %d row %d returned %q", tc.kind, row, key)
			}
		}
		panel.Items[0].Text = "Ir"
		panel.Hover(0)
		if panel.Action(0) != tc.want || panel.Items[0].Hovered != (tc.want != "") {
			t.Fatal("unexpected action or highlight", tc.kind)
		}
	}
}
