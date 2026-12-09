// Package jsonfile edits a JSON configuration file without reshuffling it.
package jsonfile

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

type member struct {
	key   string
	value jsontext.Value
}

// Object is a JSON object that keeps the order of its members, so editing
// someone's configuration file does not reshuffle it.
type Object []member

func (o *Object) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() != '{' {
		return errors.New("expected a JSON object")
	}
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	*o = nil
	for dec.PeekKind() != '}' {
		token, err := dec.ReadToken()
		if err != nil {
			return err
		}
		key := token.String()
		value, err := dec.ReadValue()
		if err != nil {
			return err
		}
		*o = append(*o, member{key, value.Clone()})
	}
	_, err := dec.ReadToken()
	return err
}

func (o Object) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, m := range o {
		if err := enc.WriteToken(jsontext.String(m.key)); err != nil {
			return err
		}
		if err := enc.WriteValue(m.value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

func (o Object) index(key string) int {
	return slices.IndexFunc(o, func(m member) bool { return m.key == key })
}

// Keys returns the member names in file order.
func (o Object) Keys() []string {
	keys := make([]string, len(o))
	for i, m := range o {
		keys[i] = m.key
	}
	return keys
}

// Set stores value under key, replacing a member of that name.
func (o *Object) Set(key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if i := o.index(key); i >= 0 {
		(*o)[i].value = raw
		return nil
	}
	*o = append(*o, member{key, raw})
	return nil
}

// Del removes the member key, if there is one.
func (o *Object) Del(key string) {
	if i := o.index(key); i >= 0 {
		*o = slices.Delete(*o, i, i+1)
	}
}

// Child decodes the member key of o into T, and returns the zero T when the
// member is missing.
func Child[T any](o Object, key string) (T, error) {
	var v T
	i := o.index(key)
	if i < 0 {
		return v, nil
	}
	if err := json.Unmarshal(o[i].value, &v); err != nil {
		return v, fmt.Errorf("unexpected shape of %q: %w", key, err)
	}
	return v, nil
}

// IgnoreMissing turns the error for a file that does not exist into nil.
func IgnoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Edit rewrites the JSON Object in path through edit, and only when that
// changed something. A file it cannot parse is left untouched.
func Edit(path string, edit func(*Object) error) error {
	before, err := os.ReadFile(path)
	if IgnoreMissing(err) != nil {
		return err
	}
	var settings Object
	if len(bytes.TrimSpace(before)) > 0 {
		if err := json.Unmarshal(before, &settings); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	// Compared without whitespace: a file that is indented another way and
	// needs no change is not ours to reformat.
	was, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	if err := edit(&settings); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if now, err := json.Marshal(settings); err != nil || (len(before) > 0 && bytes.Equal(was, now)) {
		return err
	}
	after, err := json.Marshal(settings, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return replace(path, append(after, '\n'))
}

// replace swaps the content of path in one step, so a crash cannot leave
// half a file. A symlink is followed first and stays a symlink.
func replace(path string, content []byte) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(content)
	if err := errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
