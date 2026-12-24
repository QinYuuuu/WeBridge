package worker

// ClientFactory binds each client to the current port and the instance's saved key.
type ClientFactory interface {
	ForPort(port uint16, apiKey string) Client
}

type clientFactory struct{}

func NewClientFactory() ClientFactory {
	return &clientFactory{}
}

func (*clientFactory) ForPort(port uint16, apiKey string) Client {
	return NewClient(port, apiKey)
}
