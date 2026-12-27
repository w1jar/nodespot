package helper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/w1jar/nodespot/internal/backup"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
)

// maxRestoreFile bounds each node or config file read from an archive.
const maxRestoreFile = 4 << 20

// restoreSet is the files of an archive the helper restores (the database
// is the server's).
type restoreSet struct {
	m     *backup.Manifest
	files map[string][]byte
}

func readRestoreSet(in io.Reader) (*restoreSet, error) {
	rs := &restoreSet{files: map[string][]byte{}}
	m, err := backup.Read(in, func(e backup.Entry, body io.Reader) error {
		switch e.Path {
		case backup.PathNodeConfig, backup.PathSA818, backup.PathNodespotConf, backup.PathAmbe:
		default:
			return nil
		}
		if e.Size > maxRestoreFile {
			return &backup.Error{Msg: e.Path + " is too large to restore"}
		}
		var b bytes.Buffer
		if _, err := io.Copy(&b, body); err != nil {
			return err
		}
		rs.files[e.Path] = b.Bytes()
		return nil
	})
	if err != nil {
		return nil, err
	}
	rs.m = m
	return rs, nil
}

// mergeSecrets fills every blank secret of the restored config from the
// config on this node. A mode that still lacks a required password (a backup
// made without passwords, restored on a node that has none) keeps its other settings and is not left
// selected: the owner only enters the password again. It returns the titles
// of those modes.
func mergeSecrets(restored, current *node.Config) []string {
	var missing []string
	names := make([]string, 0, len(restored.Modes))
	for n := range restored.Modes {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		s := restored.Modes[name]
		sp, ok := mode.Lookup(name)
		if !ok {
			continue // Validate reports it
		}
		if s.Values == nil {
			s.Values = map[string]string{}
		}
		var cur mode.Settings
		if current != nil {
			cur = current.Modes[name]
		}
		for _, f := range sp.Fields {
			if !f.Secret || strings.TrimSpace(s.Values[f.Key]) != "" {
				continue
			}
			delete(s.Values, f.Key) // no blank or spaces-only password is kept
			if v := cur.Values[f.Key]; v != "" {
				s.Values[f.Key] = v
			}
		}
		if len(s.Values) == 0 {
			s.Values = nil
		}
		restored.Modes[name] = s
		if len(sp.BlankSecrets(s)) > 0 {
			missing = append(missing, sp.Title)
			if a := restored.Station.Active; a != nil && a.Mode == name {
				restored.Station.Active = nil
			}
			if a := restored.Station.ActiveTS1; a != nil && a.Mode == name {
				restored.Station.ActiveTS1 = nil
			}
		}
	}
	return missing
}

// planNode validates and merges the node config of the archive.
func (o *Ops) planNode(rs *restoreSet, res *RestoreResult) ([]byte, error) {
	raw, ok := rs.files[backup.PathNodeConfig]
	if !ok {
		return nil, nil
	}
	c, err := parseNodeConfig(raw)
	if err != nil {
		return nil, &backup.Error{Msg: err.Error()}
	}
	var cur *node.Config
	if b, _, err := readRegular(o.nodeConfig(), maxNodeFile); err == nil {
		cur, _ = parseNodeConfig(b)
	}
	res.MissingSecrets = append(res.MissingSecrets, mergeSecrets(c, cur)...)
	// A restored node does not transmit on an MMDVM modem until the owner
	// checks the settings and presses Save in Settings > Radio, which clears
	// the hold. (The restore writes node.json itself: it is not a save.)
	if m := c.Station.Radio.MMDVM; m != nil {
		m.TXHold = true
	}
	if err := c.Validate(); err != nil {
		return nil, &backup.Error{Msg: "the node config in the backup is not valid: " + err.Error()}
	}
	for n := range c.Modes {
		res.Modes = append(res.Modes, n)
	}
	sort.Strings(res.Modes)
	return encodeNodeConfig(c)
}

// BackupRestore validates the archive read from in completely, then (unless
// req.DryRun) writes the node config and nodespot.conf, clears the record of what
// the SA818 was programmed with (so the node programs it) and restarts the
// node. Errors before the first change are returned as errors;
// failures while applying are reported in the result.
func (o *Ops) BackupRestore(ctx context.Context, req *RestoreRequest, in io.Reader) (RestoreResult, error) {
	if req == nil {
		req = &RestoreRequest{}
	}
	o.applyMu.Lock()
	defer o.applyMu.Unlock()

	rs, err := readRestoreSet(in)
	if err != nil {
		return RestoreResult{}, err
	}
	osi := o.osInfo()
	res := RestoreResult{DryRun: req.DryRun, Steps: []RestoreStep{}, Arch: o.arch(ctx), OSID: osi.ID,
		OSCodename: osi.Codename, OSName: osi.Pretty, Modes: []string{}, MissingSecrets: []string{}}
	if b, _, err := readRegular(o.nodeConfig(), maxNodeFile); err == nil {
		if c, err := parseNodeConfig(b); err == nil {
			res.Callsign = c.Station.Callsign
		}
	}
	nodeData, err := o.planNode(rs, &res)
	if err != nil {
		return RestoreResult{}, err
	}
	sa := rs.files[backup.PathSA818]
	if sa != nil {
		if err := validSA818(sa); err != nil {
			return RestoreResult{}, &backup.Error{Msg: err.Error()}
		}
	}
	ambeData := rs.files[backup.PathAmbe]
	if ambeData != nil {
		if _, err := parseAmbe(ambeData); err != nil {
			return RestoreResult{}, &backup.Error{Msg: err.Error()}
		}
	} else if nodeData != nil {
		s := ambeFromNode([]nodePart{{backup.Entry{Path: backup.PathNodeConfig}, nodeData}})
		if ambeData, err = json.MarshalIndent(s, "", "  "); err != nil {
			return RestoreResult{}, err
		}
	}
	conf := rs.files[backup.PathNodespotConf]
	if conf != nil && (!utf8.Valid(conf) || bytes.IndexByte(conf, 0) >= 0) {
		return RestoreResult{}, &backup.Error{Msg: "nodespot.conf in the backup is not a text file"}
	}
	if req.DryRun {
		res.OK = true
		return res, nil
	}

	step := func(name string, err error, detail string) bool {
		st := RestoreStep{Name: name, OK: err == nil, Detail: detail}
		if err != nil {
			st.Detail = err.Error()
			res.Error = name + ": " + err.Error()
		}
		res.Steps = append(res.Steps, st)
		return err == nil
	}
	nuid, ngid := lookupIDs(o.nodeUser(), o.nodeUser(), "root")
	if sa != nil {
		// The file records what the module of the backup's node was programmed
		// with, not what this node's module has. Written here, it would match
		// the restored station settings and the node would skip programming,
		// leaving the module on whatever frequency it was on. Without a file
		// the node programs the restored channel (node.json) when it starts.
		// This comes first, so a failure leaves the node as it was.
		err := os.Remove(o.sa818State())
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		if !step("Restore SA818 settings", err, "the node programs the SA818 when it starts") {
			return res, nil
		}
	}
	if nodeData != nil {
		detail := "modes: " + strings.Join(res.Modes, ", ")
		if len(res.Modes) == 0 {
			detail = "no modes set up"
		}
		if len(res.MissingSecrets) > 0 {
			detail += "; enter the password again (none in the backup): " + strings.Join(res.MissingSecrets, ", ")
		}
		if !step("Restore node settings", writeFileAt(o.nodeConfig(), nodeData, nuid, ngid, 0o600), detail) {
			return res, nil
		}
	}
	if ambeData != nil {
		// Only while the service has its directory: without it (an install in
		// progress) the service makes its settings from node.json itself.
		if _, err := os.Stat(filepath.Dir(o.ambeSettings())); err == nil {
			if !step("Restore AMBE server settings", o.restoreAmbe(ctx, ambeData), "") {
				return res, nil
			}
		}
	}
	if conf != nil {
		detail, err := o.restoreNodespotConf(conf, rs.m.Find(backup.PathNodespotConf))
		if !step("Restore nodespot.conf", err, detail) {
			return res, nil
		}
	}
	if nodeData != nil || sa != nil {
		out, code, err := o.Run.Run(ctx, "systemctl", "restart", nodeService)
		if err == nil && code != 0 {
			err = fmt.Errorf("systemctl restart failed: %s", LastLines(out, 3))
		}
		if !step("Restart the node", err, "") {
			return res, nil
		}
	}
	res.OK = true
	return res, nil
}

// restoreAmbe writes the settings of the AMBE server and restarts it, if they
// are not the ones it has.
func (o *Ops) restoreAmbe(ctx context.Context, data []byte) error {
	want, err := parseAmbe(data)
	if err != nil {
		return err
	}
	if b, _, err := readRegular(o.ambeSettings(), maxNodeFile); err == nil {
		if s, err := parseAmbe(b); err == nil && reflect.DeepEqual(s, want) {
			return nil
		}
	}
	uid, gid := lookupIDs(ambeUnit, ambeUnit, "root") // the user has the unit's name
	if err := writeFileAt(o.ambeSettings(), data, uid, gid, 0o644); err != nil {
		return err
	}
	// try-restart: a service that the owner turned off stays off.
	out, code, err := o.Run.Run(ctx, "systemctl", "try-restart", ambeUnit+".service")
	if err == nil && code != 0 {
		err = fmt.Errorf("systemctl try-restart failed: %s", LastLines(out, 3))
	}
	return err
}

// restoreNodespotConf writes the backup's nodespot.conf but keeps this node's web
// port (the [server] listen of the current file), so a backup from a node
// on another port does not move nodespot away from the port it was installed
// on and opened in the firewall. The detail names the kept port when the
// backup's differed.
func (o *Ops) restoreNodespotConf(data []byte, e *backup.Entry) (string, error) {
	detail := ""
	if cur, err := os.ReadFile(o.nodespotConf()); err == nil {
		out, kept, was, changed := keepListen(data, cur)
		if changed {
			data = out
			detail = "kept this node's web port (listen = " + kept + "); the backup had "
			if was == "" {
				detail += "no listen setting"
			} else {
				detail += was
			}
		}
	}
	uid, gid := lookupIDs("root", "nodespot", "root")
	perm := fs.FileMode(0o640)
	if e != nil {
		uid, gid = lookupIDs(e.Owner, e.Group, "root")
		if m, err := backup.ParseMode(e.Mode); err == nil {
			perm = fs.FileMode(m & 0o664)
		}
	}
	if err := writeFileAt(o.nodespotConf(), data, uid, gid, perm); err != nil {
		return "", errors.New("writing nodespot.conf: " + err.Error())
	}
	return detail, nil
}
