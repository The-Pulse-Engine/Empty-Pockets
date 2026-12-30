package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/engine"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/messages"
)

func newEngine() *engine.Engine {
	return &engine.Engine{Handlers: formats.All, Limits: handler.DefaultLimits}
}

// parse reads flags before and after the paths. It returns the exit code when the command must stop.
func parse(fs *flag.FlagSet, args []string, stderr io.Writer) (paths []string, code int, ok bool) {
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: pockets %s [flags] <path>...\n", fs.Name())
		fs.PrintDefaults()
	}
	var rest []string // everything after -- is a path, also when it starts with -
	if i := slices.Index(args, "--"); i >= 0 {
		args, rest = args[:i], args[i+1:]
	}
	for len(args) > 0 {
		if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
			return nil, 0, false
		} else if err != nil {
			return nil, 2, false
		}
		if args = fs.Args(); len(args) > 0 {
			paths, args = append(paths, args[0]), args[1:]
		}
	}
	if paths = append(paths, rest...); len(paths) == 0 {
		fs.Usage()
		return nil, 2, false
	}
	return paths, 0, true
}

func cmdShow(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print a JSON list with one entry for each file")
	paths, code, ok := parse(fs, args, stderr)
	if !ok {
		return code
	}
	t := tally{stderr: stderr, single: len(paths) == 1}
	items := engine.Files(paths, false)
	if *asJSON {
		sep := "["
		engine.Run(ctx, items, newEngine().Show, func(r engine.Report) {
			b, _ := json.Marshal(r) // a report has only text
			fmt.Fprintf(stdout, "%s\n%s", sep, b)
			sep = ","
			t.count(r)
		})
		if sep == "[" {
			fmt.Fprint(stdout, sep)
		}
		fmt.Fprintln(stdout, "\n]")
		return t.end()
	}
	engine.Run(ctx, items, newEngine().Show, func(r engine.Report) {
		if r.Format != "" {
			printReport(stdout, r)
		}
		t.count(r)
	})
	return t.end()
}

func cmdEmpty(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("empty", flag.ContinueOnError)
	e := newEngine()
	fs.BoolVar(&e.InPlace, "in-place", false, "replace the original file")
	accept := fs.Bool("accept-changes", false, "accept the tracked changes in a document")
	reject := fs.Bool("reject-changes", false, "reject the tracked changes in a document")
	paths, code, ok := parse(fs, args, stderr)
	if !ok {
		return code
	}
	switch {
	case *accept && *reject:
		fmt.Fprintln(stderr, "pockets: use --accept-changes or --reject-changes, not both")
		return 2
	case *accept:
		e.Changes = handler.AcceptChanges
	case *reject:
		e.Changes = handler.RejectChanges
	}
	t := tally{stderr: stderr, single: len(paths) == 1}
	engine.Run(ctx, engine.Files(paths, !e.InPlace), e.Empty, func(r engine.Report) {
		if r.Output != "" {
			removed := 0
			for _, f := range r.Findings {
				if f.Action == finding.Remove {
					removed++
				}
			}
			fmt.Fprintf(stdout, "%s -> %s (removed: %d)\n", finding.PrintablePath(r.Path), finding.PrintablePath(r.Output), removed)
			printKept(stdout, r.Findings)
		}
		t.count(r)
	})
	return t.end()
}

// cmdCheck never prints a value, because its output often goes to a public CI log.
func cmdCheck(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	paths, code, ok := parse(flag.NewFlagSet("check", flag.ContinueOnError), args, stderr)
	if !ok {
		return code
	}
	t := tally{stderr: stderr}
	leaks := 0
	engine.Run(ctx, engine.Files(paths, false), newEngine().Show, func(r engine.Report) {
		if finding.Leaks(r.Findings) {
			leaks++
			fmt.Fprintf(stdout, "%s leaks data:\n", finding.PrintablePath(r.Path))
			var seen []string
			for _, f := range r.Findings {
				if f.Action == finding.Remove && !slices.Contains(seen, f.ID) {
					seen = append(seen, f.ID)
					fmt.Fprintf(stdout, "  %s (%s)\n", messages.Text(f.ID), f.ID)
				}
			}
		}
		t.count(r)
	})
	code = t.end()
	if leaks > 0 {
		fmt.Fprintf(stdout, "%d file(s) leak data. Run pockets empty <path> to save a clean copy.\n", leaks)
		return 1
	}
	return code
}

func cmdFormats(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: pockets formats")
		return 2
	}
	for _, h := range formats.All {
		fmt.Fprintln(stdout, h.Name())
	}
	return 0
}

func printReport(w io.Writer, r engine.Report) {
	fmt.Fprintf(w, "%s (%s)\n", finding.PrintablePath(r.Path), r.Format)
	if !finding.Leaks(r.Findings) && r.Err == nil {
		fmt.Fprintln(w, "  Empty Pockets found no hidden data to remove.")
	}
	for _, f := range r.Findings {
		if f.Action != finding.Remove {
			continue
		}
		fmt.Fprintf(w, "  [%s] %s\n", f.Risk, messages.Text(f.ID))
		if f.Value != "" {
			fmt.Fprintf(w, "      %s\n", f.Value)
		}
		fmt.Fprintf(w, "      %s, %s\n", f.ID, finding.Clip(f.Where))
	}
	printKept(w, r.Findings)
}

func printKept(w io.Writer, fs []finding.Finding) {
	for _, f := range fs {
		if f.Action == finding.Keep {
			line := "  [stays] " + messages.Text(f.ID) + " " + f.Reason
			if f.Value != "" {
				line += " (" + f.Value + ")"
			}
			fmt.Fprintln(w, line)
		}
	}
}

// tally prints errors and skipped files, and decides the exit code.
type tally struct {
	stderr                io.Writer
	single                bool // the user named one path, so a skipped file is an error
	files, failed, others int
}

func (t *tally) count(r engine.Report) {
	t.files++
	switch {
	case r.Err != nil:
		t.failed++
		fmt.Fprintf(t.stderr, "pockets: %s: %v\n", finding.PrintablePath(r.Path), r.Err)
	case r.Skipped != "":
		t.others++
		fmt.Fprintf(t.stderr, "pockets: skipped %s: %s\n", finding.PrintablePath(r.Path), r.Skipped)
	}
}

func (t *tally) end() int {
	if t.failed > 0 || t.single && t.files == 1 && t.others == 1 {
		return 1
	}
	return 0
}
