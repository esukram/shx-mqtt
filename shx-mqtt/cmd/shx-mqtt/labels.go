package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/homeassistant"
)

// label is an entry of the option "labels". The app adds an entry for each port
// with a name in the controller, so that the user sees what can be renamed.
type label struct {
	Port    string `json:"port,omitempty"`
	SHXName string `json:"shx_name,omitempty"` // written by the app, and only shown
	Name    string `json:"name,omitempty"`     // written by the user
}

// fillLabels updates the option "labels" with the ports that have a name in the
// controller. It starts from the stored options, because the user can have
// changed them after the start of the app.
func fillLabels(ctx context.Context, log *slog.Logger, supervisor homeassistant.Supervisor, named []label) error {
	options, err := supervisor.Options(ctx)
	if err != nil {
		return err
	}
	var labels []label
	if stored, found := options["labels"]; found {
		if err := json.Unmarshal(stored, &labels); err != nil {
			return fmt.Errorf("read the labels: %w", err)
		}
	}
	merged := mergeLabels(labels, named)
	if slices.Equal(merged, labels) {
		return nil
	}
	if options["labels"], err = json.Marshal(merged); err != nil {
		return err
	}
	if err := supervisor.SetOptions(ctx, options); err != nil {
		return err
	}
	log.Info("updated the labels in the app options")
	return nil
}

// mergeLabels returns labels with the current names from the controller. It adds
// entries for ports that have none, and removes entries that have no name any
// more. It never changes what the user has set.
func mergeLabels(labels, named []label) []label {
	merged := []label{} // not nil, because the Supervisor rejects null
	for _, l := range labels {
		i := slices.IndexFunc(named, func(n label) bool { return n.Port == l.Port })
		l.SHXName = ""
		if i >= 0 {
			l.SHXName = named[i].SHXName
		} else if l.Port != "" && l.Name == "" {
			continue
		}
		merged = append(merged, l)
	}
	for _, n := range named {
		if !slices.ContainsFunc(labels, func(l label) bool { return l.Port == n.Port }) {
			merged = append(merged, n)
		}
	}
	return merged
}
