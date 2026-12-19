package extpin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/cairophp/cairo/phpext"
)

// release is a version of a PIE package as Packagist has it: what the
// package says of itself (its type, the PHP it needs, its php-ext), and
// where its source is.
type release struct {
	phpext.Meta
	Version string `json:"version"` // the tag: 6.3.0, v5.1.28
	Dist    ref    `json:"dist"`    // Composer's archive of the commit
	Source  ref    `json:"source"`  // the repository and the commit
}

type ref struct {
	URL       string `json:"url"`
	Reference string `json:"reference"`
}

// packagist reads the versions of pkg from Packagist's metadata (its p2
// file: tagged versions only, no branch), newest first as Packagist lists
// them.
func (r *Resolver) packagist(ctx context.Context, pkg string) ([]release, error) {
	var body struct {
		Packages map[string][]map[string]json.RawMessage `json:"packages"`
		Minified string                                  `json:"minified"`
	}
	err := get(ctx, r.meta, "https://repo.packagist.org/p2/"+pkg+".json", 32<<20, func(b io.Reader) error {
		return json.NewDecoder(b).Decode(&body)
	})
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("Packagist has no package %s", pkg)
	}
	if err != nil {
		return nil, fmt.Errorf("Packagist's metadata of %s: %w", pkg, err)
	}
	entries := body.Packages[pkg]
	if body.Minified == "composer/2.0" {
		entries = expand(entries)
	}
	out := make([]release, 0, len(entries))
	for _, e := range entries {
		data, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		var rel release
		if err := json.Unmarshal(data, &rel); err != nil {
			return nil, fmt.Errorf("Packagist's metadata of %s: %w", pkg, err)
		}
		if rel.Name == "" {
			rel.Name = pkg
		}
		out = append(out, rel)
	}
	return out, nil
}

// expand undoes Composer 2's minifying: each version lists only the keys
// that differ from the version before it, and "__unset" for one it lacks.
func expand(list []map[string]json.RawMessage) []map[string]json.RawMessage {
	out := make([]map[string]json.RawMessage, 0, len(list))
	prev := map[string]json.RawMessage{}
	for _, entry := range list {
		cur := make(map[string]json.RawMessage, len(prev)+len(entry))
		for k, v := range prev {
			cur[k] = v
		}
		for k, v := range entry {
			if string(v) == `"__unset"` {
				delete(cur, k)
			} else {
				cur[k] = v
			}
		}
		out = append(out, cur)
		prev = cur
	}
	return out
}
