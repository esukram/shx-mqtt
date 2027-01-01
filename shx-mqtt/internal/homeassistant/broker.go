// Package homeassistant shows the controller as a device in Home Assistant.
package homeassistant

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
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

// FindBroker asks the Supervisor for the broker.
func (s Supervisor) FindBroker(ctx context.Context) (Broker, error) {
	var broker Broker
	err := s.request(ctx, http.MethodGet, "/services/mqtt", nil, &broker)
	if err == nil && broker.Host == "" {
		err = errors.New("the reply has no host")
	}
	if err != nil {
		return Broker{}, fmt.Errorf("find the MQTT broker: %w", err)
	}
	return broker, nil
}
