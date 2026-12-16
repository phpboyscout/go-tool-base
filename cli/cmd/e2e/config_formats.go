package main

// The e2e binary reads TOML so the CLI scenarios can pass a --config file in a
// linked format and be refused one in a format it does not link (spec 0204
// D2).
import _ "gitlab.com/phpboyscout/go-tool-base/pkg/config/formats/toml"
