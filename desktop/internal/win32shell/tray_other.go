//go:build !windows

package win32shell

type Tray struct{}

func NewTray(_ TrayState, _ TrayCallbacks) (*Tray, error) { return &Tray{}, nil }
func (t *Tray) UpdateState(_ TrayState)                   {}
func (t *Tray) Close()                                    {}
