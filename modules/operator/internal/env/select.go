package env

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
)

// Item retains the JSON received by this helper, including value presence.
// It cannot restore numeric precision already lost before API retrieval.
type Item struct {
	Name      string          `json:"name"`
	Value     json.RawMessage `json:"value"`
	Secret    json.RawMessage `json:"secret"`
	Overwrite bool            `json:"overwrite"`
}

// Result is the selected textual value and destination for one name.
type Result struct {
	Name      string
	Value     string
	Secret    bool
	Overwrite bool
}

// Select converts and selects the final environment entries.
func Select(items []Item) ([]Result, error) {
	type winner struct {
		item   Item
		secret bool
	}
	winners := make(map[string]winner)
	var names []string
	for _, item := range items {
		if len(item.Value) == 0 {
			continue
		}
		secret, err := secretDestination(item.Secret)
		if err != nil {
			return nil, err
		}
		previous, exists := winners[item.Name]
		if exists && previous.secret && !secret {
			continue
		}
		if !exists {
			names = append(names, item.Name)
		}
		winners[item.Name] = winner{item: item, secret: secret}
	}
	var results []Result
	for _, name := range names {
		selected := winners[name]
		item := selected.item
		var compact bytes.Buffer
		if err := json.Compact(&compact, item.Value); err != nil {
			return nil, fmt.Errorf("invalid environment value JSON")
		}
		value := compact.String()
		if compact.Bytes()[0] == '"' {
			if err := json.Unmarshal(compact.Bytes(), &value); err != nil {
				return nil, fmt.Errorf("invalid environment string JSON")
			}
		}
		results = append(results, Result{
			Name:      item.Name,
			Value:     value,
			Secret:    selected.secret,
			Overwrite: item.Overwrite,
		})
	}
	return results, nil
}

func secretDestination(raw json.RawMessage) (bool, error) {
	if len(raw) == 0 {
		return false, nil
	}
	if !json.Valid(raw) {
		return false, fmt.Errorf("invalid environment secret JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return false, fmt.Errorf("invalid environment secret JSON")
	}
	switch value := value.(type) {
	case nil:
		return false, nil
	case bool:
		return value, nil
	case string:
		return value == "true", nil
	case json.Number:
		number, ok := new(big.Rat).SetString(string(value))
		return ok && number.Cmp(big.NewRat(1, 1)) == 0, nil
	default:
		return false, fmt.Errorf("environment secret must be boolean, number, string, or null")
	}
}
