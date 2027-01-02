package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/esukram/shx-mqtt/shx-mqtt/internal/homeassistant"
	"github.com/esukram/shx-mqtt/shx-mqtt/internal/shx"
)

// controlsFile is next to the options. It is the only file that the app writes,
// see apparmor.txt.
const controlsFile = "controls.json"

// maxUnconfirmed is the number of times that the app writes a choice without an
// answer. Each time ends the connection, so more would keep all values
// unavailable because of one port.
const maxUnconfirmed = 2

// controls are the modes that the user has chosen in Home Assistant. The
// controller forgets them when it restarts, so the app stores them, and sets them
// again each time it connects.
type controls struct {
	log     *slog.Logger
	path    string
	changed chan struct{} // has room for one signal for apply

	mutex       sync.Mutex
	chosen      map[string]string // one of homeassistant.ControlModes, by control
	saved       map[string]string // the content of the file
	pending     map[string]bool   // the controls that apply must set
	unconfirmed map[string]int    // writes without an answer since the last choice
}

// newControls loads the stored choices for the ports that the user can control,
// and forgets all others.
func newControls(log *slog.Logger, path string, ports []string) *controls {
	c := &controls{
		log: log, path: path, changed: make(chan struct{}, 1),
		chosen: map[string]string{}, pending: map[string]bool{}, unconfirmed: map[string]int{},
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &c.saved)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Warn("could not read the stored choices", "error", err)
		c.saved = nil // it can have a part of them
	}
	for _, id := range ports {
		if option, found := c.saved[controlKey(id)]; found {
			c.chosen[controlKey(id)] = option
		}
	}
	c.save()
	return c
}

// restore makes apply set all choices again.
func (c *controls) restore() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	for control := range c.chosen {
		c.pending[control] = true
	}
	c.signal()
}

// choose stores what the user has selected, for apply. It stores it at once, so
// that neither a failure nor a stop can bring back an older choice.
func (c *controls) choose(control, option string) {
	if !slices.Contains(homeassistant.ControlModes, option) {
		c.log.Warn("ignoring an unknown option", "control", control, "option", option)
		return
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.chosen[control] = option
	c.pending[control] = true
	delete(c.unconfirmed, control)
	c.save()
	c.signal()
}

func (c *controls) signal() {
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

// apply sets the choices that are pending, and returns the new values of their
// ports. After an error, the connection to the controller cannot
// be used any more.
func (c *controls) apply(ports []port) (homeassistant.State, error) {

	state := homeassistant.State{}
	for _, p := range ports {
		option, pending := c.take(p.control)
		if !pending {
			continue
		}
		if err := c.set(p, option); err != nil {
			return nil, err
		}
		values, err := p.read()
		if err != nil {
			return nil, err
		}
		maps.Copy(state, values)
	}
	return state, nil
}

// take returns the choice for a control if it is pending. Just before the write,
// because the user can select something else while apply sets other ports.
func (c *controls) take(control string) (option string, pending bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	pending = c.pending[control]
	delete(c.pending, control)
	return c.chosen[control], pending
}

func (c *controls) set(p port, option string) error {
	log := c.log.With("control", p.control, "option", option)
	c.mutex.Lock()
	unconfirmed := c.unconfirmed[p.control]
	c.mutex.Unlock()
	if unconfirmed >= maxUnconfirmed {
		log.Error("not setting the port again, because the SHX does not confirm it; select the option again to retry")
		return nil
	}
	err := p.set(shx.Mode(slices.Index(homeassistant.ControlModes, option)))
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if errors.Is(err, shx.ErrUnconfirmed) {
		// It does not count if the port was closed, or if the user has selected
		// something else since then.
		if errors.Is(err, shx.ErrNoReply) && c.chosen[p.control] == option {
			c.unconfirmed[p.control]++
		}
		return err
	}
	if errors.Is(err, shx.ErrNotSet) {
		log.Error("could not set the port", "error", err)
		return nil
	}
	if err != nil {
		return err
	}
	delete(c.unconfirmed, p.control)
	log.Info("set the port")
	return nil
}

// save stores the choices so that they survive a power failure. Without them,
// the app still works, so a failure is only logged. Then it tries to delete the
// older choices, because nobody wants them any more.
func (c *controls) save() {
	if maps.Equal(c.chosen, c.saved) {
		return
	}
	if err := writeFile(c.path, c.chosen); err != nil {
		c.log.Error("could not store the choices, so the next start of the app can restore older ones or none",
			"error", errors.Join(err, os.Remove(c.path)))
		c.saved = nil
		return
	}
	c.saved = maps.Clone(c.chosen)
}

// writeFile replaces the file at once: after a power failure, it has either the
// old or the new content.
func writeFile(path string, content map[string]string) error {
	data, err := json.Marshal(content)
	if err != nil {
		return err
	}
	temporary := path + ".tmp"
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// controlKey returns the key of the control of a port: x0_1_control for X0.1.
func controlKey(id string) string {
	return key(id) + "_control"
}

func controlEntity(id, name string) homeassistant.Entity {
	return homeassistant.Entity{Key: controlKey(id), Name: name + " control", Kind: homeassistant.Control}
}

func modeValue(mode shx.Mode) any {
	if mode == shx.UnknownMode {
		return nil
	}
	return homeassistant.ControlModes[mode]
}
