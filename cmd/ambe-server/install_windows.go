package main

import (
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName = "ambe-server"

	// serviceUser is an account that Windows makes for the service. It has no
	// rights but those of every user, and the ones given to it below.
	serviceUser = `NT SERVICE\` + serviceName

	firewallRule = "ambe-server"
)

// places is where the installed server is.
type places struct {
	program string // directory of the program
	data    string // directory of the settings, the log and md380-emu
}

func (p places) exe() string      { return filepath.Join(p.program, "ambe-server.exe") }
func (p places) settings() string { return filepath.Join(p.data, "settings.json") }

func findPlaces() (p places, err error) {
	program, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return p, err
	}
	data, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	return places{filepath.Join(program, "ambe-server"), filepath.Join(data, "ambe-server")}, err
}

// elevate runs this program again as administrator, with a window of its
// own, unless it runs as one.
func elevate(args ...string) (done bool, err error) {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false, nil
	}
	self, err := os.Executable()
	if err != nil {
		return false, err
	}
	for i, a := range args {
		args[i] = syscall.EscapeArg(a)
	}
	str := windows.StringToUTF16Ptr
	fmt.Println("This takes the rights of an administrator. Windows asks you for them now.")
	err = windows.ShellExecute(0, str("runas"), str(self), str(strings.Join(args, " ")), nil, windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		err = errors.New("nothing was changed")
	}
	return true, err
}

// install installs the program next to it or updates the installed one.
func install(args []string) error {
	var n network
	flags := flag.NewFlagSet("ambe-server install", flag.ExitOnError)
	n.add(flags)
	_ = flags.Parse(args)
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if _, err := n.address(); err != nil {
		return err
	}
	if done, err := elevate(append([]string{"install"}, args...)...); done || err != nil {
		return err
	}
	p, err := findPlaces()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	fmt.Printf("Installing ambe-server %s\n", version)
	s, err := m.OpenService(serviceName)
	if err == nil {
		defer s.Close()
		if err := stop(s); err != nil {
			return err
		}
		// Without options, those it has stay.
		if len(args) == 0 {
			if args, err = serviceOptions(s); err != nil {
				return err
			}
			flags.VisitAll(func(f *flag.Flag) { _ = f.Value.Set(f.DefValue) })
			_ = flags.Parse(args)
		}
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	for _, dir := range []string{p.program, p.data} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := copyProgram(p); err != nil {
		return err
	}
	if err := protect(p.data); err != nil {
		return fmt.Errorf("rights for %s: %w", p.data, err)
	}

	command := append([]string{"-settings", p.settings()}, args...)
	if s == nil {
		if s, err = m.CreateService(serviceName, p.exe(), mgr.Config{
			StartType:        mgr.StartAutomatic,
			ErrorControl:     mgr.ErrorNormal,
			ServiceStartName: serviceUser,
			DisplayName:      "ambe-server",
			Description:      "AMBE vocoders on the network",
		}, command...); err != nil {
			return fmt.Errorf("create the service: %w", err)
		}
		defer s.Close()
	} else if err := setCommand(s, append([]string{p.exe()}, command...)); err != nil {
		return fmt.Errorf("change the service: %w", err)
	}
	again := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: 5 * time.Second}
	if err := errors.Join(
		s.SetRecoveryActions([]mgr.RecoveryAction{again, again, again}, 60),
		s.SetRecoveryActionsOnNonCrashFailures(true),
	); err != nil {
		fmt.Println("Warning: the service will not start again after a failure:", err)
	}
	removeFirewallRule()
	if err := netsh("add", "rule", "name="+firewallRule, "dir=in", "action=allow", "program="+p.exe(), "remoteip=localsubnet", "profile=any"); err != nil {
		fmt.Println("Warning: Windows Firewall may keep other computers out:", err)
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("start the service: %w", err)
	}

	fmt.Println("\nambe-server is installed, and starts with Windows.")
	if n.panel != "" {
		fmt.Println("Control panel:", panelURL(n.panel))
	}
	fmt.Println("Settings and log:", p.data)
	beforeExit()
	return nil
}

func panelURL(address string) string {
	host, port, _ := net.SplitHostPort(address)
	if host == "" || net.ParseIP(host).IsUnspecified() {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// serviceOptions is the options that the service was installed with.
func serviceOptions(s *mgr.Service) ([]string, error) {
	var need uint32
	err := windows.QueryServiceConfig(s.Handle, nil, 0, &need)
	if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
		return nil, fmt.Errorf("read the service: %w", err)
	}
	b := make([]uint64, need/8+1) // for its alignment
	c := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&b[0]))
	if err := windows.QueryServiceConfig(s.Handle, c, uint32(8*len(b)), &need); err != nil {
		return nil, fmt.Errorf("read the service: %w", err)
	}
	args, err := windows.DecomposeCommandLine(windows.UTF16PtrToString(c.BinaryPathName))
	if err != nil || len(args) < 3 { // the program, -settings and the file
		return nil, err
	}
	return args[3:], nil
}

// setCommand changes what the service runs, and nothing else.
func setCommand(s *mgr.Service, args []string) error {
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return err
	}
	const same = windows.SERVICE_NO_CHANGE
	return windows.ChangeServiceConfig(s.Handle, same, same, same, line, nil, nil, nil, nil, nil, nil)
}

func stop(s *mgr.Service) error {
	_, err := s.Control(svc.Stop)
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return fmt.Errorf("stop the service: %w", err)
	}
	for end := time.Now().Add(2 * stopWait); ; time.Sleep(100 * time.Millisecond) {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == svc.Stopped {
			return nil
		}
		if time.Now().After(end) {
			return errors.New("the service does not stop")
		}
	}
}

// copyProgram puts this program, and the texts that go with it, in its place.
func copyProgram(p places) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if same(self, p.exe()) {
		return nil
	}
	if err := copyFile(self, p.exe()); err != nil {
		return err
	}
	for _, name := range []string{"LICENSE.txt", "THIRD-PARTY-NOTICES.txt"} {
		if err := copyFile(filepath.Join(filepath.Dir(self), name), filepath.Join(p.program, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func same(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to + ".new")
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err == nil {
		// The process of a service can be there a little longer than the
		// service, and its file cannot be replaced until then.
		for try := 0; ; try++ {
			if err = os.Rename(to+".new", to); err == nil || try == 50 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if err != nil {
		_ = os.Remove(to + ".new")
	}
	return err
}

// protect lets the service write in dir, and users only read. By default,
// every user can make files there.
func protect(dir string) error {
	const inherit, modify, read = "OICI", "0x1301bf", "0x1200a9"
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P" +
		"(A;" + inherit + ";FA;;;SY)(A;" + inherit + ";FA;;;BA)" +
		"(A;" + inherit + ";" + modify + ";;;" + serviceSID(serviceName) + ")" +
		"(A;" + inherit + ";" + read + ";;;BU)")
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, acl, nil)
}

// serviceSID is the ID of the account that Windows makes for a service.
// Windows makes it out of the name, so it is known before the service is there.
func serviceSID(service string) string {
	h := sha1.New()
	for _, c := range utf16.Encode([]rune(strings.ToUpper(service))) {
		h.Write([]byte{byte(c), byte(c >> 8)})
	}
	sid := "S-1-5-80"
	for sum := h.Sum(nil); len(sum) > 0; sum = sum[4:] {
		sid += fmt.Sprintf("-%d", binary.LittleEndian.Uint32(sum))
	}
	return sid
}

func netsh(verb string, args ...string) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	out, err := exec.Command(filepath.Join(system, "netsh.exe"), append([]string{"advfirewall", "firewall", verb}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func removeFirewallRule() { _ = netsh("delete", "rule", "name="+firewallRule) }

// uninstall removes the service and the program, but not the settings.
func uninstall(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unexpected argument %q", args[0])
	}
	if done, err := elevate("uninstall"); done || err != nil {
		return err
	}
	p, err := findPlaces()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return errors.New("the service is not installed")
	} else if err != nil {
		return err
	}
	defer s.Close()
	if err := stop(s); err != nil {
		return err
	}
	if err := s.Delete(); err != nil {
		return err
	}
	removeFirewallRule()
	for _, name := range []string{"ambe-server.exe", "LICENSE.txt", "THIRD-PARTY-NOTICES.txt"} {
		file := filepath.Join(p.program, name)
		for try := 0; try < 50; try++ { // see copyFile
			if err = os.Remove(file); err == nil || errors.Is(err, os.ErrNotExist) {
				err = nil
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			fmt.Printf("Delete %s yourself: %v\n", file, err)
		}
	}
	_ = os.Remove(p.program)
	fmt.Println("ambe-server is removed. The settings and the log are still in", p.data)
	beforeExit()
	return nil
}
