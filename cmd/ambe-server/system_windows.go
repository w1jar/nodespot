package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"github.com/w1jar/ambe-server/internal/app"
)

const (
	md380Dir  = ""
	md380Help = "; empty for md380-emu next to the settings"
)

func run(args []string) error {
	if is, err := svc.IsWindowsService(); err != nil {
		return err
	} else if is {
		return svc.Run(serviceName, service{args})
	}
	if len(args) > 0 {
		switch args[0] {
		case "install":
			return install(args[1:])
		case "uninstall":
			return uninstall(args[1:])
		}
	}
	return foreground(args, app.Stamped(os.Stderr))
}

func software(o options) app.Software {
	dir := o.md380
	if dir == "" {
		dir = filepath.Join(filepath.Dir(o.settings), "md380-emu")
	}
	return app.NewDownload(dir)
}

func addUsage(flags *flag.FlagSet) {
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), `ambe-server [options]            runs the server in this window
ambe-server install [options]    installs it as a service, or updates it
ambe-server uninstall            removes the service

Options:
`)
		flags.PrintDefaults()
	}
}

// beforeExit keeps the window open for its last words, if it closes with
// this program.
func beforeExit() {
	var ids [2]uint32
	n, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids)), uintptr(len(ids)))
	if n == 1 {
		fmt.Print("\nPress Enter to close this window.")
		_, _ = fmt.Scanln()
	}
}

// service is the server as a Windows service.
type service struct{ args []string }

// Execute implements svc.Handler.
func (s service) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- s.serve(ctx) }()
	const accepts = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case err := <-ended:
			if err != nil {
				return true, 1
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: uint32(stopWait.Milliseconds())}
				cancel()
			}
		}
	}
}

// stopWait is how long the service may take to stop.
const stopWait = 15 * time.Second

func (s service) serve(ctx context.Context) error {
	o, err := parse(s.args)
	file := &app.LogFile{
		Path: filepath.Join(filepath.Dir(o.settings), "ambe-server.log"),
		Old:  filepath.Join(filepath.Dir(o.settings), "ambe-server.old.log"),
		Max:  1 << 20,
	}
	defer file.Close()
	output := app.Stamped(file)
	if err == nil {
		err = serve(ctx, o, output)
	}
	if err != nil {
		_, _ = io.WriteString(output, err.Error()+"\n")
	}
	return err
}
