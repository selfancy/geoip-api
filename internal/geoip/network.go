//go:build full

package geoip

import (
	"fmt"
	"net"
)

// Network returns an empty prefix when no record matches the address.
func (m *Manager) Network(kind Kind, ip net.IP) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	reader := m.readers[kind]
	if reader == nil {
		return "", fmt.Errorf("database %s is not loaded", kind)
	}
	var record struct{}
	network, ok, err := reader.LookupNetwork(ip, &record)
	if err != nil || !ok || network == nil {
		return "", err
	}
	return network.String(), nil
}
