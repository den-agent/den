// Command conform runs den's conformance cases against a harness that is
// already running, and reports each case that differs from den.
//
//	conform -target http://localhost:8080/invocations -gateway :4000
//
// Start the harness with every setting at its default, MODEL_BASE_URL set
// to the gateway's address followed by /v1, here http://localhost:4000/v1,
// and SKILLS_ORIGINS and ATTACHMENT_ORIGINS to the gateway's origin, here
// http://localhost:4000, which serves the skills' bundles and attachments. A harness that reaches the gateway at
// another address, such as from a container, names it with -gateway-url.
// See package conformance.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"time"

	"github.com/den-agent/harness"
	"github.com/den-agent/harness/conformance"
)

type options struct {
	target, gateway, gatewayURL, only string
	timeout                           time.Duration
}

func main() {
	var o options
	flag.StringVar(&o.target, "target", "http://localhost:8080/invocations", "the harness's invocation URL")
	flag.StringVar(&o.gateway, "gateway", ":4000", "the address the fake model gateway listens on")
	flag.StringVar(&o.gatewayURL, "gateway-url", "", "the gateway's origin as the harness reaches it; default http://localhost:<port of -gateway>")
	flag.StringVar(&o.only, "run", "", "run only the cases whose name matches this regular expression")
	flag.DurationVar(&o.timeout, "timeout", time.Minute, "how long each case may take")
	version := flag.Bool("version", false, "print the harness version these cases are, which every assistant message must name, and exit")
	flag.Parse()
	if *version {
		fmt.Println(harness.Version)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, o)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "conform:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, o options) error {
	match, err := regexp.Compile(o.only)
	if err != nil {
		return fmt.Errorf("-run: %w", err)
	}
	cases, err := conformance.Cases()
	if err != nil {
		return err
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", o.gateway)
	if err != nil {
		return fmt.Errorf("-gateway: %w", err)
	}
	g := &conformance.Gateway{URL: o.gatewayURL}
	if addr, ok := ln.Addr().(*net.TCPAddr); ok && g.URL == "" {
		g.URL = fmt.Sprintf("http://localhost:%d", addr.Port)
	}
	hs := &http.Server{Handler: g.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	defer func() { _ = hs.Close() }()
	fmt.Printf("gateway at %s: the harness's MODEL_BASE_URL is %s/v1, and its SKILLS_ORIGINS and ATTACHMENT_ORIGINS %s\n", ln.Addr(), g.URL, g.URL)

	var failed, ran int
	for i := range cases {
		c := &cases[i]
		if !match.MatchString(c.Name) {
			continue
		}
		ran++
		cctx, cancel := context.WithTimeout(ctx, o.timeout)
		got, err := conformance.Run(cctx, o.target, g, *c)
		cancel()
		if err == nil {
			err = conformance.Check(*c, got)
		} else {
			err = fmt.Errorf("%s: %w", c.Name, err)
		}
		if err != nil {
			failed++
			fmt.Printf("FAIL %s\n%v\n\n", c.Name, err)
			continue
		}
		fmt.Printf("ok   %s\n", c.Name)
	}
	switch {
	case ran == 0:
		return errors.New("no case matches -run")
	case failed > 0:
		return fmt.Errorf("%d of %d cases differ from den", failed, ran)
	}
	fmt.Printf("all %d cases behave as den does at harness %s\n", ran, harness.Version)
	return nil
}
