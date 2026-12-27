package main

import (
	"flag"
	"os"

	"github.com/w1jar/ambe-server/internal/app"
	"github.com/w1jar/ambe-server/internal/md380"
)

const (
	md380Dir  = md380.Dir
	md380Help = ""
)

func run(args []string) error {
	if len(args) > 0 && args[0] == "vocoder" {
		return vocoder(args[1:])
	}
	return foreground(args, os.Stderr) // the journal adds the time
}

// vocoder is the relay to one md380-emu. The server starts it, or systemd
// does for the server; see package md380.
func vocoder(args []string) error {
	flags := flag.NewFlagSet("vocoder", flag.ExitOnError)
	dir := flags.String("dir", md380.Dir, "directory of md380-emu")
	_ = flags.Parse(args)
	return md380.Relay(*dir, os.Stdin, os.Stdout)
}

func software(o options) app.Software { return app.NewPackage(o.md380) }

func addUsage(*flag.FlagSet) {}

func beforeExit() {}
