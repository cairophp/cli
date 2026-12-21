package attest

import "github.com/cairophp/cli/internal/release"

// before is each release that was published without attestations and that
// the CLI still takes, with the SHA-256 of the SHA256SUMS it was published
// with: the releases themselves, not a range of versions. A release made
// later under an old number is none of them, and one whose SHA256SUMS was
// replaced does not match. Cairo's older releases cannot read cairo.yml,
// so the CLI takes none of them (lock.Oldest).
var before = map[string]map[string]string{
	release.Runtime: {
		"v0.18.0": "1cfe13870d0b73213d40218d9b58e314f69eb3dbdf8354e80d7e7b768b299cde",
	},
	release.CLI: {
		"v0.1.0": "4e00883de38cb6466cc4971d45bbbbaaaf9e0e4eb5472dc86db7644103f640bd",
		"v0.1.1": "72c7140c18721484f01e677f47c5220d3aa48ded8d7b047a23438d363f3c4028",
	},
}

// beforeImages is the digest of each image of those releases. An image of
// one is pinned, so it is never pushed again under its tag: one pushed
// again is refused.
var beforeImages = map[string]string{
	"ghcr.io/cairophp/cairo:0.18.0-php8.3":              "sha256:c99fe052607212cf7ef162ad458a862ac7c8ea869d49ca3b93515f8a18e42d0e",
	"ghcr.io/cairophp/cairo:0.18.0-php8.3-trixie":       "sha256:1290d234d00f0bb27b713f88833b59c1e40ddd52a7ed4c9b6cd2e3bce9115e6e",
	"ghcr.io/cairophp/cairo:0.18.0-php8.4":              "sha256:237119e38368fea972a4a4d53458999e0b0ad809fca75c4ce14457f2c2f65980",
	"ghcr.io/cairophp/cairo:0.18.0-php8.4-trixie":       "sha256:be1701e4bc05f83e8d392236bd03296ef512a559bd3314ce67a861845e4a521b",
	"ghcr.io/cairophp/cairo:0.18.0-php8.5":              "sha256:3f2326d1a5fc5a3dc0d855b7ddd21ecfacf39f13909412f28bb064fcf6a9e59f",
	"ghcr.io/cairophp/cairo:0.18.0-php8.5-trixie":       "sha256:9bb683018300c0f8de44c7c85463b829a23772684f67fd186fb9e63b01496d06",
	"ghcr.io/cairophp/cairo:0.18.0-php8.6":              "sha256:dd271807fb167fd2c925f0e01875d8f74d6f08e30878d596ff9011169d7176b6",
	"ghcr.io/cairophp/cairo:0.18.0-php8.6-trixie":       "sha256:70842bde1c4ce405a0f1bb79de86eefe6ce4ba34da0ac9198c495e1a09fc98c4",
	"ghcr.io/cairophp/cairo-builder:0.18.0-php8.3":      "sha256:e91f09eada3381305ab7b56393cc07fd0c8afb673f8e767e5799ff5f902d5f85",
	"ghcr.io/cairophp/cairo-builder:0.18.0-php8.3-rust": "sha256:d36810af5935d6206d0a05b535ea1d5088a3d1ed8818d55d55b8a12d956fc9ab",
	"ghcr.io/cairophp/cairo-builder:0.18.0-php8.4":      "sha256:7bfbb44bf72c38bc6f7b7ee635de5fdb49bac4eafdb978bc32d8a548f34311dc",
	"ghcr.io/cairophp/cairo-builder:0.18.0-php8.4-rust": "sha256:ae0dc2665afcf932ddc68530da3edef8ddce24dd0391fbb3c42548a6a98cb875",
	"ghcr.io/cairophp/cairo-builder:0.18.0-php8.5":      "sha256:860ce07a9b473b0d92729d745341ad22750b2cdc95832e832a45bd2e72c0fd05",
	"ghcr.io/cairophp/cairo-builder:0.18.0-php8.5-rust": "sha256:791d4ae4a2385bb8faff9cdfacedb02f25184776165b24adcbdd0720f87ebd11",
	"ghcr.io/cairophp/cairo-builder:0.18.0-php8.6":      "sha256:f9f86a43f9b97e2d11b976fc32f40210d266b40c93d23156282c29575c243a52",
	"ghcr.io/cairophp/cairo-builder:0.18.0-php8.6-rust": "sha256:cb11ff0fc3173516383967bf79260164b5738d0e6d384ea494711dc77624399c",
}

// newestBefore is the newest release of repo that has no attestation.
var newestBefore = map[string]string{release.Runtime: "0.18.0", release.CLI: "0.1.1"}
