package filter

import "backend/libs/dynamicquery"

// KeyGroup is the heading a key is offered under in the filter bar.
type KeyGroup string

// Key is one thing a person can filter on. The embedded field is what the
// filter logic reads; the rest is how the filter bar shows the key.
type Key struct {
	dynamicquery.Field
	Label       string   `json:"label"`
	Description string   `json:"description"`
	KeyGroup    KeyGroup `json:"key_group"`
}

func IndexKeysByName(keys []Key) map[string]Key {
	byName := make(map[string]Key, len(keys))
	for _, key := range keys {
		byName[key.Name] = key
	}
	return byName
}

func keyFields(keys []Key) map[string]dynamicquery.Field {
	byName := make(map[string]dynamicquery.Field, len(keys))
	for _, key := range keys {
		byName[key.Name] = key.Field
	}
	return byName
}
