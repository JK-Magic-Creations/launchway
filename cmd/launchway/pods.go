package main

// launchway pods, exec and port-forward: look into the pods of a delivery,
// open a shell or a debug container in one, or a pod's port on this
// machine. The same routes the web interface and MCP use; the server
// decides who may (everything is off until an administrator grants it per
// Airfield) and its refusals are printed as they are.

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/jk-magic-creations/launchway/internal/api"
	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
)

const podsUsage = `Usage:
  launchway pods logs     RUN DEPLOYMENT (--pod P | --replica-set R | --role ROLE | --job J)
                          [--container C] [--previous] [--tail N] [--follow]
  launchway pods events   RUN DEPLOYMENT (--pod P | --replica-set R | --role ROLE | --job J) [--warnings] [--json]
  launchway pods describe RUN DEPLOYMENT --pod P
  launchway exec          RUN DEPLOYMENT --pod P [--container C] [--read-only] [--reason TEXT] [-- COMMAND...]
  launchway exec          RUN DEPLOYMENT --pod P --debug IMAGE [--container TARGET] [--reason TEXT] [-- COMMAND...]
  launchway port-forward  RUN DEPLOYMENT --pod P [LOCAL:]PORT [--reason TEXT]

Logs, events and describe need the operator right on the environment, or a grant of access.view.
exec, --debug and port-forward are off for everyone until an administrator grants access.shell,
access.debug or access.forward for the environment (workload_access in the server's configuration);
on a production environment the grant must name it, and a reason is required. A shell and a debug
container are recorded unless the server says otherwise, and every session is in the audit log.
port-forward listens on 127.0.0.1 only and carries one session for all its connections.
`

func cmdPods(args []string) error {
	return runClient(func() error {
		if len(args) == 0 {
			fmt.Print(podsUsage)
			return cliErr{exitUsage, ""}
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		return newClient(c, os.Stdout).pods(args)
	})
}

func cmdExec(args []string) error {
	return runClient(func() error {
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		return newClient(c, os.Stdout).execSession("exec", args)
	})
}

func cmdPortForward(args []string) error {
	return runClient(func() error {
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		return newClient(c, os.Stdout).portForward(args)
	})
}

func (cl *client) pods(args []string) error {
	cmd, rest := args[0], args[1:]
	if cmd != "logs" && cmd != "events" && cmd != "describe" {
		return usageErr("unknown command pods %s\n\n%s", cmd, podsUsage)
	}
	fs := flag.NewFlagSet("pods "+cmd, flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	pod := fs.String("pod", "", "a pod")
	rs := fs.String("replica-set", "", "all pods of a ReplicaSet")
	role := fs.String("role", "", "the pods of the ReplicaSet with this role")
	job := fs.String("job", "", "a Job's pods")
	container := fs.String("container", "", "a container")
	previous := fs.Bool("previous", false, "the earlier container of a restarted pod")
	tail := fs.Int("tail", 200, "lines from the end")
	follow := fs.Bool("follow", false, "keep reading new lines")
	warnings := fs.Bool("warnings", false, "events: only warnings")
	pos, err := parseArgs(fs, rest)
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return usageErr("say which deployment: RUN DEPLOYMENT\n\n%s", podsUsage)
	}
	base := "/api/v1/runs/" + url.PathEscape(pos[0]) + "/deployments/" + url.PathEscape(pos[1])
	switch cmd {
	case "logs":
		return cl.rolloutLogs(base, logFlags{*pod, *rs, *role, *job, *container, *previous, *tail, *follow})
	case "events":
		return cl.podEvents(base, *pod, *rs, *role, *job, *warnings, *asJSON)
	}
	if *pod == "" {
		return usageErr("say which pod: --pod NAME")
	}
	var v struct {
		Text string `json:"text"`
	}
	if err := cl.call("GET", base+"/inspect/describe?pod="+url.QueryEscape(*pod), nil, &v); err != nil {
		return err
	}
	fmt.Fprint(cl.out, v.Text)
	return nil
}

func (cl *client) podEvents(base, pod, rs, role, job string, warnings, asJSON bool) error {
	q := url.Values{}
	for k, v := range map[string]string{"pod": pod, "replica_set": rs, "role": role, "job": job} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if len(q) == 0 {
		return usageErr("say what to read: --pod, --replica-set, --role or --job\n\n%s", podsUsage)
	}
	if warnings {
		q.Set("warnings", "true")
	}
	var v struct {
		Events []inspect.PodEvent `json:"events"`
		Notes  []string           `json:"notes"`
	}
	if err := cl.call("GET", base+"/inspect/events?"+q.Encode(), nil, &v); err != nil {
		return err
	}
	if asJSON {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(cl.out, string(b))
		return nil
	}
	for _, e := range v.Events {
		fmt.Fprintf(cl.out, "%s %-7s %-22s %s  %s\n", time.UnixMilli(e.Last).UTC().Format("15:04:05"), e.Type, e.Reason, e.Pod, e.Message)
	}
	for _, n := range v.Notes {
		fmt.Fprintln(os.Stderr, "note:", n)
	}
	return nil
}

// splitDashes splits args at the first "--": what is after is the command.
func splitDashes(args []string) (flags, command []string) {
	for i, a := range args {
		if a == "--" {
			return args[:i], args[i+1:]
		}
	}
	return args, nil
}

// sessionOut is the server's answer to opening a session.
type sessionOut = api.SessionOut

func (cl *client) openSession(base string, body map[string]any) (*sessionOut, error) {
	var out sessionOut
	if err := cl.call("POST", base+"/access/sessions", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (cl *client) execSession(kind string, args []string) error {
	flagArgs, command := splitDashes(args)
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	pod := fs.String("pod", "", "the pod")
	container := fs.String("container", "", "the container (with --debug: the container to share processes with)")
	readOnly := fs.Bool("read-only", false, "watch only: what you type is not sent")
	reason := fs.String("reason", "", "why; required on a production environment, kept in the audit log")
	debug := fs.String("debug", "", "add a debug container running this image (it must be one the environment allows)")
	pos, err := parseArgs(fs, flagArgs)
	if err != nil {
		return err
	}
	if len(pos) < 2 || *pod == "" {
		return usageErr("say which pod: RUN DEPLOYMENT --pod NAME\n\n%s", podsUsage)
	}
	if *debug != "" {
		kind = "debug"
	}
	base := "/api/v1/runs/" + url.PathEscape(pos[0]) + "/deployments/" + url.PathEscape(pos[1])
	tty := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	body := map[string]any{"kind": kind, "pod": *pod, "container": *container, "command": command, "tty": tty, "read_only": *readOnly, "reason": *reason, "image": *debug}
	if tty {
		if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
			body["cols"], body["rows"] = w, h
		}
	}
	s, err := cl.openSession(base, body)
	if err != nil {
		return err
	}
	if s.Recorded {
		fmt.Fprintln(os.Stderr, "this session is recorded; it ends after", time.Until(time.UnixMilli(s.ExpiresAt)).Round(time.Minute))
	}
	if s.ReadOnly {
		fmt.Fprintln(os.Stderr, "read-only: what you type is not sent")
	}
	return cl.runShell(s, tty)
}

func (cl *client) runShell(s *sessionOut, tty bool) error {
	if tty {
		if old, err := term.MakeRaw(int(os.Stdin.Fd())); err == nil {
			defer func() { _ = term.Restore(int(os.Stdin.Fd()), old) }()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer func() { _ = cl.call("DELETE", "/api/v1/access/sessions/"+s.ID, nil, nil) }()
	input := "/api/v1/access/sessions/" + s.ID + "/input"
	send := func(f inspect.InFrame) { _ = cl.call("POST", input, f, nil) }
	go func() { // what is typed
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				send(inspect.InFrame{I: base64.StdEncoding.EncodeToString(buf[:n])})
			}
			if err != nil || ctx.Err() != nil {
				return
			}
		}
	}()
	if tty {
		winch := make(chan os.Signal, 1)
		signal.Notify(winch, syscall.SIGWINCH)
		defer signal.Stop(winch)
		go func() {
			for range winch {
				if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
					send(inspect.InFrame{R: []uint16{uint16(w), uint16(h)}})
				}
			}
		}()
	}
	exit := -1
	err := cl.streamSession(ctx, s.ID, func(f inspect.OutFrame) {
		switch {
		case f.O != "":
			if b, err := base64.StdEncoding.DecodeString(f.O); err == nil {
				_, _ = os.Stdout.Write(b)
			}
		case f.E != "":
			fmt.Fprintf(os.Stderr, "\r\n%s\r\n", f.E)
		case f.C != "":
			fmt.Fprintf(os.Stderr, "debug container %s added to the pod\r\n", f.C)
		case f.X != nil:
			exit = *f.X
		}
	})
	if err != nil {
		return err
	}
	if exit > 0 {
		return cliErr{exit, ""}
	}
	return nil
}

// streamSession reads a session's server-sent events until it ends.
func (cl *client) streamSession(ctx context.Context, id string, on func(inspect.OutFrame)) error {
	req, err := http.NewRequestWithContext(ctx, "GET", cl.c.Server+"/api/v1/access/sessions/"+id+"/stream", nil) //nolint:gosec // G704: the user's own configured server
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cl.c.Token)
	req.Header.Set("User-Agent", "launchway-cli/"+version)
	resp, err := (&http.Client{}).Do(req) //nolint:gosec // G704: the user's own configured server
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return apiErr("%s: %s", resp.Status, e.Error)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	event := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data := strings.TrimPrefix(line, "data: ")
			if event == "frame" {
				var f inspect.OutFrame
				if json.Unmarshal([]byte(data), &f) == nil {
					on(f)
				}
			} else if event == "end" {
				var e struct{ State, Error string }
				_ = json.Unmarshal([]byte(data), &e)
				if e.Error != "" && e.State != "done" {
					fmt.Fprintf(os.Stderr, "\r\nthe session ended: %s\r\n", e.Error)
				}
				return nil
			}
		}
	}
	return sc.Err()
}

// parsePortSpec reads [LOCAL:]PORT.
func parsePortSpec(s string) (local, remote int, err error) {
	parts := strings.Split(s, ":")
	var nums []int
	for _, p := range parts {
		var n int
		if _, e := fmt.Sscanf(p, "%d", &n); e != nil || n < 1 || n > 65535 || fmt.Sprint(n) != p {
			return 0, 0, fmt.Errorf("%q is not a port", p)
		}
		nums = append(nums, n)
	}
	switch len(nums) {
	case 1:
		return nums[0], nums[0], nil
	case 2:
		return nums[0], nums[1], nil
	}
	return 0, 0, fmt.Errorf("write the ports as [LOCAL:]PORT, not %q", s)
}

func (cl *client) portForward(args []string) error {
	fs := flag.NewFlagSet("port-forward", flag.ContinueOnError)
	pod := fs.String("pod", "", "the pod")
	reason := fs.String("reason", "", "why; required on a production environment, kept in the audit log")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 3 || *pod == "" {
		return usageErr("say RUN DEPLOYMENT --pod NAME [LOCAL:]PORT\n\n%s", podsUsage)
	}
	local, remote, err := parsePortSpec(pos[2])
	if err != nil {
		return usageErr("%v", err)
	}
	base := "/api/v1/runs/" + url.PathEscape(pos[0]) + "/deployments/" + url.PathEscape(pos[1])
	s, err := cl.openSession(base, map[string]any{"kind": "forward", "pod": *pod, "port": remote, "mode": "tcp", "reason": *reason})
	if err != nil {
		return err
	}
	defer func() { _ = cl.call("DELETE", "/api/v1/access/sessions/"+s.ID, nil, nil) }()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", local))
	if err != nil {
		return fmt.Errorf("listening on 127.0.0.1:%d: %w", local, err)
	}
	defer ln.Close()
	fmt.Fprintf(cl.out, "Forwarding 127.0.0.1:%d to port %d of pod %s until %s (Ctrl-C ends it)\n", local, remote, *pod, time.UnixMilli(s.ExpiresAt).Format("15:04"))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() { <-ctx.Done(); _ = ln.Close() }()
	return cl.serveForward(ctx, cancel, s.ID, ln)
}

// serveForward gives each local connection a number, carries its bytes
// both ways over the one session, and ends when the session does.
func (cl *client) serveForward(ctx context.Context, cancel context.CancelFunc, sid string, ln net.Listener) error {
	var mu sync.Mutex
	conns := map[int]net.Conn{}
	input := "/api/v1/access/sessions/" + sid + "/input"
	go func() {
		_ = cl.streamSession(ctx, sid, func(f inspect.OutFrame) {
			if f.E != "" {
				fmt.Fprintln(os.Stderr, "launchway:", f.E)
			}
			mu.Lock()
			c := conns[f.N]
			mu.Unlock()
			if c == nil {
				return
			}
			if f.O != "" {
				if b, err := base64.StdEncoding.DecodeString(f.O); err == nil {
					_, _ = c.Write(b)
				}
			}
			if f.Fin {
				_ = c.Close()
			}
		})
		cancel() // the session ended
		_ = ln.Close()
	}()
	for n := 1; ; n++ {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		mu.Lock()
		conns[n] = c
		mu.Unlock()
		go func(n int, c net.Conn) {
			defer func() {
				mu.Lock()
				delete(conns, n)
				mu.Unlock()
				_ = c.Close()
				_ = cl.call("POST", input, inspect.InFrame{N: n, Fin: true}, nil)
			}()
			buf := make([]byte, 32<<10)
			for {
				k, err := c.Read(buf)
				if k > 0 {
					if cl.call("POST", input, inspect.InFrame{N: n, I: base64.StdEncoding.EncodeToString(buf[:k])}, nil) != nil {
						return
					}
				}
				if err != nil {
					return
				}
			}
		}(n, c)
	}
}
