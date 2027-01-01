// Package homeassistant shows the controller as a device in Home Assistant.
package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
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

// FindBroker asks the Supervisor at url for the broker. The token is the one
// that the Supervisor has given to the app.
func FindBroker(ctx context.Context, url, token string) (Broker, error) {
	broker, err := findBroker(ctx, url, token)
	if err != nil {
		return Broker{}, fmt.Errorf("find the MQTT broker: %w", err)
	}
	return broker, nil
}

func findBroker(ctx context.Context, url, token string) (Broker, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/services/mqtt", nil)
	if err != nil {
		return Broker{}, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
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
