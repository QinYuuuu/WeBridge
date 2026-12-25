package worker

import (
	"context"
	"io"
	"net/http"

	"webridge/apps/server/common/types"
)

// Use RoundTrip directly: no redirects and no http.Client body timeout after
// the upgrade. The caller bounds setup and owns the upgraded connection.
func (c *client) Control(ctx context.Context) (io.ReadWriteCloser, error) {
	if !c.endpoint.IsValid() || c.endpoint.Port() == 0 {
		return nil, ErrUnavailable
	}
	if c.apiKey == "" {
		return nil, ErrUnauthorized
	}
	url := "http://" + c.endpoint.String() + "/v1/wechat/control"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "webridge-rfb")
	resp, err := localHTTP.Transport.RoundTrip(req)
	if err != nil {
		return nil, requestError(err)
	}
	stream, ok := resp.Body.(io.ReadWriteCloser)
	if resp.StatusCode == http.StatusSwitchingProtocols && ok && resp.Header.Get("Upgrade") == "webridge-rfb" {
		return stream, nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusConflict:
		return nil, types.ErrBusy
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, ErrUnauthorized
	default:
		return nil, ErrUnavailable
	}
}
