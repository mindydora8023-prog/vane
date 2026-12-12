//go:build !linux && !android

package androidbind

func queryTunInterfaceName(_ int) (string, error) {
	return "", nil
}
