package node

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// connectionsVersion is the config version that added Connections.
const connectionsVersion = 2

// Connection finds the DMR+ connection id.
func (c *Config) Connection(id string) (mode.Connection, bool) {
	for _, cn := range c.Connections {
		if cn.ID == id {
			return cn, true
		}
	}
	return mode.Connection{}, false
}

// Spec is the spec of mode id under c: a built-in mode, or a connection of
// c titled by its name. A DMR+ ID that is no connection of c is unknown.
func (c *Config) Spec(id string) (mode.Spec, bool) {
	if mode.IsDMRPlus(id) {
		cn, ok := c.Connection(id)
		if !ok {
			return mode.Spec{}, false
		}
		return mode.LookupNamed(id, cn.Name)
	}
	return mode.Lookup(id)
}

// ModeTitle is the name of connection id, "" for any other mode.
func (c *Config) ModeTitle(id string) string {
	if cn, ok := c.Connection(id); ok {
		return cn.Name
	}
	return ""
}

// migrateConnections turns a config from before connections into one with
// them: a node that had DMR+ set up (settings, a dial code, or a selection)
// gets one connection named "DMR+" with the ID "dmr", so everything that
// refers to it (favorites, schedules, tunes, dial code, selection) keeps
// working. It runs once, when the version is older than 2, and sets the
// version, so a second call changes nothing, and a node that later deletes
// every connection does not get one back.
func (c *Config) migrateConnections() {
	if c.Version >= connectionsVersion {
		return
	}
	c.Version = ConfigVersion
	if _, ok := c.Connection(mode.DMR); ok {
		return
	}
	_, has := c.Modes[mode.DMR]
	_, coded := c.DialPlan.Codes[mode.DMR]
	for _, a := range []*Selection{c.Station.Active, c.Station.ActiveTS1} {
		if a != nil && strings.EqualFold(strings.TrimSpace(a.Mode), mode.DMR) {
			has = true
		}
	}
	if has || coded {
		c.Connections = append([]mode.Connection{{ID: mode.DMR, Name: "DMR+"}}, c.Connections...)
	}
}

// syncConnectionCodes gives every connection a dial code (the first one
// keeps the old default, 9003, when it is free; the others take the next free
// code from 9011) and drops the codes of connections that no longer exist.
func (c *Config) syncConnectionCodes() {
	p := &c.DialPlan
	for k := range p.Codes {
		if mode.IsDMRPlus(k) {
			if _, ok := c.Connection(k); !ok {
				delete(p.Codes, k)
			}
		}
	}
	for _, cn := range c.Connections {
		if p.Codes[cn.ID] != 0 {
			continue
		}
		code := uint32(0)
		if cn.ID == mode.DMR && p.Unlink() != mode.DefaultDMRCode {
			if _, taken := p.ModeOfCode(mode.DefaultDMRCode); !taken {
				code = mode.DefaultDMRCode
			}
		}
		if code == 0 {
			code = p.NextConnectionCode()
		}
		if code == 0 {
			continue
		}
		if p.Codes == nil {
			p.Codes = map[string]uint32{}
		}
		p.Codes[cn.ID] = code
	}
	if len(p.Codes) == 0 {
		p.Codes = nil
	}
}

// checkConnections reports the problems of the connection list.
func (c *Config) checkConnections() []error {
	var errs []error
	seen := map[string]bool{}
	names := map[string]bool{}
	for _, cn := range c.Connections {
		switch {
		case !mode.ValidConnectionID(cn.ID):
			errs = append(errs, fmt.Errorf("connection %q: the ID must be %q or %q followed by 1 to %d letters, digits or dashes", cn.ID, mode.DMR, mode.ConnectionPrefix, mode.MaxSlug))
			continue
		case seen[cn.ID]:
			errs = append(errs, fmt.Errorf("connection %q is listed twice", cn.ID))
			continue
		}
		seen[cn.ID] = true
		if n, err := mode.CleanConnectionName(cn.Name); err != nil || n != cn.Name {
			errs = append(errs, fmt.Errorf("connection %q: the name %q is not valid (1 to %d characters)", cn.ID, cn.Name, mode.MaxConnectionName))
		} else if key := strings.ToLower(cn.Name); names[key] {
			errs = append(errs, fmt.Errorf("connection %q: the name %q is used by another connection", cn.ID, cn.Name))
		} else {
			names[key] = true
		}
	}
	return errs
}

// connectionIDs lists the IDs of c's connections in order.
func (c *Config) connectionIDs() []string {
	out := make([]string, len(c.Connections))
	for i, cn := range c.Connections {
		out[i] = cn.ID
	}
	return out
}

// modeKnown reports whether id is a mode under c (see Spec).
func (c *Config) modeKnown(id string) bool {
	_, ok := c.Spec(id)
	return ok
}

// ConnInfo describes a DMR+ connection in ModeInfo.
type ConnInfo struct {
	Name   string `json:"name"`
	Preset string `json:"preset,omitempty"`
	// Hosts are the masters of the connection's preset to pick from (empty
	// for a preset that uses the DMR+ host list).
	Hosts []string `json:"hosts,omitempty"`
	// Master is the preset ID of the IPSC3 server the connection logs in
	// to, by its master address ("" for any other): a node has one
	// connection per IPSC3 server.
	Master string `json:"master,omitempty"`
}

func connInfo(c *Config, id string) *ConnInfo {
	cn, ok := c.Connection(id)
	if !ok {
		return nil
	}
	out := &ConnInfo{Name: cn.Name, Preset: cn.Preset}
	if p, ok := dv.PresetByID(cn.Preset); ok {
		out.Hosts = p.Hosts
	}
	if m, ok := dv.IPSC3Master(c.connAddress(cn)); ok {
		out.Master = m.ID
	}
	return out
}

// connAddress is the master address connection cn logs in to: its saved
// one, else the one its preset starts with (settings not saved yet).
func (c *Config) connAddress(cn mode.Connection) string {
	if a := c.Modes[cn.ID].Values[dv.KeyAddress]; a != "" {
		return a
	}
	if p, ok := dv.PresetByID(cn.Preset); ok {
		return p.PresetAddress()
	}
	return ""
}

// ErrIPSC3Master is returned for a second connection to an IPSC3 server.
var ErrIPSC3Master = errors.New("one connection per IPSC3 server")

// checkIPSC3Master refuses address for connection id (skip "" for a new
// one) when it is an IPSC3 server another connection already logs in to.
func (c *Config) checkIPSC3Master(id, address string) error {
	m, ok := dv.IPSC3Master(address)
	if !ok {
		return nil
	}
	for _, cn := range c.Connections {
		if cn.ID == id {
			continue
		}
		if o, ok := dv.IPSC3Master(c.connAddress(cn)); ok && o.ID == m.ID {
			return fmt.Errorf("%w: %s already has the connection %q", ErrIPSC3Master, m.Name, cn.Name)
		}
	}
	return nil
}

// checkIPSC3Move refuses the new master address of connection cn when it
// moves cn to an IPSC3 server another connection logs in to. Staying on its
// own server is always allowed, so a config that already has two
// connections to one server can still be edited.
func (c *Config) checkIPSC3Move(cn mode.Connection, address string) error {
	m, ok := dv.IPSC3Master(address)
	if !ok {
		return nil
	}
	if o, ok := dv.IPSC3Master(c.connAddress(cn)); ok && o.ID == m.ID {
		return nil
	}
	return c.checkIPSC3Master(cn.ID, address)
}

// MaxConnections is the most DMR+ connections a node holds.
const MaxConnections = 16

// ErrNoConnection is returned for a connection ID the config does not have.
var ErrNoConnection = errors.New("no such connection")

// ErrConnectionName is returned for a name that is empty, too long or used
// by another connection.
var ErrConnectionName = errors.New("bad connection name")

// Connections lists the connections in display order.
func (e *Engine) Connections() []mode.Connection {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.cfg.Connections)
}

// uniqueName reports whether no connection of c except skip has name (case
// does not matter).
func (c *Config) uniqueName(name, skip string) bool {
	for _, cn := range c.Connections {
		if cn.ID != skip && strings.EqualFold(cn.Name, name) {
			return false
		}
	}
	return true
}

// AddConnection adds a DMR+ connection named name (the preset's name when
// name is empty; then a number is added if another connection has it), with
// the settings of the preset, and a dial code. It returns the connection.
func (e *Engine) AddConnection(presetID, name string) (mode.Connection, error) {
	p, ok := dv.PresetByID(strings.ToLower(strings.TrimSpace(presetID)))
	if !ok {
		return mode.Connection{}, fmt.Errorf("%w: unknown preset %q", ErrConnectionName, presetID)
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	if len(c.Connections) >= MaxConnections {
		return mode.Connection{}, fmt.Errorf("at most %d connections", MaxConnections)
	}
	if err := c.checkIPSC3Master("", p.PresetAddress()); err != nil {
		return mode.Connection{}, err
	}
	if strings.TrimSpace(name) == "" {
		name = p.Name
		for i := 2; !c.uniqueName(name, ""); i++ {
			name = fmt.Sprintf("%s %d", p.Name, i)
		}
	}
	name, err := mode.CleanConnectionName(name)
	if err != nil {
		return mode.Connection{}, fmt.Errorf("%w: %v", ErrConnectionName, err)
	}
	if !c.uniqueName(name, "") {
		return mode.Connection{}, fmt.Errorf("%w: another connection is called %q", ErrConnectionName, name)
	}
	id := mode.NewConnectionID(func(id string) bool { _, has := c.Connection(id); _, used := c.Modes[id]; return has || used })
	cn := mode.Connection{ID: id, Name: name, Preset: p.ID}
	c.Connections = append(c.Connections, cn)
	// The preset's settings are saved when they are complete under the
	// station (a saved mode must pass its check, or the config would not
	// load); otherwise the Modes page offers them as the form's defaults
	// (see presetDefaults) and the operator saves them with the rest.
	if s := p.Settings(); len(s.Values) > 0 {
		if sp, ok := c.Spec(id); ok && sp.CheckEnv(e.env(c), s) == nil {
			c.Modes[id] = s
		}
	}
	c.syncConnectionCodes()
	if err := errors.Join(c.checkConnections()...); err != nil {
		return mode.Connection{}, err
	}
	if err := e.commit(c, true); err != nil {
		return mode.Connection{}, err
	}
	return cn, nil
}

// RenameConnection changes the name of connection id. A running connection
// keeps running; its title changes at once.
func (e *Engine) RenameConnection(id, name string) (mode.Connection, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	name, err := mode.CleanConnectionName(name)
	if err != nil {
		return mode.Connection{}, fmt.Errorf("%w: %v", ErrConnectionName, err)
	}
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	i := slices.IndexFunc(c.Connections, func(cn mode.Connection) bool { return cn.ID == id })
	if i < 0 {
		return mode.Connection{}, fmt.Errorf("%w: %q", ErrNoConnection, id)
	}
	if !c.uniqueName(name, id) {
		return mode.Connection{}, fmt.Errorf("%w: another connection is called %q", ErrConnectionName, name)
	}
	c.Connections[i].Name = name
	if err := e.commit(c, true); err != nil {
		return mode.Connection{}, err
	}
	return c.Connections[i], nil
}

// DeleteConnection removes connection id: it is stopped and taken off its
// timeslot (the node then has no mode on it), and its settings, remembered
// tune and dial code are deleted. Favorites, schedules and the hidden-modes
// list live outside the node (the API cleans them).
func (e *Engine) DeleteConnection(ctx context.Context, id string) error {
	id = strings.ToLower(strings.TrimSpace(id))
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	_, known := e.cfg.Connection(id)
	act := e.active != nil && e.active.name == id
	act1 := e.active1 != nil && e.active1.name == id
	e.mu.Unlock()
	if !known {
		return fmt.Errorf("%w: %q", ErrNoConnection, id)
	}
	var errs []error
	if act {
		errs = append(errs, e.selectOnLocked(ctx, 2, "", nil, true))
	}
	if act1 {
		errs = append(errs, e.selectOnLocked(ctx, 1, "", nil, true))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	c.Connections = slices.DeleteFunc(c.Connections, func(cn mode.Connection) bool { return cn.ID == id })
	delete(c.Modes, id)
	for _, a := range []**Selection{&c.Station.Active, &c.Station.ActiveTS1} {
		if *a != nil && (*a).Mode == id {
			*a = nil
		}
	}
	c.syncConnectionCodes()
	if len(c.Connections) == 0 {
		c.Connections = nil
	}
	err := e.forgetTune(id)
	err = errors.Join(err, e.commit(c, true))
	e.mu.Lock()
	delete(e.buildErr, id)
	e.mu.Unlock()
	return err
}

// presetDefaults are the settings the form of a connection with no saved
// settings starts with: its preset's, without the password (an empty one
// logs in with the shared default anyway).
func presetDefaults(c *Config, id string) mode.Settings {
	cn, ok := c.Connection(id)
	if !ok {
		return mode.Settings{}
	}
	p, ok := dv.PresetByID(cn.Preset)
	if !ok {
		return mode.Settings{}
	}
	s := p.Settings()
	delete(s.Values, dv.KeyPassword)
	return s
}
