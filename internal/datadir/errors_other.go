//go:build !windows

package datadir

func platformErrorText(err error) (string, bool) {
	return "", false
}
