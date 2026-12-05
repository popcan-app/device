// Command devicectl talks to the Popcan system app's control socket
// (docs/PROTOCOL.md), directly from the device's network namespace
// (-addr @popcan.device, as a sidecar does) or through a forwarded port:
//
//	adb forward tcp:7100 localabstract:popcan.device
//	devicectl hello
//	devicectl screenshot -display 0 -format jpeg -max-side 720 screen.jpg
//	devicectl call ime.commit '{"text":"привет"}'
//	devicectl wait biometric.prompt
//	devicectl events
//	devicectl authenticator passkeys.json
//	devicectl card -uid 08112233 apdus.json
//
//	adb forward tcp:7101 localabstract:popcan.camera.feed
//	devicectl -addr 127.0.0.1:7101 camera -camera front a.jpg b.jpg
//	adb forward tcp:7102 localabstract:popcan.microphone
//	devicectl -addr 127.0.0.1:7102 microphone -tone 440
//
//	adb forward tcp:7103 localabstract:popcan.packages
//	devicectl install game.xapk
//	devicectl uninstall com.example.game
//
//	devicectl -addr @popcan.screen screen -display 0 out.h264
//	devicectl -addr @popcan.files push a.jpg /DCIM/a.jpg
//	devicectl -addr @popcan.logs logs -package com.example.app
//	devicectl -addr @popcan.appdata appdata export com.example.app app.tar
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"time"
)

type message struct {
	ID     *int64          `json:"id,omitempty"`
	OK     *bool           `json:"ok,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
	Event string          `json:"event,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

func main() {
	addr := flag.String("addr", "127.0.0.1:7100", "control socket: host:port, or @name for an abstract socket in this network namespace")
	timeout := flag.Duration("timeout", 30*time.Second, "how long to wait for a reply or an event")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: devicectl [-addr host:port|@abstract] [-timeout d] hello | call <method> [params JSON] | screenshot [-display n] [-format png|jpeg] [-quality q] [-max-side n] <file> | wait <event> | events | authenticator [-deny] <keys.json> | card [-uid hex] [-historical hex] <apdus.json> | camera [-camera c] [-fps n] [-duration d] <image>... | microphone [-tone hz] [-duration d] [-channels n] [file.s16le] | install [-packages host:port] [-splits device|all] [-grant=false] [-replace=false] [-downgrade] [-target user|system] <file>... | uninstall [-keep-data] <package> | screen [-display n] [-max-size n] [-bit-rate n] [-max-fps n] [-duration d] [-keyframe-every d] <out.h264> | pull <path> <file> | push <file> <path> | logs [-package p] [-level l] [-tag t] [-tail n] [-since ms] | appdata export|import [-parts p,...] [-cache] <package> <file.tar> | web pages [-display n] | web html-clean|markdown|text|links|images [-main=false] [-max-bytes n] <page>")
		flag.PrintDefaults()
	}
	flag.Parse()
	if err := run(*addr, *timeout, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "devicectl:", err)
		os.Exit(1)
	}
}

func run(addr string, timeout time.Duration, args []string) error {
	if len(args) == 0 {
		flag.Usage()
		return errors.New("no command")
	}
	switch args[0] {
	case "camera":
		return feedCamera(addr, args[1:])
	case "microphone":
		return feedMicrophone(addr, args[1:])
	case "screen":
		return screen(addr, args[1:])
	case "pull":
		return pull(addr, args[1:])
	case "push":
		return push(addr, args[1:])
	case "logs":
		return logs(addr, args[1:])
	case "appdata":
		return appdata(addr, args[1:])
	}
	var inst installOptions
	var uploads []string
	if args[0] == "install" {
		var err error
		if inst, err = parseInstall(args[1:]); err != nil {
			return err
		}
		if uploads, err = uploadAll(inst, os.Stderr); err != nil {
			return err
		}
	}
	conn, err := dial(addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	in := bufio.NewScanner(conn)
	in.Buffer(make([]byte, 1<<20), 1<<24)
	next := func() (message, error) {
		if timeout > 0 {
			_ = conn.SetReadDeadline(time.Now().Add(timeout))
		}
		if !in.Scan() {
			if in.Err() != nil {
				return message{}, in.Err()
			}
			return message{}, errors.New("connection closed")
		}
		var m message
		err := json.Unmarshal(in.Bytes(), &m)
		return m, err
	}
	hello, err := next()
	if err != nil {
		return fmt.Errorf("hello: %w", err)
	}
	if hello.Event != "hello" {
		return fmt.Errorf("expected hello, got %s", in.Text())
	}
	switch args[0] {
	case "hello":
		fmt.Println(in.Text())
		return nil
	case "screenshot":
		o, err := parseScreenshot(args[1:])
		if err != nil {
			return err
		}
		return screenshot(sender(conn), next, o, os.Stderr)
	case "call":
		if len(args) < 2 {
			return errors.New("call needs a method")
		}
		params := json.RawMessage("{}")
		if len(args) > 2 {
			params = json.RawMessage(args[2])
			if !json.Valid(params) {
				return errors.New("params are not valid JSON")
			}
		}
		req, _ := json.Marshal(map[string]any{"id": 1, "method": args[1], "params": params})
		if _, err := conn.Write(append(req, '\n')); err != nil {
			return err
		}
		for {
			m, err := next()
			if err != nil {
				return err
			}
			if m.ID == nil {
				continue
			}
			fmt.Println(in.Text())
			if m.OK == nil || !*m.OK {
				return errors.New("call failed")
			}
			return nil
		}
	case "wait":
		if len(args) < 2 {
			return errors.New("wait needs an event name")
		}
		for {
			m, err := next()
			if err != nil {
				return err
			}
			if m.Event == args[1] {
				fmt.Println(in.Text())
				return nil
			}
		}
	case "events":
		timeout = 0
		_ = conn.SetReadDeadline(time.Time{})
		for {
			if _, err := next(); err != nil {
				return err
			}
			fmt.Println(in.Text())
		}
	case "authenticator":
		_ = conn.SetReadDeadline(time.Time{})
		timeout = 0
		deny := len(args) > 1 && args[1] == "-deny"
		if deny {
			args = args[1:]
		}
		if len(args) < 2 {
			return errors.New("authenticator needs a key file")
		}
		return authenticate(sender(conn), next, args[1], deny)
	case "card":
		_ = conn.SetReadDeadline(time.Time{})
		timeout = 0
		fs := flag.NewFlagSet("card", flag.ContinueOnError)
		uid := fs.String("uid", "", "UID in hex: 4, 7 or 10 bytes")
		historical := fs.String("historical", "", "ATS historical bytes in hex")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("card needs an APDU script")
		}
		script, err := openCardScript(fs.Arg(0))
		if err != nil {
			return err
		}
		params := map[string]any{}
		if *uid != "" {
			params["uid"] = *uid
		}
		if *historical != "" {
			params["historical"] = *historical
		}
		return emulateCard(sender(conn), next, script, params)
	case "install":
		timeout = max(timeout, installWait)
		return installUploads(sender(conn), next, inst, uploads, os.Stdout, os.Stderr)
	case "web":
		method, params, err := parseWeb(args[1:])
		if err != nil {
			return err
		}
		return webCall(sender(conn), next, method, params, os.Stdout)
	case "uninstall":
		params, err := parseUninstall(args[1:])
		if err != nil {
			return err
		}
		return call(sender(conn), next, "packages.uninstall", params, os.Stdout)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func sender(conn net.Conn) func(method string, params any) error {
	id := int64(0)
	return func(method string, params any) error {
		id++
		req, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		if err != nil {
			return err
		}
		_, err = conn.Write(append(req, '\n'))
		return err
	}
}
