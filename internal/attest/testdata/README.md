Recorded from sigstore-go v1.4.2's test data (Apache-2.0,
github.com/sigstore/sigstore-go, `pkg/testing/data`), so the tests need no
network:

- `provenance.sigstore.json`: the build provenance attestation of
  sigstore-js 2.0.0's npm package, made by sigstore/sigstore-js's
  `release.yml` on main and signed with Sigstore's public-good instance.
- `trusted-root.json`: that instance's trusted root.
