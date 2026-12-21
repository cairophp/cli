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
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/fulcio/certificate"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/cairophp/cli/internal/release"
)

const (
	// Bundle is the asset of a release whose attestation covers its files.
	Bundle = "attestation.sigstore.json"
	// Require names the setting of what becomes of a download that could
	// not be checked: 1 refuses it whatever its release, 0 takes it.
	Require = "CAIRO_REQUIRE_ATTESTATION"

	issuer    = "https://token.actions.githubusercontent.com"
	maxBundle = 4 << 20
	maxSums   = 1 << 20
)

// Workflows that build what is checked: a release's files, and its images.
const (
	ReleaseWorkflow = "release.yml"
	ImageWorkflow   = "image.yml"
)

var (
	// errNone: the release has no attestation.
	errNone = errors.New("has no attestation")
	// errUnchecked: the check could not be made (GitHub or Sigstore out
	// of reach).
	errUnchecked = errors.New("could not be checked")
	// errRefused: an attestation is there and does not vouch for it.
	errRefused = errors.New("is not vouched for by its release's attestation")
)

// Mode is what becomes of a download that no attestation refuses and none
// vouches for: one that has none, or whose check could not be made.
type Mode int

const (
	// ByRelease refuses it where its release is newer than the last one
	// that was published without attestations, and warns for an older one.
	ByRelease Mode = iota
	// Always refuses it, whatever its release (CAIRO_REQUIRE_ATTESTATION=1).
	Always
	// Never refuses it: a warning (CAIRO_REQUIRE_ATTESTATION=0).
	Never
)

// Checker checks the attestations of what the CLI downloads.
type Checker struct {
	GitHub *release.Client
	Warn   io.Writer
	Mode   Mode
	Cache  string // TUF's cache of Sigstore's roots

	once     sync.Once
	material root.TrustedMaterial
	err      error
}

// New is a checker that warns on w and keeps Sigstore's roots under cache.
func New(gh *release.Client, w io.Writer, cache string) *Checker {
	k := &Checker{GitHub: gh, Warn: w, Cache: cache}
	switch os.Getenv(Require) {
	case "1":
		k.Mode = Always
	case "0":
		k.Mode = Never
	}
	return k
}

// requires says whether a file or image of repo's release tag is refused
// when its attestation could not be checked: every release but those
// published before attestations (before) has one, so one that shows none
// had it taken away, and that is refused as a wrong one is.
func (k *Checker) requires(repo, tag string) bool {
	switch k.Mode {
	case Always:
		return true
	case Never:
		return false
	}
	_, old := before[repo][tag]
	return !old
}

// File checks the file at path, the asset of repo's release tag, and says
// whether it is vouched for: by its release's attestation, or, for a
// release from before attestations, by the SHA256SUMS it was published
// with. A file taken with a warning is not.
func (k *Checker) File(ctx context.Context, repo, tag, asset, path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil {
		return false, err
	}
	what := asset + " of " + repo + " " + tag
	if pin, old := before[repo][tag]; old && k.Mode != Always {
		return k.pinned(ctx, what, repo, tag, asset, pin, h.Sum(nil))
	}
	err = k.check(ctx, repo, tag, ReleaseWorkflow, asset, h.Sum(nil), true)
	return err == nil, k.outcome(what, repo, tag, err)
}

// pinned checks a file of a release from before attestations: the release's
// SHA256SUMS is the one it was published with (pin), and lists sum for the
// asset.
func (k *Checker) pinned(ctx context.Context, what, repo, tag, asset, pin string, sum []byte) (bool, error) {
	b, err := k.GitHub.Small(ctx, repo, tag, release.Sums, maxSums)
	if err != nil {
		return false, k.outcome(what, repo, tag, fmt.Errorf("%w (its %s: %v)", errUnchecked, release.Sums, err))
	}
	if got := sha256.Sum256(b); hex.EncodeToString(got[:]) != pin {
		return false, fmt.Errorf("%s: the %s of %s %s is not the one it was released with: not used", what, release.Sums, repo, tag)
	}
	if !strings.EqualFold(release.ParseSums(b)[asset], hex.EncodeToString(sum)) {
		return false, fmt.Errorf("%s is not the file that the %s of %s %s lists: not used", what, release.Sums, repo, tag)
	}
	return true, nil
}

// Image checks image, named by its digest, of repo's release tag, and says
// whether it is vouched for: by its release's attestation, or, for a
// release from before attestations, by the digest it was published with.
func (k *Checker) Image(ctx context.Context, repo, tag, image string) (bool, error) {
	if _, old := before[repo][tag]; old && k.Mode != Always {
		pinned, err := PinnedImage(repo, tag, image)
		if err == nil && pinned != image && strings.Contains(image, "@") {
			err = fmt.Errorf("%s is not the image %s %s was published with (%s): not used", image, repo, tag, pinned)
		}
		return err == nil, err
	}
	_, digest, ok := strings.Cut(image, "@")
	sum, err := hex.DecodeString(strings.TrimPrefix(digest, "sha256:"))
	if !ok || !strings.HasPrefix(digest, "sha256:") || err != nil || len(sum) != sha256.Size {
		return false, k.outcome(image, repo, tag, fmt.Errorf("%w (cairo.lock names it by its tag, with no digest: remove the lock and run the command again where the registry answers)", errUnchecked))
	}
	err = k.check(ctx, repo, tag, ImageWorkflow, Repository(image), sum, false)
	return err == nil, k.outcome(image, repo, tag, err)
}

// PinnedImage is image of repo's release tag as the CLI runs it: an image
// of a release from before attestations by the digest it was published
// with, which a lock that names it by its tag alone does not say. Such a
// release's image that has no pin is refused; any other image is image.
func PinnedImage(repo, tag, image string) (string, error) {
	if _, old := before[repo][tag]; !old {
		return image, nil
	}
	tagged, _, _ := strings.Cut(image, "@")
	pin, ok := beforeImages[tagged]
	if !ok {
		return "", fmt.Errorf("%s is no image that %s %s was published with: not used", tagged, repo, tag)
	}
	return tagged + "@" + pin, nil
}

// Repository is the name of image without its tag or digest, the name its
// attestation is made for: ghcr.io/cairophp/cairo.
func Repository(image string) string {
	name, _, _ := strings.Cut(image, "@")
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name = name[:i]
	}
	return name
}

// outcome is what the result of a check means for what, of repo's release
// tag: refused where an attestation does not vouch for it, and where none
// could be checked for a release that has them; otherwise a warning.
func (k *Checker) outcome(what, repo, tag string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errRefused):
		return fmt.Errorf("%s %w: not used", what, err)
	case !k.requires(repo, tag):
		fmt.Fprintf(k.Warn, "warning: %s %v: checked by its SHA-256 alone\n", what, err)
		return nil
	case k.Mode == Always:
		return fmt.Errorf("%s %v, and %s=1 refuses it", what, err, Require)
	}
	return fmt.Errorf("%s %v: not used. Every release after %s is attested, and its check needs GitHub and Sigstore once on this machine; %s=0 takes it by its SHA-256 alone",
		what, err, newestBefore[repo], Require)
}

// check finds the attestations of digest, the release's bundle first and
// then GitHub's attestations API, and verifies them: made by the workflow,
// at the commit that the release's tag names, for subject by its name.
func (k *Checker) check(ctx context.Context, repo, tag, workflow, subject string, digest []byte, asset bool) error {
	var bundles [][]byte
	if asset {
		b, err := k.GitHub.Small(ctx, repo, tag, Bundle, maxBundle)
		if err != nil && !errors.Is(err, release.ErrNotFound) {
			return fmt.Errorf("%w (%v)", errUnchecked, err)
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
	commit, err := k.commitOf(ctx, repo, tag)
	if err != nil {
		return fmt.Errorf("%w: the commit of %s (%v)", errUnchecked, tag, err)
	}
	material, err := k.roots(ctx)
	if err != nil {
		return fmt.Errorf("%w: Sigstore's roots (%v)", errUnchecked, err)
	}
	for _, b := range bundles {
		if err = Verify(material, b, Identity(repo, tag, workflow, commit), subject, "sha256", digest); err == nil {
			return nil
		}
	}
	return fmt.Errorf("%w (%v)", errRefused, err)
}

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// commitOf is the commit that repo's tag names, which the release workflow
// ran at: an attestation of another commit is another release's, whatever
// it was made by.
func (k *Checker) commitOf(ctx context.Context, repo, tag string) (string, error) {
	type object struct {
		Object struct {
			SHA  string `json:"sha"`
			Type string `json:"type"`
		} `json:"object"`
	}
	var ref object
	if err := k.GitHub.Get(ctx, "repos/"+repo+"/git/ref/tags/"+url.PathEscape(tag), &ref); err != nil {
		return "", err
	}
	if ref.Object.Type == "tag" { // an annotated tag names its commit
		sha := ref.Object.SHA
		if !commitSHA.MatchString(sha) {
			return "", fmt.Errorf("GitHub names the tag %q", sha)
		}
		ref = object{}
		if err := k.GitHub.Get(ctx, "repos/"+repo+"/git/tags/"+sha, &ref); err != nil {
			return "", err
		}
	}
	if ref.Object.Type != "commit" || !commitSHA.MatchString(ref.Object.SHA) {
		return "", fmt.Errorf("GitHub names a %s %q, not a commit", ref.Object.Type, ref.Object.SHA)
	}
	return ref.Object.SHA, nil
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
		return nil, fmt.Errorf("%w (%v)", errUnchecked, err)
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
		ctx, cancel := context.WithTimeout(ctx, release.CallTimeout)
		defer cancel()
		opts := tuf.DefaultOptions().WithContext(ctx)
		if k.Cache != "" {
			opts = opts.WithCachePath(k.Cache)
		}
		k.material, k.err = root.FetchTrustedRootWithOptions(opts)
	})
	return k.material, k.err
}

// Identity is the certificate of repo's workflow for the release tag: run
// by the tag's push (release.yml), or called by that run or run by hand
// from the tag (image.yml), at commit, which is the one the tag names.
// Without the commit, an older release's file and attestation would pass
// for a newer one's.
func Identity(repo, tag, workflow, commit string) verify.CertificateIdentity {
	return identity(repo, workflow, "refs/tags/"+tag, commit)
}

// identity is the certificate of repo's workflow run at ref and commit.
func identity(repo, workflow, ref, commit string) verify.CertificateIdentity {
	pattern := "^https://github\\.com/" + regexp.QuoteMeta(repo) + "/\\.github/workflows/" + regexp.QuoteMeta(workflow) +
		"@" + regexp.QuoteMeta(ref) + "$"
	san, err := verify.NewSANMatcher("", pattern)
	if err != nil {
		panic(err) // the pattern is ours
	}
	by, err := verify.NewIssuerMatcher(issuer, "")
	if err != nil {
		panic(err)
	}
	if commit == "" {
		commit = "no commit" // an empty one would not be compared
	}
	id, err := verify.NewCertificateIdentity(san, by, certificate.Extensions{SourceRepositoryDigest: commit})
	if err != nil {
		panic(err)
	}
	return id
}

// Verify says whether the bundle b vouches for the digest as the subject
// named name, signed by id, with a certificate of Fulcio's, an entry in
// Rekor and a timestamp. One attestation covers every file of a release
// run: the name is what makes it this file's and not another's of it.
func Verify(material root.TrustedMaterial, b []byte, id verify.CertificateIdentity, name, alg string, digest []byte) error {
	var sb bundle.Bundle
	if err := sb.UnmarshalJSON(b); err != nil {
		return fmt.Errorf("a bundle that is none: %w", err)
	}
	v, err := verify.NewVerifier(material,
		verify.WithSignedCertificateTimestamps(1), verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1))
	if err != nil {
		return err
	}
	result, err := v.Verify(&sb, verify.NewPolicy(verify.WithArtifactDigest(alg, digest), verify.WithCertificateIdentity(id)))
	if err != nil {
		return err
	}
	want := hex.EncodeToString(digest)
	for _, s := range result.Statement.GetSubject() {
		if s.GetName() == name && strings.EqualFold(s.GetDigest()[alg], want) {
			return nil
		}
	}
	return fmt.Errorf("the attestation is not for %s", name)
}
