// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strconv"

	"github.com/tidwall/gjson"
)

// Keep variable order stable for upstream caches. An empty cursor is
// omitted, while a nil cursor is sent as JSON null.
type obj []struct {
	key   string
	value any
}

func (o obj) String() string {
	b := make([]byte, 1, 192)
	b[0] = '{'
	for _, m := range o {
		if m.key == "cursor" && m.value == "" {
			continue
		}
		if len(b) > 1 {
			b = append(b, ',')
		}
		b, _ = jsontext.AppendQuote(b, m.key)
		b = append(b, ':')
		switch v := m.value.(type) {
		case string:
			b, _ = jsontext.AppendQuote(b, v)
		case int:
			b = strconv.AppendInt(b, int64(v), 10)
		case bool:
			b = strconv.AppendBool(b, v)
		default:
			data, err := json.Marshal(v, jsontext.AllowInvalidUTF8(true))
			if err != nil {
				panic(err)
			}
			b = append(b, data...)
		}
	}
	return string(append(b, '}'))
}

// The getters below follow packedjson's: a value of the wrong kind reads as
// the zero value instead of being converted.

func notNull(js gjson.Result) bool { return js.Exists() && js.Type != gjson.Null }

func getStr(js gjson.Result) string {
	if js.Type == gjson.String {
		return js.Str
	}
	return ""
}

func getStrOr(js gjson.Result, def string) string {
	if js.Type == gjson.String {
		return js.Str
	}
	return def
}

func getInt(js gjson.Result) int {
	if js.Type == gjson.Number {
		return int(js.Int())
	}
	return 0
}

func getIntOr(js gjson.Result, def int) int {
	if js.Type == gjson.Number {
		return int(js.Int())
	}
	return def
}

func getFloat(js gjson.Result) float64 {
	if js.Type == gjson.Number {
		return js.Num
	}
	return 0
}

func getBool(js gjson.Result) bool { return js.Type == gjson.True }

// items returns the elements of an array, and nothing for anything else.
func items(js gjson.Result) []gjson.Result {
	if !js.IsArray() {
		return nil
	}
	return js.Array()
}
