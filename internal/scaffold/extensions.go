package scaffold

import (
	"slices"
	"strings"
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
	// PECL's
	"amqp":      {"librabbitmq-dev"},
	"event":     {"libevent-dev", "libssl-dev"},
	"grpc":      {"zlib1g-dev"},
	"imagick":   {"libmagickwand-dev"},
	"memcached": {"libmemcached-dev", "libssl-dev", "zlib1g-dev"},
	"mongodb":   {"libssl-dev"},
	"uuid":      {"uuid-dev"},
	"yaml":      {"libyaml-dev"},
}

// configure is what an extension needs docker-php-ext-configure for.
var configure = map[string]string{
	"gd": "gd --with-freetype --with-jpeg --with-webp",
}

// packagesOf are the Debian packages and the configure lines that
// extensions and PECL packages need, sorted and each once.
func packagesOf(exts, pecl []string) (pkgs, conf []string) {
	for _, e := range exts {
		pkgs = append(pkgs, debianPackages[e]...)
		if c, ok := configure[e]; ok {
			conf = append(conf, c)
		}
	}
	for _, p := range pecl {
		name, _, _ := strings.Cut(p, "-")
		pkgs = append(pkgs, debianPackages[name]...)
	}
	slices.Sort(pkgs)
	return slices.Compact(pkgs), conf
}
