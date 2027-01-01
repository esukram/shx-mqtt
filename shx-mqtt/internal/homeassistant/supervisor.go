package homeassistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

// Supervisor is the API of the Supervisor. A request uses the Unix socket if that
// file exists, or else TCP with the token. The Supervisor has given both to the
// app, but older versions have no socket, and later ones no token.
type Supervisor struct {
	URL, Token, Socket string
}

// Options are the stored options of the app by name. They can differ from the
// options at the start of the app, and references to secrets are not resolved.
type Options map[string]json.RawMessage

// Options returns the options that are stored now.
func (s Supervisor) Options(ctx context.Context) (Options, error) {
	var info struct {
		Options Options `json:"options"`
	}
	err := s.request(ctx, http.MethodGet, "/addons/self/info", nil, &info)
	if err == nil && info.Options == nil {
		err = errors.New("the reply has no options")
	}
	if err != nil {
		return nil, fmt.Errorf("read the app options: %w", err)
	}
	return info.Options, nil
}

// SetOptions replaces all stored options. The app gets them at its next start.
func (s Supervisor) SetOptions(ctx context.Context, options Options) error {
	body, err := json.Marshal(map[string]Options{"options": options})
	if err != nil {
		return fmt.Errorf("write the app options: %w", err)
	}
	if err := s.request(ctx, http.MethodPost, "/addons/self/options", body, new(json.RawMessage)); err != nil {
		return fmt.Errorf("write the app options: %w", err)
	}
	return nil
}

// request sends body, if there is one, and decodes the data of the reply.
func (s Supervisor) request(ctx context.Context, method, path string, body []byte, data any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, s.URL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	client := http.DefaultClient
	if _, err := os.Stat(s.Socket); err == nil {
		// Without the token: each app has its own socket, which identifies it.
		client = &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", s.Socket)
			},
			DisableKeepAlives: true, // the transport is only for this request
		}}
	} else {
		request.Header.Set("Authorization", "Bearer "+s.Token)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()

	content, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	// An error reply is not always JSON, so the status comes first.
	if response.StatusCode != http.StatusOK {
		var reply struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(content, &reply)
		return fmt.Errorf("%s %s", response.Status, reply.Message)
	}
	return json.Unmarshal(content, &struct {
		Data any `json:"data"`
	}{data})
}
