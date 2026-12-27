// Command nodespot-ambe is the AMBE server: it puts AMBE-3000 vocoder chips on
// serial ports, and software that stands in for them, on UDP ports. The node
// on this machine uses them, and those of other machines if the settings let
// them. The web app and the root helper speak to it over a unix socket.
//
// "nodespot-ambe vocoder" is the relay to one md380-emu (see package md380).
// "nodespot-ambe import" makes the first settings out of the node's.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/w1jar/nodespot/internal/ambeserver/app"
	"github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/control"
	"github.com/w1jar/nodespot/internal/ambeserver/md380"
)

var version = "dev"

func main() {
	log.SetFlags(0) // the journal adds the time
	if err := run(os.Args[1:]); err != nil {
		log.Fatal("nodespot-ambe: ", err)
	}
}

func run(args []string) error {
	command := ""
	if len(args) > 0 && (args[0] == "vocoder" || args[0] == "import") {
		command, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet("nodespot-ambe "+command, flag.ExitOnError)
	dir := flags.String("dir", md380.Dir, "directory of md380-emu, the software vocoder")
	settings := flags.String("settings", config.DefaultPath, "`file` for the settings")
	node := flags.String("node", "/etc/nodespot/node.json", "`file` of the node's settings, for import")
	socket := flags.String("socket", control.DefaultSocket, "control socket")
	only := flags.String("ambe-only", config.AmbeOnlyFile, "`file` that is there on a machine without a node")
	show := flags.Bool("version", false, "print the version and exit")
	_ = flags.Parse(args)
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	switch {
	case *show:
		fmt.Println("nodespot-ambe", version)
		return nil
	case command == "vocoder":
		return md380.Relay(*dir, os.Stdin, os.Stdout)
	case command == "import":
		done, err := config.Import(*settings, *node)
		if done && err == nil {
			log.Printf("took the vocoder settings over from %s", *node)
		}
		return err
	}
	return serve(*dir, *settings, *socket, *only)
}

func serve(dir, settings, socket, only string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a := app.Start(app.Options{
		Version: version, File: settings, Software: app.Package(dir), Output: os.Stderr,
		MayFind: func() bool { _, err := os.Stat(only); return err == nil },
	})
	defer a.Close()
	if err := os.Remove(socket); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	if err := os.Chmod(socket, 0o660); err != nil {
		return err
	}
	web := control.Server(a)
	defer context.AfterFunc(ctx, func() { web.Close() })()
	if err := web.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
