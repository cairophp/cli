package scaffold

import (
	"slices"
	"strings"

	"github.com/cairophp/cairo/phpext"

	"github.com/cairophp/cli/internal/lock"
)

// debianPackages are the libraries an extension is built against in the
// official PHP image (Debian), for those that need any.
var debianPackages = map[string][]string{
	"bz2":       {"libbz2-dev"},
	"gd":        {"libfreetype-dev", "libjpeg62-turbo-dev", "libpng-dev", "libwebp-dev"},
	"gmp":       {"libgmp-dev"},
	"intl":      {"libicu-dev"},
	"ldap":      {"libldap-dev"},
	"pgsql":     {"libpq-dev"},
	"pdo_pgsql": {"libpq-dev"},
	"snmp":      {"libsnmp-dev"},
	"soap":      {"libxml2-dev"},
	"tidy":      {"libtidy-dev"},
	"xsl":       {"libxslt1-dev"},
	"zip":       {"libzip-dev"},
	// PECL's and PIE's
	"amqp":      {"librabbitmq-dev"},
	"event":     {"libevent-dev", "libssl-dev"},
	"grpc":      {"zlib1g-dev"},
	"imagick":   {"libmagickwand-dev"},
	"memcached": {"libmemcached-dev", "libssl-dev", "zlib1g-dev"},
	"mongodb":   {"libssl-dev"},
	"uuid":      {"uuid-dev"},
	"yaml":      {"libyaml-dev"},
}

// configure is what one of PHP's own extensions is configured with in the
// official PHP image; the others have their pin's options.
var configure = map[string][]string{
	"gd": {"--with-freetype", "--with-jpeg", "--with-webp"},
}

// DebianFor is how the Debian image builds the extensions that pins name,
// in their order.
func DebianFor(pins []phpext.Extension, strict bool) *Debian {
	d := &Debian{Strict: strict}
	for _, e := range pins {
		name := strings.ToLower(e.Name)
		d.Install = append(d.Install, name)
		d.Packages = append(d.Packages, debianPackages[name]...)
		options := e.Options
		switch e.Kind() {
		case phpext.PHP:
			options = configure[name]
		case phpext.Path:
			d.Copy = append(d.Copy, e.Path)
		}
		d.Sources = d.Sources || e.Kind() != phpext.PHP
		if len(options) > 0 {
			d.Configure = append(d.Configure, append([]string{name}, options...))
		}
	}
	if d.Sources {
		d.Copy = append([]string{lock.Name}, d.Copy...)
	}
	slices.Sort(d.Packages)
	d.Packages = slices.Compact(d.Packages)
	return d
}
