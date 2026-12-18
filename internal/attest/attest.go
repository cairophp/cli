// Package attest checks that a file or an image of a release was built by
// the release workflow of its repository: GitHub's build provenance
// attestation, a Sigstore bundle, verified against Sigstore's public-good
// roots, which TUF keeps current.
package attest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/cairophp/cli/internal/release"
)

const (
	// Bundle is the asset of a release whose attestation covers its files.
	Bundle = "attestation.sigstore.json"
	// Require names the setting that refuses what could not be checked.
	Require = "CAIRO_REQUIRE_ATTESTATION"

	issuer    = "https://token.actions.githubusercontent.com"
	maxBundle = 4 << 20
)

// Workflows that build what is checked: a release's files, and its images.
const (
	ReleaseWorkflow = "release.yml"
	ImageWorkflow   = "image.yml"
)

var (
	// errNone: the release has no attestation (it is from before them).
	errNone = errors.New("has no attestation")
	// errRefused: an attestation is there and does not vouch for it.
	errRefused = errors.New("is not vouched for by its release's attestation")
)

// Checker checks the attestations of what the CLI downloads.
type Checker struct {
	GitHub   *release.Client
	Warn     io.Writer
	Required bool   // CAIRO_REQUIRE_ATTESTATION=1: what is not checked is refused
	Cache    string // TUF's cache of Sigstore's roots

	once     sync.Once
	material root.TrustedMaterial
	err      error
}

// New is a checker that warns on w and keeps Sigstore's roots under cache.
func New(gh *release.Client, w io.Writer, cache string) *Checker {
	return &Checker{GitHub: gh, Warn: w, Cache: cache, Required: os.Getenv(Require) == "1"}
}

// File checks the file at path, the asset of repo's release tag.
func (k *Checker) File(ctx context.Context, repo, tag, asset, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil {
		return err
	}
	return k.outcome(asset+" of "+repo+" "+tag, k.check(ctx, repo, tag, ReleaseWorkflow, h.Sum(nil), true))
}

// Image checks image, named by its digest, of repo's release tag.
func (k *Checker) Image(ctx context.Context, repo, tag, image string) error {
	_, digest, ok := strings.Cut(image, "@sha256:")
	sum, err := hex.DecodeString(digest)
	if !ok || err != nil || len(sum) != sha256.Size {
		return k.outcome(image, fmt.Errorf("%w (it is not named by its digest)", errNone))
	}
	return k.outcome(image, k.check(ctx, repo, tag, ImageWorkflow, sum, false))
}

// outcome is what the result of a check means for what: refused, or
// accepted with a warning where it could not be made, unless Required.
func (k *Checker) outcome(what string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errRefused):
		return fmt.Errorf("%s %w: not used", what, err)
	case k.Required:
		return fmt.Errorf("%s %v, and %s=1 refuses it", what, err, Require)
	}
	fmt.Fprintf(k.Warn, "warning: %s %v: checked by its SHA-256 alone\n", what, err)
	return nil
}

// check finds the attestations of digest, the release's bundle first and
// then GitHub's attestations API, and verifies them.
func (k *Checker) check(ctx context.Context, repo, tag, workflow string, digest []byte, asset bool) error {
	var bundles [][]byte
	if asset {
		b, err := k.GitHub.Small(ctx, repo, tag, Bundle, maxBundle)
		if err != nil && !errors.Is(err, release.ErrNotFound) {
			return fmt.Errorf("could not be checked (%v)", err)
		}
		if b != nil {
			bundles = append(bundles, b)
		}
	}
	if len(bundles) == 0 {
		var err error
		if bundles, err = k.fromAPI(ctx, repo, digest); err != nil {
			return err
		}
	}
	if len(bundles) == 0 {
		return errNone
	}
	material, err := k.roots(ctx)
	if err != nil {
		return fmt.Errorf("could not be checked: Sigstore's roots (%v)", err)
	}
	for _, b := range bundles {
		if err = Verify(material, b, Identity(repo, tag, workflow), "sha256", digest); err == nil {
			return nil
		}
	}
	return fmt.Errorf("%w (%v)", errRefused, err)
}

// fromAPI asks GitHub's attestations API for the bundles of digest.
func (k *Checker) fromAPI(ctx context.Context, repo string, digest []byte) ([][]byte, error) {
	var answer struct {
		Attestations []struct {
			Bundle json.RawMessage `json:"bundle"`
		} `json:"attestations"`
	}
	err := k.GitHub.Get(ctx, "repos/"+repo+"/attestations/sha256:"+hex.EncodeToString(digest), &answer)
	if errors.Is(err, release.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not be checked (%v)", err)
	}
	var out [][]byte
	for _, a := range answer.Attestations {
		out = append(out, a.Bundle)
	}
	return out, nil
}

// roots are Sigstore's public-good roots, from TUF once a process.
func (k *Checker) roots(ctx context.Context) (root.TrustedMaterial, error) {
	k.once.Do(func() {
		if k.material != nil {
			return
		}
		opts := tuf.DefaultOptions().WithContext(ctx)
		if k.Cache != "" {
			opts = opts.WithCachePath(k.Cache)
		}
		k.material, k.err = root.FetchTrustedRootWithOptions(opts)
	})
	return k.material, k.err
}

// Identity is the certificate of repo's workflow at tag: run by the tag's
// push, or by hand on main (where a release can be made from).
func Identity(repo, tag, workflow string) verify.CertificateIdentity {
	san := "^https://github\\.com/" + regexp.QuoteMeta(repo) + "/\\.github/workflows/" + regexp.QuoteMeta(workflow) +
		"@refs/(tags/" + regexp.QuoteMeta(tag) + "|heads/main)$"
	id, err := verify.NewShortCertificateIdentity(issuer, "", "", san)
	if err != nil {
		panic(err) // the pattern is ours
	}
	return id
}

// Verify says whether the bundle b vouches for the digest, signed by id,
// with a certificate of Fulcio's, an entry in Rekor and a timestamp.
func Verify(material root.TrustedMaterial, b []byte, id verify.CertificateIdentity, alg string, digest []byte) error {
	var sb bundle.Bundle
	if err := sb.UnmarshalJSON(b); err != nil {
		return fmt.Errorf("a bundle that is none: %w", err)
	}
	v, err := verify.NewVerifier(material,
		verify.WithSignedCertificateTimestamps(1), verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1))
	if err != nil {
		return err
	}
	_, err = v.Verify(&sb, verify.NewPolicy(verify.WithArtifactDigest(alg, digest), verify.WithCertificateIdentity(id)))
	return err
}
