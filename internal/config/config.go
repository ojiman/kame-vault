// Package config reads kv.json from the data folder (design §9). It never
// writes it.
package config

import "errors"

// Config is a valid kv.json.
type Config struct{}

// Load reads and checks kv.json in dataDir. Unknown keys are an error, so that
// a typing mistake is not ignored.
func Load(dataDir string) (*Config, error) { return nil, errors.New("not implemented") }
