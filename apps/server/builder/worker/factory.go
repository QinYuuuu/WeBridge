package worker

import "net/netip"

// ClientFactory binds each client to the inspected endpoint and the instance's saved key.
type ClientFactory interface {
	ForPort(port uint16, apiKey string) Client
	ForEndpoint(endpoint netip.AddrPort, apiKey string) Client
}

type clientFactory struct{}

func NewClientFactory() ClientFactory {
	return &clientFactory{}
}

func (*clientFactory) ForEndpoint(endpoint netip.AddrPort, apiKey string) Client {
	return newClient(endpoint, apiKey)
}

func (*clientFactory) ForPort(port uint16, apiKey string) Client {
	return NewClient(port, apiKey)
}
