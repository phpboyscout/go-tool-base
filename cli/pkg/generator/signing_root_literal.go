package generator

import (
	"fmt"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// rootSigningLiteral is what a root's props.SigningConfig literal states. A nil
// field is one the literal leaves out, which is not the same as one set to its
// zero value.
type rootSigningLiteral struct {
	embedsKeys                bool
	requireChecksum           *bool
	requireSignature          *bool
	requireExternalCrosscheck *bool
	keySource                 *string
	externalKeyEmail          *string
}

// readRootSigningLiteral finds the Signing: literal in a root's NewCmdRoot. A
// root that does not parse, or has no such literal, states nothing.
func readRootSigningLiteral(src []byte) rootSigningLiteral {
	f, err := decorator.Parse(src)
	if err != nil {
		return rootSigningLiteral{}
	}

	fn := findFuncDecl(f, "NewCmdRoot")
	if fn == nil {
		return rootSigningLiteral{}
	}

	var (
		lit  rootSigningLiteral
		done bool
	)

	dst.Inspect(fn, func(n dst.Node) bool {
		if done {
			return false
		}

		kv, ok := n.(*dst.KeyValueExpr)
		if !ok {
			return true
		}

		if key, ok := kv.Key.(*dst.Ident); ok && key.Name == "Signing" {
			if comp, ok := kv.Value.(*dst.CompositeLit); ok {
				lit, done = signingLiteralFrom(comp), true
			}
		}

		return !done
	})

	return lit
}

func signingLiteralFrom(comp *dst.CompositeLit) rootSigningLiteral {
	var lit rootSigningLiteral

	for _, elt := range comp.Elts {
		kv, ok := elt.(*dst.KeyValueExpr)
		if !ok {
			continue
		}

		if key, ok := kv.Key.(*dst.Ident); ok {
			setSigningField(&lit, key.Name, kv.Value)
		}
	}

	return lit
}

func setSigningField(l *rootSigningLiteral, field string, value dst.Expr) {
	switch field {
	case "EmbeddedKeys":
		l.embedsKeys = true
	case "RequireChecksum":
		l.requireChecksum = boolPtrFromCall(value)
	case "RequireSignature":
		l.requireSignature = boolPtrFromCall(value)
	case "RequireExternalCrosscheck":
		l.requireExternalCrosscheck = boolPtrFromCall(value)
	case "KeySource":
		if v, ok := stringLitValue(value); ok {
			l.keySource = &v
		}
	case "ExternalKeyEmail":
		if v, ok := stringLitValue(value); ok {
			l.externalKeyEmail = &v
		}
	}
}

func stringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

// applyTo sets every field the literal states on sg, and returns a description
// of each one that changed a value sg already held.
func (l rootSigningLiteral) applyTo(sg *ManifestSigning) []string {
	var changed []string

	setBool := func(name string, from *bool, to *bool) {
		if from == nil {
			return
		}

		if *to != *from {
			changed = append(changed, fmt.Sprintf("%s: %t in the provenance, %t in the root", name, *to, *from))
		}

		*to = *from
	}

	setString := func(name string, from *string, to *string) {
		if from == nil {
			return
		}

		if *to != *from {
			changed = append(changed, fmt.Sprintf("%s: %q in the provenance, %q in the root", name, *to, *from))
		}

		*to = *from
	}

	setBool("require_checksum", l.requireChecksum, &sg.RequireChecksum)
	setBool("require_signature", l.requireSignature, &sg.RequireSignature)
	setBool("require_external_crosscheck", l.requireExternalCrosscheck, &sg.RequireExternalCrosscheck)
	setString("key_source", l.keySource, &sg.KeySource)
	setString("external_key_email", l.externalKeyEmail, &sg.ExternalKeyEmail)

	return changed
}

// normalisedKeySource maps props.KeySourceDefault to empty, so a literal that
// leaves KeySource out and one naming "both" compare equal.
func normalisedKeySource(s string) string {
	if s == props.KeySourceDefault {
		return ""
	}

	return s
}

// weakerThan names each part of sg's posture the literal would not ship: a
// required signature or cross-check it leaves off, or a key source or external
// key email that differs (spec 0225 D4).
func (l rootSigningLiteral) weakerThan(sg ManifestSigning) []string {
	var weaker []string

	if sg.RequireSignature && (l.requireSignature == nil || !*l.requireSignature) {
		weaker = append(weaker, "RequireSignature: props.BoolPtr(true)")
	}

	if sg.RequireExternalCrosscheck && (l.requireExternalCrosscheck == nil || !*l.requireExternalCrosscheck) {
		weaker = append(weaker, "RequireExternalCrosscheck: props.BoolPtr(true)")
	}

	if want := normalisedKeySource(sg.KeySource); normalisedKeySource(stringOrEmpty(l.keySource)) != want {
		if want == "" {
			want = props.KeySourceDefault
		}

		weaker = append(weaker, fmt.Sprintf("KeySource: %q", want))
	}

	if stringOrEmpty(l.externalKeyEmail) != sg.ExternalKeyEmail {
		weaker = append(weaker, fmt.Sprintf("ExternalKeyEmail: %q", sg.ExternalKeyEmail))
	}

	return weaker
}
