//go:build !windows

package install

import "fmt"

func createShortcut(string, string, string) error {
	return fmt.Errorf("kısayol oluşturma yalnızca Windows'ta desteklenir")
}
