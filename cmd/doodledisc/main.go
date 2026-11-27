// Command doodledisc generates 3D-printable drawing template discs.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/server"
)

const usage = `usage:
  doodledisc serve [-addr 127.0.0.1:8080] [-defaults params.json]
  doodledisc params [-defaults params.json]    print the effective parameters
`

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], os.Stdout); err != nil {
		log.Fatal("doodledisc: ", err)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("missing command\n" + usage)
	}
	cmd := args[0]
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	addr := flags.String("addr", "127.0.0.1:8080", "listen address")
	file := flags.String("defaults", "", "JSON file overriding the built-in parameters")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	params := project.Defaults()
	if *file != "" {
		data, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		if params, err = project.Overlay(params, data); err != nil {
			return err
		}
	}
	if err := params.Validate(); err != nil {
		return err
	}
	switch cmd {
	case "params":
		return writeParams(out, params)
	case "serve":
		log.SetFlags(log.Ltime)
		listener, err := net.Listen("tcp", *addr)
		if err != nil {
			return err
		}
		tcp, ok := listener.Addr().(*net.TCPAddr)
		loopback := ok && tcp.IP.IsLoopback()
		if !loopback {
			log.Printf("warning: listening on a non-loopback address; there is no authentication")
		}
		log.Printf("listening on http://%s", listener.Addr())
		srv := &http.Server{Handler: server.New(params, loopback), ReadHeaderTimeout: 10 * time.Second}
		return srv.Serve(listener)
	}
	return fmt.Errorf("unknown command %q\n%s", cmd, usage)
}
