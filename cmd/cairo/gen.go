package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/cairophp/cairo/codegen"
)

// genCommand writes PHP message classes, service interfaces and clients
// for .proto files: the runtime's cairo gen, which needs no runtime.
func genCommand(_ context.Context, c *cli, args []string) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	out := fs.String("out", "gen", "output directory")
	var includes multiFlag
	fs.Var(&includes, "I", "import path for .proto imports (repeatable)")
	// Flags may come before and after the files.
	var protos, rest []string
	for _, a := range args {
		if strings.HasSuffix(a, ".proto") && !strings.HasPrefix(a, "-") {
			protos = append(protos, a)
		} else {
			rest = append(rest, a)
		}
	}
	if err := fs.Parse(rest); err != nil {
		return err
	}
	protos = append(protos, fs.Args()...)
	if len(protos) == 0 {
		return errors.New("gen: no .proto files (cairo gen [--out DIR] [-I DIR] FILE.proto...)")
	}
	files, err := codegen.Generate(protos, codegen.Options{ImportPaths: includes})
	if err != nil {
		return err
	}
	if err := codegen.Write(*out, files); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "cairo gen: wrote %d files to %s (require %s/autoload.php)\n", len(files), *out, *out)
	return nil
}
