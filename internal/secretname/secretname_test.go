package secretname_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/internal/secretname"
)

func TestIsKey(t *testing.T) {
	t.Parallel()

	for key, want := range map[string]bool{
		"db.password":              true,
		"db.passwd":                true,
		"db.pwd":                   true,
		"db.pass":                  true,
		"DB.Passwd":                true,
		"ssh.passphrase":           true,
		"aws.secret_access_key":    true,
		"aws.access_key":           true,
		"tls.private_key":          true,
		"tls.private-key":          true,
		"service.apikey":           true,
		"service.api-key":          true,
		"service.apiToken":         true,
		"vault.credentials":        true,
		"anthropic.api.key":        true,
		"github.auth":              true,
		"http.authorization":       true,
		"http.auth_origin":         true,
		"x.token.y":                true,
		"github_token.laptop":      true,
		"tokens.laptop":            true,
		"bitbucket.app_password.x": true,

		"":                           false,
		"log.level":                  false,
		"usage.token_count":          false,
		"usage.secret_token_count":   false,
		"chat.max_tokens":            false,
		"chat.max_output_tokens":     false,
		"chat.token_limit":           false,
		"max_tokens.chat":            false,
		"book.author":                false,
		"revocation.authority":       false,
		"github.auth.env":            false,
		"github.auth.keychain":       false,
		"bitbucket.app_password.env": false,
		"x.token.keychain":           false,
		"github.auth.client_id":      false,
		"gitlab.ssh.key.type":        false,
		"update.key_source":          false,
		"signing.key_id":             false,
		"aws.access_key_id":          false,
		"tls.private_key_path":       false,
		"compass.bearing":            false,
		"plugins.token-tool.colour":  false,
	} {
		assert.Equal(t, want, secretname.IsKey(key), key)
	}
}

func TestInValue(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]bool{
		"Bearer hunter22":                true,
		"bearer  hunter22":               true,
		`"Bearer hunter22"`:              true,
		"{token: hunter22}":              true,
		"{user: matt, passwd: hunter22}": true,
		"{'api-key': 'hunter22'}":        true,
		"token: [hunter22]":              true,
		"host=db password=hunter22":      true,
		"Authorization: hunter22":        true,
		"a:token:hunter22":               true,

		"":                             false,
		"info":                         false,
		"bearer":                       false,
		"{token_count: 42}":            false,
		"{token.env: GITHUB_TOKEN}":    false,
		"{token: }":                    false,
		"token={{ .Token }}":           false,
		"https://host?token=***":       false,
		"password=<redacted>":          false,
		"secret://team/app":            false,
		"registry.example.org/auth:v1": false,
		"host:8080":                    false,
	} {
		assert.Equal(t, want, secretname.InValue(value), value)
	}
}
