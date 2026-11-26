// Command upstreamfixtures regenerates golden fixtures from the pinned
// upstream Traccar test classes (differential harness, TC-04-010).
//
//	go run ./internal/protocol/protocoltest/cmd/upstreamfixtures \
//	  -upstream ~/.cache/trackcore-upstream/traccar \
//	  -protocol gt06 \
//	  -class Gt06ProtocolDecoderTest,Gt06FrameDecoderTest,Gt06ProtocolEncoderTest \
//	  -out tests/fixtures/protocols/gt06
//
// With -check the tool exits 1 when committed fixtures differ from a fresh
// extraction (CI drift gate). Warnings list upstream statements that could
// not be translated; they must be reviewed and recorded in the adapter
// manifest notes or as hand-written fixtures.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"trackcore/internal/protocol/protocoltest/upstream"
)

func main() {
	root := flag.String("upstream", os.Getenv(upstream.EnvUpstreamDir), "pinned traccar checkout")
	classes := flag.String("class", "", "comma-separated upstream test class names")
	proto := flag.String("protocol", "", "TrackCore protocol id")
	transport := flag.String("transport", "tcp", "default transport")
	out := flag.String("out", "", "fixture directory")
	check := flag.Bool("check", false, "verify instead of writing")
	flag.Parse()
	if *root == "" || *classes == "" || *proto == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	failed := false
	for _, c := range strings.Split(*classes, ",") {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		o := upstream.Options{Root: *root, TestClass: c, Protocol: *proto, Transport: *transport}
		if *check {
			drift, err := upstream.Diff(o, *out)
			if err != nil {
				fmt.Fprintln(os.Stderr, c+":", err)
				os.Exit(1)
			}
			for _, d := range drift {
				fmt.Fprintln(os.Stderr, "drift:", d)
				failed = true
			}
			continue
		}
		names, warns, err := upstream.Write(o, *out)
		if err != nil {
			fmt.Fprintln(os.Stderr, c+":", err)
			os.Exit(1)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Println("wrote", n)
		}
		for _, w := range warns {
			fmt.Fprintln(os.Stderr, "warning:", c, w)
		}
	}
	if failed {
		os.Exit(1)
	}
}
