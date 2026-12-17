package docker

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"slices"
)

// recorded holds answers of a real daemon, byte for byte (see
// recorded/README.md). The stand-in daemon writes its answers from
// them, so that what the tests read is what Docker writes, down to a
// key named " Parents".
//
//go:embed recorded/*.json
var recorded embed.FS

// object is a JSON object that keeps its keys in the order they came,
// each value as it was written.
type object []field

type field struct {
	key   string
	value json.RawMessage
}

var errNotObject = errors.New("not a JSON object")

// parseObject reads a JSON object, keeping the order of its keys.
func parseObject(data []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(data))

	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errNotObject
	}

	var out object

	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}

		key, ok := t.(string)
		if !ok {
			return nil, errNotObject
		}

		var value json.RawMessage

		err = dec.Decode(&value)
		if err != nil {
			return nil, err
		}

		out = append(out, field{key: key, value: value})
	}

	if _, err := dec.Token(); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}

	return out, nil
}

// MarshalJSON writes the object with its keys in their order.
func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer

	b.WriteByte('{')

	for i, f := range o {
		if i > 0 {
			b.WriteByte(',')
		}

		key, err := json.Marshal(f.key)
		if err != nil {
			return nil, err
		}

		b.Write(key)
		b.WriteByte(':')
		b.Write(f.value)
	}

	b.WriteByte('}')

	return b.Bytes(), nil
}

// with returns a copy of the object with the values given set at their
// keys, where the object has them; keys it does not have are not added.
func (o object) with(values map[string]any) object {
	out := slices.Clone(o)

	for i, f := range out {
		v, ok := values[f.key]
		if !ok {
			continue
		}

		data, err := json.Marshal(v)
		if err == nil {
			out[i].value = data
		}
	}

	return out
}

// without returns a copy of the object without a key: the daemon leaves
// " Parents" out of a record that is built on none.
func (o object) without(key string) object {
	return slices.DeleteFunc(slices.Clone(o), func(f field) bool { return f.key == key })
}

// keys are the keys of the object, in order.
func (o object) keys() []string {
	out := make([]string, 0, len(o))
	for _, f := range o {
		out = append(out, f.key)
	}

	return out
}

// templates are objects of the recorded answers, one of each kind the
// stand-in writes.
type templates struct {
	image, container, volume, record, inspect, version object
	dfTop                                              object
}

// loadTemplates reads the templates from the recorded answers. They
// are part of the build: an error is a broken build, and the tests
// say so.
func loadTemplates() (templates, error) {
	var t templates

	df, err := readRecorded("system-df.json")
	if err != nil {
		return t, err
	}

	t.dfTop, err = parseObject(df)
	if err != nil {
		return t, err
	}

	for _, want := range []struct {
		list, key string
		into      *object
	}{
		{"Images", keyRepoTags, &t.image}, {keyContainers, keyImageID, &t.container},
		{"Volumes", "UsageData", &t.volume}, {"BuildCache", keyParents, &t.record},
	} {
		*want.into, err = firstWith(t.dfTop, want.list, want.key)
		if err != nil {
			return t, err
		}
	}

	for name, into := range map[string]*object{"image-inspect.json": &t.inspect, "version.json": &t.version} {
		data, err := readRecorded(name)
		if err != nil {
			return t, err
		}

		*into, err = parseObject(data)
		if err != nil {
			return t, err
		}
	}

	return t, nil
}

// firstWith is the first object of a list of an answer that has a key.
func firstWith(answer object, list, key string) (object, error) {
	for _, f := range answer {
		if f.key != list {
			continue
		}

		var items []json.RawMessage

		err := json.Unmarshal(f.value, &items)
		if err != nil {
			return nil, err
		}

		for _, raw := range items {
			o, err := parseObject(raw)
			if err == nil && slices.Contains(o.keys(), key) {
				return o, nil
			}
		}
	}

	return nil, errNotObject
}

func readRecorded(name string) ([]byte, error) {
	return recorded.ReadFile("recorded/" + name)
}
