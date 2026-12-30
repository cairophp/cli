package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/semver"
)

// runSince is the first release whose runtime has `cairo run`.
const runSince = "v0.21"

// hasRun says whether the runtime of the release tag has `cairo run`.
func hasRun(tag string) bool {
	return semver.Compare(semver.MajorMinor(tag), runSince) >= 0
}

// startCommand is the command that serves an app on the release tag:
// `cairo run`, or `cairo serve` on a release from before it.
func startCommand(tag string) string {
	if hasRun(tag) {
		return "cairo run"
	}
	return "cairo serve"
}

// hasCommand refuses a runtime from before the command name, which would
// print its usage.
func hasCommand(name, tag string) error {
	if name != "run" || hasRun(tag) {
		return nil
	}
	return fmt.Errorf("cairo run needs Cairo %s or later, and this is %s: cairo upgrade moves the app to the newest, and cairo serve and cairo php work with this one",
		strings.TrimPrefix(runSince, "v"), strings.TrimPrefix(tag, "v"))
}

// serves says whether `cairo run` with args is the app's server, which in
// Docker has the container's name and the ports of cairo.yml: what it runs
// is a folder, cairo.yml's entry, not named, or a file for --mode classic,
// which serves it to each request. Any other file is a script, which can run
// beside the server.
func (p *project) serves(args []string) bool {
	classic := false
	for i, arg := range args {
		if phpOption(arg) {
			return false
		}
		before := ""
		if i > 0 && strings.HasPrefix(args[i-1], "-") {
			before = strings.TrimLeft(args[i-1], "-")
		}
		classic = classic || before == "mode" && arg == "classic" || strings.TrimLeft(arg, "-") == "mode=classic"
		if strings.HasPrefix(arg, "-") || before == "mode" || slices.Contains(withPath, before) {
			continue
		}
		info, err := os.Stat(arg)
		if err != nil {
			continue // the value of a flag, or a file the runtime will say is not there
		}
		entry, err := os.Stat(cmp.Or(p.file.App.Entry, filepath.Join(p.dir, "server.php")))
		return classic || info.IsDir() || err == nil && os.SameFile(info, entry)
	}
	return true
}

// phpOption says whether arg is an option of PHP's that serves nothing: a
// line of code, the modules, a script on standard input (-r, -m, --ri, -).
// PHP's -d stands before a file.
func phpOption(arg string) bool {
	return arg == "-" || arg == "--" || arg == "--ini" || arg == "--ri" || len(arg) == 2 && arg[0] == '-' && arg != "-d"
}

// withPath are the flags of `cairo run` whose value is a path.
var withPath = []string{"config", "php-ini", "watch-path", "admin-socket"}
