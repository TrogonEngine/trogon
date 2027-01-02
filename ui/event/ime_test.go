package event

import (
	"strings"
	"testing"
)

func TestIMEEventType_String(t *testing.T) {
	tests := []struct {
		kind IMEEventType
		want string
	}{
		{IMECompositionStart, "CompositionStart"},
		{IMECompositionUpdate, "CompositionUpdate"},
		{IMECompositionEnd, "CompositionEnd"},
		{IMECanceled, "Canceled"},
		{IMEDisabled, "Disabled"},
		{IMEDeleteSurrounding, "DeleteSurrounding"},
		{IMEEventType(0), unknownStr},
	}
	for _, tt := range tests {
		if got := tt.kind.String(); got != tt.want {
			t.Errorf("IMEEventType(%d).String() = %q, want %q", tt.kind, got, tt.want)
		}
	}
}

func TestIMERange(t *testing.T) {
	const text = "aかb" // a: 0, か: 1-3, b: 4
	tests := []struct {
		r     IMERange
		valid bool
	}{
		{IMERange{0, 0}, true},
		{IMERange{1, 4}, true},
		{IMERange{0, 5}, true},
		{IMERange{5, 5}, true},
		{IMERange{2, 4}, false}, // starts inside か
		{IMERange{1, 3}, false}, // ends inside か
		{IMERange{-1, 1}, false},
		{IMERange{3, 1}, false},
		{IMERange{0, 6}, false},
		{IMEHiddenCursor, false},
	}
	for _, tt := range tests {
		if got := tt.r.ValidIn(text); got != tt.valid {
			t.Errorf("%v.ValidIn(%q) = %v, want %v", tt.r, text, got, tt.valid)
		}
	}
	if !(IMERange{2, 2}).Empty() || (IMERange{1, 2}).Empty() {
		t.Error("Empty() wrong")
	}
}

func TestIMEEvent_Constructors(t *testing.T) {
	start := NewIMEEvent(IMECompositionStart)
	if start.Type() != TypeText || start.IMEType != IMECompositionStart || start.Modifiers() != ModNone {
		t.Errorf("start = %+v", start)
	}

	cursor := IMERange{Start: 3, End: 3}
	clause := IMERange{Start: 0, End: 3}
	up := NewIMECompositionUpdate("かな", cursor, clause)
	if up.IMEType != IMECompositionUpdate || up.Text != "かな" || up.Cursor != cursor || up.Selection != clause || !up.HasCursor() {
		t.Errorf("update = %+v", up)
	}
	if NewIMECompositionUpdate("かな", IMEHiddenCursor, IMERange{}).HasCursor() {
		t.Error("hidden cursor reported as visible")
	}

	end := NewIMECompositionEnd("仮名")
	if end.IMEType != IMECompositionEnd || end.Text != "仮名" {
		t.Errorf("end = %+v", end)
	}

	del := NewIMEDeleteSurrounding(-2, 3)
	if del.IMEType != IMEDeleteSurrounding || del.Before != 0 || del.After != 3 {
		t.Errorf("delete = %+v, want negative counts clamped to 0", del)
	}

	if start.Handled() {
		t.Error("new event already handled")
	}
	start.SetHandled()
	if !start.Handled() {
		t.Error("SetHandled had no effect")
	}
}

func TestIMEEvent_String(t *testing.T) {
	tests := []struct {
		e    *IMEEvent
		want []string
	}{
		{NewIMEEvent(IMECanceled), []string{"Canceled"}},
		{NewIMECompositionUpdate("かな", IMERange{3, 3}, IMERange{}), []string{"CompositionUpdate", `"かな"`, "3-3"}},
		{NewIMECompositionEnd("仮名"), []string{"CompositionEnd", `"仮名"`}},
		{NewIMEDeleteSurrounding(1, 2), []string{"DeleteSurrounding", "Before: 1", "After: 2"}},
	}
	for _, tt := range tests {
		got := tt.e.String()
		for _, part := range tt.want {
			if !strings.Contains(got, part) {
				t.Errorf("String() = %q, missing %q", got, part)
			}
		}
	}
}
