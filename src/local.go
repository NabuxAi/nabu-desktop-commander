//go:build linux || darwin

package main

import (
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// localGateway starts the private console without exporting administrator
// credentials into the environment, argv, a browser URL or the server log.
func localGateway(args []string) error {
	flags := flag.NewFlagSet("local", flag.ContinueOnError)
	port := flags.Int("port", 8787, "fixed port on 127.0.0.1 (if omitted, automatically switch when busy)")
	dir := flags.String("data-dir", "", "private state directory (default: nabu-commander/local under the user config directory)")
	show := flags.Bool("show-token", false, "print the existing administrator token and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *port < 1 || *port > 65535 {
		return errors.New("usage: local [--port 1-65535] [--data-dir DIR] [--show-token]")
	}
	defaultDir := *dir == ""
	if defaultDir {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*dir = filepath.Join(base, "nabu-commander", "local")
	}
	path, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	key := filepath.Join(path, "admin.token")
	if *show {
		if err := checkLocalPath(path, true); err != nil {
			return err
		}
		admin, err := readLocalToken(key)
		if err != nil {
			return err
		}
		fmt.Println(admin)
		return nil
	}
	if os.Getenv("NABU_CLOUD_MCP_MODE") == "public" {
		return errors.New("local requires private mode; unset NABU_CLOUD_MCP_MODE or use gateway for a public site")
	}
	lock, err := lockLocalDir(path)
	if err != nil {
		return err
	}
	defer lock.Close()
	state := filepath.Join(path, "state.json")
	if err := checkLocalPath(state, false); err != nil && !os.IsNotExist(err) {
		return err
	}
	admin, err := loadLocalToken(key)
	if err != nil {
		return err
	}
	// An explicit --port 8787 is just as strict as any other requested port.
	auto := true
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			auto = false
		}
	})
	listener, err := listenLocalDashboard(*port, auto)
	if err != nil {
		return err
	}
	addr := listener.Addr().String()
	server, err := gatewayServer(addr, state, admin)
	if err != nil {
		listener.Close()
		return err
	}
	if listener.Addr().(*net.TCPAddr).Port != *port {
		fmt.Fprintf(os.Stderr, "Port %d is busy. Using a free loopback port for this session. Sign in at the URL below.\n", *port)
	}
	fmt.Fprintf(os.Stderr, "Nabu Commander %s   http://%s/\n", version, addr)
	fmt.Fprintf(os.Stderr, "Admin token file: %q\n", key)
	fmt.Fprint(os.Stderr, "In a private second terminal: ")
	fmt.Fprintf(os.Stderr, "'%s' local --show-token", strings.ReplaceAll(os.Args[0], "'", "'\\''"))
	if !defaultDir {
		fmt.Fprintf(os.Stderr, " --data-dir '%s'", strings.ReplaceAll(path, "'", "'\\''"))
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintf(os.Stderr, "SSH tunnel from your computer: ssh -N -L %s:%s user@server\n", addr, addr)
	fmt.Fprintln(os.Stderr, "Press Ctrl+C to stop the gateway.")
	return server.Serve(listener)
}

// Bind directly instead of probing for a free port, so another process cannot
// take the dashboard address between port selection and serving requests.
func listenLocalDashboard(port int, auto bool) (net.Listener, error) {
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if auto && errors.Is(err, syscall.EADDRINUSE) {
		return net.Listen("tcp4", "127.0.0.1:0")
	}
	return listener, err
}

// A gateway rewrites its state file atomically. Lock the containing directory
// for the server lifetime so a second port cannot silently overwrite its state.
func lockLocalDir(path string) (*os.File, error) {
	if err := os.MkdirAll(path, 0700); err != nil {
		return nil, err
	}
	if err := checkLocalPath(path, true); err != nil {
		return nil, err
	}
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		return nil, fmt.Errorf("cannot lock %q; check for another Commander process using this directory: %w", path, err)
	}
	return dir, nil
}

func checkLocalPath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || info.Mode().Perm()&0077 != 0 ||
		(directory && !info.IsDir()) || (!directory && (!info.Mode().IsRegular() || stat.Nlink != 1)) {
		return fmt.Errorf("%q must be private, owned by you and not linked (directory mode 0700, file mode 0600)", path)
	}
	return nil
}

// Only start-up may create a token. A read-only request must never alter state.
func loadLocalToken(path string) (string, error) {
	admin, err := readLocalToken(path)
	if !os.IsNotExist(err) {
		return admin, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	admin = token()
	_, err = fmt.Fprintln(file, admin)
	if err := errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	return admin, nil
}

func readLocalToken(path string) (string, error) {
	if err := checkLocalPath(path, false); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	admin := strings.TrimSuffix(string(data), "\n")
	if _, err := hex.DecodeString(admin); len(admin) != 64 || err != nil {
		return "", fmt.Errorf("invalid local administrator token in %q", path)
	}
	return admin, nil
}

// Pairing and running share one lease. Re-running connect must not invalidate
// a pending link or create a second listener for the same device.
func lockServerProfile(dir string) (func(), error) {
	lock, err := lockLocalDir(dir)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"agent-central.json", "agent-central.json.pending"} {
		if err := checkLocalPath(filepath.Join(dir, name), false); err != nil && !os.IsNotExist(err) {
			lock.Close()
			return nil, err
		}
	}
	return func() { lock.Close() }, nil
}
