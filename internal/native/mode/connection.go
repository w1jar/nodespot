package mode

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Connections are user-defined, named logins to a DMR+ (Homebrew) master. Each
// is a mode of its own: it has its own master, password, options and
// favorites, and appears everywhere a mode does. BrandMeister and TGIF stay
// single modes.
//
// A connection's mode ID is DMR ("dmr") for the first one, the connection
// every node that ran before connections existed has, and "dmr:<slug>" for
// each one added later. The slug is generated when the connection is created
// and never changes (renaming changes the Name only), so every stored
// reference to the ID (favorites, schedules, tunes, dial codes) stays valid.
// The ID is a plain mode name everywhere else: a key of the config's modes
// section, a column in the favorites table, a path segment of the control
// API (the colon is escaped as %3A in a URL).

// ConnectionPrefix starts the ID of every connection but the first.
const ConnectionPrefix = DMR + ":"

// Slug limits of a connection ID.
const (
	MinSlug = 1
	MaxSlug = 24
)

var slugRE = regexp.MustCompile(`^[a-z0-9-]+$`)

// BaseOf is the mode kind an ID belongs to: DMR for "dmr" and every
// "dmr:<slug>", the ID itself for any other mode.
func BaseOf(id string) string {
	if IsDMRPlus(id) {
		return DMR
	}
	return id
}

// IsDMRPlus reports whether id is a DMR+ connection: "dmr" or "dmr:<slug>"
// with a valid slug.
func IsDMRPlus(id string) bool {
	if id == DMR {
		return true
	}
	slug, ok := strings.CutPrefix(id, ConnectionPrefix)
	return ok && validSlug(slug)
}

// ValidConnectionID reports whether id may be the ID of a connection: the
// same as IsDMRPlus.
func ValidConnectionID(id string) bool { return IsDMRPlus(id) }

func validSlug(s string) bool {
	return len(s) >= MinSlug && len(s) <= MaxSlug && slugRE.MatchString(s)
}

// Connection is one user-defined DMR+ connection of the config.
type Connection struct {
	// ID is the mode ID (see ConnectionPrefix). Immutable.
	ID string `json:"id"`
	// Name is what the operator calls it ("DMR+ IPSC2", "FreeSTAR").
	Name string `json:"name"`
	// Preset names the preset the connection was created from ("freestar",
	// "ipsc2", "custom"). It is informational: the settings are the truth.
	Preset string `json:"preset,omitempty"`
}

// UnmarshalJSON reads a connection and drops "selfcarePending", which a build with the retired FreeSTAR
// Selfcare password feature wrote, so that config still loads (the strict decoder would refuse the key).
func (c *Connection) UnmarshalJSON(b []byte) error {
	type plain Connection
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if _, ok := raw["selfcarePending"]; !ok {
		return json.Unmarshal(b, (*plain)(c))
	}
	delete(raw, "selfcarePending")
	nb, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(nb, (*plain)(c))
}

// MaxConnectionName is the longest connection name, in characters.
const MaxConnectionName = 32

// CleanConnectionName trims name and checks it: not empty, at most
// MaxConnectionName characters, no control characters.
func CleanConnectionName(name string) (string, error) {
	n := strings.Join(strings.Fields(name), " ")
	switch {
	case n == "":
		return "", fmt.Errorf("the connection needs a name")
	case len([]rune(n)) > MaxConnectionName:
		return "", fmt.Errorf("the connection name must be at most %d characters", MaxConnectionName)
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("the connection name has a control character")
		}
	}
	return n, nil
}

// NewConnectionID returns a fresh "dmr:<slug>" ID that is not in taken. The
// slug is random: it does not depend on the name, so a rename never has to
// change an ID.
func NewConnectionID(taken func(id string) bool) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	for {
		var b [6]byte
		if _, err := rand.Read(b[:]); err != nil {
			panic(err) // crypto/rand does not fail on supported systems
		}
		s := make([]byte, len(b))
		for i, v := range b {
			s[i] = alphabet[int(v)%len(alphabet)]
		}
		id := ConnectionPrefix + string(s)
		if taken == nil || !taken(id) {
			return id
		}
	}
}
