// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"bytes"
	"strings"
)

// Section is one section of nitter.example.conf.
type Section struct {
	Name    string
	Doc     string
	Entries []Entry
}

// Entry is one documented key = value line of nitter.example.conf.
type Entry struct {
	Key   string
	Value string
	Doc   string
}

// ExampleSections documents the sections defined by Options.
func ExampleSections() []Section {
	var out []Section
	for _, sd := range sectionDocs {
		s := Section{Name: sd.Name, Doc: sd.Doc}
		for _, o := range Options {
			if o.Section == sd.Name {
				s.Entries = append(s.Entries, Entry{Key: o.Key, Value: o.Literal(), Doc: o.Doc})
			}
		}
		out = append(out, s)
	}
	return out
}

const confHeader = `Copy this file to nitter.conf or set NITTER_CONF_FILE to its path.
Missing or empty keys use the defaults below. Unknown keys are ignored.
Strings can be double-quoted. Booleans accept true/false, yes/no, on/off, y/n or 1/0.

Generated from internal/config/options.go and internal/prefs/prefs.go by make generate.`

// ExampleConf renders nitter.example.conf.
func ExampleConf(sections []Section) []byte {
	var b bytes.Buffer
	comment(&b, confHeader)
	for _, s := range sections {
		b.WriteString("\n[" + s.Name + "]\n")
		comment(&b, s.Doc)
		for _, e := range s.Entries {
			b.WriteString("\n")
			comment(&b, e.Doc)
			b.WriteString(e.Key + " = " + e.Value + "\n")
		}
	}
	return b.Bytes()
}

const envHeader = `Set these variables in the shell, Docker --env-file, Compose env_file or systemd EnvironmentFile. Empty or unset variables use the defaults below.

Generated from internal/config/options.go by make generate.`

// ExampleEnv renders nitter.example.env.
func ExampleEnv() []byte {
	var b bytes.Buffer
	comment(&b, envHeader)
	for _, e := range EnvVars {
		b.WriteString("\n")
		doc := e.Doc
		if e.Secret {
			doc += " Keep this secret out of version control, logs and images."
		}
		comment(&b, doc)
		b.WriteString(e.Name + "=" + e.Default + "\n")
	}
	return b.Bytes()
}

// commentWidth is the widest a wrapped comment line may be, including "# ".
const commentWidth = 72

// comment writes text as # lines, wrapping each line of text at word
// boundaries. A blank line in text becomes a lone #.
func comment(b *bytes.Buffer, text string) {
	for line := range strings.SplitSeq(text, "\n") {
		cur := "#"
		for w := range strings.FieldsSeq(line) {
			if len(cur) > 1 && len(cur)+1+len(w) > commentWidth {
				b.WriteString(cur + "\n")
				cur = "#"
			}
			cur += " " + w
		}
		b.WriteString(cur + "\n")
	}
}
