//go:build !windows

package winnet

import (
	"context"
	"fmt"
)

type unsupportedAdapterSource struct{}

func newSystemAdapterSource() AdapterSource { return unsupportedAdapterSource{} }

func (unsupportedAdapterSource) Active(context.Context) ([]Adapter, error) {
	return nil, fmt.Errorf("ağ bağdaştırıcısı yönetimi yalnızca Windows'ta desteklenir")
}

func (unsupportedAdapterSource) All(context.Context) ([]Adapter, error) {
	return nil, fmt.Errorf("ağ bağdaştırıcısı yönetimi yalnızca Windows'ta desteklenir")
}
