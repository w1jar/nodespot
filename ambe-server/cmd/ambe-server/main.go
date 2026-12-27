// Command ambe-server puts AMBE-3000 vocoder chips on serial ports, and
// software that stands in for them, on the network, over UDP. It has a
// control panel for a web browser.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/w1jar/ambe-server/internal/app"
	"github.com/w1jar/ambe-server/internal/panel"
)

var version = "dev"

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:]); err != nil {
		log.Print("ambe-server: ", err)
		beforeExit()
		os.Exit(1)
	}
}

// options are those of the command line.
type options struct {
	network
	settings string
	md380    string
	version  bool
}

// network is the options that a service can have too.
type network struct{ panel, hosts, bind string }

func (n *network) add(flags *flag.FlagSet) {
	flags.StringVar(&n.panel, "panel", ":2460", "TCP `address` of the control panel; empty for none")
	flags.StringVar(&n.hosts, "panel-hosts", "", "`names`, separated by commas, that the control panel may be opened by besides local ones")
	flags.StringVar(&n.bind, "bind", "", "IP `address` the encoders listen on; empty for all")
}

func (n *network) address() (a netip.Addr, err error) {
	if n.bind != "" {
		if a, err = netip.ParseAddr(n.bind); err != nil {
			err = fmt.Errorf("-bind: %w", err)
		}
	}
	return a, err
}

// parse reads the options in args; nothing else may be there.
func parse(args []string) (o options, err error) {
	flags := flag.NewFlagSet("ambe-server", flag.ExitOnError)
	o.add(flags)
	flags.StringVar(&o.settings, "settings", "ambe-server.json", "`file` for the settings made in the control panel")
	flags.StringVar(&o.md380, "md380", md380Dir, "`directory` of md380-emu, the software vocoder"+md380Help)
	flags.BoolVar(&o.version, "version", false, "print the version and exit")
	addUsage(flags)
	_ = flags.Parse(args)
	if flags.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	return o, nil
}

// foreground runs the server until it is told to stop by a signal.
func foreground(args []string, output io.Writer) error {
	o, err := parse(args)
	if err != nil {
		return err
	}
	if o.version {
		fmt.Println(version)
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, o, output)
}

// serve runs the server until ctx ends.
func serve(ctx context.Context, o options, output io.Writer) error {
	bind, err := o.address()
	if err != nil {
		return err
	}
	a := app.Start(app.Options{Version: version, File: o.settings, Bind: bind, Software: software(o), Output: output})
	defer a.Close()
	if o.panel == "" {
		<-ctx.Done()
		return nil
	}
	web := panel.Server(panel.Handler(a, strings.FieldsFunc(o.hosts, func(r rune) bool { return r == ',' || r == ' ' })))
	defer context.AfterFunc(ctx, func() { web.Close() })()
	// The encoders work without the panel, so it may come up later.
	for last := ""; ctx.Err() == nil; {
		l, err := net.Listen("tcp", o.panel)
		if err == nil {
			a.Logf("control panel on TCP %s", l.Addr())
			if err = web.Serve(l); errors.Is(err, http.ErrServerClosed) {
				break
			}
		}
		if err.Error() != last {
			last = err.Error()
			a.Logf("control panel: %s; trying again every 5s", last)
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
	return nil
}
