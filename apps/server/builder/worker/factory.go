package worker

import "strings"

// ClientFactory creates clients for the current port reported by the container runtime.
type ClientFactory interface {
	ForPort(port uint16) Client
}

type clientFactory struct {
	apiKey string
}

// NewClientFactory returns nil when no Worker API key is configured.
func NewClientFactory(apiKey string) ClientFactory {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil
	}
	return &clientFactory{apiKey: apiKey}
}

func (f *clientFactory) ForPort(port uint16) Client {
	return NewClient(port, f.apiKey)
}
