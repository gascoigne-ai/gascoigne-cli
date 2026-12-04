package weboptimizer

import (
	"errors"
	"fmt"

	"github.com/gascoigne-ai/gascoigne-cli/internal/compress/jsonx"
)

// Config holds the settings of each web dialect under its own key.
type Config struct {
	HTML   HTMLConfig   `yaml:"html"`
	HTTP   HTTPConfig   `yaml:"http"`
	ARIA   ARIAConfig   `yaml:"aria"`
	Search SearchConfig `yaml:"search"`
}

// Validate checks each dialect's settings and names the key of a bad one.
func (c *Config) Validate() error {
	for _, part := range []struct {
		key      string
		validate func() error
	}{{"http", c.HTTP.Validate}, {"aria", c.ARIA.Validate}, {"search", c.Search.Validate}} {
		if err := part.validate(); err != nil {
			return fmt.Errorf("%s: %w", part.key, err)
		}
	}
	return nil
}

// HTMLConfig sets whether links survive the conversion to markdown.
type HTMLConfig struct {
	// Links keeps hrefs as [text](url); false keeps link text only.
	Links bool `yaml:"links"`
}

// HTTPConfig tunes HTTP responses: the headers to drop, the JSON crusher for
// bodies and whether HTML links are kept.
type HTTPConfig struct {
	// DropHeaders are response headers (lowercase) that tell an agent nothing.
	DropHeaders []string `yaml:"drop_headers"`
	// JSON tunes the crusher for JSON bodies.
	JSON jsonx.Config `yaml:"json"`
	// Links keeps hrefs when HTML bodies become markdown.
	Links bool `yaml:"links"`
}

func (c *HTTPConfig) Validate() error {
	if len(c.DropHeaders) == 0 {
		return errors.New("drop_headers must not be empty")
	}
	return c.JSON.Validate()
}

// ARIAConfig caps runs of like siblings (menu links, list items, table rows).
type ARIAConfig struct {
	// MaxItems is the longest run of siblings with the same role kept whole.
	MaxItems int `yaml:"max_items"`
	// Head and Tail are the siblings kept from the start and end of a longer
	// run; ones matching the query attr are kept too.
	Head int `yaml:"head"`
	Tail int `yaml:"tail"`
}

func (c *ARIAConfig) Validate() error {
	if c.Head < 0 || c.Tail < 0 || c.Head+c.Tail >= c.MaxItems {
		return errors.New("head and tail must not be negative and head + tail must be below max_items")
	}
	return nil
}

// SearchConfig caps the links of one search.
type SearchConfig struct {
	// MaxLinks is the most links kept per Links: line; over it, the ones
	// matching the query best stay (in the engine's order).
	MaxLinks int `yaml:"max_links"`
}

func (c *SearchConfig) Validate() error {
	if c.MaxLinks < 1 {
		return errors.New("max_links must be at least 1")
	}
	return nil
}
