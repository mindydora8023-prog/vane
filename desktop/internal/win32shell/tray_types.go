package win32shell

// MainTargetOption represents one selectable main outbound target shown in the
// native Win32 tray menu ("自动优选" plus available regional/custom groups).
type MainTargetOption struct {
	ID    string
	Label string
}

// TrayState holds the live daemon snapshot slice reflected as real-time checkmarks
// inside the native Win32 right-click popup menu.
type TrayState struct {
	Connected       bool
	Running         bool
	TakeoverEnabled bool
	TakeoverMethod  string // "system-proxy" | "tun"
	Mode            string // "rule" | "global" | "direct"
	MixedPort       uint16
	MainSelected    string
	MainTargets     []MainTargetOption
	Tooltip         string
}

// TrayCallbacks wires native Win32 tray left-click and popup menu commands back
// into DesktopApp without opening a second WebView2 instance.
type TrayCallbacks struct {
	OnToggleWindow       func()
	OnOpenWindow         func()
	OnToggleTakeover     func(enabled bool)
	OnSetMethod          func(method string)
	OnSetMode            func(mode string)
	OnSelectMainOutbound func(targetID string)
	OnCopyTerminalCmd    func(shell string)
	OnSystemThemeChanged func(systemLight bool)
	OnQuit               func()
}
