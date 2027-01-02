package platform

// Key is a physical key position: a USB HID usage ID from the keyboard
// page (0x07), the code of [core.DeviceKeyboard] events. A Key names a
// position, not a character: KeyQ is the key labeled Q on a US layout and
// A on a French one. Bindings store Keys; the label shown to the user
// comes from the active layout.
//
// The values are the HID usage IDs, so a code that has no constant here
// (a key the window library does not report yet) keeps a stable value.
type Key = uint16

// Letters, by their US-layout position.
const (
	KeyA Key = 0x04 + iota
	KeyB
	KeyC
	KeyD
	KeyE
	KeyF
	KeyG
	KeyH
	KeyI
	KeyJ
	KeyK
	KeyL
	KeyM
	KeyN
	KeyO
	KeyP
	KeyQ
	KeyR
	KeyS
	KeyT
	KeyU
	KeyV
	KeyW
	KeyX
	KeyY
	KeyZ
)

// The digit row. HID orders it 1 to 9, then 0.
const (
	Key1 Key = 0x1E + iota
	Key2
	Key3
	Key4
	Key5
	Key6
	Key7
	Key8
	Key9
	Key0
)

// Editing and punctuation keys.
const (
	KeyEnter        Key = 0x28
	KeyEscape       Key = 0x29
	KeyBackspace    Key = 0x2A
	KeyTab          Key = 0x2B
	KeySpace        Key = 0x2C
	KeyMinus        Key = 0x2D
	KeyEqual        Key = 0x2E
	KeyLeftBracket  Key = 0x2F
	KeyRightBracket Key = 0x30
	KeyBackslash    Key = 0x31
	KeySemicolon    Key = 0x33
	KeyApostrophe   Key = 0x34
	KeyGrave        Key = 0x35
	KeyComma        Key = 0x36
	KeyPeriod       Key = 0x37
	KeySlash        Key = 0x38
	KeyCapsLock     Key = 0x39
)

// Function keys. F13 to F24 are in a second HID range.
const (
	KeyF1  Key = 0x3A
	KeyF12 Key = 0x45
	KeyF13 Key = 0x68
	KeyF24 Key = 0x73
)

// Navigation and system keys.
const (
	KeyPrintScreen Key = 0x46
	KeyScrollLock  Key = 0x47
	KeyPause       Key = 0x48
	KeyInsert      Key = 0x49
	KeyHome        Key = 0x4A
	KeyPageUp      Key = 0x4B
	KeyDelete      Key = 0x4C
	KeyEnd         Key = 0x4D
	KeyPageDown    Key = 0x4E
	KeyRight       Key = 0x4F
	KeyLeft        Key = 0x50
	KeyDown        Key = 0x51
	KeyUp          Key = 0x52
	KeyContextMenu Key = 0x65
)

// The numeric keypad.
const (
	KeyNumLock        Key = 0x53
	KeyNumpadDivide   Key = 0x54
	KeyNumpadMultiply Key = 0x55
	KeyNumpadSubtract Key = 0x56
	KeyNumpadAdd      Key = 0x57
	KeyNumpadEnter    Key = 0x58
	KeyNumpad1        Key = 0x59 // KeyNumpad1+n-1 is digit n, up to 9
	KeyNumpad0        Key = 0x62
	KeyNumpadDecimal  Key = 0x63
	KeyNumpadEqual    Key = 0x67
	KeyNumpadComma    Key = 0x85
	KeyIntlBackslash  Key = 0x64 // the ISO key between left Shift and Z
	KeyIntlYen        Key = 0x89
)

// Modifiers.
const (
	KeyLeftControl  Key = 0xE0
	KeyLeftShift    Key = 0xE1
	KeyLeftAlt      Key = 0xE2
	KeyLeftSuper    Key = 0xE3
	KeyRightControl Key = 0xE4
	KeyRightShift   Key = 0xE5
	KeyRightAlt     Key = 0xE6
	KeyRightSuper   Key = 0xE7
)

// Mouse buttons, the codes of [core.DeviceMouse] events.
const (
	MouseLeft    uint16 = 0
	MouseRight   uint16 = 1
	MouseMiddle  uint16 = 2
	MouseBack    uint16 = 3
	MouseForward uint16 = 4
)
