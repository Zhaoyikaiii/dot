// Package jsonmerge renders shared JSONC settings and removes local-only values.
package jsonmerge

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/tidwall/jsonc"
)

type object = map[string]any

func parse(data []byte) (object, error) {
	var obj object
	if err := json.Unmarshal(jsonc.ToJSON(data), &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("expected a JSON object")
	}
	return obj, nil
}

func render(obj object) ([]byte, error) {
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func merge(dst, src object) {
	for key, value := range src {
		child, ok := dst[key].(object)
		if overlay, isObject := value.(object); ok && isObject {
			merge(child, overlay)
		} else {
			dst[key] = value
		}
	}
}

// parent walks a path without creating objects during lookups or deletes.
func parent(obj object, path []string, create bool) object {
	for _, part := range path[:len(path)-1] {
		next, ok := obj[part].(object)
		if !ok {
			if !create {
				return nil
			}
			next = object{}
			obj[part] = next
		}
		obj = next
	}
	return obj
}

// Apply merges objects recursively. Arrays and preserved values replace the
// entire corresponding value, including an explicit null.
func Apply(repoBase, osOverlay, localExisting []byte, preserveKeys []string) ([]byte, error) {
	base, err := parse(repoBase)
	if err != nil {
		return nil, fmt.Errorf("base: %w", err)
	}
	if len(osOverlay) > 0 {
		overlay, err := parse(osOverlay)
		if err != nil {
			return nil, fmt.Errorf("overlay: %w", err)
		}
		merge(base, overlay)
	}
	if len(localExisting) > 0 && len(preserveKeys) > 0 {
		local, err := parse(localExisting)
		if err != nil {
			return nil, fmt.Errorf("local settings: %w", err)
		}
		for _, key := range preserveKeys {
			path := strings.Split(key, ".")
			leaf := path[len(path)-1]
			if value, ok := parent(local, path, false)[leaf]; ok {
				parent(base, path, true)[leaf] = value
			}
		}
	}
	return render(base)
}

func remove(obj object, path []string) {
	key := path[0]
	if len(path) == 1 {
		delete(obj, key)
		return
	}
	child, ok := obj[key].(object)
	if !ok || len(child) == 0 {
		return
	}
	remove(child, path[1:])
	if len(child) == 0 {
		delete(obj, key)
	}
}

func Strip(localData []byte, stripKeys []string) ([]byte, error) {
	obj, err := parse(localData)
	if err != nil {
		return nil, err
	}
	for _, key := range stripKeys {
		remove(obj, strings.Split(key, "."))
	}
	return render(obj)
}

// Equal compares any two valid JSON or JSONC values, ignoring formatting.
func Equal(a, b []byte) bool {
	var left, right any
	return json.Unmarshal(jsonc.ToJSON(a), &left) == nil &&
		json.Unmarshal(jsonc.ToJSON(b), &right) == nil && reflect.DeepEqual(left, right)
}
