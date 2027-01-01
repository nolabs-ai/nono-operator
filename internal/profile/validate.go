// Package profile validates submitted JSON against the nono runtime's schema.
package profile

import (
	_ "embed"
	"errors"
	"regexp"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Exported verbatim with "nono profile schema" from nono v0.84.0 (Apache-2.0).
//
//go:embed nono-profile.schema.json
var schemaJSON string

var schema = compile()

func compile() *jsonschema.Schema {
	const uri = "https://nono.sh/schemas/nono-profile.schema.json"
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(schemaJSON))
	if err != nil {
		panic(err)
	}
	c := jsonschema.NewCompiler()
	// Translate the schema's ECMAScript NUL escape to Go's RE2 spelling.
	c.UseRegexpEngine(func(pattern string) (jsonschema.Regexp, error) {
		return regexp.Compile(strings.ReplaceAll(pattern, `\u0000`, `\x00`))
	})
	if err := c.AddResource(uri, doc); err != nil {
		panic(err)
	}
	return c.MustCompile(uri)
}

func Validate(raw string) error {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(raw))
	if err != nil {
		return errors.New("profile must be a single JSON object")
	}
	if err := schema.Validate(doc); err != nil {
		// Do not copy profile contents into status, logs or events.
		return errors.New("profile does not match the nono v0.84.0 schema. Check it with nono profile validate")
	}
	return nil
}
