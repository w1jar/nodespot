package helper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/control"
)

// OpAmbeOnly makes this machine only an AMBE server, or a node again
// (SysRequest.AmbeOnly). On a machine that is only an AMBE server there is the
// file config.AmbeOnlyFile, without which nodespot-node.service does not start
// (its ConditionPathExists).
const OpAmbeOnly = "ambe-only"

// ambeWait is how long the AMBE server may take to answer: the installer asks
// right after the package started it.
var ambeWait = 15 * time.Second

func init() {
	registerSysOp(OpAmbeOnly, func(o *Ops, ctx context.Context, r *SysRequest) (any, error) {
		return OKResult{OK: true}, o.AmbeOnly(ctx, r.AmbeOnly)
	})
}

// AmbeOnly turns the node off and shares this machine's encoders, or turns
// the node on again. It can be repeated. The encoders and whether they are
// shared stay as they are when the node comes back.
func (o *Ops) AmbeOnly(ctx context.Context, on bool) error {
	file := orDefault(o.AmbeOnlyFile, config.AmbeOnlyFile)
	verb := "start"
	if on {
		verb = "stop"
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			return err
		}
	} else if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if out, code, err := o.Run.Run(ctx, "systemctl", verb, nodeService+".service"); err != nil {
		return fmt.Errorf("systemctl: %w", err)
	} else if code != 0 {
		return fmt.Errorf("systemctl %s %s failed: %s", verb, nodeService, LastLines(out, 3))
	}
	if !on {
		return nil
	}
	c := control.NewClient(orDefault(o.AmbeSocket, control.DefaultSocket))
	for end := time.Now().Add(ambeWait); ; {
		st, err := c.Status(ctx)
		if err == nil {
			_, err = c.Change(ctx, st.Settings.ForOthers(st.Devices))
			return err
		}
		if !errors.Is(err, control.ErrUnavailable) || time.Now().After(end) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// AmbeOnly calls ambe-only.
func (c *Client) AmbeOnly(ctx context.Context, on bool) error {
	var v OKResult
	return c.sys(ctx, OpAmbeOnly, &SysRequest{AmbeOnly: on}, &v, 1<<20)
}
