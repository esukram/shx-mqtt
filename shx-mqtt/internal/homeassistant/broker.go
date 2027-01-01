// Package homeassistant shows the controller as a device in Home Assistant.
package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

// Broker is the MQTT broker that Home Assistant uses.
type Broker struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	TLS      bool   `json:"ssl"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func (b Broker) url() string {
	scheme := "tcp"
	if b.TLS {
		scheme = "ssl"
	}
	return scheme + "://" + net.JoinHostPort(b.Host, strconv.Itoa(b.Port))
}

// FindBroker asks the Supervisor at url for the broker. It uses the Unix socket
// if that file exists, or else TCP with the token. The Supervisor has given both
// to the app, but older versions have no socket, and later ones no token.
func FindBroker(ctx context.Context, url, token, socket string) (Broker, error) {
	broker, err := findBroker(ctx, url, token, socket)
	if err != nil {
		return Broker{}, fmt.Errorf("find the MQTT broker: %w", err)
	}
	return broker, nil
}

func findBroker(ctx context.Context, url, token, socket string) (Broker, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/services/mqtt", nil)
	if err != nil {
		return Broker{}, err
	}
	client := http.DefaultClient
	if _, err := os.Stat(socket); err == nil {
		// Without the token: each app has its own socket, which identifies it.
		client = &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", socket)
			},
			DisableKeepAlives: true, // there is only one request
		}}
	} else {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return Broker{}, err
	}
	defer func() { _ = response.Body.Close() }()

	var reply struct {
		Message string `json:"message"` // only in errors
		Data    Broker `json:"data"`
	}
	err = json.NewDecoder(response.Body).Decode(&reply)
	// An error reply is not always JSON, so the status comes first.
	if response.StatusCode != http.StatusOK {
		return Broker{}, fmt.Errorf("%s %s", response.Status, reply.Message)
	}
	if err != nil {
		return Broker{}, err
	}
	if reply.Data.Host == "" {
		return Broker{}, errors.New("the reply has no host")
	}
	return reply.Data, nil
}
